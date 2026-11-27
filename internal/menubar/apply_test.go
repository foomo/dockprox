package menubar_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/foomo/dockprox/internal/menubar"
	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/sshclient"
	"github.com/foomo/dockprox/pkg/upstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeConn stands in for an ssh dialer: it never dials a bastion, and the
// test drives its state.
type fakeConn struct {
	name string

	state      atomic.Int32
	onChange   atomic.Pointer[func()]
	regBlock   chan struct{} // OnStateChange waits on it when set
	autoOn     atomic.Bool
	autoSet    atomic.Bool
	downs      atomic.Int32
	closes     atomic.Int32
	ctxDoneAtD atomic.Bool // the last Up's ctx was done when Down ran
	lastErr    atomic.Pointer[error]

	mu    sync.Mutex
	upCtx context.Context //nolint:containedctx // recorded for assertions
}

func (f *fakeConn) Name() string { return f.name }

func (f *fakeConn) Dial(ctx context.Context, hostPort string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "tcp", hostPort)
}

func (f *fakeConn) SetAutoconnect(on bool) {
	f.autoOn.Store(on)
	f.autoSet.Store(true)
}

func (f *fakeConn) Up(ctx context.Context) error {
	f.mu.Lock()
	f.upCtx = ctx
	f.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}

	f.set(sshclient.ConnConnected)

	return nil
}

func (f *fakeConn) Down() {
	f.mu.Lock()
	if f.upCtx != nil {
		f.ctxDoneAtD.Store(f.upCtx.Err() != nil)
	}
	f.mu.Unlock()

	f.downs.Add(1)
	f.set(sshclient.ConnUnknown)
}

func (f *fakeConn) Close() error {
	f.closes.Add(1)
	return nil
}

func (f *fakeConn) State() sshclient.ConnState { return sshclient.ConnState(f.state.Load()) }

func (f *fakeConn) LastError() error {
	if p := f.lastErr.Load(); p != nil {
		return *p
	}

	return nil
}

func (f *fakeConn) OnStateChange(fn func()) {
	if f.regBlock != nil {
		<-f.regBlock
	}

	f.onChange.Store(&fn)
}

func (f *fakeConn) set(s sshclient.ConnState) {
	if sshclient.ConnState(f.state.Swap(int32(s))) == s {
		return
	}

	if fn := f.onChange.Load(); fn != nil {
		(*fn)()
	}
}

// fakeBuild builds a fakeConn for every ssh upstream and the real dialer
// for any other type.
type fakeBuild struct {
	mu     sync.Mutex
	built  []*fakeConn
	latest map[string]*fakeConn
	fail   string        // building this name fails
	hold   string        // building this name waits on release
	held   chan struct{} // closed when the held build starts
	rel    chan struct{}
	block  bool // new fakes block in OnStateChange until unblock
	unblk  chan struct{}
}

func newFakeBuild() *fakeBuild {
	return &fakeBuild{latest: map[string]*fakeConn{}}
}

func (b *fakeBuild) build(name string, u config.Upstream, via upstream.Dialer) (upstream.Dialer, error) {
	b.mu.Lock()
	fail, hold, held, rel := b.fail, b.hold, b.held, b.rel
	b.mu.Unlock()

	if name == hold && rel != nil {
		close(held)
		<-rel
	}

	if name == fail {
		return nil, errors.New("fake build failed")
	}

	if u.Type != config.UpstreamSSH {
		return upstream.Build(name, u, via)
	}

	f := &fakeConn{name: name}

	b.mu.Lock()
	if b.block {
		f.regBlock = b.unblk
	}

	b.built = append(b.built, f)
	b.latest[name] = f
	b.mu.Unlock()

	return f, nil
}

func (b *fakeBuild) get(name string) *fakeConn {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.latest[name]
}

func (b *fakeBuild) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()

	return len(b.built)
}

// holdBuild makes the next build of name wait until the returned release
// is called; started is closed once that build runs.
func (b *fakeBuild) holdBuild(name string) (<-chan struct{}, func()) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.hold = name
	b.held = make(chan struct{})
	b.rel = make(chan struct{})
	rel := b.rel

	var once sync.Once

	return b.held, func() { once.Do(func() { close(rel) }) }
}

// cfgText builds a config file: KEY and FP in body are replaced with a test
// key path and a host key fingerprint.
func cfgText(t *testing.T, dir, listen, body string) []byte {
	t.Helper()

	key := filepath.Join(dir, "id_ed25519")
	if _, err := os.Stat(key); err != nil {
		key = writeTestKey(t, dir)
	}

	body = strings.ReplaceAll(body, "KEY", key)
	body = strings.ReplaceAll(body, "FP", fixedFingerprint())

	return []byte("version: 1\nlisten: " + listen + "\nlogLevel: error\n" + body)
}

// abBody is a config with ssh upstreams a and b, each used by a rule.
const abRules = "rules:\n  - match: a.test\n    upstream: a\n  - match: b.test\n    upstream: b\n"

func abBody() string {
	return "upstreams:\n" + sshUp("a") + sshUp("b") + abRules
}

func sshUp(name string) string {
	return "  " + name + ":\n    type: ssh\n    host: " + name + ".invalid\n    keyFile: KEY\n    hostKey: \"FP\"\n"
}

type harness struct {
	t    *testing.T
	dir  string
	path string
	b    *fakeBuild
	c    *menubar.ProxyController
}

// newHarness writes text as the config file and returns a controller using
// fake ssh dialers. It does not start it.
func newHarness(t *testing.T, listen, body string) *harness {
	t.Helper()

	dir := t.TempDir()
	h := &harness{t: t, dir: dir, path: filepath.Join(dir, "config.yaml"), b: newFakeBuild()}
	require.NoError(t, os.WriteFile(h.path, cfgText(t, dir, listen, body), 0o600))

	h.c = menubar.New(h.path, newTestLogger(), menubar.WithBuildFunc(h.b.build))

	t.Cleanup(func() { _ = h.c.Stop() })

	return h
}

func startHarness(t *testing.T, listen, body string) *harness {
	t.Helper()

	h := newHarness(t, listen, body)
	require.NoError(t, h.c.Start())
	require.Equal(t, menubar.StateRunning, h.c.Snapshot().State)

	return h
}

func (h *harness) cfg(listen, body string) *config.Config {
	h.t.Helper()

	cfg, err := config.LoadBytes(cfgText(h.t, h.dir, listen, body))
	require.NoError(h.t, err)

	return cfg
}

func (h *harness) apply(listen, body string) menubar.ApplyResult {
	h.t.Helper()

	res, err := h.c.Apply(h.cfg(listen, body), "test")
	require.NoError(h.t, err)

	return res
}

func (h *harness) tunnel(name string) menubar.TunnelStatus {
	h.t.Helper()

	for _, ts := range h.c.Snapshot().Tunnels {
		if ts.Name == name {
			return ts
		}
	}

	h.t.Fatalf("tunnel %q not found", name)

	return menubar.TunnelStatus{}
}

// ports returns n distinct free addresses; see freePort.
func ports(t *testing.T, n int) []string {
	t.Helper()

	out := make([]string, n)
	for i := range out {
		out[i] = freePort(t)
	}

	return out
}

func listening(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		return false
	}

	_ = c.Close()

	return true
}

func eventually(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	eventuallyf(t, cond, func() string { return msg })
}

func eventuallyf(t *testing.T, cond func() bool, msg func() string) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatal(msg())
}

// holdAddr takes addr until the test ends or the returned func runs.
func holdAddr(t *testing.T, addr string) func() {
	t.Helper()

	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr)
	require.NoError(t, err)

	var once sync.Once

	free := func() { once.Do(func() { _ = ln.Close() }) }
	t.Cleanup(free)

	return free
}

func TestApply_RuleOnlyChange(t *testing.T) {
	p := ports(t, 2)
	proxyAddr, sock := p[0], p[1]
	body := "upstreams:\n" + sshUp("a") + "listeners:\n  - listen: " + sock + "\nrules:\n  - match: a.test\n    upstream: a\n"
	h := startHarness(t, proxyAddr, body)

	builds := h.b.count()
	a := h.b.get("a")
	open, err := net.Dial("tcp", sock)
	require.NoError(t, err)

	defer open.Close()

	res := h.apply(proxyAddr, body+"  - match: b.test\n    upstream: a\n")

	assert.Equal(t, "rules changed", res.Summary)
	assert.Equal(t, builds, h.b.count(), "no dialer built")
	assert.Equal(t, int32(0), a.closes.Load(), "no dialer closed")
	assert.Equal(t, proxyAddr, h.c.Snapshot().ListenAddr)
	assert.Equal(t, menubar.TunnelListening, h.tunnel(sock).State)

	// The connection accepted before the apply is still open: a read times
	// out instead of hitting EOF.
	require.NoError(t, open.SetReadDeadline(time.Now().Add(50*time.Millisecond)))

	_, err = open.Read(make([]byte, 1))

	var ne net.Error
	assert.True(t, errors.As(err, &ne) && ne.Timeout(), "connection closed by the apply: %v", err)
	assert.False(t, h.c.Snapshot().LastApply.At.IsZero())
}

func TestApply_SSHChangedReplacesOnlyIt(t *testing.T) {
	p := ports(t, 2)
	proxyAddr, pinned := p[0], p[1]
	body := func(host string) string {
		return "upstreams:\n" + sshUp("a") + strings.Replace(sshUp("b"), "b.invalid", host, 1) +
			"listeners:\n  - listen: " + pinned + "\n    upstream: b\nrules:\n  - match: a.test\n    upstream: a\n"
	}
	h := startHarness(t, proxyAddr, body("b.invalid"))

	a, oldB := h.b.get("a"), h.b.get("b")
	require.NoError(t, h.c.ConnectUpstream("b"))
	eventually(t, func() bool { return h.tunnel(pinned).State == menubar.TunnelListening }, "pinned tunnel not bound")

	res := h.apply(proxyAddr, body("b2.invalid"))

	assert.Equal(t, int32(1), oldB.closes.Load(), "changed dialer closed once")
	assert.Equal(t, a, h.b.get("a"), "other ssh upstream keeps its dialer")
	assert.Equal(t, int32(0), a.closes.Load())
	assert.Contains(t, res.Summary, "1 session(s) cut")
	assert.Equal(t, menubar.TunnelStopped, h.tunnel(pinned).State, "pinned tunnel waits for the new dialer")

	newB := h.b.get("b")
	require.NotSame(t, oldB, newB)
	newB.set(sshclient.ConnConnected)
	eventuallyf(t, func() bool { return h.tunnel(pinned).State == menubar.TunnelListening },
		func() string {
			return fmt.Sprintf("pinned tunnel not rebound on the new dialer: %+v, b=%v", h.tunnel(pinned), h.b.get("b").State())
		})
	require.NoError(t, h.tunnel(pinned).Err)
}

func TestApply_ListenerAddedOnConnectedUpstreamBinds(t *testing.T) {
	p := ports(t, 2)
	proxyAddr, sock := p[0], p[1]
	body := "upstreams:\n" + sshUp("a") + "rules:\n  - match: a.test\n    upstream: a\n"
	h := startHarness(t, proxyAddr, body)

	require.NoError(t, h.c.ConnectUpstream("a"))
	eventually(t, func() bool { return h.b.get("a").State() == sshclient.ConnConnected }, "not connected")

	h.apply(proxyAddr, body+"listeners:\n  - listen: "+sock+"\n    upstream: a\n")

	eventually(t, func() bool { return h.tunnel(sock).State == menubar.TunnelListening }, "listener not bound by the apply")
	require.NoError(t, h.tunnel(sock).Err)
}

func TestApply_AutoconnectPushedBeforeRoutesStore(t *testing.T) {
	proxyAddr := freePort(t)
	body := "upstreams:\n" + sshUp("a") + "rules:\n  - match: a.test\n    upstream: a\n"
	h := startHarness(t, proxyAddr, body)
	h.c.SetAutoconnect(false)

	var seen atomic.Bool

	menubar.SetBeforeRoutesStoreForTest(h.c, func() {
		if f := h.b.get("b"); f != nil && f.autoSet.Load() && !f.autoOn.Load() {
			seen.Store(true)
		}
	})

	h.apply(proxyAddr, "upstreams:\n"+sshUp("a")+sshUp("b")+
		"rules:\n  - match: a.test\n    upstream: a\n  - match: b.test\n    upstream: b\n")

	assert.True(t, seen.Load(), "new dialer did not have autoconnect off before the routes were stored")
}

func TestApply_RemovedUpstreamClosedOnce(t *testing.T) {
	proxyAddr := freePort(t)
	h := startHarness(t, proxyAddr, "upstreams:\n"+sshUp("a")+sshUp("b")+
		"rules:\n  - match: a.test\n    upstream: a\n  - match: b.test\n    upstream: b\n")

	b := h.b.get("b")
	h.apply(proxyAddr, "upstreams:\n"+sshUp("a")+"rules:\n  - match: a.test\n    upstream: a\n")

	assert.Equal(t, int32(1), b.closes.Load())
	assert.Equal(t, int32(1), b.downs.Load())
}

func TestApply_ListenerChanges(t *testing.T) {
	p := ports(t, 4)
	proxyAddr, s1, s2, fwd := p[0], p[1], p[2], p[3]
	h := startHarness(t, proxyAddr, "listeners:\n  - listen: "+s1+"\n")

	open, err := net.Dial("tcp", s1)
	require.NoError(t, err)

	defer open.Close()

	// s1 removed, s2 added.
	h.apply(proxyAddr, "listeners:\n  - listen: "+s2+"\n")
	assert.True(t, listening(s2), "added listener serves")
	assert.False(t, listening(s1), "removed listener refuses")

	require.NoError(t, open.SetReadDeadline(time.Now().Add(50*time.Millisecond)))

	_, err = open.Read(make([]byte, 1))

	var ne net.Error
	assert.True(t, errors.As(err, &ne) && ne.Timeout(), "accepted connection closed by unbind: %v", err)

	// s2 changes type: rebound on the same address.
	h.apply(proxyAddr, "upstreams:\n  f:\n    type: forward\n    addr: "+fwd+"\nlisteners:\n  - type: tcp\n    listen: "+s2+"\n    target: x.test:1\n    upstream: f\n")
	assert.True(t, listening(s2))
	assert.Equal(t, "f", h.tunnel(s2).Upstream)
}

func TestApply_StoppedTunnelStaysStoppedOnRebind(t *testing.T) {
	p := ports(t, 2)
	proxyAddr, sock := p[0], p[1]
	h := startHarness(t, proxyAddr, "listeners:\n  - type: tcp\n    listen: "+sock+"\n    target: a.test:1\n")

	require.NoError(t, h.c.StopTunnel(sock))
	h.apply(proxyAddr, "listeners:\n  - type: tcp\n    listen: "+sock+"\n    target: b.test:1\n")

	assert.Equal(t, menubar.TunnelStopped, h.tunnel(sock).State)
	assert.False(t, listening(sock))
}

func TestApply_ListenerBindFailureIsItemError(t *testing.T) {
	p := ports(t, 2)
	proxyAddr, sock := p[0], p[1]
	h := startHarness(t, proxyAddr, "")
	free := holdAddr(t, sock)

	res, err := h.c.ApplyBytes(cfgText(t, h.dir, proxyAddr,
		"upstreams:\n  d:\n    type: direct\nlisteners:\n  - listen: "+sock+"\n    upstream: d\n"), "test")
	require.NoError(t, err)
	require.Len(t, res.Items, 1)
	assert.Equal(t, "listener", res.Items[0].Kind)

	// The tunnel carries the bind error, not ConfigError, as at Start, so
	// nothing goes stale once StartTunnel binds it.
	require.NoError(t, h.c.Snapshot().ConfigError)
	require.Error(t, h.tunnel(sock).Err)

	free()
	require.NoError(t, h.c.StartTunnel(sock))
	assert.True(t, listening(sock))
	require.NoError(t, h.tunnel(sock).Err)
}

// A listener that cannot bind at Start fails on its own: the proxy and
// the other listeners run, and Try again binds it once the address is free.
func TestStart_ListenerBindFailureIsItemError(t *testing.T) {
	p := ports(t, 3)
	proxyAddr, taken, other := p[0], p[1], p[2]
	free := holdAddr(t, taken)

	h := startHarness(t, proxyAddr, "listeners:\n  - type: tcp\n    listen: "+taken+"\n    target: a.test:1\n"+
		"  - type: tcp\n    listen: "+other+"\n    target: b.test:1\n")

	assert.True(t, listening(proxyAddr))
	assert.True(t, listening(other))
	assert.Equal(t, menubar.TunnelStopped, h.tunnel(taken).State)
	require.Error(t, h.tunnel(taken).Err)
	assert.Contains(t, h.tunnel(taken).Err.Error(), "address already in use")

	free()
	require.NoError(t, h.c.StartTunnel(taken))
	assert.True(t, listening(taken))
	require.NoError(t, h.tunnel(taken).Err)
}

func TestApply_PrepareFailureChangesNothing(t *testing.T) {
	p := ports(t, 2)
	proxyAddr, sock := p[0], p[1]
	body := "upstreams:\n" + sshUp("a") + "rules:\n  - match: a.test\n    upstream: a\n"
	h := startHarness(t, proxyAddr, body)
	holdAddr(t, sock)

	a := h.b.get("a")
	builds := h.b.count()

	_, err := h.c.Apply(h.cfg(proxyAddr, abBody()+"listeners:\n  - listen: "+sock+"\n"), "test")
	require.Error(t, err)

	assert.Equal(t, menubar.StateRunning, h.c.Snapshot().State)
	assert.Equal(t, a, h.b.get("a"))
	assert.Equal(t, builds+1, h.b.count(), "b was built")
	assert.Equal(t, int32(1), h.b.get("b").closes.Load(), "dialer built by the failed Prepare closed")
	assert.Empty(t, h.c.Snapshot().Tunnels)
}

func TestApply_ProxyListenChanged(t *testing.T) {
	p := ports(t, 2)
	oldAddr, newAddr := p[0], p[1]
	h := startHarness(t, oldAddr, "")

	open, err := net.Dial("tcp", oldAddr)
	require.NoError(t, err)

	defer open.Close()

	h.apply(newAddr, "")

	assert.Equal(t, newAddr, h.c.Snapshot().ListenAddr)
	assert.True(t, listening(newAddr))
	assert.False(t, listening(oldAddr))
	assert.Equal(t, menubar.StateRunning, h.c.Snapshot().State)

	require.NoError(t, open.SetReadDeadline(time.Now().Add(50*time.Millisecond)))

	_, err = open.Read(make([]byte, 1))

	var ne net.Error
	assert.True(t, errors.As(err, &ne) && ne.Timeout(), "accepted connection closed by the swap: %v", err)
}

func TestApply_AddressMovesBetweenProxyAndListener(t *testing.T) {
	p := ports(t, 2)
	a, b := p[0], p[1]
	h := startHarness(t, a, "listeners:\n  - listen: "+b+"\n")

	// Swap: the proxy takes b, a listener takes a.
	res := h.apply(b, "listeners:\n  - listen: "+a+"\n")
	require.Empty(t, res.Items)

	assert.Equal(t, b, h.c.Snapshot().ListenAddr)
	assert.Equal(t, menubar.TunnelListening, h.tunnel(a).State)
	assert.True(t, listening(a))
	assert.True(t, listening(b))
}

func TestApply_ProxySwapFailureKeepsOldProxy(t *testing.T) {
	p := ports(t, 2)
	a, b := p[0], p[1]
	h := startHarness(t, a, "listeners:\n  - listen: "+b+"\n")

	var free func()

	menubar.SetBeforeProxyBindForTest(h.c, func(addr string) { free = holdAddr(t, addr) })

	res := h.apply(b, "listeners:\n  - listen: "+a+"\n")
	require.Len(t, res.Items, 1)
	assert.Equal(t, "proxy", res.Items[0].Kind)
	assert.Equal(t, a, h.c.Snapshot().ListenAddr, "old proxy keeps serving")
	assert.True(t, listening(a))

	for _, ts := range h.c.Snapshot().Tunnels {
		assert.NotEqual(t, a, ts.Name, "listener on the old proxy address has no handle")
	}

	menubar.SetBeforeProxyBindForTest(h.c, nil)
	free()

	res = h.apply(b, "listeners:\n  - listen: "+a+"\n")
	require.Empty(t, res.Items, "the next apply retries")
	assert.Equal(t, b, h.c.Snapshot().ListenAddr)
	assert.Equal(t, menubar.TunnelListening, h.tunnel(a).State)
}

func TestApply_LogSettings(t *testing.T) {
	proxyAddr := freePort(t)
	h := startHarness(t, proxyAddr, "")

	res := h.apply(proxyAddr, "logFile: "+filepath.Join(h.dir, "x.log")+"\nchrome:\n  app: Chromium\n")
	assert.Equal(t, "logFile ignored by the menubar, chrome changed", res.Summary)
}

func TestApply_NoDifference(t *testing.T) {
	proxyAddr := freePort(t)
	h := startHarness(t, proxyAddr, "")

	h.apply(proxyAddr, "chrome:\n  app: Chromium\n")
	last := h.c.Snapshot().LastApply

	res := h.apply(proxyAddr, "chrome:\n  app: Chromium\n")
	assert.Empty(t, res.Summary)
	assert.Equal(t, last.At, h.c.Snapshot().LastApply.At)
}

func TestApplyBytes_InvalidThenRevertClearsError(t *testing.T) {
	proxyAddr := freePort(t)
	h := startHarness(t, proxyAddr, "")

	_, err := h.c.ApplyBytes([]byte("version: 1\nlisten: [\n"), "watch")
	require.Error(t, err)
	require.Error(t, h.c.Snapshot().ConfigError)

	_, err = h.c.ApplyBytes(cfgText(t, h.dir, proxyAddr, ""), "watch")
	require.NoError(t, err)
	assert.NoError(t, h.c.Snapshot().ConfigError)
}

func TestApply_WhileStopped(t *testing.T) {
	h := newHarness(t, freePort(t), "")

	res, err := h.c.Apply(h.cfg(freePort(t), ""), "test")
	require.NoError(t, err)
	assert.Equal(t, "not running; applies on Start", res.Summary)
	assert.Equal(t, menubar.StateStopped, h.c.Snapshot().State)
}

// A proxy address that is taken fails the start and closes the dialers
// it built; a taken listener address does not (see
// TestStart_ListenerBindFailureIsItemError).
func TestStart_ProxyBindErrorEndsInErrorAndClosesDialers(t *testing.T) {
	proxyAddr := freePort(t)
	h := newHarness(t, proxyAddr, "upstreams:\n"+sshUp("a")+"rules:\n  - match: a.test\n    upstream: a\n")
	free := holdAddr(t, proxyAddr)

	require.Error(t, h.c.Start())
	assert.Equal(t, menubar.StateError, h.c.Snapshot().State)
	assert.Equal(t, int32(1), h.b.get("a").closes.Load())

	free()
	require.NoError(t, h.c.Start())
	assert.Equal(t, menubar.StateRunning, h.c.Snapshot().State)
}

func TestUnexpectedProxyExitEndsInError(t *testing.T) {
	p := ports(t, 2)
	proxyAddr, sock := p[0], p[1]
	h := startHarness(t, proxyAddr, "upstreams:\n"+sshUp("a")+"listeners:\n  - listen: "+sock+
		"\nrules:\n  - match: a.test\n    upstream: a\n")

	a := h.b.get("a")
	menubar.CloseProxyListenerForTest(h.c)

	waitUntil(t, menubar.StateError, h.c)
	eventually(t, func() bool { return a.closes.Load() == 1 }, "dialer not closed after the proxy exit")
	eventually(t, func() bool { return !listening(sock) }, "tunnel still listening")
	assert.Equal(t, menubar.StateError, h.c.Snapshot().State, "stays in error")

	builds := h.b.count()
	require.NoError(t, h.c.Start())
	assert.Equal(t, builds+1, h.b.count(), "each upstream built once")
}

func TestProxyExitWhileApplyInPrepareDiscards(t *testing.T) {
	proxyAddr := freePort(t)
	body := "upstreams:\n" + sshUp("a") + "rules:\n  - match: a.test\n    upstream: a\n"
	h := startHarness(t, proxyAddr, body)

	started, release := h.b.holdBuild("b")
	defer release()

	type result struct {
		res menubar.ApplyResult
		err error
	}

	out := make(chan result, 1)

	go func() {
		res, err := h.c.Apply(h.cfg(proxyAddr, abBody()), "test")
		out <- result{res, err}
	}()

	<-started
	menubar.CloseProxyListenerForTest(h.c)
	waitUntil(t, menubar.StateError, h.c)
	release()

	r := <-out
	require.NoError(t, r.err)
	assert.True(t, r.res.Discarded)
	assert.Equal(t, int32(1), h.b.get("b").closes.Load(), "dialer built by the discarded apply closed")
	assert.Equal(t, menubar.StateError, h.c.Snapshot().State)
}

func TestStopWhileApplyInPrepare(t *testing.T) {
	proxyAddr := freePort(t)
	body := "upstreams:\n" + sshUp("a") + "rules:\n  - match: a.test\n    upstream: a\n"
	h := startHarness(t, proxyAddr, body)

	started, release := h.b.holdBuild("b")
	defer release()

	out := make(chan menubar.ApplyResult, 1)

	go func() {
		res, _ := h.c.Apply(h.cfg(proxyAddr, abBody()), "test")
		out <- res
	}()

	<-started

	stopped := make(chan error, 1)
	go func() { stopped <- h.c.Stop() }()

	select {
	case err := <-stopped:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("Stop waited for the apply in Prepare")
	}

	release()
	assert.True(t, (<-out).Discarded)
	assert.Equal(t, int32(1), h.b.get("b").closes.Load())
	assert.Equal(t, menubar.StateStopped, h.c.Snapshot().State)
}

func TestStopWhileStartInPrepare(t *testing.T) {
	proxyAddr := freePort(t)
	h := newHarness(t, proxyAddr, "upstreams:\n"+sshUp("a")+"rules:\n  - match: a.test\n    upstream: a\n")

	started, release := h.b.holdBuild("a")
	defer release()

	out := make(chan error, 1)
	go func() { out <- h.c.Start() }()

	<-started
	require.NoError(t, h.c.Stop())
	release()

	require.NoError(t, <-out)
	assert.Equal(t, menubar.StateStopped, h.c.Snapshot().State)
	assert.False(t, listening(proxyAddr))
}

func TestStopThenStartWhileApplyInPrepare(t *testing.T) {
	proxyAddr := freePort(t)
	body := "upstreams:\n" + sshUp("a") + "rules:\n  - match: a.test\n    upstream: a\n"
	h := startHarness(t, proxyAddr, body)

	started, release := h.b.holdBuild("b")
	defer release()

	out := make(chan menubar.ApplyResult, 1)

	go func() {
		res, _ := h.c.Apply(h.cfg(proxyAddr, abBody()), "test")
		out <- res
	}()

	<-started
	require.NoError(t, h.c.Restart())
	require.Equal(t, menubar.StateRunning, h.c.Snapshot().State)

	release()
	assert.True(t, (<-out).Discarded)
	assert.Equal(t, menubar.StateRunning, h.c.Snapshot().State, "the new run is untouched")
	assert.True(t, listening(proxyAddr))
}

func TestReleasedDialerLifetimeEndsBeforeDown(t *testing.T) {
	proxyAddr := freePort(t)
	body := func(host string) string {
		return "upstreams:\n" + strings.Replace(sshUp("a"), "a.invalid", host, 1) + "rules:\n  - match: a.test\n    upstream: a\n"
	}
	h := startHarness(t, proxyAddr, body("a.invalid"))

	old := h.b.get("a")
	require.NoError(t, h.c.ConnectUpstream("a"))
	eventually(t, func() bool { return old.State() == sshclient.ConnConnected }, "not connected")

	h.apply(proxyAddr, body("a2.invalid"))

	assert.True(t, old.ctxDoneAtD.Load(), "lifetime context still live when Down ran")
	assert.Equal(t, int32(1), old.closes.Load())
}

func TestReleasedSSHDialerStillEndsApproval(t *testing.T) {
	proxyAddr := freePort(t)
	body := func(host string) string {
		return "upstreams:\n" + strings.Replace(sshUp("a"), "a.invalid", host, 1) + "rules:\n  - match: a.test\n    upstream: a\n"
	}
	h := newHarness(t, proxyAddr, body("a.invalid"))

	var pending atomic.Bool

	h.c.OnApproval(pending.Store)
	require.NoError(t, h.c.Start())

	old := h.b.get("a")
	old.set(sshclient.ConnAwaitingApproval)
	require.True(t, pending.Load())

	h.apply(proxyAddr, body("a2.invalid"))

	assert.False(t, pending.Load(), "approval end lost for a released dialer")
}

func TestStartTunnelWaitsForCommit(t *testing.T) {
	p := ports(t, 2)
	proxyAddr, sock := p[0], p[1]
	h := startHarness(t, proxyAddr, "listeners:\n  - type: tcp\n    listen: "+sock+"\n    target: a.test:1\n")
	require.NoError(t, h.c.StopTunnel(sock))

	h.b.mu.Lock()
	h.b.block = true
	h.b.unblk = make(chan struct{})
	unblock := h.b.unblk
	h.b.mu.Unlock()

	applied := make(chan struct{})

	go func() {
		defer close(applied)

		h.apply(proxyAddr, "upstreams:\n"+sshUp("b")+"listeners:\n  - type: tcp\n    listen: "+sock+
			"\n    target: a.test:1\nrules:\n  - match: b.test\n    upstream: b\n")
	}()

	eventually(t, func() bool { return h.b.get("b") != nil }, "build did not run")

	startDone := make(chan error, 1)
	go func() { startDone <- h.c.StartTunnel(sock) }()

	select {
	case err := <-startDone:
		t.Fatalf("StartTunnel ran during Commit: %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	close(unblock)
	<-applied
	require.NoError(t, <-startDone)
}

func TestPlanApplyCost(t *testing.T) {
	proxyAddr := freePort(t)
	body := "upstreams:\n" + sshUp("a") + sshUp("b") + "rules:\n  - match: a.test\n    upstream: a\n  - match: b.test\n    upstream: b\n"
	h := startHarness(t, proxyAddr, body)

	require.NoError(t, h.c.ConnectUpstream("a"))
	eventually(t, func() bool { return h.b.get("a").State() == sshclient.ConnConnected }, "not connected")

	_, cost := h.c.PlanApply(h.cfg(proxyAddr, "chrome:\n  app: x\n"))

	require.Len(t, cost.Sessions, 1, "only the connected upstream costs a session")
	assert.Equal(t, "a", cost.Sessions[0].Upstream)
	assert.Equal(t, "removed", cost.Sessions[0].Reason)
}
