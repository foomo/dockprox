//go:build darwin

package main

import (
	"context"
	"flag"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/log"
	"github.com/foomo/dockprox/internal/menubar"
	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/openconnect"
	"github.com/foomo/dockprox/pkg/secret"
	"github.com/pkg/errors"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

func main() {
	cfgPath := flag.String("config", "", "YAML config file (default: auto-resolve)")

	flag.Parse()

	if err := run(*cfgPath); err != nil {
		log.Error("menubar exited with error", "err", err)
		os.Exit(1)
	}
}

func run(cfgPath string) error {
	// Config is the user's own file, so cmd: references are trusted. Launched
	// from Finder, PATH lacks the Homebrew prefixes where op lives.
	secret.SetDefault(secret.New(secret.WithCmd(), secret.WithSearchDirs("/opt/homebrew/bin", "/usr/local/bin")))

	// firstRun is set when the app just wrote the default config: the
	// window opens on Overview, where the empty state starts the setup.
	firstRun := false

	if cfgPath == "" {
		resolved, created, err := menubar.Resolve()
		if err != nil {
			return err
		}

		cfgPath, firstRun = resolved, created
	}

	// Log setup must not depend on config validity: a bad config file is a
	// runtime condition surfaced via ctrl.Start() -> StateError, not a
	// reason to fail before the tray (and its log output) even exists.
	logPath, err := config.DefaultLogPath()
	if err != nil {
		return err
	}

	logWriter, err := config.OpenLogWriter(config.Defaults())
	if err != nil {
		return err
	}

	// The window's log page reads every line the logger writes from an
	// in-memory ring.
	emitter := menubar.NewEmitter()
	logSvc, logHooks := menubar.NewLogService(emitter)

	logger := log.NewWithOptions(io.MultiWriter(logWriter, logHooks.Writer), log.Options{ReportTimestamp: true})
	log.SetDefault(logger)

	ctrl := menubar.New(cfgPath, logger)
	cfgSvc, cfgHooks := menubar.NewConfigService(ctrl, cfgPath, emitter)

	settings, err := menubar.LoadSettings(menubar.SettingsPath())
	if err != nil {
		logger.Warn("settings", "err", err)
	}

	ctrl.SetAutoconnect(settings.AutoconnectOn())
	ctrl.SetTraffic(settings.TrafficOn())
	menubar.ApplyAppearance(settings.AppearanceMode())

	// Watch the config file whether or not Start succeeds, so fixing a bad
	// file applies it. The watcher hashes the file before Start reads it: a
	// save in between becomes an empty plan, and Apply waits for nothing
	// Start holds. The config service applies what it reports, including
	// the window's own saves.
	watchCtx, watchCancel := context.WithCancel(context.Background())

	watcher, err := menubar.NewWatcher(cfgPath, cfgHooks.OnChange, ctrl.SetConfigError)
	if err != nil {
		logger.Warn("watch config", "err", err)
		ctrl.SetConfigError(errors.Wrap(err, "watch config"))
		cfgHooks.NoWatcher()
	} else {
		go watcher.Run(watchCtx)
	}

	// The app exists only after the services; the hooks reach it when the
	// window calls, which is later.
	var app *application.App

	appSvc := menubar.NewAppService(menubar.SettingsPath(), ctrl, menubar.AppHooks{
		Version:     menubar.Version(),
		LogPath:     logPath,
		SudoersPath: openconnect.SudoersPath,
		Appearance:  menubar.ApplyAppearance,
		LoginItem:   func() (bool, error) { return app.Autostart.IsEnabled() },
		SetLoginItem: func(on bool) error {
			if on {
				return app.Autostart.Enable()
			}

			return app.Autostart.Disable()
		},
		Reveal:         func(path string) error { return menubar.RevealInFinder(context.Background(), path) },
		InstallSudoers: openconnect.InstallSudoersGUI,
		OpenPrivacySettings: func() error {
			return menubar.OpenPrivacySettings(context.Background())
		},
		FullDiskAccess: menubar.HasFullDiskAccess,
		ConfigPath:     cfgPath,
		LaunchChrome: func(ctx context.Context) error {
			return menubar.LaunchChromeFor(ctx, ctrl.Snapshot())
		},
	})

	// Notifications need the app bundle's identifier: run as a bare binary,
	// the service would fail to start, so there is none.
	// The map's traffic: sampled once a second while it is open.
	trafficSvc, trafficHooks := menubar.NewTrafficService(ctrl, emitter)

	services := menubar.Services(cfgSvc, logSvc, menubar.NewControlService(ctrl),
		menubar.NewCheckService(ctrl, cfgPath, emitter), appSvc, trafficSvc)

	var (
		notifier *notifications.NotificationService
		notify   menubar.Notify
	)

	if exe, err := os.Executable(); err == nil && strings.Contains(exe, ".app/Contents/MacOS/") {
		notifier = notifications.New()
		services = append(services, application.NewService(notifier))
		notify = func(id, title, body string) {
			err := notifier.SendNotification(notifications.NotificationOptions{ID: id, Title: title, Body: body})
			if err != nil {
				logger.Debug("notify", "err", err)
			}
		}
	}

	app = application.New(application.Options{
		Name: "Dockprox",
		Mac: application.MacOptions{
			ActivationPolicy: application.ActivationPolicyAccessory,
		},
		Services: services,
		Assets:   application.AssetOptions{Handler: menubar.AssetHandler()},
	})

	emitter.Bind(app.Event.Emit)

	win := menubar.NewWindow(app)
	logHooks.SetVisible(win.Visible)
	trafficHooks.SetVisible(win.Visible)

	menubar.NewTray(app, ctrl, logger, win, notify)

	if notifier != nil {
		notifier.OnNotificationResponse(func(r notifications.NotificationResult) {
			if r.Error == nil {
				menubar.OpenNote(app, win, r.Response.ID)
			}
		})
	}

	// Start off the UI thread: it reads the config, validates ssh keys and
	// binds every listener, which would otherwise leave the menu bar
	// unresponsive for as long as that takes. The tray renders the
	// resulting state via its controller subscription.
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		if firstRun {
			win.Show()
		}

		if notifier != nil {
			go func() {
				if _, err := notifier.RequestNotificationAuthorization(); err != nil {
					logger.Debug("notification authorization", "err", err)
				}
			}()
		}

		go func() {
			if err := ctrl.Start(); err != nil {
				logger.Warn("auto-start failed", "err", err)
			}
		}()
	})

	// After sleep, connection states may be stale until the next keepalive;
	// the window shows "Checking…" meanwhile.
	app.Event.OnApplicationEvent(events.Common.SystemDidWake, func(*application.ApplicationEvent) {
		emitter.Emit(menubar.EventWake, time.Now().Format(time.RFC3339))
	})

	app.OnShutdown(func() {
		watchCancel()

		_ = ctrl.Stop()
	})

	sigCh := make(chan os.Signal, 1)

	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		logger.Info("signal received, quitting")
		app.Quit()
	}()

	return app.Run()
}
