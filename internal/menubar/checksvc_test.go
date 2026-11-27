package menubar_test

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/foomo/dockprox/internal/menubar"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// checkEnv is a controller over a config with an ssh upstream, a forward
// to a local listener, and a shadowed rule.
type checkEnv struct {
	ctrl *menubar.ProxyController
	svc  *menubar.CheckService
	emit *fakeEmitter
}

func newCheckEnv(t *testing.T, sshAddr, hostFP string) *checkEnv {
	t.Helper()

	dir := t.TempDir()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}

			_ = c.Close()
		}
	}()

	host, port, err := net.SplitHostPort(sshAddr)
	require.NoError(t, err)

	yaml := fmt.Sprintf(`version: 1
listen: 127.0.0.1:0
upstreams:
  jump:
    type: ssh
    host: %s
    port: %s
    user: tester
    keyFile: %s
    hostKey: %q
  fwd:
    type: forward
    addr: %s
rules:
  - match: "*.example.com"
    upstream: jump
  - match: "ok.test"
    upstream: fwd
  - match: "api.example.com"
    upstream: fwd
`, host, port, writeTestKey(t, dir), hostFP, ln.Addr())

	path := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(yaml), 0o600))

	env := &checkEnv{ctrl: menubar.New(path, newTestLogger()), emit: &fakeEmitter{}}
	env.svc = menubar.NewCheckService(env.ctrl, path, env.emit)

	t.Cleanup(func() { _ = env.ctrl.Stop() })

	return env
}

func (e *checkEnv) start(t *testing.T) {
	t.Helper()

	require.NoError(t, e.ctrl.Start())
	waitUntil(t, menubar.StateRunning, e.ctrl)
}

func TestCheckService_Route(t *testing.T) {
	sshAddr, hostFP := startTestSSHServer(t)
	env := newCheckEnv(t, sshAddr, hostFP)

	assert.Equal(t, menubar.RouteResult{Invalid: "Enter a host name, host:port or URL."}, env.svc.Route("a b"))

	// Stopped: the file answers.
	got := env.svc.Route("https://API.example.com/v2/")
	assert.Equal(t, menubar.RouteResult{
		Target:       menubar.Target{Host: "api.example.com", Port: 443, DefaultPort: true},
		Rule:         &menubar.RuleRef{Pattern: "*.example.com", Upstream: "jump", RuleIndex: 0},
		UpstreamType: "ssh",
		Shadowed:     []menubar.RuleRef{{Pattern: "api.example.com", Upstream: "fwd", RuleIndex: 2}},
		FromFile:     true,
	}, got)

	env.start(t)

	got = env.svc.Route("docker.io:5000")
	assert.Equal(t, menubar.RouteResult{Target: menubar.Target{Host: "docker.io", Port: 5000}}, got)

	got = env.svc.Route("ok.test")
	require.NotNil(t, got.Rule)
	assert.Equal(t, "fwd", got.Rule.Upstream)
	assert.False(t, got.FromFile)
}

func TestCheckService_Paths(t *testing.T) {
	sshAddr, hostFP := startTestSSHServer(t)
	env := newCheckEnv(t, sshAddr, hostFP)

	assert.Equal(t, []menubar.PathView{
		{Upstream: "jump", Type: "ssh", Patterns: []string{"*.example.com"}},
		{Upstream: "fwd", Type: "forward", Patterns: []string{"ok.test", "api.example.com"}},
	}, env.svc.Paths())
}

func TestCheckService_Test(t *testing.T) {
	sshAddr, hostFP := startTestSSHServer(t)
	env := newCheckEnv(t, sshAddr, hostFP)

	res := env.svc.Test("t0", "ok.test", false)
	require.NotNil(t, res.Failure)
	assert.Equal(t, menubar.FailStopped, res.Failure.Kind)

	env.start(t)

	res = env.svc.Test("t1", "ok.test", false)
	assert.True(t, res.OK, "%+v", res.Failure)
	assert.Equal(t, "fwd", res.Upstream)
	assert.NotEmpty(t, res.At)

	res = env.svc.Test("t2", freePort(t), false)
	assert.False(t, res.OK)
	assert.Equal(t, "direct", res.Upstream)
	require.NotNil(t, res.Failure)
	assert.Equal(t, menubar.FailRefused, res.Failure.Kind)

	// The test server connects but refuses every channel.
	res = env.svc.Test("t3", "x.example.com", true)
	assert.Equal(t, "jump", res.Upstream)
	require.NotNil(t, res.Failure)
	assert.Equal(t, menubar.FailOther, res.Failure.Kind)
	assert.Contains(t, res.Failure.Detail, "no channels")

	assert.Contains(t, env.emit.named(menubar.EventCheckProgress), menubar.CheckProgress{ID: "t3", Hop: "jump"})
}

func TestCheckService_TestTimesOutPerHop(t *testing.T) {
	env := newCheckEnv(t, startStalledSSHServer(t), fixedFingerprint())
	menubar.SetHopTimeoutForTest(env.svc, 200*time.Millisecond)
	env.start(t)

	res := env.svc.Test("t", "x.example.com", true)
	require.NotNil(t, res.Failure)
	assert.Equal(t, menubar.FailTimeout, res.Failure.Kind)
	assert.Equal(t, "jump", res.Failure.Hop)
	assert.Equal(t, "jump", res.Hop)
}

func TestCheckService_Cancel(t *testing.T) {
	env := newCheckEnv(t, startStalledSSHServer(t), fixedFingerprint())
	env.start(t)

	done := make(chan menubar.TestResult, 1)

	go func() { done <- env.svc.Test("t", "x.example.com", true) }()

	require.Eventually(t, func() bool {
		return len(env.emit.named(menubar.EventCheckProgress)) > 0
	}, 5*time.Second, 10*time.Millisecond)

	env.svc.Cancel("t")

	select {
	case res := <-done:
		require.NotNil(t, res.Failure)
		assert.Equal(t, menubar.FailCancelled, res.Failure.Kind)
	case <-time.After(5 * time.Second):
		t.Fatal("Cancel did not end the test")
	}

	env.svc.Cancel("unknown")
}
