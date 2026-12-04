package menubar

import (
	"context"
	"io"
	"maps"
	"net/url"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/log"
	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/listener"
	"github.com/foomo/dockprox/pkg/meter"
	"github.com/foomo/dockprox/pkg/openconnect"
	"github.com/foomo/dockprox/pkg/proxy"
	"github.com/foomo/dockprox/pkg/sshclient"
	"github.com/foomo/dockprox/pkg/supervisor"
	"github.com/foomo/dockprox/pkg/upstream"
	"github.com/pkg/errors"
)

// ShutdownTimeout bounds how long Stop and StopTunnel wait for a
// listener's Serve goroutine to return after its context is cancelled.
//
// Cancelling closes the listener, so Accept unblocks and Serve returns in
// microseconds; this deadline only matters if that goroutine is wedged.
// Exceeding it is not fatal — the listener is already closed and the
// controller state is already updated, so we stop waiting and let the
// goroutine finish on its own rather than blocking the caller forever.
const ShutdownTimeout = 5 * time.Second

// errShutdownTimeout is returned by Stop/StopTunnel when a Serve goroutine
// did not return within ShutdownTimeout.
var errShutdownTimeout = errors.Errorf("shutdown timed out after %s", ShutdownTimeout)

// waitDone waits for every channel in dones to close, sharing one deadline
// across all of them. Returns false if the deadline expired first.
func waitDone(dones []chan struct{}, timeout time.Duration) bool {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()

	for _, d := range dones {
		if d == nil {
			continue
		}

		select {
		case <-d:
		case <-deadline.C:
			return false
		}
	}

	return true
}

// State is the proxy lifecycle state.
type State int

// Proxy lifecycle states. StateStopped is the zero value.
const (
	StateStopped State = iota
	StateStarting
	StateRunning
	StateError
)

// String returns the lowercase state name.
func (s State) String() string {
	switch s {
	case StateStopped:
		return "stopped"
	case StateStarting:
		return "starting"
	case StateRunning:
		return "running"
	case StateError:
		return "error"
	default:
		return "unknown"
	}
}

// TunnelState is a tunnel's SOCKS5 listener lifecycle, independent of the
// HTTP proxy and other tunnels.
type TunnelState int

// Tunnel listener states. TunnelListening is the zero value.
const (
	TunnelListening TunnelState = iota
	TunnelStopped
)

// String returns the lowercase state name.
func (s TunnelState) String() string {
	switch s {
	case TunnelListening:
		return "listening"
	case TunnelStopped:
		return "stopped"
	default:
		return "unknown"
	}
}

// Status is a snapshot of controller state.
type Status struct {
	State      State
	ListenAddr string
	ConfigPath string
	// Autoconnect is the autoconnect setting; see SetAutoconnect.
	Autoconnect bool
	LastError   error
	Tunnels     []TunnelStatus
	Forwards    []ForwardStatus
	Proxies     []ProxyStatus
	Upstreams   []UpstreamStatus
	// Chrome is the loaded config's chrome section, or nil when the
	// controller is not running or the section is absent.
	Chrome *config.Chrome
	// StartedAt is when Start applied the config; zero unless running.
	StartedAt time.Time
	// LastApply is the last live config change; its At is zero until one
	// ran since Start.
	LastApply ApplyResult
	// ConfigError says why the running config differs from the file: a
	// parse error, a failed apply or item, or a watcher error. Nil when
	// they match.
	ConfigError error
}

// ForwardStatus describes one "forward" upstream's fixed dial target. It
// carries no reachability verdict: a forward has no lifecycle the
// controller owns (unlike a tunnel, which owns a listener), so whether the
// endpoint answers is probed on demand by the UI — see ProbeForwards.
type ForwardStatus struct {
	Name string
	// Addr is the upstream's configured fixed dial target ("host:port").
	Addr string
}

// ProxyStatus describes one socks5 or http upstream. It has no state: the
// proxy is dialed per request and holds no connection to open or close.
type ProxyStatus struct {
	Name string
	// Type is the config type, socks5 or http.
	Type string
	// Addr is the proxy's host:port, without credentials.
	Addr string
}

// UpstreamStatus describes one upstream that holds a connection the user
// can open and close from the menu: an ssh session or an openconnect VPN.
type UpstreamStatus struct {
	Name string
	// Type is the config type, config.UpstreamSSH or
	// config.UpstreamOpenConnect.
	Type string
	// Target is what it connects to: the ssh host or the VPN server.
	Target string
	// ConnState is the connection state. ConnUnknown means not connected:
	// never dialled, or disconnected from the menu.
	ConnState sshclient.ConnState
	// Err is the last failed connect, cleared by a successful one and by
	// a disconnect.
	Err error
}

// TunnelStatus describes one SOCKS5 listener. The connection of the
// upstream it may be pinned to is reported in Status.Upstreams.
type TunnelStatus struct {
	// Name is the configured listen address, which keys the tunnel.
	Name string
	// Upstream is the pinned upstream, or "" when the listener routes by
	// rules.
	Upstream string
	// Target is a tcp listener's forward target, "" for socks5.
	Target string
	// Addr is the listener's bound address, or "" when State is
	// TunnelStopped.
	Addr string
	// State reflects whether this tunnel's SOCKS5 listener is currently
	// accepting connections.
	State TunnelState
	// Err is the last bind failure, cleared by a successful bind.
	Err error
	// Held is set while the user keeps the listener stopped (StopTunnel).
	Held bool
}

// tunnelHandle is the controller's live bookkeeping for one tunnel,
// independent of the HTTP proxy and other tunnels. srv/ctx/cancel/done are
// nil when the tunnel is stopped.
type tunnelHandle struct {
	// name is the configured listen address, which keys the tunnel.
	name string
	// upstream and dialer are the pinned upstream, or "" and nil for a
	// listener that routes by rules. An apply that replaces the pinned
	// upstream replaces dialer.
	upstream string
	dialer   upstream.Dialer
	// listener rebinds the listener on StartTunnel.
	listener config.Listener
	// stopped is set by StopTunnel and cleared by StartTunnel. A tunnel
	// pinned to an upstream with a connection listens only while it is not
	// stopped and that upstream is connected; see syncTunnels.
	stopped bool
	// bindErr is the last bind failure, cleared by a successful bind.
	bindErr error

	srv    listener.Server
	cancel context.CancelFunc
	done   chan struct{}
}

// proxyInstance is the running HTTP proxy server. An apply that changes
// the listen address swaps it.
type proxyInstance struct {
	srv  *proxy.Server
	done chan struct{}
}

// dialerCtx is the lifetime of one ssh or openconnect dialer: Up runs under
// ctx, which is cancelled when an apply or Stop releases the dialer, so a
// late Up cannot bring a released dialer back.
type dialerCtx struct {
	ctx    context.Context //nolint:containedctx // lifetime handle, paired with cancel
	cancel context.CancelFunc
}

// ProxyController owns the embedded proxy lifecycle.
//
// A run is one Start to the matching Stop or failure; gen numbers it.
// Start, Stop and fail change gen, and work that belongs to a run (an
// apply, a proxy serve goroutine) records it first and does nothing once it
// changed. Locks are taken in the order applyMu, opMu, mu. applyMu keeps two
// Apply calls apart, including their Prepare, which can wait on 1Password;
// opMu covers every state change (Commit, Start's first step, Stop, fail)
// and every menu operation; mu is the short lock for fields. Up, Down and
// Close never run under opMu or mu, hooks never take opMu on their own
// goroutine, and serve goroutines close done before they take opMu.
type ProxyController struct {
	logger  *log.Logger
	cfgPath string
	build   supervisor.BuildFunc
	pool    *supervisor.Pool
	routes  *supervisor.Routes
	// traffic counts the bytes of every hop, rule and local port for the
	// map, for the life of the process; see Traffic.
	traffic *meter.Set

	applyMu sync.Mutex
	opMu    sync.Mutex

	mu         sync.Mutex
	gen        uint64
	state      State
	listen     string
	tunnels    map[string]*tunnelHandle
	baseCtx    context.Context //nolint:containedctx // supervisor handle: paired with cancel for later teardown, never threaded through calls
	cancel     context.CancelFunc
	proxy      *proxyInstance
	cfg        *config.Config
	dialerLife map[string]dialerCtx
	lastErr    error
	lastApply  ApplyResult
	startedAt  time.Time
	configErr  error
	listeners  []subscriber
	nextSub    int
	// onApproval is set once, before Start; see OnApproval.
	onApproval func(pending bool)
	// manualOnly is the inverse of the autoconnect setting, so the zero
	// value keeps connecting on demand; see SetAutoconnect.
	manualOnly atomic.Bool

	// Test hooks, nil in production; set by export_test.go, read under
	// opMu.
	beforeProxyBind   func(addr string)
	beforeRoutesStore func()
}

// Option configures a ProxyController.
type Option func(*ProxyController)

// WithBuildFunc replaces upstream.Build for creating dialers. Tests pass a
// fake.
func WithBuildFunc(b supervisor.BuildFunc) Option {
	return func(c *ProxyController) { c.build = b }
}

// New returns a stopped controller bound to cfgPath.
func New(cfgPath string, logger *log.Logger, opts ...Option) *ProxyController {
	c := &ProxyController{
		logger:  logger,
		cfgPath: cfgPath,
		state:   StateStopped,
		routes:  &supervisor.Routes{},
		traffic: meter.NewSet(),
	}

	for _, o := range opts {
		o(c)
	}

	c.routes.SetMeter(c.traffic)
	c.pool = supervisor.NewPool(c.meteredBuild(c.build))

	return c
}

// Snapshot returns the current status. Safe to call concurrently.
func (c *ProxyController) Snapshot() Status {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.statusLocked()
}

// Subscribe registers a listener for state changes. The returned function
// removes the listener.
func (c *ProxyController) Subscribe(fn func(Status)) func() {
	c.mu.Lock()
	c.nextSub++
	id := c.nextSub
	c.listeners = append(c.listeners, subscriber{id: id, fn: fn})
	c.mu.Unlock()

	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()

		c.listeners = slices.DeleteFunc(c.listeners, func(s subscriber) bool { return s.id == id })
	}
}

// subscriber is one Subscribe listener; id lets its unsubscribe remove it.
type subscriber struct {
	id int
	fn func(Status)
}

// OnApproval registers fn to be told when an SSH tunnel starts (true) and
// stops (false) waiting on its agent to approve a key. fn runs synchronously
// on the dialing goroutine before the sign request reaches the agent, so it
// can act before the agent decides whether to show its prompt; it must not
// call back into the controller. Call before Start.
func (c *ProxyController) OnApproval(fn func(pending bool)) {
	c.onApproval = fn
}

// SetConfigError records why the running config differs from the file, or
// clears it with nil, and repaints.
func (c *ProxyController) SetConfigError(err error) {
	c.mu.Lock()
	c.configErr = err
	c.mu.Unlock()
	c.notify()
}

// Start loads config and runs the proxy. Returns nil if already running or
// starting. Any error ends the run in StateError. Start does not wait for
// an Apply in progress: that Apply discards its work.
func (c *ProxyController) Start() error {
	c.opMu.Lock()
	c.mu.Lock()

	if c.state == StateRunning || c.state == StateStarting {
		c.mu.Unlock()
		c.opMu.Unlock()

		return nil
	}

	c.gen++
	g := c.gen
	c.baseCtx, c.cancel = context.WithCancel(context.Background())
	c.tunnels = map[string]*tunnelHandle{}
	c.dialerLife = map[string]dialerCtx{}
	c.state = StateStarting
	c.lastErr = nil
	c.mu.Unlock()
	c.opMu.Unlock()
	c.notify()

	cfg, err := config.LoadFile(c.cfgPath)
	if err != nil {
		err = &configLoadError{err: err}
		c.fail(g, err)

		return err
	}

	res, err := c.apply(g, nil, cfg, "start")
	if err != nil {
		c.fail(g, err)
		return err
	}

	if res.Discarded {
		return nil
	}

	c.mu.Lock()
	if c.gen == g {
		c.startedAt = res.At
	}
	c.mu.Unlock()

	c.SetConfigError(nil)
	c.logger.Info("start", "listen", c.Snapshot().ListenAddr, "upstreams", len(cfg.Upstreams),
		"rules", len(cfg.Rules), "tunnels", len(cfg.Listeners))

	return nil
}

// StopTunnel stops the named tunnel's SOCKS5 listener only, and keeps it
// stopped until StartTunnel. The HTTP proxy and other tunnels are
// unaffected. Idempotent if the tunnel is already stopped.
func (c *ProxyController) StopTunnel(name string) error {
	c.opMu.Lock()
	defer c.opMu.Unlock()

	c.mu.Lock()

	h, ok := c.tunnels[name]
	if !ok {
		c.mu.Unlock()
		return errors.Errorf("tunnel %q: unknown", name)
	}

	h.stopped = true
	c.mu.Unlock()

	return c.unbindTunnel(h)
}

// StartTunnel undoes a StopTunnel. A tunnel pinned to an upstream with a
// connection (an ssh session or a VPN) listens only while that upstream is
// connected, the way an ssh upstream only connects through a connected
// via: StartTunnel brings the upstream up in the background, even with
// autoconnect off, and syncTunnels binds the listener once it is
// connected. A failed connect leaves the tunnel stopped. Any other tunnel
// binds right away; this also retries a bind that failed in an apply.
// Idempotent if already running.
func (c *ProxyController) StartTunnel(name string) error {
	c.opMu.Lock()
	defer c.opMu.Unlock()

	c.mu.Lock()

	if c.state != StateRunning {
		c.mu.Unlock()
		return errors.New("controller not running")
	}

	h, ok := c.tunnels[name]
	if !ok {
		c.mu.Unlock()
		return errors.Errorf("tunnel %q: unknown", name)
	}

	h.stopped = false
	baseCtx := c.baseCtx
	life := c.dialerLife[h.upstream]
	c.mu.Unlock()

	if d, ok := h.dialer.(connDialer); ok {
		c.connectTunnel(h, d, life.ctx)

		return nil
	}

	return c.bindTunnel(h, baseCtx)
}

// Stop cancels the proxy and every still-running tunnel, then closes every
// dialer. Returns nil if already stopped. It does not wait for an Apply in
// Prepare: that Apply discards its work at Commit.
func (c *ProxyController) Stop() error {
	c.opMu.Lock()
	c.mu.Lock()

	if c.state != StateRunning && c.state != StateStarting {
		c.mu.Unlock()
		c.opMu.Unlock()

		return nil
	}

	c.gen++
	cancel := c.cancel

	dones := make([]chan struct{}, 0, len(c.tunnels)+1)
	if c.proxy != nil {
		dones = append(dones, c.proxy.done)
	}

	for _, h := range c.tunnels {
		if h.done != nil {
			dones = append(dones, h.done)
		}
	}
	c.mu.Unlock()

	c.logger.Info("stop")
	cancel()

	// One deadline covers the proxy and every tunnel, so a wedged listener
	// cannot stack ShutdownTimeout per goroutine. State is cleared either
	// way — the contexts are cancelled and the listeners closed, so a
	// straggler goroutine cannot accept new connections. Serve goroutines
	// close done before they take opMu, so waiting here cannot deadlock.
	timedOut := !waitDone(dones, ShutdownTimeout)

	rs := c.clearRunLocked(StateStopped, nil)
	c.opMu.Unlock()

	rs.release()
	c.notify()

	if timedOut {
		c.logger.Warn("stop", "err", errShutdownTimeout)

		return errShutdownTimeout
	}

	return nil
}

// Restart stops then starts. A Stop that times out waiting for a wedged
// listener does not abort the restart: the listener is already closed, so
// Start can rebind, and giving up here would leave the proxy down.
func (c *ProxyController) Restart() error {
	if err := c.Stop(); err != nil && !errors.Is(err, errShutdownTimeout) {
		return err
	}

	return c.Start()
}

// RunningConfig returns the config the proxy runs, or nil when it is not
// running. The caller must not change it.
func (c *ProxyController) RunningConfig() *config.Config {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.state != StateRunning {
		return nil
	}

	return c.cfg
}

// Router returns the router the proxy dials through, so a check takes the
// same path as a request.
func (c *ProxyController) Router() upstream.Router { return c.routes }

// Autoconnect reports whether connections open on demand.
func (c *ProxyController) Autoconnect() bool { return !c.manualOnly.Load() }

// SetAutoconnect sets whether ssh and openconnect upstreams connect on
// demand when a request needs them (the default). With it off, a request
// only uses a connection that is already up; opening one takes a click on
// the upstream's row. Applies immediately when running, and to every Start.
func (c *ProxyController) SetAutoconnect(on bool) {
	c.manualOnly.Store(!on)

	c.opMu.Lock()
	c.mu.Lock()
	cfg := c.cfg
	c.mu.Unlock()

	if cfg != nil {
		c.applyAutoconnect(connNames(cfg))
	}
	c.opMu.Unlock()

	c.notify()
}

// ConnectUpstream opens the named ssh or openconnect upstream's connection
// in the background, undoing a DisconnectUpstream. It returns once the
// attempt has started: connecting can wait on an MFA push or an agent
// approval, which must not hold the menu busy. A failure is logged and
// shows in the upstream's state.
func (c *ProxyController) ConnectUpstream(name string) error {
	c.opMu.Lock()
	d, ctx, err := c.conn(name)
	c.opMu.Unlock()

	if err != nil {
		return err
	}

	go func() {
		// Up publishes its states through OnStateChange; the notify after
		// it returns covers the outcome.
		if err := d.Up(ctx); err != nil && ctx.Err() == nil {
			c.logger.Warn("connect upstream", "name", name, "err", err)
		}

		c.notify()
	}()

	return nil
}

// DisconnectUpstream closes the named upstream's connection, aborting a
// connect in flight, and keeps it closed until ConnectUpstream: requests
// routed through it fail rather than silently reconnecting and prompting
// for another approval. Its dependents follow it down: the ssh upstreams
// that reach their bastion through it, and through syncTunnels the tunnels
// pinned to it or to one of those, so none of them is left looking up
// while it cannot work.
func (c *ProxyController) DisconnectUpstream(name string) error {
	c.opMu.Lock()

	d, _, err := c.conn(name)
	if err != nil {
		c.opMu.Unlock()
		return err
	}

	deps := c.downDependentsLocked(name)
	c.opMu.Unlock()

	c.logger.Info("disconnect upstream", "name", name, "state", d.State())

	d.Down()

	for _, dep := range deps {
		dep.Down()
	}

	c.notify()

	return nil
}

// bindTunnel binds and serves h's listener, recording the outcome in
// h.bindErr. Idempotent if already bound. Callers hold opMu.
func (c *ProxyController) bindTunnel(h *tunnelHandle, baseCtx context.Context) error {
	c.mu.Lock()
	bound := h.srv != nil
	c.mu.Unlock()

	if bound {
		return nil
	}

	tctx, tcancel := context.WithCancel(baseCtx)

	port := c.traffic.Get(PortKey(h.name))

	srv, err := listener.New(tctx, h.listener, upstream.Metered(h.dialer, port), upstream.MeterRouter(c.routes, port), c.logger)
	if err != nil {
		tcancel()

		err = errors.Wrapf(err, "tunnel %q", h.name)

		c.mu.Lock()
		h.bindErr = err
		c.mu.Unlock()
		c.notify()

		return err
	}

	c.mu.Lock()
	h.srv = srv
	h.cancel = tcancel
	h.done = make(chan struct{})
	h.bindErr = nil
	c.mu.Unlock()

	c.serveTunnel(h, tctx)
	c.notify()

	return nil
}

// unbindTunnel closes h's listener and waits for its Serve to return.
// Idempotent if not bound.
func (c *ProxyController) unbindTunnel(h *tunnelHandle) error {
	c.mu.Lock()
	cancel := h.cancel
	done := h.done
	c.mu.Unlock()

	if cancel == nil {
		return nil
	}

	cancel()

	if !waitDone([]chan struct{}{done}, ShutdownTimeout) {
		c.logger.Warn("stop tunnel", "name", h.name, "err", errShutdownTimeout)

		return errors.Wrapf(errShutdownTimeout, "tunnel %q", h.name)
	}

	return nil
}

// syncTunnels makes every tunnel pinned to an upstream with a connection
// listen exactly while that upstream is connected and the tunnel is not
// stopped. It runs on every connection state change.
func (c *ProxyController) syncTunnels() {
	c.opMu.Lock()
	defer c.opMu.Unlock()

	c.syncTunnelsLocked()
}

// syncTunnelsLocked is syncTunnels for callers that hold opMu.
func (c *ProxyController) syncTunnelsLocked() {
	c.mu.Lock()
	if c.state != StateRunning {
		c.mu.Unlock()
		return
	}

	baseCtx := c.baseCtx

	var bind, unbind []*tunnelHandle

	for _, name := range slices.Sorted(maps.Keys(c.tunnels)) {
		h := c.tunnels[name]

		d, ok := h.dialer.(connDialer)
		if !ok {
			continue
		}

		switch up := d.State() == sshclient.ConnConnected; {
		case up && !h.stopped && h.srv == nil:
			bind = append(bind, h)
		case (!up || h.stopped) && h.srv != nil:
			unbind = append(unbind, h)
		}
	}
	c.mu.Unlock()

	for _, h := range unbind {
		c.logger.Info("tunnel down", "name", h.name, "upstream", h.upstream)

		_ = c.unbindTunnel(h)
	}

	for _, h := range bind {
		c.logger.Info("tunnel up", "name", h.name, "upstream", h.upstream)

		if err := c.bindTunnel(h, baseCtx); err != nil {
			c.logger.Warn("tunnel up", "name", h.name, "err", err)
		}
	}
}

// upstreamDropped returns the OnDrop hook for d, the dialer of the
// openconnect upstream name: when the connection goes down on its own, its
// dependents follow it down as on DisconnectUpstream, but the upstream
// itself is not held, so it still reconnects on demand. It runs on its own
// goroutine, because a hook must not take opMu.
func (c *ProxyController) upstreamDropped(name string, d upstream.Dialer) func() {
	return func() {
		go c.downDependents(name, d)
	}
}

// downDependents holds down the ssh upstreams that use name as via, then
// repaints. It does nothing when d is no longer name's dialer. The tunnels
// pinned to name or to one of those follow through syncTunnels.
func (c *ProxyController) downDependents(name string, d upstream.Dialer) {
	c.opMu.Lock()

	if !c.pool.Has(name, d) {
		c.opMu.Unlock()
		return
	}

	deps := c.downDependentsLocked(name)
	c.opMu.Unlock()

	c.logger.Warn("upstream dropped", "name", name)

	for _, dep := range deps {
		dep.Down()
	}

	c.notify()
}

// downDependentsLocked returns the dialers of the ssh upstreams that use
// name as via, for the caller to Down after it releases opMu. Callers hold
// opMu.
func (c *ProxyController) downDependentsLocked(name string) []connDialer {
	c.mu.Lock()
	cfg := c.cfg
	running := c.state == StateRunning
	c.mu.Unlock()

	if cfg == nil || !running {
		return nil
	}

	var (
		ups  []string
		deps []connDialer
	)

	for _, n := range connNames(cfg) {
		if cfg.Upstreams[n].Via != name {
			continue
		}

		if d := c.connDialer(n); d != nil {
			ups = append(ups, n)
			deps = append(deps, d)
		}
	}

	if len(ups) > 0 {
		c.logger.Info("down dependents", "name", name, "upstreams", ups)
	}

	return deps
}

// serveTunnel runs h's listener in its own goroutine, using tctx (h's own
// derived context) until it is cancelled (via StopTunnel or the
// whole-controller Stop) or it errors unexpectedly. An unexpected error
// demotes only this tunnel to TunnelStopped — it never touches
// controller-level State or LastError.
//
// Stopping a tunnel's listener stops it from accepting new connections; it
// does not forcibly close connections already accepted (identical to the
// whole-proxy Stop's behavior — see pkg/socks5server/handler.go, which
// never selects on ctx.Done() once a connection is established).
func (c *ProxyController) serveTunnel(h *tunnelHandle, tctx context.Context) {
	go func() {
		defer close(h.done)

		serveErr := h.srv.Serve(tctx)

		c.mu.Lock()
		if cur, ok := c.tunnels[h.name]; ok && cur == h {
			if serveErr != nil && tctx.Err() == nil {
				c.logger.Warn("tunnel", "name", h.name, "err", serveErr)
			}

			cur.srv = nil
			cur.cancel = nil
			cur.done = nil
		}
		c.mu.Unlock()
		c.notify()
	}()
}

// serveProxy runs the proxy server srv of run g until ctx ends or its
// listener closes. It closes done before anything that takes opMu, so Stop
// can wait on done while holding opMu.
func (c *ProxyController) serveProxy(g uint64, srv *proxy.Server, ctx context.Context, done chan struct{}) {
	go func() {
		var err error

		func() {
			defer close(done)
			defer func() {
				if r := recover(); r != nil {
					err = errors.Errorf("proxy panic: %v", r)
				}
			}()

			err = srv.Serve(ctx)
		}()

		if err != nil {
			c.proxyExited(g, srv, err)
		}
	}()
}

// proxyExited ends run g in StateError when srv was still its proxy. A
// server that an apply swapped out, or one that Stop or fail shut down,
// changes nothing.
func (c *ProxyController) proxyExited(g uint64, srv *proxy.Server, err error) {
	c.opMu.Lock()

	c.mu.Lock()
	current := c.gen == g && c.proxy != nil && c.proxy.srv == srv
	c.mu.Unlock()

	var rs releaseSet
	if current {
		rs = c.failLocked(g, err)
	}
	c.opMu.Unlock()

	rs.release()
	c.notify()
}

// connectTunnel brings up d, h's pinned upstream, in the background, the
// way an ssh upstream's Up brings up its via: Up clears a Down left on the
// upstream or its via by an earlier disconnect, whether or not autoconnect
// is on. Once Up succeeds, syncTunnels binds the listener; it runs here too
// because an upstream that was already connected changes no state. ctx is
// d's lifetime, so a released d does not come back.
func (c *ProxyController) connectTunnel(h *tunnelHandle, d connDialer, ctx context.Context) {
	if ctx == nil {
		return
	}

	go func() {
		// Up publishes its states through OnStateChange.
		if err := d.Up(ctx); err != nil {
			if ctx.Err() == nil && !errors.Is(err, sshclient.ErrDisconnected) &&
				!errors.Is(err, openconnect.ErrDisconnected) {
				c.logger.Warn("connect tunnel", "name", h.name, "err", err)
			}
		}

		c.syncTunnels()
		c.notify()
	}()
}

// fail ends run g in StateError with err. It does nothing when g already
// ended.
func (c *ProxyController) fail(g uint64, err error) {
	c.opMu.Lock()
	rs := c.failLocked(g, err)
	c.opMu.Unlock()

	rs.release()
	c.notify()
}

// failLocked is fail for callers that hold opMu. The caller releases the
// returned dialers after it releases opMu.
func (c *ProxyController) failLocked(g uint64, err error) releaseSet {
	c.mu.Lock()
	active := c.gen == g && (c.state == StateRunning || c.state == StateStarting)
	c.mu.Unlock()

	if !active {
		return releaseSet{}
	}

	c.logger.Warn("proxy failed", "err", err)

	return c.clearRunLocked(StateError, err)
}

// clearRunLocked ends the current run: it moves to the next generation,
// cancels the base context (which stops the proxy and every tunnel), clears
// the run's state and takes every dialer out of the pool. Callers hold
// opMu and release the result after releasing it.
func (c *ProxyController) clearRunLocked(state State, err error) releaseSet {
	c.mu.Lock()
	c.gen++

	if c.cancel != nil {
		c.cancel()
	}

	rs := releaseSet{lives: slices.Collect(maps.Values(c.dialerLife))}

	c.state = state
	c.lastErr = err
	c.listen = ""
	c.tunnels = nil
	c.cfg = nil
	c.proxy = nil
	c.baseCtx = nil
	c.cancel = nil
	c.dialerLife = nil
	c.lastApply = ApplyResult{}
	c.startedAt = time.Time{}
	c.mu.Unlock()

	rs.dialers = c.pool.Clear()

	return rs
}

// releaseSet is what an apply, Stop or fail takes out of the run: dialers
// to shut down and their lifetimes to end.
type releaseSet struct {
	dialers []upstream.Dialer
	lives   []dialerCtx
}

// release ends each lifetime, then Downs and Closes the dialers in
// parallel, so N VPNs do not wait N stop timeouts. It runs without opMu or
// mu: Down and Close can wait on a dial in flight.
func (rs releaseSet) release() {
	for _, l := range rs.lives {
		l.cancel()
	}

	var wg sync.WaitGroup

	for _, d := range rs.dialers {
		wg.Go(func() {
			if cd, ok := d.(connDialer); ok {
				cd.Down()
			}

			if cl, ok := d.(io.Closer); ok {
				_ = cl.Close()
			}
		})
	}

	wg.Wait()
}

func (c *ProxyController) notify() {
	c.mu.Lock()
	status := c.statusLocked()
	listeners := slices.Clone(c.listeners)
	c.mu.Unlock()

	for _, l := range listeners {
		l.fn(status)
	}
}

// sshStateChanged returns an SSH dialer's state-change hook: it reports
// entering and leaving ConnAwaitingApproval to onApproval, once per edge,
// then repaints.
func (c *ProxyController) sshStateChanged(state func() sshclient.ConnState) func() {
	var pending atomic.Bool

	return func() {
		p := state() == sshclient.ConnAwaitingApproval
		if pending.Swap(p) != p && c.onApproval != nil {
			c.onApproval(p)
		}

		c.notify()
	}
}

// attachHooks repaints on every state change of d, the new dialer of the
// upstream name of config type typ, and keeps the tunnels pinned to it in
// step: connections also open lazily from proxied requests, and the
// approval-pending state appears in the middle of an SSH dial. Hooks of a
// dialer that an apply released do nothing, except that an ssh dialer still
// reports the end of an approval.
func (c *ProxyController) attachHooks(name, typ string, d upstream.Dialer) {
	notifier, ok := d.(interface{ OnStateChange(fn func()) })
	if !ok {
		return
	}

	switch typ {
	case config.UpstreamSSH:
		cd, ok := d.(connDialer)
		if !ok {
			return
		}

		changed := c.sshStateChanged(cd.State)

		notifier.OnStateChange(func() {
			changed()

			if c.pool.Has(name, d) {
				go c.syncTunnels()
			}
		})
	case config.UpstreamOpenConnect:
		notifier.OnStateChange(func() {
			if !c.pool.Has(name, d) {
				return
			}

			c.notify()

			go c.syncTunnels()
		})

		if dn, ok := d.(interface{ OnDrop(fn func()) }); ok {
			dn.OnDrop(c.upstreamDropped(name, d))
		}
	}
}

// statusLocked builds a Status snapshot. Callers must hold c.mu.
func (c *ProxyController) statusLocked() Status {
	st := Status{
		State:       c.state,
		ListenAddr:  c.listen,
		ConfigPath:  c.cfgPath,
		Autoconnect: c.Autoconnect(),
		LastError:   c.lastErr,
		Tunnels:     c.tunnelStatusLocked(),
		StartedAt:   c.startedAt,
		LastApply:   c.lastApply,
		ConfigError: c.configErr,
	}

	if c.cfg != nil {
		st.Chrome = c.cfg.Chrome
		st.Forwards = forwardStatus(c.cfg)
		st.Proxies = proxyStatus(c.cfg)
		st.Upstreams = c.upstreamStatusLocked()
	}

	return st
}

// forwardStatus lists the config's "forward" upstreams, sorted by name so
// the menu order is stable across rebuilds.
func forwardStatus(cfg *config.Config) []ForwardStatus {
	out := make([]ForwardStatus, 0, len(cfg.Upstreams))

	for _, name := range slices.Sorted(maps.Keys(cfg.Upstreams)) {
		if u := cfg.Upstreams[name]; u.Type == config.UpstreamForward {
			out = append(out, ForwardStatus{Name: name, Addr: u.Addr})
		}
	}

	return out
}

// proxyStatus lists the config's socks5 and http upstreams, sorted by name.
func proxyStatus(cfg *config.Config) []ProxyStatus {
	var out []ProxyStatus

	for _, name := range slices.Sorted(maps.Keys(cfg.Upstreams)) {
		switch u := cfg.Upstreams[name]; u.Type {
		case config.UpstreamSocks5:
			out = append(out, ProxyStatus{Name: name, Type: u.Type, Addr: u.Addr})
		case config.UpstreamHTTP:
			// Only the host: the URL may carry credentials.
			addr := ""
			if p, err := url.Parse(u.URL); err == nil {
				addr = p.Host
			}

			out = append(out, ProxyStatus{Name: name, Type: u.Type, Addr: addr})
		}
	}

	return out
}

// connDialer is what the menu needs from an upstream with a connection.
type connDialer interface {
	SetAutoconnect(on bool)
	Up(ctx context.Context) error
	Down()
	State() sshclient.ConnState
	LastError() error
}

// applyAutoconnect pushes the autoconnect setting to the connection
// upstreams names. Callers hold opMu.
func (c *ProxyController) applyAutoconnect(names []string) {
	for _, name := range names {
		if d := c.connDialer(name); d != nil {
			d.SetAutoconnect(c.Autoconnect())
		}
	}
}

// connNames lists the config's ssh and openconnect upstreams, sorted by
// name so the menu order is stable across rebuilds.
func connNames(cfg *config.Config) []string {
	var out []string

	for _, name := range slices.Sorted(maps.Keys(cfg.Upstreams)) {
		if isConnType(cfg.Upstreams[name].Type) {
			out = append(out, name)
		}
	}

	return out
}

// upstreamTarget names what an ssh or openconnect upstream connects to.
func upstreamTarget(u config.Upstream) string {
	if u.Type == config.UpstreamOpenConnect {
		if p, err := url.Parse(u.Server); err == nil && p.Host != "" {
			return p.Host
		}

		return u.Server
	}

	return u.Host
}

// isConnType reports whether an upstream of config type typ holds a
// connection the menu can open and close.
func isConnType(typ string) bool {
	return typ == config.UpstreamSSH || typ == config.UpstreamOpenConnect
}

// upstreamStatusLocked builds the []UpstreamStatus snapshot. Callers must
// hold c.mu.
func (c *ProxyController) upstreamStatusLocked() []UpstreamStatus {
	names := connNames(c.cfg)
	out := make([]UpstreamStatus, 0, len(names))

	for _, name := range names {
		u := c.cfg.Upstreams[name]
		st := UpstreamStatus{Name: name, Type: u.Type, Target: upstreamTarget(u)}

		// State and LastError are lock-free reads, so they may run under
		// c.mu.
		if d := c.connDialer(name); d != nil {
			st.ConnState = d.State()
			st.Err = d.LastError()
		}

		out = append(out, st)
	}

	return out
}

// connDialer returns the named upstream's current dialer if it holds a
// connection, else nil.
func (c *ProxyController) connDialer(name string) connDialer {
	d, _ := c.pool.Get(name)
	cd, _ := d.(connDialer)

	return cd
}

// conn returns the named connection upstream and its lifetime context.
// Callers hold opMu.
func (c *ProxyController) conn(name string) (connDialer, context.Context, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.state != StateRunning {
		return nil, nil, errors.New("controller not running")
	}

	d := c.connDialer(name)
	if d == nil {
		return nil, nil, errors.Errorf("upstream %q: unknown or has no connection", name)
	}

	return d, c.dialerLife[name].ctx, nil
}

// tunnelStatusLocked builds the []TunnelStatus snapshot from c.tunnels.
// Callers must hold c.mu.
func (c *ProxyController) tunnelStatusLocked() []TunnelStatus {
	out := make([]TunnelStatus, 0, len(c.tunnels))

	for _, name := range slices.Sorted(maps.Keys(c.tunnels)) {
		h := c.tunnels[name]

		st := TunnelStatus{Name: name, Upstream: h.upstream, Target: h.listener.Target, Err: h.bindErr, Held: h.stopped}
		if h.srv != nil {
			st.State = TunnelListening
			st.Addr = h.srv.Addr()
		} else {
			st.State = TunnelStopped
		}

		out = append(out, st)
	}

	return out
}
