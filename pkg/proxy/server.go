package proxy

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
	// Listen is the address the server binds to (e.g. "127.0.0.1:8888").
	Listen string
	// Router picks the Dialer for each request's host. Required.
	Router upstream.Router
	// Logger receives structured log lines. Required.
	Logger *log.Logger
}

// Server is a bypass-by-default HTTP(S) proxy. Serve blocks until the
// context is cancelled or the listener closes.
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

	if opts.Router == nil {
		return nil, errors.New("router required")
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
