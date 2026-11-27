package socks5server

import (
	"context"
	"net"

	"github.com/foomo/dockprox/internal/serve"

	"github.com/charmbracelet/log"
	"github.com/foomo/dockprox/pkg/upstream"
	"github.com/pkg/errors"
)

// Options configures a Server.
type Options struct {
	// Listen is the address the server binds to (e.g. "127.0.0.1:1080").
	Listen string
	// Router picks the Dialer for each requested host. Required without
	// Dialer.
	Router upstream.Router
	// Dialer, when set, handles every connection regardless of host. This
	// is the per-tunnel listener mode; Router is then unused and may be
	// nil.
	Dialer upstream.Dialer
	// Logger receives structured log lines. Required.
	Logger *log.Logger
}

// Server is a SOCKS5 server accepting no-auth CONNECT requests. Serve
// blocks until the context is cancelled or the listener closes.
type Server struct {
	opts Options
	ln   net.Listener
}

// NewServer returns a Server bound to opts.Listen. The listener is held
// until Serve runs; callers may inspect Addr() to discover the bound
// address (useful when Listen specifies port 0). The supplied context is
// used only for the listener handshake; Serve uses its own ctx.
func NewServer(ctx context.Context, opts Options) (*Server, error) {
	if opts.Logger == nil {
		return nil, errors.New("logger required")
	}

	if opts.Dialer == nil && opts.Router == nil {
		return nil, errors.New("dialer or router required")
	}

	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", opts.Listen)
	if err != nil {
		return nil, errors.Wrap(err, "listen")
	}

	return &Server{opts: opts, ln: ln}, nil
}

// Addr returns the listener's resolved address (host:port).
func (s *Server) Addr() string { return s.ln.Addr().String() }

// Close releases the listener.
func (s *Server) Close() error { return s.ln.Close() }

// Serve accepts connections until ctx is cancelled or the listener closes.
// The listener is closed before Serve returns.
func (s *Server) Serve(ctx context.Context) error { return serve.Accept(ctx, s.ln, s.handle) }

func (s *Server) pick(host string) upstream.Dialer {
	if s.opts.Dialer != nil {
		return s.opts.Dialer
	}

	return s.opts.Router.Route(host)
}
