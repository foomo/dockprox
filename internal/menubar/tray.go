//go:build darwin

package menubar

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/log"
	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/openconnect"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// probeBudget bounds a whole forward-probe round. The probes run
// concurrently and each is capped at ProbeTimeout, so this is a backstop
// against a wedged resolver rather than a per-endpoint deadline.
const probeBudget = 2 * time.Second

// launchTimeout bounds the Chrome launch (profile mkdir plus fork/exec).
// Both are local, so this only trips if the filesystem is wedged — e.g. a
// stalled network home directory.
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
	logPath string
	busy    atomic.Bool
	// autostart caches Autostart.IsEnabled() so rebuildMenu never makes
	// that call on the UI thread.
	autostart atomic.Bool
	// forwardUp caches the last ProbeForwards verdict (map[name]bool) so
	// rebuildMenu never dials on the UI thread. Refreshed off-thread when
	// the menu opens; nil until the first probe completes.
	forwardUp atomic.Pointer[map[string]bool]
	// probing guards against overlapping probes when the menu is opened
	// repeatedly in quick succession.
	probing atomic.Bool
	// blinkStop stops the icon blink while an upstream connects; nil when
	// not blinking. blinkOn is the frame shown. Both are only touched on
	// the UI thread.
	blinkStop chan struct{}
	blinkOn   bool
}

// NewTray creates the system tray and wires it to the controller.
// The tray rebuilds its menu and icon whenever the controller's state changes.
func NewTray(app *application.App, ctrl *ProxyController, logger *log.Logger, logPath string, win *Window) *Tray {
	t := &Tray{
		app:     app,
		systray: app.SystemTray.New(),
		win:     win,
		ctrl:    ctrl,
		logger:  logger,
		logPath: logPath,
	}

	ctrl.OnApproval(newForeground(app, logger, win.Visible).set)

	t.refreshAutostart()
	t.applyIcon(ctrl.Snapshot())
	t.rebuildMenu()

	ctrl.Subscribe(func(s Status) {
		application.InvokeAsync(func() {
			t.applyIcon(s)
			t.rebuildMenu()
		})
	})

	// Both click handlers open the menu themselves. Wails only falls back
	// to native menu tracking when the corresponding handler is nil (see
	// systrayPreClickCallback), so setting them is what gives us a
	// Go-side "menu is opening" signal at all — and the left click needs
	// the explicit OpenMenu it would otherwise have gotten natively.
	//
	// Probing dials the network, so it cannot happen inside rebuildMenu
	// on the UI thread. Kick it off here and rebuild once the verdicts
	// land: the menu opens immediately showing the previous verdicts,
	// then updates in place a few hundred milliseconds later.
	open := func() {
		t.rebuildMenu()
		t.systray.OpenMenu()
		t.refreshForwards()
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

// refreshForwards probes the configured forwards off the UI thread and
// rebuilds the menu with the result. A probe already in flight wins; this
// call then returns immediately rather than queueing a duplicate.
func (t *Tray) refreshForwards() {
	if !t.probing.CompareAndSwap(false, true) {
		return
	}

	forwards := t.ctrl.Snapshot().Forwards
	if len(forwards) == 0 {
		t.probing.Store(false)

		return
	}

	go func() {
		defer t.probing.Store(false)

		ctx, cancel := context.WithTimeout(context.Background(), probeBudget)
		defer cancel()

		up := ProbeForwards(ctx, forwards)
		t.forwardUp.Store(&up)

		application.InvokeAsync(t.rebuildMenu)
	}()
}

// Refresh re-reads the start-at-login state and repaints the menu, after
// the window changed it or installed the sudoers file.
func (t *Tray) Refresh() {
	go func() {
		t.refreshAutostart()
		application.InvokeAsync(t.rebuildMenu)
	}()
}

// refreshAutostart re-reads the autostart state into the cache. Called at
// startup (before the event loop runs) and after a successful toggle, both
// of which are off the menu-build path.
func (t *Tray) refreshAutostart() {
	enabled, err := t.app.Autostart.IsEnabled()
	if err != nil {
		t.logger.Warn("autostart status", "err", err)

		return
	}

	t.autostart.Store(enabled)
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

func (t *Tray) rebuildMenu() {
	snap := t.ctrl.Snapshot()
	menu := t.app.NewMenu()

	menu.Add("🏄‍♂️ " + version).OnClick(func(_ *application.Context) {
		if err := openReleases(); err != nil {
			t.logger.Warn("open releases", "err", err)
		}
	})

	if snap.State == StateError && snap.LastError != nil {
		menu.Add(fmt.Sprintf("⚠️ %s", snap.LastError)).SetEnabled(false)
	}

	if !snap.LastApply.At.IsZero() {
		menu.Add(fmt.Sprintf("Applied %s: %s", snap.LastApply.At.Format("15:04"), snap.LastApply.Summary)).SetEnabled(false)
	}

	if snap.ConfigError != nil {
		menu.Add(fmt.Sprintf("⚠️ Config not applied: %s", snap.ConfigError)).SetEnabled(false)
	}

	// Tun mode needs a sudoers drop-in, and Start fails for lack of it.
	// Install it one-time through the macOS authorization dialog, then
	// Start again.
	if errors.Is(snap.LastError, openconnect.ErrSudoers) {
		menu.Add("🔐 Install VPN sudoers…").OnClick(func(_ *application.Context) {
			t.runBusy("install sudoers", func() error {
				if err := openconnect.InstallSudoersGUI(context.Background()); err != nil {
					return err
				}

				return t.ctrl.Start()
			})
		})
	}

	menu.AddSeparator()

	menu.Add("☎︎ Listeners").SetEnabled(false)

	if snap.ListenAddr != "" {
		menu.Add("◉ " + snap.ListenAddr).SetEnabled(false)
	}

	// Listeners, grouped with the HTTP proxy row above: one row each,
	// click to start/stop it — see tunnelRow.
	for _, ts := range snap.Tunnels {
		name := ts.Name

		// Glyph and click action are derived together — see tunnelRow.
		glyph, label, action := tunnelRow(ts)

		item := menu.Add(glyph + " " + label)
		item.SetEnabled(snap.State == StateRunning)

		if action == tunnelActionStop {
			item.OnClick(func(_ *application.Context) {
				t.runBusy("stop tunnel "+name, func() error {
					return t.ctrl.StopTunnel(name)
				})
			})
		} else {
			item.OnClick(func(_ *application.Context) {
				t.runBusy("start tunnel "+name, func() error {
					return t.ctrl.StartTunnel(name)
				})
			})
		}
	}

	// Upstreams: ssh and openconnect connections, click to connect or
	// disconnect (see upstreamRow), then forwards.
	if len(snap.Upstreams)+len(snap.Forwards) > 0 {
		menu.AddSeparator()
		menu.Add("⬆︎ Upstreams").SetEnabled(false)
	}

	for _, us := range snap.Upstreams {
		name := us.Name
		glyph, label, connect := upstreamRow(us)

		item := menu.Add(glyph + " " + label)
		item.SetEnabled(snap.State == StateRunning)

		if connect {
			item.OnClick(func(_ *application.Context) {
				t.runBusy("connect "+name, func() error {
					return t.ctrl.ConnectUpstream(name)
				})
			})
		} else {
			item.OnClick(func(_ *application.Context) {
				t.runBusy("disconnect "+name, func() error {
					return t.ctrl.DisconnectUpstream(name)
				})
			})
		}
	}

	// Forwards: glyph reflecting whether the configured endpoint currently
	// accepts a connection. They have nothing to connect or disconnect, so
	// the rows are informational only.
	up := t.forwardUp.Load()

	if len(snap.Forwards) > 0 {
		menu.AddSeparator()
		menu.Add("➡︎ Forwards").SetEnabled(false)
	}

	for _, fs := range snap.Forwards {
		// "?" until the first probe returns, so an unprobed forward is not
		// misreported as down.
		glyph := "?"

		if up != nil {
			if reachable, ok := (*up)[fs.Name]; ok {
				glyph = "○"

				if reachable {
					glyph = "◉"
				}
			}
		}

		menu.Add(fmt.Sprintf("%s %s (%s): %s", glyph, fs.Name, config.UpstreamForward, fs.Addr)).SetEnabled(false)
	}

	// Everything that is not a listener or upstream lives in Settings, so
	// the top level stays a status view.
	menu.AddSeparator()

	menu.Add("Open window…").OnClick(func(_ *application.Context) {
		t.win.Show()
	})

	settings := menu.AddSubmenu("⚙︎ Settings")

	// Isolated Chrome instance pointed at the local proxy.
	chrome := settings.Add("▶︎ Chrome Sandbox")
	chrome.SetEnabled(snap.State == StateRunning)
	chrome.OnClick(func(_ *application.Context) {
		t.runBusy("launch chrome", func() error {
			ctx, cancel := context.WithTimeout(context.Background(), launchTimeout)
			defer cancel()

			return LaunchChrome(ctx, snap.ListenAddr, snap.Chrome)
		})
	})

	// Proxy lifecycle controls.
	settings.AddSeparator()

	if snap.State == StateRunning {
		settings.Add("⏹︎ Stop").OnClick(func(_ *application.Context) {
			t.runBusy("stop", t.ctrl.Stop)
		})
	} else {
		settings.Add("▶︎ Start").OnClick(func(_ *application.Context) {
			t.runBusy("start", t.ctrl.Start)
		})
	}

	settings.Add("↺ Restart").OnClick(func(_ *application.Context) {
		t.runBusy("restart", t.ctrl.Restart)
	}).SetEnabled(snap.State == StateRunning)

	// Applies the saved file without a restart; only what changed is
	// rebuilt, so unrelated ssh and VPN sessions stay up.
	settings.Add("⟳ Apply config").OnClick(func(_ *application.Context) {
		t.runBusy("apply config", func() error {
			b, err := os.ReadFile(snap.ConfigPath)
			if err != nil {
				t.ctrl.SetConfigError(err)
				return err
			}

			_, err = t.ctrl.ApplyBytes(b, "menu")

			return err
		})
	}).SetEnabled(snap.State == StateRunning)

	// Toggles.
	settings.AddSeparator()

	autoconnect := t.ctrl.Autoconnect()

	settings.Add(checkGlyph(autoconnect) + " Autoconnect").OnClick(func(_ *application.Context) {
		t.runBusy("toggle autoconnect", func() error {
			on := !autoconnect
			if err := UpdateSettings(SettingsPath(), func(s *Settings) { s.Autoconnect = &on }); err != nil {
				return err
			}

			t.ctrl.SetAutoconnect(on)

			return nil
		})
	})

	// Read the cached value rather than calling Autostart.IsEnabled() here:
	// that is a synchronous SMAppService call, and rebuildMenu runs on the
	// UI thread on every controller notify. refreshAutostart keeps the
	// cache current off-thread.
	autostartEnabled := t.autostart.Load()

	settings.Add(checkGlyph(autostartEnabled) + " Start at Login").OnClick(func(_ *application.Context) {
		t.runBusy("toggle autostart", func() error {
			var err error
			if autostartEnabled {
				err = t.app.Autostart.Disable()
			} else {
				err = t.app.Autostart.Enable()
			}

			if err != nil {
				return err
			}

			t.refreshAutostart()

			return nil
		})
	})

	// Logs and config path: click to reveal in Finder.
	settings.AddSeparator()

	// Reveal only forks `open` and never waits, so it cannot stall the UI
	// thread the way the lifecycle actions can — no runBusy needed.
	settings.Add("↗ Reveal logs in Finder").OnClick(func(_ *application.Context) {
		if err := RevealInFinder(context.Background(), t.logPath); err != nil {
			t.logger.Warn("reveal", "err", err)
		}
	})

	settings.Add("↗ Reveal config in Finder").OnClick(func(_ *application.Context) {
		if err := RevealInFinder(context.Background(), snap.ConfigPath); err != nil {
			t.logger.Warn("reveal", "err", err)
		}
	})

	// Only once tun mode's drop-in is installed; see openconnect.SudoersPath.
	if _, err := os.Stat(openconnect.SudoersPath); err == nil {
		settings.Add("↗ Reveal sudoers in Finder").OnClick(func(_ *application.Context) {
			if err := RevealInFinder(context.Background(), openconnect.SudoersPath); err != nil {
				t.logger.Warn("reveal", "err", err)
			}
		})
	}

	// Quit isolated at the bottom.
	menu.AddSeparator()

	menu.Add("⏏︎ Quit").OnClick(func(_ *application.Context) {
		t.app.Quit()
	})

	t.systray.SetMenu(menu)
}

// checkGlyph renders a toggle's state as a menu glyph.
func checkGlyph(on bool) string {
	if on {
		return "☑︎"
	}

	return "□"
}
