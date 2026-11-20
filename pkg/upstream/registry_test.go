package upstream_test

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/upstream"
)

// fakeOpenConnectPath puts no-op openconnect and ocproxy binaries on PATH,
// which is all NewOpenConnect checks in ocproxy mode.
func fakeOpenConnectPath(t *testing.T) {
	t.Helper()

	dir := t.TempDir()
	for _, name := range []string{"openconnect", "ocproxy"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestBuild_Types(t *testing.T) {
	fakeOpenConnectPath(t)

	key := writeTestKey(t)

	for _, tc := range []struct {
		u    config.Upstream
		want any
	}{
		{config.Upstream{Type: config.UpstreamDirect}, &upstream.DirectDialer{}},
		{config.Upstream{Type: config.UpstreamSocks5, Addr: "127.0.0.1:1"}, &upstream.Socks5Dialer{}},
		{config.Upstream{Type: config.UpstreamHTTP, URL: "http://127.0.0.1:1"}, &upstream.HTTPDialer{}},
		{config.Upstream{Type: config.UpstreamForward, Addr: "127.0.0.1:1"}, &upstream.ForwardDialer{}},
		{config.Upstream{Type: config.UpstreamSSH, Host: "127.0.0.1", KeyFile: key, HostKey: "SHA256:test"}, &upstream.SSHDialer{}},
		{config.Upstream{
			Type: config.UpstreamOpenConnect, Server: "https://vpn.example.com",
			Auth: &config.UpstreamAuth{Username: "u", Password: "p"},
		}, &upstream.OpenConnectDialer{}},
	} {
		t.Run(tc.u.Type, func(t *testing.T) {
			d, err := upstream.Build("x", tc.u, nil)
			if err != nil {
				t.Fatalf("Build: %v", err)
			}

			if got, want := reflect.TypeOf(d), reflect.TypeOf(tc.want); got != want {
				t.Fatalf("type = %v, want %v", got, want)
			}

			if d.Name() != "x" {
				t.Fatalf("Name = %q", d.Name())
			}
		})
	}
}

func TestBuild_SSHDialsThroughVia(t *testing.T) {
	sshAddr, hostFP, _ := startSSHServer(t)
	echoAddr := echoServer(t)

	host, portStr, _ := net.SplitHostPort(sshAddr)
	port, _ := strconv.Atoi(portStr)

	via := &viaDialer{}

	d, err := upstream.Build("bastion", config.Upstream{
		Type: config.UpstreamSSH, Host: host, Port: port,
		User: "tester", KeyFile: writeTestKey(t), HostKey: hostFP,
	}, via)
	if err != nil {
		t.Fatal(err)
	}

	ssh, ok := d.(*upstream.SSHDialer)
	if !ok {
		t.Fatalf("Build returned %T", d)
	}

	t.Cleanup(func() { _ = ssh.Close() })

	c, err := d.Dial(t.Context(), echoAddr)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}

	_ = c.Close()

	if got := via.dialed.Load(); got != sshAddr {
		t.Fatalf("via dialed %v, want %s", got, sshAddr)
	}
}

func TestBuild_MissingSecretTool(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	_, err := upstream.Build("s", config.Upstream{
		Type: config.UpstreamSocks5, Addr: "127.0.0.1:1",
		Auth: &config.UpstreamAuth{Username: "op://vault/item/user", Password: "p"},
	}, nil)
	if err == nil {
		t.Fatal("Build succeeded without the op tool on PATH")
	}
}

func TestNewRegistryFrom(t *testing.T) {
	a := upstream.NewDirect("a")

	reg := upstream.NewRegistryFrom(map[string]upstream.Dialer{"a": a})

	if d, ok := reg.Get("a"); !ok || d != a {
		t.Fatalf("Get(a) = %v, %v", d, ok)
	}

	if _, ok := reg.Get("b"); ok {
		t.Fatal("Get(b) found an unknown name")
	}

	if reg.Direct() == nil {
		t.Fatal("Direct() is nil")
	}
}

// upVia records Up calls, like a VPN via upstream.
type upVia struct {
	viaDialer
	ups atomic.Int32
}

func (v *upVia) Up(context.Context) error {
	v.ups.Add(1)
	return nil
}

func TestSSHDialer_UpWithDoneContextSkipsVia(t *testing.T) {
	via := &upVia{}

	d, err := upstream.NewSSH("bastion", config.Upstream{
		Type: config.UpstreamSSH, Host: "127.0.0.1", KeyFile: writeTestKey(t), HostKey: "SHA256:test",
	}, via)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = d.Close() })

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if err := d.Up(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Up with a done context: err=%v, want context.Canceled", err)
	}

	if got := via.ups.Load(); got != 0 {
		t.Fatalf("via.Up called %d times, want 0", got)
	}
}
