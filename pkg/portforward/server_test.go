package portforward_test

import (
	"context"
	"io"
	"net"
	"testing"

	"github.com/charmbracelet/log"
	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/match"
	"github.com/foomo/dockprox/pkg/portforward"
	"github.com/foomo/dockprox/pkg/supervisor"
	"github.com/foomo/dockprox/pkg/upstream"
)

// echoServer echoes every connection until the client half-closes.
func echoServer(t *testing.T) string {
	t.Helper()

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}

			go func() {
				defer c.Close()

				_, _ = io.Copy(c, c)
			}()
		}
	}()

	return ln.Addr().String()
}

// recordingDialer dials directly and records the requested target.
type recordingDialer struct{ got chan string }

func (d *recordingDialer) Name() string { return "rec" }

func (d *recordingDialer) Dial(ctx context.Context, hostPort string) (net.Conn, error) {
	d.got <- hostPort

	return (&net.Dialer{}).DialContext(ctx, "tcp", hostPort)
}

func serve(t *testing.T, opts portforward.Options) string {
	t.Helper()

	opts.Listen = "127.0.0.1:0"
	opts.Logger = log.New(io.Discard)

	srv, err := portforward.NewServer(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}

	go func() { _ = srv.Serve(t.Context()) }()

	return srv.Addr()
}

// roundTrip writes msg, half-closes, and returns everything read back.
func roundTrip(t *testing.T, addr, msg string) string {
	t.Helper()

	c, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	if _, err := c.Write([]byte(msg)); err != nil {
		t.Fatal(err)
	}

	tc, ok := c.(*net.TCPConn)
	if !ok {
		t.Fatalf("conn is %T, want *net.TCPConn", c)
	}

	_ = tc.CloseWrite()

	got, err := io.ReadAll(c)
	if err != nil {
		t.Fatal(err)
	}

	return string(got)
}

func TestServer_PinnedDialerForwardsToTarget(t *testing.T) {
	target := echoServer(t)
	d := &recordingDialer{got: make(chan string, 1)}

	addr := serve(t, portforward.Options{Target: target, Dialer: d})

	// The response arrives although the client half-closed first.
	if got := roundTrip(t, addr, "ping"); got != "ping" {
		t.Fatalf("echo = %q, want %q", got, "ping")
	}

	if got := <-d.got; got != target {
		t.Fatalf("dialed %q, want %q", got, target)
	}
}

func TestServer_RoutesTargetHostByRules(t *testing.T) {
	target := echoServer(t)
	_, port, _ := net.SplitHostPort(target)

	// db.routed.test matches a rule pointing at a forward upstream that lands on
	// the echo server, proving the target's host went through the matcher.
	cfg := &config.Config{Upstreams: map[string]config.Upstream{
		"fwd": {Type: config.UpstreamForward, Addr: target},
	}}

	cfg.Rules = []config.Rule{{Match: "db.routed.test", Upstream: "fwd"}}

	routes, pool, err := supervisor.Build(cfg)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = pool.Close() })

	addr := serve(t, portforward.Options{Target: "db.routed.test:" + port, Router: routes})

	if got := roundTrip(t, addr, "via rules"); got != "via rules" {
		t.Fatalf("echo = %q", got)
	}
}

// TestServer_RoutesSwap checks that a Routes swap between two connections
// routes the second one through the new rules' dialer.
func TestServer_RoutesSwap(t *testing.T) {
	target := echoServer(t)
	_, port, _ := net.SplitHostPort(target)

	first := &recordingDialer{got: make(chan string, 1)}
	second := &recordingDialer{got: make(chan string, 1)}

	routes := &supervisor.Routes{}
	store := func(d upstream.Dialer) {
		m, err := match.New([]match.Rule{{Pattern: "127.0.0.1", Upstream: "u"}}, map[string]struct{}{"u": {}})
		if err != nil {
			t.Fatal(err)
		}

		routes.Store(m, upstream.NewRegistryFrom(map[string]upstream.Dialer{"u": d}))
	}

	store(first)

	addr := serve(t, portforward.Options{Target: "127.0.0.1:" + port, Router: routes})

	if got := roundTrip(t, addr, "one"); got != "one" {
		t.Fatalf("echo = %q", got)
	}

	store(second)

	if got := roundTrip(t, addr, "two"); got != "two" {
		t.Fatalf("echo = %q", got)
	}

	if len(first.got) != 1 || len(second.got) != 1 {
		t.Fatalf("dials: first=%d second=%d, want 1 and 1", len(first.got), len(second.got))
	}
}

// Serve returns only after its listener is closed: nothing accepts on the
// address any more and it can be bound again right away.
func TestServer_ServeReleasesAddress(t *testing.T) {
	for range 5000 {
		ctx, cancel := context.WithCancel(t.Context())

		srv, err := portforward.NewServer(ctx, portforward.Options{
			Listen: "127.0.0.1:0", Target: "127.0.0.1:1", Dialer: upstream.NewDirect("d"),
			Logger: log.New(io.Discard),
		})
		if err != nil {
			t.Fatal(err)
		}

		addr := srv.Addr()
		done := make(chan error, 1)

		go func() { done <- srv.Serve(ctx) }()

		cancel()

		if err := <-done; err != nil {
			t.Fatal(err)
		}

		if c, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", addr); err == nil {
			_ = c.Close()

			t.Fatalf("%s accepts after Serve returned", addr)
		}
	}
}
