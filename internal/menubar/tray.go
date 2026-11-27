//go:build darwin

package menubar

import (
	"runtime"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/log"
	"github.com/wailsapp/wails/v3/pkg/application"
)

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
}

// NewTray creates the system tray and wires it to the controller.
// The tray rebuilds its menu and icon whenever the controller's state changes.
func NewTray(app *application.App, ctrl *ProxyController, logger *log.Logger, win *Window) *Tray {
	t := &Tray{
		app:     app,
		systray: app.SystemTray.New(),
		win:     win,
		ctrl:    ctrl,
		logger:  logger,
	}

	ctrl.OnApproval(newForeground(app, logger, win.Visible).set)

	t.applyIcon(ctrl.Snapshot())
	t.rebuildMenu()

	ctrl.Subscribe(func(s Status) {
		application.InvokeAsync(func() {
			t.applyIcon(s)
			t.rebuildMenu()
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
		if err := fn(); err != nil {
			t.logger.Warn(label, "err", err)
		}

		t.busy.Store(false)

		application.InvokeAsync(func() {
			t.applyIcon(t.ctrl.Snapshot())
			t.rebuildMenu()
		})
	}()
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

// rebuildMenu builds the small menu: the version and status lines, the
// connections to open and close, Check a host, the window and Restart.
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

	menu.Add("Open Dockprox…").OnClick(func(_ *application.Context) {
		t.win.Show()
	})

	menu.AddSeparator()

	// Rebuilds everything from the file, without opening the window.
	menu.Add("Restart").OnClick(func(_ *application.Context) {
		t.runBusy("restart", t.ctrl.Restart)
	}).SetEnabled(snap.State == StateRunning)

	menu.Add("Quit Dockprox").OnClick(func(_ *application.Context) {
		t.app.Quit()
	})

	t.systray.SetMenu(menu)
}
