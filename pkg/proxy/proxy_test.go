package proxy_test

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/charmbracelet/log"
	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/match"
	"github.com/foomo/dockprox/pkg/proxy"
	"github.com/foomo/dockprox/pkg/supervisor"
	"github.com/foomo/dockprox/pkg/upstream"
)

func setup(t *testing.T, cfg *config.Config) (string, func()) {
	t.Helper()

	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}

	routes, pool, err := supervisor.Build(cfg)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = pool.Close() })

	ctx, cancel := context.WithCancel(context.Background())

	srv, err := proxy.NewServer(ctx, proxy.Options{
		Listen: "127.0.0.1:0",
		Router: routes,
		Logger: log.New(io.Discard),
	})
	if err != nil {
		cancel()
		t.Fatal(err)
	}

	go func() { _ = srv.Serve(ctx) }()

	for srv.Addr() == "" {
		time.Sleep(5 * time.Millisecond)
	}

	return srv.Addr(), func() { cancel(); _ = srv.Close() }
}

func TestProxy_Bypass_HTTPS(t *testing.T) {
	backend := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer backend.Close()

	addr, stop := setup(t, &config.Config{Listen: "127.0.0.1:0", LogLevel: "info"})
	defer stop()

	client := &http.Client{Transport: &http.Transport{
		Proxy:           http.ProxyURL(&url.URL{Scheme: "http", Host: addr}),
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}}

	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, backend.URL, nil)

	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if string(body) != "ok" {
		t.Fatalf("body=%q", body)
	}
}

func TestProxy_Forward_HTTP(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("plain"))
	}))
	defer backend.Close()

	addr, stop := setup(t, &config.Config{Listen: "127.0.0.1:0", LogLevel: "info"})
	defer stop()

	client := &http.Client{Transport: &http.Transport{
		Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: addr}),
	}}

	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, backend.URL, nil)

	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if string(body) != "plain" {
		t.Fatalf("body=%q", body)
	}
}

func TestProxy_MalformedCONNECT(t *testing.T) {
	addr, stop := setup(t, &config.Config{Listen: "127.0.0.1:0", LogLevel: "info"})
	defer stop()

	c, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	_, _ = c.Write([]byte("GARBAGE\r\n\r\n"))
	buf := make([]byte, 64)

	n, _ := c.Read(buf)
	if !strings.Contains(string(buf[:n]), "400") && !strings.Contains(string(buf[:n]), "405") {
		t.Fatalf("expected 4xx, got %q", buf[:n])
	}
}

// countingDialer dials a fixed backend and counts its dials.
type countingDialer struct {
	backend string
	n       atomic.Int32
}

func (d *countingDialer) Name() string { return "counting" }

func (d *countingDialer) Dial(ctx context.Context, _ string) (net.Conn, error) {
	d.n.Add(1)

	return (&net.Dialer{}).DialContext(ctx, "tcp", d.backend)
}

// TestProxy_RoutesSwap checks that a Routes swap between two requests
// routes the second one by the new rules.
func TestProxy_RoutesSwap(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("plain"))
	}))
	defer backend.Close()

	first := &countingDialer{backend: backend.Listener.Addr().String()}
	second := &countingDialer{backend: backend.Listener.Addr().String()}

	routes := &supervisor.Routes{}
	store := func(d upstream.Dialer) {
		m, err := match.New([]match.Rule{{Pattern: "*.swap.test", Upstream: "u"}}, map[string]struct{}{"u": {}})
		if err != nil {
			t.Fatal(err)
		}

		routes.Store(m, upstream.NewRegistryFrom(map[string]upstream.Dialer{"u": d}))
	}

	store(first)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	srv, err := proxy.NewServer(ctx, proxy.Options{
		Listen: "127.0.0.1:0", Router: routes, Logger: log.New(io.Discard),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	go func() { _ = srv.Serve(ctx) }()

	client := &http.Client{Transport: &http.Transport{
		Proxy:             http.ProxyURL(&url.URL{Scheme: "http", Host: srv.Addr()}),
		DisableKeepAlives: true,
	}}

	request := func() {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://a.swap.test/", nil)

		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()

		if body, _ := io.ReadAll(resp.Body); string(body) != "plain" {
			t.Fatalf("body=%q", body)
		}
	}

	request()
	store(second)
	request()

	if first.n.Load() != 1 || second.n.Load() != 1 {
		t.Fatalf("dials: first=%d second=%d, want 1 and 1", first.n.Load(), second.n.Load())
	}
}

// Serve returns only after its listener is closed: nothing accepts on the
// address any more and it can be bound again right away.
func TestProxy_ServeReleasesAddress(t *testing.T) {
	cfg := &config.Config{Listen: "127.0.0.1:0"}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}

	routes, pool, err := supervisor.Build(cfg)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = pool.Close() })

	for range 5000 {
		ctx, cancel := context.WithCancel(t.Context())

		srv, err := proxy.NewServer(ctx, proxy.Options{Listen: "127.0.0.1:0", Router: routes, Logger: log.New(io.Discard)})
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
