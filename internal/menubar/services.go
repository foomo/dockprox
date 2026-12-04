//go:build darwin || server

package menubar

import (
	"context"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func init() {
	application.RegisterEvent[Applied](EventConfigChanged)
	application.RegisterEvent[StatusView](EventStatus)
	application.RegisterEvent[[]string](EventLogLines)
	application.RegisterEvent[CheckProgress](EventCheckProgress)
	application.RegisterEvent[string](EventWake)
	application.RegisterEvent[string](EventCheckHost)
	application.RegisterEvent[string](EventNavigate)
	application.RegisterEvent[TrafficView](EventTraffic)
}

// Services returns the services the window binds to. The Wails bindings
// generator finds them through the application.NewService calls.
func Services(cfg *ConfigService, log *LogService, ctl *ControlService, check *CheckService, app *AppService, traffic *TrafficService) []application.Service {
	return []application.Service{
		application.NewService(cfg),
		application.NewService(log),
		application.NewService(ctl),
		application.NewService(check),
		application.NewService(app),
		application.NewService(traffic),
	}
}

// ServiceStartup starts sending new log lines to the window.
func (l *LogService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	l.start(ctx)

	return nil
}

// ServiceShutdown stops sending log lines.
func (l *LogService) ServiceShutdown() error {
	l.shutdown()

	return nil
}

// ServiceStartup sets the lifetime of the traffic samples.
func (t *TrafficService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	t.start(ctx)

	return nil
}

// ServiceShutdown stops sending traffic samples.
func (t *TrafficService) ServiceShutdown() error {
	t.shutdown()

	return nil
}
