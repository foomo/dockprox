package listener

import (
	"context"

	"github.com/charmbracelet/log"
	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/portforward"
	"github.com/foomo/dockprox/pkg/socks5server"
	"github.com/foomo/dockprox/pkg/upstream"
	"github.com/pkg/errors"
)

// Server is a bound listener. Serve blocks until ctx is cancelled or the
// listener closes.
type Server interface {
	Serve(ctx context.Context) error
	Addr() string
	Close() error
}

// New binds l. A pinned listener (l.Upstream set) sends every connection
// through pinned, which the caller resolves; an unpinned one routes by r.
// ctx is used only for binding.
func New(
	ctx context.Context,
	l config.Listener,
	pinned upstream.Dialer,
	r upstream.Router,
	logger *log.Logger,
) (Server, error) {
	var d upstream.Dialer

	if l.Upstream != "" {
		if pinned == nil {
			return nil, errors.Errorf("upstream %q: no dialer", l.Upstream)
		}

		d = pinned
	}

	switch l.Type {
	case "", config.ListenerSocks5:
		return socks5server.NewServer(ctx, socks5server.Options{
			Listen: l.Listen, Dialer: d, Router: r, Logger: logger,
		})
	case config.ListenerTCP:
		return portforward.NewServer(ctx, portforward.Options{
			Listen: l.Listen, Target: l.Target, Dialer: d, Router: r, Logger: logger,
		})
	default:
		return nil, errors.Errorf("listener type %q: unknown", l.Type)
	}
}
