package menubar_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/foomo/dockprox/internal/menubar"
	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/sshclient"
	"github.com/foomo/dockprox/pkg/supervisor"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const svcConfig = `version: 1
# the VPN proxy
upstreams:
  vpn:
    type: socks5 # local tunnel
    addr: "127.0.0.1:1080"
rules:
  - match: "*.example.com"
    upstream: vpn
`

type applyCall struct {
	b      string
	source string
}

// fakeCtrl stands in for the ProxyController.
type fakeCtrl struct {
	mu      sync.Mutex
	state   menubar.State
	cost    []menubar.CostItem
	planned *config.Config
	applies []applyCall
	res     menubar.ApplyResult
	err     error
	subs    []func(menubar.Status)
	// snap is what Snapshot returns, with State set to state.
	snap menubar.Status
}

func (f *fakeCtrl) PlanApply(cfg *config.Config) (supervisor.Plan, menubar.Cost) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.planned = cfg

	return supervisor.Plan{RulesChanged: true}, menubar.Cost{Sessions: f.cost}
}

func (f *fakeCtrl) ApplyBytes(b []byte, source string) (menubar.ApplyResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.applies = append(f.applies, applyCall{string(b), source})

	return f.res, f.err
}

func (f *fakeCtrl) Subscribe(fn func(menubar.Status)) func() {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.subs = append(f.subs, fn)

	return func() {}
}

func (f *fakeCtrl) Snapshot() menubar.Status {
	f.mu.Lock()
	defer f.mu.Unlock()

	st := f.snap
	st.State = f.state

	return st
}

func (f *fakeCtrl) calls() []applyCall {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]applyCall(nil), f.applies...)
}

type event struct {
	name string
	data any
}

type fakeEmitter struct {
	mu     sync.Mutex
	events []event
}

func (f *fakeEmitter) Emit(name string, data ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.events = append(f.events, event{name, data[0]})
}

func (f *fakeEmitter) named(name string) []any {
	f.mu.Lock()
	defer f.mu.Unlock()

	var out []any

	for _, e := range f.events {
		if e.name == name {
			out = append(out, e.data)
		}
	}

	return out
}

type svcEnv struct {
	path  string
	ctrl  *fakeCtrl
	emit  *fakeEmitter
	svc   *menubar.ConfigService
	hooks menubar.ConfigHooks
}

func newSvc(t *testing.T, content string, state menubar.State) *svcEnv {
	t.Helper()

	path := filepath.Join(t.TempDir(), "config.yaml")
	writeFile(t, path, content)

	env := &svcEnv{path: path, ctrl: &fakeCtrl{state: state}, emit: &fakeEmitter{}}
	env.svc, env.hooks = menubar.NewConfigService(env.ctrl, path, env.emit)

	return env
}

func (e *svcEnv) file(t *testing.T) string {
	t.Helper()

	b, err := os.ReadFile(e.path)
	require.NoError(t, err)

	return string(b)
}

// edit loads a draft and applies mutate to its config.
func (e *svcEnv) edit(t *testing.T, mutate func(c *config.Config)) menubar.Draft {
	t.Helper()

	d, err := e.svc.Load()
	require.NoError(t, err)

	var c config.Config
	require.NoError(t, json.Unmarshal(d.Config, &c))
	mutate(&c)

	d.Config, err = json.Marshal(&c)
	require.NoError(t, err)

	return d
}

func hashString(s string) string {
	sum := sha256.Sum256([]byte(s))

	return hex.EncodeToString(sum[:])
}

func TestConfigService_LoadIsRaw(t *testing.T) {
	env := newSvc(t, svcConfig, menubar.StateRunning)

	d, err := env.svc.Load()
	require.NoError(t, err)
	assert.Equal(t, hashString(svcConfig), d.Hash)

	var c config.Config
	require.NoError(t, json.Unmarshal(d.Config, &c))
	assert.Empty(t, c.Listen, "listen omitted in the file stays empty")
	assert.Equal(t, "127.0.0.1:1080", c.Upstreams["vpn"].Addr)
}

func TestConfigService_SaveValidationErrors(t *testing.T) {
	env := newSvc(t, svcConfig, menubar.StateRunning)

	d := env.edit(t, func(c *config.Config) {
		c.Listen = "nope"
		c.Rules[0].Upstream = "missing"
	})

	res, err := env.svc.Save(d, nil)
	require.NoError(t, err)
	require.Len(t, res.Errors, 2)
	assert.Equal(t, "listen", res.Errors[0].Path)
	assert.Equal(t, "rules[0].upstream", res.Errors[1].Path)
	assert.Equal(t, svcConfig, env.file(t))
}

func TestConfigService_SaveStaleHash(t *testing.T) {
	env := newSvc(t, svcConfig, menubar.StateRunning)

	d := env.edit(t, func(c *config.Config) { c.Listen = "127.0.0.1:9999" })

	changed := svcConfig + "# edited elsewhere\n"
	writeFile(t, env.path, changed)

	res, err := env.svc.Save(d, nil)
	require.NoError(t, err)
	assert.True(t, res.ChangedOnDisk)
	assert.Equal(t, changed, env.file(t))
}

func TestConfigService_SaveConfirmsCost(t *testing.T) {
	env := newSvc(t, svcConfig, menubar.StateRunning)
	env.ctrl.cost = []menubar.CostItem{{Upstream: "vpn", State: "connected", Reason: "changed"}}

	d := env.edit(t, func(c *config.Config) {
		u := c.Upstreams["vpn"]
		u.Addr = "127.0.0.1:2080"
		c.Upstreams["vpn"] = u
	})

	res, err := env.svc.Save(d, nil)
	require.NoError(t, err)
	assert.Equal(t, env.ctrl.cost, res.Confirm)
	assert.Equal(t, svcConfig, env.file(t))
	assert.Equal(t, "127.0.0.1:8888", env.ctrl.planned.Listen, "the plan sees defaults")

	res, err = env.svc.Save(d, []string{"vpn"})
	require.NoError(t, err)
	assert.Empty(t, res.Confirm)
	assert.Contains(t, env.file(t), `addr: "127.0.0.1:2080"`)
}

func TestConfigService_SaveKeepsCommentsAndDoesNotApply(t *testing.T) {
	env := newSvc(t, svcConfig, menubar.StateRunning)

	d := env.edit(t, func(c *config.Config) { c.Rules[0].Match = "*.example.org" })

	res, err := env.svc.Save(d, nil)
	require.NoError(t, err)

	want := `version: 1
# the VPN proxy
upstreams:
  vpn:
    type: socks5 # local tunnel
    addr: "127.0.0.1:1080"
rules:
  - match: "*.example.org"
    upstream: vpn
`
	assert.Equal(t, want, env.file(t))
	assert.Equal(t, hashString(want), res.Hash)
	assert.Empty(t, env.ctrl.calls(), "the watcher applies the file")
}

func TestConfigService_SaveUnchanged(t *testing.T) {
	env := newSvc(t, svcConfig, menubar.StateRunning)

	d, err := env.svc.Load()
	require.NoError(t, err)

	res, err := env.svc.Save(d, nil)
	require.NoError(t, err)
	assert.Equal(t, d.Hash, res.Hash)
	assert.Equal(t, svcConfig, env.file(t))
}

func TestConfigService_SaveRename(t *testing.T) {
	env := newSvc(t, svcConfig, menubar.StateRunning)

	d := env.edit(t, func(c *config.Config) {
		c.Upstreams["proxy"] = c.Upstreams["vpn"]
		delete(c.Upstreams, "vpn")
		c.Rules[0].Upstream = "proxy"
	})
	d.Renames = map[string]string{"vpn": "proxy"}

	_, err := env.svc.Save(d, nil)
	require.NoError(t, err)

	want := `version: 1
# the VPN proxy
upstreams:
  proxy:
    type: socks5 # local tunnel
    addr: "127.0.0.1:1080"
rules:
  - match: "*.example.com"
    upstream: proxy
`
	assert.Equal(t, want, env.file(t))
}

func TestConfigService_SaveRoundTripMismatch(t *testing.T) {
	env := newSvc(t, svcConfig, menubar.StateRunning)

	// An empty auth section is dropped on write, so the file would not
	// load back as the draft. The listen change makes the bytes differ.
	d := env.edit(t, func(c *config.Config) {
		c.Listen = "127.0.0.1:9999"
		u := c.Upstreams["vpn"]
		u.Auth = &config.UpstreamAuth{}
		c.Upstreams["vpn"] = u
	})

	_, err := env.svc.Save(d, nil)
	require.ErrorContains(t, err, "round-trip")
	assert.Equal(t, svcConfig, env.file(t))
}

func TestConfigService_SaveWriteFails(t *testing.T) {
	env := newSvc(t, svcConfig, menubar.StateRunning)
	dir := filepath.Dir(env.path)

	d := env.edit(t, func(c *config.Config) { c.Listen = "127.0.0.1:9999" })

	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	_, err := env.svc.Save(d, nil)
	require.Error(t, err)
	assert.Equal(t, svcConfig, env.file(t))
}

func TestConfigService_SaveWhileStopped(t *testing.T) {
	env := newSvc(t, svcConfig, menubar.StateStopped)
	env.ctrl.cost = []menubar.CostItem{{Upstream: "vpn"}}

	p, err := env.svc.Preview(env.edit(t, func(*config.Config) {}))
	require.NoError(t, err)
	assert.True(t, p.Stopped)

	d := env.edit(t, func(c *config.Config) { c.Listen = "127.0.0.1:9999" })

	res, err := env.svc.Save(d, nil)
	require.NoError(t, err)
	assert.Empty(t, res.Confirm, "no cost check while stopped")
	assert.Nil(t, env.ctrl.planned)
	assert.Contains(t, env.file(t), "listen: 127.0.0.1:9999")
}

func TestConfigService_Preview(t *testing.T) {
	env := newSvc(t, svcConfig, menubar.StateRunning)
	env.ctrl.cost = []menubar.CostItem{{Upstream: "vpn", State: "connected", Reason: "changed"}}

	p, err := env.svc.Preview(env.edit(t, func(*config.Config) {}))
	require.NoError(t, err)
	assert.Equal(t, "rules changed", p.Summary)
	assert.Equal(t, env.ctrl.cost, p.Cost)
}

func TestConfigService_OnChangeSource(t *testing.T) {
	env := newSvc(t, svcConfig, menubar.StateRunning)
	env.ctrl.res = menubar.ApplyResult{
		Summary: "rules changed",
		Items:   []menubar.ItemResult{{Kind: "listener", Name: ":1080", Action: "add", Err: errors.New("bind")}},
	}

	d := env.edit(t, func(c *config.Config) { c.Listen = "127.0.0.1:9999" })

	res, err := env.svc.Save(d, nil)
	require.NoError(t, err)

	own := env.file(t)
	env.hooks.OnChange([]byte(own))
	env.hooks.OnChange([]byte(svcConfig))

	assert.Equal(t, []applyCall{{own, "window"}, {svcConfig, "watch"}}, env.ctrl.calls())

	evs := env.emit.named(menubar.EventConfigChanged)
	require.Len(t, evs, 2)

	a, ok := evs[0].(menubar.Applied)
	require.True(t, ok)
	assert.Equal(t, res.Hash, a.Hash)
	assert.Equal(t, "window", a.Source)
	assert.Equal(t, "rules changed", a.Summary)
	assert.Equal(t, []menubar.AppliedItem{{Kind: "listener", Name: ":1080", Action: "add", Error: "bind"}}, a.Items)

	b, ok := evs[1].(menubar.Applied)
	require.True(t, ok)
	assert.Equal(t, hashString(svcConfig), b.Hash)
	assert.Equal(t, "watch", b.Source)
}

func TestConfigService_OnChangeError(t *testing.T) {
	env := newSvc(t, svcConfig, menubar.StateRunning)
	env.ctrl.err = errors.New("parse yaml")

	env.hooks.OnChange([]byte("{"))

	evs := env.emit.named(menubar.EventConfigChanged)
	require.Len(t, evs, 1)
	assert.Equal(t, "parse yaml", evs[0].(menubar.Applied).Error) //nolint:forcetypeassert // fails the test either way
}

func TestConfigService_NoWatcherApplies(t *testing.T) {
	env := newSvc(t, svcConfig, menubar.StateRunning)
	env.hooks.NoWatcher()

	d := env.edit(t, func(c *config.Config) { c.Listen = "127.0.0.1:9999" })

	_, err := env.svc.Save(d, nil)
	require.NoError(t, err)
	assert.Equal(t, []applyCall{{env.file(t), "window"}}, env.ctrl.calls())
	assert.Len(t, env.emit.named(menubar.EventConfigChanged), 1)
}

func TestConfigService_Status(t *testing.T) {
	env := newSvc(t, svcConfig, menubar.StateRunning)
	require.Len(t, env.ctrl.subs, 1)

	env.ctrl.subs[0](menubar.Status{
		State:       menubar.StateRunning,
		ConfigError: errors.New("bad file"),
		LastApply:   menubar.ApplyResult{At: time.Now(), Source: "watch", Summary: "rules changed"},
	})

	evs := env.emit.named(menubar.EventStatus)
	require.Len(t, evs, 1)

	v, ok := evs[0].(menubar.StatusView)
	require.True(t, ok)
	assert.Equal(t, "running", v.State)
	assert.Equal(t, "bad file", v.ConfigError)
	require.NotNil(t, v.LastApply)
	assert.Equal(t, "rules changed", v.LastApply.Summary)
	assert.NotEmpty(t, v.AppliedAt)
}

const statusConfig = `version: 1
listen: "127.0.0.1:9999"
upstreams:
  vpn:
    type: openconnect
    server: https://vpn.example.com
  bastion:
    type: ssh
    host: bastion.example.com
    user: me
    keyFile: /dev/null
  db:
    type: forward
    addr: "127.0.0.1:5432"
  corp:
    type: http
    url: "http://me:secret@proxy.corp:3128"
  sock:
    type: socks5
    addr: "127.0.0.1:1090"
listeners:
  - listen: "127.0.0.1:1081"
    upstream: bastion
  - type: tcp
    listen: "127.0.0.1:1080"
    target: "db.internal:5432"
`

func TestConfigService_StatusStoppedReadsFile(t *testing.T) {
	env := newSvc(t, statusConfig, menubar.StateStopped)
	env.ctrl.snap = menubar.Status{ConfigPath: env.path, Autoconnect: true}

	v := env.svc.Status()

	assert.Equal(t, menubar.StatusView{
		State:       "stopped",
		ListenAddr:  "127.0.0.1:9999",
		ConfigPath:  env.path,
		Autoconnect: true,
		FromFile:    true,
		Upstreams: []menubar.UpstreamView{
			{Name: "bastion", Type: "ssh", Target: "bastion.example.com"},
			{Name: "vpn", Type: "openconnect", Target: "vpn.example.com"},
		},
		Forwards: []menubar.ForwardView{{Name: "db", Addr: "127.0.0.1:5432"}},
		Proxies: []menubar.ProxyView{
			{Name: "corp", Type: "http", Addr: "proxy.corp:3128"},
			{Name: "sock", Type: "socks5", Addr: "127.0.0.1:1090"},
		},
		Tunnels: []menubar.TunnelView{
			{Listen: "127.0.0.1:1080", Target: "db.internal:5432"},
			{Listen: "127.0.0.1:1081", Upstream: "bastion"},
		},
	}, v)
}

func TestConfigService_StatusStoppedInvalidFile(t *testing.T) {
	env := newSvc(t, "version: 1\nlisten: [\n", menubar.StateError)
	env.ctrl.snap = menubar.Status{LastError: errors.New("load config: boom")}

	v := env.svc.Status()

	assert.Equal(t, "error", v.State)
	assert.Equal(t, "load config: boom", v.LastError)
	require.NotNil(t, v.LastFailure)
	assert.Equal(t, "load config: boom", v.LastFailure.Detail)
	assert.False(t, v.FromFile)
	assert.Empty(t, v.Upstreams)
	assert.NotNil(t, v.Upstreams)
}

func TestConfigService_StatusRunningIsLive(t *testing.T) {
	env := newSvc(t, statusConfig, menubar.StateRunning)
	env.ctrl.snap = menubar.Status{
		ListenAddr: "127.0.0.1:8888",
		StartedAt:  time.Date(2026, 11, 27, 14, 2, 0, 0, time.UTC),
		Upstreams: []menubar.UpstreamStatus{
			{Name: "bastion", Type: "ssh", Target: "bastion.example.com", ConnState: sshclient.ConnAwaitingApproval},
			{Name: "vpn", Type: "openconnect", ConnState: sshclient.ConnDisconnected, Err: errors.New("login failed")},
		},
		Forwards: []menubar.ForwardStatus{{Name: "db", Addr: "127.0.0.1:5432"}},
		Proxies:  []menubar.ProxyStatus{{Name: "sock", Type: "socks5", Addr: "127.0.0.1:1090"}},
		Tunnels: []menubar.TunnelStatus{
			{Name: "127.0.0.1:1081", Upstream: "bastion", State: menubar.TunnelStopped, Err: errors.New("address in use")},
			{Name: "127.0.0.1:1082", State: menubar.TunnelListening, Addr: "127.0.0.1:1082"},
			{Name: "127.0.0.1:1083", State: menubar.TunnelStopped, Held: true},
		},
	}

	v := env.svc.Status()

	assert.False(t, v.FromFile)
	assert.Equal(t, "127.0.0.1:8888", v.ListenAddr)
	assert.Equal(t, "2026-11-27T14:02:00Z", v.AppliedAt)
	assert.Equal(t, []menubar.UpstreamView{
		{Name: "bastion", Type: "ssh", Target: "bastion.example.com", State: "awaiting approval"},
		{
			Name: "vpn", Type: "openconnect", State: "disconnected", Error: "login failed",
			Failure: &menubar.Failure{Kind: menubar.FailOther, Detail: "login failed"},
		},
	}, v.Upstreams)
	assert.Equal(t, []menubar.ForwardView{{Name: "db", Addr: "127.0.0.1:5432"}}, v.Forwards)
	assert.Equal(t, []menubar.ProxyView{{Name: "sock", Type: "socks5", Addr: "127.0.0.1:1090"}}, v.Proxies)
	assert.Equal(t, []menubar.TunnelView{
		{Listen: "127.0.0.1:1081", Upstream: "bastion", State: "stopped", Error: "address in use",
			Failure: &menubar.Failure{Kind: menubar.FailOther, Detail: "address in use"}},
		{Listen: "127.0.0.1:1082", State: "listening", Addr: "127.0.0.1:1082"},
		{Listen: "127.0.0.1:1083", State: "stopped", Held: true},
	}, v.Tunnels)
}

const pinConfig = `version: 1
upstreams:
  bastion:
    type: ssh # jumphost
    host: bastion.example.com
    user: me
    keyFile: /dev/null
  proxy:
    type: socks5
    addr: "127.0.0.1:1080"
rules:
  - match: "*.example.com"
    upstream: bastion
  - match: "*.example.org"
    upstream: proxy
`

func TestConfigService_PinHostKey(t *testing.T) {
	env := newSvc(t, pinConfig, menubar.StateRunning)
	env.ctrl.cost = []menubar.CostItem{{Upstream: "bastion"}}
	fp := "SHA256:" + strings.Repeat("B", 43)

	res, err := env.svc.PinHostKey("bastion", fp, hashString(pinConfig))
	require.NoError(t, err)
	require.Empty(t, res.Errors)
	assert.Empty(t, res.Confirm, "the pinned upstream's session is acknowledged")
	assert.NotEmpty(t, res.Hash)
	assert.Contains(t, env.file(t), "    keyFile: /dev/null\n    hostKey: "+fp+"\n")
	assert.Contains(t, env.file(t), "type: ssh # jumphost")

	_, err = env.svc.PinHostKey("proxy", fp, res.Hash)
	require.Error(t, err)

	res, err = env.svc.PinHostKey("bastion", fp, "stale")
	require.NoError(t, err)
	assert.True(t, res.ChangedOnDisk)
}

func TestConfigService_SetLogLevel(t *testing.T) {
	env := newSvc(t, svcConfig, menubar.StateRunning)

	d, err := env.svc.Load()
	require.NoError(t, err)

	res, err := env.svc.SetLogLevel("debug", d.Hash)
	require.NoError(t, err)

	want := "version: 1\nlogLevel: debug\n" + svcConfig[len("version: 1\n"):]
	assert.Equal(t, want, env.file(t))
	assert.Equal(t, hashString(want), res.Hash)

	res, err = env.svc.SetLogLevel("info", d.Hash)
	require.NoError(t, err)
	assert.True(t, res.ChangedOnDisk)
	assert.Equal(t, want, env.file(t))
}

func TestConfigService_ValidateAndSchema(t *testing.T) {
	env := newSvc(t, svcConfig, menubar.StateRunning)

	errs, err := env.svc.Validate(env.edit(t, func(c *config.Config) { c.LogLevel = "loud" }))
	require.NoError(t, err)
	require.Len(t, errs, 1)
	assert.Equal(t, "logLevel", errs[0].Path)

	_, err = env.svc.Validate(menubar.Draft{Config: json.RawMessage(`{"nope":1}`)})
	require.Error(t, err, "unknown fields are rejected")

	s, err := env.svc.Schema()
	require.NoError(t, err)
	assert.Contains(t, string(s), "x-types")
}
