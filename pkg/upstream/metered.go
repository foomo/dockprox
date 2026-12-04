package upstream

import (
	"context"
	"net"

	"github.com/foomo/dockprox/pkg/meter"
)

// MeteredDialer counts the bytes of the conns its Dialer returns.
type MeteredDialer struct {
	Dialer

	c *meter.Counter
}

// Metered returns d with the conns it dials counted by c, or d itself when
// c is nil.
func Metered(d Dialer, c *meter.Counter) Dialer {
	if c == nil || d == nil {
		return d
	}

	return &MeteredDialer{Dialer: d, c: c}
}

// Dial implements Dialer.
func (m *MeteredDialer) Dial(ctx context.Context, hostPort string) (net.Conn, error) {
	conn, err := m.Dialer.Dial(ctx, hostPort)
	if err != nil {
		return nil, err //nolint:wrapcheck // the dialer's own errors, unchanged
	}

	return m.c.Conn(conn), nil
}

// Unwrap returns the counted Dialer.
func (m *MeteredDialer) Unwrap() Dialer { return m.Dialer }

// MeteredRouter counts the bytes of the conns its Router's dialers return.
type MeteredRouter struct {
	Router

	c *meter.Counter
}

// MeterRouter returns r with the conns of every route counted by c, or r
// itself when c is nil.
func MeterRouter(r Router, c *meter.Counter) Router {
	if c == nil || r == nil {
		return r
	}

	return &MeteredRouter{Router: r, c: c}
}

// Route implements Router.
func (m *MeteredRouter) Route(host string) Dialer { return Metered(m.Router.Route(host), m.c) }
