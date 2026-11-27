//go:build darwin

package menubar

import (
	"context"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/log"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// launchTimeout bounds the Chrome launch (profile mkdir plus `open`).
const launchTimeout = 10 * time.Second

// blinkInterval is how long each frame of the connecting blink shows.
const blinkInterval = 500 * time.Millisecond

// Tray binds a ProxyController to a Wails v3 system tray.
type Tray struct {
	app     *application.App
	systray *application.SystemTray
	win     *Window
	ctrl    *ProxyController
	logger  *log.Logger
	busy    atomic.Bool
	// blinkStop stops the icon blink while an upstream connects; nil when
	// not blinking. blinkOn is the frame shown. Both are only touched on
	// the UI thread.
	blinkStop chan struct{}
	blinkOn   bool
	// notify posts a notification, or is nil when the app cannot (not run
	// as Dockprox.app). prev is the last snapshot, the base notes are
	// worked out against; only touched on the UI thread.
	notify Notify
	prev   Status
}

// Notify posts a macOS notification; id replaces an earlier one with the
// same id.
type Notify func(id, title, body string)

// NewTray creates the system tray and wires it to the controller.
// The tray rebuilds its menu and icon whenever the controller's state
// changes, and posts upstream state changes through notify, which may be
// nil.
func NewTray(app *application.App, ctrl *ProxyController, logger *log.Logger, win *Window, notify Notify) *Tray {
	t := &Tray{
		app:     app,
		systray: app.SystemTray.New(),
		win:     win,
		ctrl:    ctrl,
		logger:  logger,
		notify:  notify,
	}

	ctrl.OnApproval(newForeground(app, logger, win.Visible).set)

	first := ctrl.Snapshot()
	t.prev = first
	t.applyIcon(first)
	t.rebuildMenu()

	ctrl.Subscribe(func(s Status) {
		application.InvokeAsync(func() {
			t.applyIcon(s)
			t.rebuildMenu()
			t.postNotes(s)
		})
	})

	// Both click handlers open the menu themselves: Wails only falls back
	// to native menu tracking when the handler is nil, and rebuilding on
	// open shows the latest state.
	open := func() {
		t.rebuildMenu()
		t.systray.OpenMenu()
	}

	t.systray.OnClick(open)
	t.systray.OnRightClick(open)

	return t
}

// runBusy runs fn off the UI thread, holding the tray in its busy state
// until it returns. Every menu action that touches the filesystem, binds a
// listener, or waits on a goroutine goes through here: Wails dispatches
// OnClick on the UI thread, so doing that work inline freezes the menu bar
// for the duration.
//
// The CompareAndSwap below is what prevents overlapping actions: a second
// click while one is in flight is rejected outright. The menu is
// deliberately NOT rebuilt to paint that busy state — doing so greyed out
// the row the user had just clicked (and every other row) for as long as
// the action ran, which for a tunnel means the whole SSH dial including any
// agent confirmation prompt. The guard does not need the menu's help.
func (t *Tray) runBusy(label string, fn func() error) {
	if !t.busy.CompareAndSwap(false, true) {
		t.logger.Warn("busy", "action", label)

		return
	}

	go func() {
		err := fn()
		if err != nil {
			t.logger.Warn(label, "err", err)
		}

		t.busy.Store(false)

		application.InvokeAsync(func() {
			t.applyIcon(t.ctrl.Snapshot())
			t.rebuildMenu()
		})

		t.alert(label, err)
	}()
}

// postNotes notifies what changed since the last status (see
// statusNotes). A request for approval always posts. A result posts unless
// the window is open, which shows it. A failed connect posts unless the
// window is open or a menu action runs, whose alert says it; an alert
// (not started, config not applied, port not listening) only unless a menu
// action runs. Run it on the UI thread.
func (t *Tray) postNotes(s Status) {
	notes := statusNotes(t.prev, s)
	t.prev = s

	if t.notify == nil {
		return
	}

	visible, busy := t.win.Visible(), t.busy.Load()

	for _, n := range notes {
		skip := map[string]bool{
			noteProgress: false,
			noteResult:   visible,
			noteFailure:  visible || busy,
			noteAlert:    busy,
		}[n.kind]
		if skip {
			continue
		}

		go t.notify(n.id, n.title, n.body)
	}
}

// OpenNote opens the window on the section a clicked notification is
// about: Connections for a connection, Local ports for a local port, else
// Overview.
func OpenNote(app *application.App, win *Window, id string) {
	win.Show()
	app.Event.Emit(EventNavigate, noteSection(id))
}

// alert shows a failed menu action in a dialog: the menu has no room for
// the reason, and the log is out of sight. Call it off the UI thread:
// Show waits on the UI thread itself.
func (t *Tray) alert(action string, err error) {
	a, ok := failureAlert(action, err)
	if !ok {
		return
	}

	// An accessory app's dialog opens behind the active app otherwise.
	application.InvokeSync(func() { _ = activateApp() })

	d := t.app.Dialog.Warning().SetTitle(a.title).SetMessage(a.message)

	if a.privacy {
		d.AddButton("Open Full Disk Access").OnClick(func() {
			if err := OpenPrivacySettings(context.Background()); err != nil {
				t.logger.Warn("open privacy settings", "err", err)
			}
		})
	}

	d.AddButton("Open Dockprox").OnClick(t.win.Show)
	d.SetDefaultButton(d.AddButton("OK"))
	d.Show()
}

// applyIcon sets the tray icon from the proxy lifecycle state alone. It
// deliberately ignores t.busy: most menu actions (toggling one tunnel,
// launching Chrome, toggling autostart) leave the proxy running, so dimming
// the global icon for them read as the proxy restarting. Actions that do
// change the state — Start, Stop, Restart — move the icon on their own,
// because the controller notifies.
//
// While an upstream connects (see upstreamConnecting) the icon blinks
// between the running and stopped images instead.
func (t *Tray) applyIcon(st Status) {
	if upstreamConnecting(st) {
		if t.blinkStop == nil {
			t.blinkStop = make(chan struct{})
			go t.blink(t.blinkStop)
		}

		return
	}

	if t.blinkStop != nil {
		close(t.blinkStop)
		t.blinkStop = nil
		t.blinkOn = false
	}

	if st.State == StateRunning {
		t.setIcon(iconRunning)
	} else {
		t.setIcon(iconStopped)
	}
}

// blink flips the icon every blinkInterval until stop closes.
func (t *Tray) blink(stop <-chan struct{}) {
	ticker := time.NewTicker(blinkInterval)
	defer ticker.Stop()

	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			application.InvokeAsync(t.blinkTick)
		}
	}
}

// blinkTick shows the next blink frame. It runs on the UI thread; a tick
// queued before the blink stopped finds blinkStop nil and does nothing.
func (t *Tray) blinkTick() {
	if t.blinkStop == nil {
		return
	}

	t.blinkOn = !t.blinkOn

	if t.blinkOn {
		t.setIcon(iconStopped)
	} else {
		t.setIcon(iconRunning)
	}
}

func (t *Tray) setIcon(icon []byte) {
	if runtime.GOOS == "darwin" {
		t.systray.SetTemplateIcon(icon)
	} else {
		t.systray.SetIcon(icon)
	}
}

// rebuildMenu builds the small menu: the version and status lines and the
// window, the connections to open and close, Check a host, Launch Chrome,
// Restart and Quit.
// Everything else lives in the window.
func (t *Tray) rebuildMenu() {
	snap := t.ctrl.Snapshot()
	menu := t.app.NewMenu()

	menu.Add("🏄‍♂️ " + version).OnClick(func(_ *application.Context) {
		if err := openReleases(); err != nil {
			t.logger.Warn("open releases", "err", err)
		}
	})
	menu.Add(menuStatus(snap)).SetEnabled(false)

	menu.Add("Open Dockprox…").OnClick(func(_ *application.Context) {
		t.win.Show()
	})

	// Connections: ssh and openconnect, click to connect or disconnect
	// (see upstreamRow). Only while running; stopped, there is nothing to
	// open.
	if snap.State == StateRunning && len(snap.Upstreams) > 0 {
		menu.AddSeparator()

		for _, us := range snap.Upstreams {
			name := us.Name
			glyph, label, connect := upstreamRow(us)

			action, run := "disconnect", t.ctrl.DisconnectUpstream
			if connect {
				action, run = "connect", t.ctrl.ConnectUpstream
			}

			menu.Add(glyph + " " + label).OnClick(func(_ *application.Context) {
				t.runBusy(action+" "+name, func() error { return run(name) })
			})
		}
	}

	menu.AddSeparator()

	menu.Add("Check a host…").OnClick(func(_ *application.Context) {
		t.win.Show()
		t.app.Event.Emit(EventCheckHost, "")
	})

	// Isolated Chrome profile pointed at the proxy; needs it running.
	menu.Add("Launch Chrome").OnClick(func(_ *application.Context) {
		t.runBusy("launch Chrome", func() error {
			ctx, cancel := context.WithTimeout(context.Background(), launchTimeout)
			defer cancel()

			return LaunchChrome(ctx, snap.ListenAddr, snap.Chrome)
		})
	}).SetEnabled(snap.State == StateRunning)

	menu.AddSeparator()

	// Rebuilds everything from the file, without opening the window.
	menu.Add("↺ Restart").OnClick(func(_ *application.Context) {
		t.runBusy("restart", t.ctrl.Restart)
	}).SetEnabled(snap.State == StateRunning)

	menu.Add("⏏︎ Quit Dockprox").OnClick(func(_ *application.Context) {
		t.app.Quit()
	})

	t.systray.SetMenu(menu)
}
