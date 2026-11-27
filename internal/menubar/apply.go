package menubar

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/listener"
	"github.com/foomo/dockprox/pkg/match"
	"github.com/foomo/dockprox/pkg/proxy"
	"github.com/foomo/dockprox/pkg/sshclient"
	"github.com/foomo/dockprox/pkg/supervisor"
	"github.com/pkg/errors"
)

// notRunningSummary is the ApplyResult summary of an Apply while the proxy
// is not running: nothing changes, because Start reads the file again.
const notRunningSummary = "not running; applies on Start"

// ApplyResult is the outcome of one config change.
type ApplyResult struct {
	At      time.Time
	Summary string
	// Items lists what failed; the rest of the change applied.
	Items []ItemResult
	// Cut lists the ssh and openconnect sessions the change closed.
	Cut []CostItem
	// Source is "menu", "watch", "window" or "start".
	Source string
	// Discarded is set when the run ended (Stop, a failure) while the
	// change was being prepared, so nothing was applied.
	Discarded bool

	empty bool
}

// ItemResult is one part of a config change that failed.
type ItemResult struct {
	// Kind is "upstream", "listener" or "proxy".
	Kind   string
	Name   string
	Action string
	Err    error
}

// Cost lists the live sessions a config change would close.
type Cost struct {
	Sessions []CostItem
}

// CostItem is one ssh or openconnect session a change closes.
type CostItem struct {
	Upstream string `json:"upstream"`
	// State is the session's state, such as "connected".
	State string `json:"state"`
	// Reason is "changed", "via changed" or "removed"; a rename shows as
	// "removed".
	Reason string `json:"reason"`
}

// PlanApply reports what applying cfg would change and which live sessions
// it would close, without changing anything.
func (c *ProxyController) PlanApply(cfg *config.Config) (supervisor.Plan, Cost) {
	c.mu.Lock()
	old := c.cfg
	c.mu.Unlock()

	plan := supervisor.Diff(old, cfg)

	return plan, Cost{Sessions: c.costOf(plan, old)}
}

// Apply changes the running proxy to cfg without a restart: only the
// upstreams, listeners and proxy address that changed are rebuilt, so
// sessions of unchanged upstreams stay up. While the proxy is not running
// it changes nothing, because Start reads the file again. An error means
// nothing changed; failed parts of an otherwise applied change are in the
// result's Items.
func (c *ProxyController) Apply(cfg *config.Config, source string) (ApplyResult, error) {
	c.applyMu.Lock()
	defer c.applyMu.Unlock()

	c.opMu.Lock()
	c.mu.Lock()
	state, g, old := c.state, c.gen, c.cfg
	c.mu.Unlock()
	c.opMu.Unlock()

	if state != StateRunning {
		return ApplyResult{At: time.Now(), Source: source, Summary: notRunningSummary}, nil
	}

	res, err := c.apply(g, old, cfg, source)
	if err != nil || res.Discarded || res.empty {
		return res, err
	}

	c.opMu.Lock()
	c.mu.Lock()
	if c.gen == g {
		c.lastApply = res
	}
	c.mu.Unlock()
	c.opMu.Unlock()
	c.notify()

	return res, nil
}

// ApplyBytes parses b as a config file and applies it, recording in
// ConfigError whether the running config now differs from the file.
func (c *ProxyController) ApplyBytes(b []byte, source string) (ApplyResult, error) {
	cfg, err := config.LoadBytes(b)
	if err != nil {
		c.SetConfigError(err)
		return ApplyResult{}, err
	}

	res, err := c.Apply(cfg, source)

	var failed []ItemResult

	for _, it := range res.Items {
		if it.Err != nil {
			failed = append(failed, it)
		}
	}

	switch {
	case res.Discarded:
	case err != nil:
		c.SetConfigError(err)
	case len(failed) > 0:
		first := failed[0]
		c.SetConfigError(errors.Wrapf(first.Err, "%d item(s) failed: %s %s", len(failed), first.Kind, first.Name))
	default:
		c.SetConfigError(c.firstBindErr())
	}

	return res, err
}

// firstBindErr returns the first tunnel's bind failure, by name, so a
// listener that is still unbound keeps showing after an unrelated apply.
func (c *ProxyController) firstBindErr() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	for _, name := range slices.Sorted(maps.Keys(c.tunnels)) {
		if err := c.tunnels[name].bindErr; err != nil {
			return err
		}
	}

	return nil
}

// prepared holds what Prepare bound before Commit.
type prepared struct {
	listeners map[string]listener.Server
	proxy     *proxy.Server
}

func (p *prepared) close() {
	for _, s := range p.listeners {
		_ = s.Close()
	}

	if p.proxy != nil {
		_ = p.proxy.Close()
	}
}

// apply changes run g from old to new; old is nil for Start. Plan and
// Prepare run without opMu, Commit takes it. The error is a Prepare error,
// or for Start the first failed item; a live apply reports failed items
// only in the result.
func (c *ProxyController) apply(g uint64, old, new *config.Config, source string) (ApplyResult, error) { //nolint:predeclared // old/new pair
	plan := supervisor.Diff(old, new)
	res := ApplyResult{At: time.Now(), Source: source, Summary: plan.Summary()}

	if plan.Empty() {
		res.empty = true
		return res, nil
	}

	res.Cut = c.costOf(plan, old)
	if len(res.Cut) > 0 {
		res.Summary += fmt.Sprintf(", %d session(s) cut", len(res.Cut))
	}

	m, err := supervisor.Matcher(new)
	if err != nil {
		return res, err
	}

	pd, err := c.pool.Prepare(new, plan)
	if err != nil {
		return res, errors.Wrap(err, "registry")
	}

	prep, err := c.prepareBinds(plan, new, old == nil)
	if err != nil {
		c.pool.Discard(pd)
		return res, err
	}

	c.opMu.Lock()
	rs, err := c.commitLocked(g, plan, old, new, m, pd, prep, &res)
	c.opMu.Unlock()

	rs.release()

	if !res.Discarded {
		c.logger.Info("apply", "source", source, "summary", res.Summary)

		for _, it := range res.Items {
			c.logger.Warn("apply", "kind", it.Kind, "name", it.Name, "action", it.Action, "err", it.Err)
		}
	}

	c.notify()

	return res, err
}

// prepareBinds binds what can be bound before Commit: added unpinned
// listeners and a new proxy address, unless the address moves from another
// holder (plan.Reused). Every other bind needs a dialer that exists only
// after pool.Commit, or an address that Commit frees first. At start
// there is nothing to keep, so listeners are left to Commit, where a
// failed bind is that listener's error instead of failing the start.
func (c *ProxyController) prepareBinds(plan supervisor.Plan, new *config.Config, start bool) (*prepared, error) { //nolint:predeclared // matches apply
	p := &prepared{listeners: map[string]listener.Server{}}
	reused := setOf(plan.Reused)
	newL := listenersByAddr(new)
	ctx := context.Background() // used only to bind

	for _, ch := range plan.Listeners {
		l := newL[ch.Listen]
		if start || ch.Action != supervisor.Add || reused[ch.Listen] || l.Upstream != "" {
			continue
		}

		srv, err := listener.New(ctx, l, nil, c.routes, c.logger)
		if err != nil {
			p.close()
			return nil, errors.Wrapf(err, "listener %q", ch.Listen)
		}

		p.listeners[ch.Listen] = srv
	}

	if pl := plan.ProxyListen; pl.Changed() && pl.New != "" && !reused[pl.New] {
		srv, err := proxy.NewServer(ctx, proxy.Options{Listen: pl.New, Router: c.routes, Logger: c.logger})
		if err != nil {
			p.close()
			return nil, errors.Wrap(err, "server")
		}

		p.proxy = srv
	}

	return p, nil
}

// commitLocked installs a prepared change in run g. Callers hold opMu and
// release the result after releasing it. When the run ended in the
// meantime, it closes what Prepare built and marks res Discarded.
func (c *ProxyController) commitLocked( //nolint:funlen // the Commit steps of the design, in order
	g uint64,
	plan supervisor.Plan,
	old, new *config.Config, //nolint:predeclared // old/new pair
	m *match.Matcher,
	pd *supervisor.Pending,
	prep *prepared,
	res *ApplyResult,
) (releaseSet, error) {
	start := old == nil
	want := StateRunning

	if start {
		want = StateStarting
	}

	// 1. Discard check.
	c.mu.Lock()
	ok := c.gen == g && c.state == want
	baseCtx := c.baseCtx
	c.mu.Unlock()

	if !ok {
		prep.close()
		c.pool.Discard(pd)

		res.Discarded = true

		return releaseSet{}, nil
	}

	// 2. Install dialers, then publish them.
	reg, released := c.pool.Commit(pd)
	rs := releaseSet{dialers: released}

	c.mu.Lock()
	for _, ch := range plan.Upstreams {
		if ch.Action != supervisor.Replace && ch.Action != supervisor.Remove {
			continue
		}

		if l, ok := c.dialerLife[ch.Name]; ok {
			rs.lives = append(rs.lives, l)

			delete(c.dialerLife, ch.Name)
		}
	}
	c.mu.Unlock()

	for _, ch := range plan.Upstreams {
		if ch.Action != supervisor.Add && ch.Action != supervisor.Replace {
			continue
		}

		typ := new.Upstreams[ch.Name].Type
		if !isConnType(typ) {
			continue
		}

		d, _ := c.pool.Get(ch.Name)
		ctx, cancel := context.WithCancel(baseCtx)

		c.mu.Lock()
		c.dialerLife[ch.Name] = dialerCtx{d: d, ctx: ctx, cancel: cancel}
		c.mu.Unlock()

		if cd, ok := d.(connDialer); ok {
			cd.SetAutoconnect(c.Autoconnect())
		}

		c.attachHooks(ch.Name, typ, d)
	}

	if c.beforeRoutesStore != nil {
		c.beforeRoutesStore()
	}

	c.routes.Store(m, reg)

	newL := listenersByAddr(new)

	// 3. Handles for the listeners Prepare bound.
	for _, addr := range slices.Sorted(maps.Keys(prep.listeners)) {
		h := c.newHandle(newL[addr])
		tctx, tcancel := context.WithCancel(baseCtx)

		c.mu.Lock()
		h.srv = prep.listeners[addr]
		h.ctx = tctx //nolint:fatcontext // one context per tunnel, not nested across iterations
		h.cancel = tcancel
		h.done = make(chan struct{})
		c.tunnels[addr] = h
		c.mu.Unlock()

		c.serveTunnel(h, tctx)
	}

	// 4. Unbind removed and rebound listeners.
	for _, ch := range plan.Listeners {
		if ch.Action != supervisor.Remove && ch.Action != supervisor.Rebind {
			continue
		}

		c.mu.Lock()
		h := c.tunnels[ch.Listen]
		c.mu.Unlock()

		if h == nil {
			continue
		}

		if err := c.unbindTunnel(h); err != nil {
			res.Items = append(res.Items, ItemResult{Kind: "listener", Name: ch.Listen, Action: string(ch.Action), Err: err})
		}

		c.mu.Lock()
		if ch.Action == supervisor.Remove {
			delete(c.tunnels, ch.Listen)
		} else {
			l := newL[ch.Listen]
			d, _ := c.pool.Get(l.Upstream)
			h.listener, h.upstream, h.dialer, h.bindErr = l, l.Upstream, d, nil
		}
		c.mu.Unlock()
	}

	// 5. Swap the proxy.
	proxyFailed := false

	if pl := plan.ProxyListen; pl.Changed() {
		srv := prep.proxy

		if srv == nil && pl.New != "" {
			if c.beforeProxyBind != nil {
				c.beforeProxyBind(pl.New)
			}

			var err error

			srv, err = proxy.NewServer(context.Background(), proxy.Options{Listen: pl.New, Router: c.routes, Logger: c.logger})
			if err != nil {
				res.Items = append(res.Items, ItemResult{Kind: "proxy", Name: pl.New, Action: "rebind", Err: err})
				proxyFailed = true
			}
		}

		if !proxyFailed && srv != nil {
			done := make(chan struct{})

			c.mu.Lock()
			oldInst := c.proxy
			c.proxy = &proxyInstance{srv: srv, done: done}
			c.listen = srv.Addr()
			c.mu.Unlock()

			c.serveProxy(g, srv, baseCtx, done)

			if oldInst != nil {
				// Accepted connections, including dials in progress, keep
				// running on baseCtx until the run ends.
				_ = oldInst.srv.Close()
			}
		}
	}

	// 6 and 7. Bind the remaining listeners; those pinned to an ssh or
	// openconnect upstream follow it through syncTunnels.
	var omitted []string

	for _, ch := range plan.Listeners {
		if ch.Action != supervisor.Add && ch.Action != supervisor.Rebind {
			continue
		}

		if _, done := prep.listeners[ch.Listen]; done {
			continue
		}

		if ch.Action == supervisor.Add && proxyFailed && old != nil && ch.Listen == old.Listen {
			omitted = append(omitted, ch.Listen)
			continue
		}

		l := newL[ch.Listen]

		c.mu.Lock()

		h := c.tunnels[ch.Listen]
		if h == nil {
			h = c.newHandle(l)
			c.tunnels[ch.Listen] = h
		}

		stopped := h.stopped
		c.mu.Unlock()

		if stopped || (l.Upstream != "" && isConnType(new.Upstreams[l.Upstream].Type)) {
			continue
		}

		if err := c.bindTunnel(h, baseCtx); err != nil {
			res.Items = append(res.Items, ItemResult{Kind: "listener", Name: ch.Listen, Action: string(ch.Action), Err: err})
		}
	}

	// 9. Store the config.
	if c.logger != nil {
		c.logger.SetLevel(config.LevelFromString(new.LogLevel))
	}

	stored := new
	if proxyFailed {
		cp := *new
		cp.Listen = old.Listen
		cp.Listeners = slices.DeleteFunc(slices.Clone(new.Listeners), func(l config.Listener) bool {
			return slices.Contains(omitted, l.Listen)
		})
		stored = &cp
	}

	c.mu.Lock()
	c.cfg = stored
	c.mu.Unlock()

	// 10 and 11. Start ends in StateError on any failed item, else running.
	// A listener that cannot bind is not fatal: it keeps its bindErr, and
	// StartTunnel retries it.
	if start {
		for _, it := range res.Items {
			if it.Err != nil && it.Kind != "listener" {
				err := errors.Wrapf(it.Err, "%s %s", it.Kind, it.Name)
				frs := c.failLocked(g, err)
				rs.dialers = append(rs.dialers, frs.dialers...)
				rs.lives = append(rs.lives, frs.lives...)

				return rs, err
			}
		}

		c.mu.Lock()
		c.state = StateRunning
		c.mu.Unlock()
	}

	// 8. Bind pinned listeners whose upstream is already connected.
	c.syncTunnelsLocked()

	return rs, nil
}

// newHandle returns an unbound handle for l, pinned to its upstream's
// current dialer when it has one.
func (c *ProxyController) newHandle(l config.Listener) *tunnelHandle {
	d, _ := c.pool.Get(l.Upstream)

	return &tunnelHandle{
		name:     l.Listen,
		upstream: l.Upstream,
		dialer:   d,
		listener: l,
		routes:   c.routes,
		logger:   c.logger,
	}
}

// costOf lists the ssh and openconnect sessions that plan would close:
// replaced or removed upstreams of old whose connection is connecting,
// awaiting approval or connected.
func (c *ProxyController) costOf(plan supervisor.Plan, old *config.Config) []CostItem {
	if old == nil {
		return nil
	}

	var out []CostItem

	for _, ch := range plan.Upstreams {
		if ch.Action != supervisor.Replace && ch.Action != supervisor.Remove {
			continue
		}

		if !isConnType(old.Upstreams[ch.Name].Type) {
			continue
		}

		d := c.connDialer(ch.Name)
		if d == nil {
			continue
		}

		st := d.State()
		if st != sshclient.ConnConnecting && st != sshclient.ConnAwaitingApproval && st != sshclient.ConnConnected {
			continue
		}

		reason := "removed"

		switch {
		case ch.Action == supervisor.Replace && ch.Reason == "via":
			reason = "via changed"
		case ch.Action == supervisor.Replace:
			reason = "changed"
		}

		out = append(out, CostItem{Upstream: ch.Name, State: st.String(), Reason: reason})
	}

	return out
}

func listenersByAddr(cfg *config.Config) map[string]config.Listener {
	out := make(map[string]config.Listener, len(cfg.Listeners))
	for _, l := range cfg.Listeners {
		out[l.Listen] = l
	}

	return out
}

func setOf(xs []string) map[string]bool {
	out := make(map[string]bool, len(xs))
	for _, x := range xs {
		out[x] = true
	}

	return out
}
