package menubar

import (
	"context"
	"os"
	"sync"
	"time"

	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/sshclient"
	"github.com/foomo/dockprox/pkg/supervisor"
	"github.com/foomo/dockprox/pkg/upstream"
	"github.com/pkg/errors"
)

// EventCheckProgress carries a CheckProgress while a test runs.
const EventCheckProgress = "check:progress"

// HopTimeout bounds each hop of a test: connecting one upstream, or
// reaching the target. Time spent waiting for an approval (an agent, MFA)
// does not count.
const HopTimeout = 15 * time.Second

// Test outcomes besides the Classify kinds.
const (
	// FailStopped: the proxy is not running, so there is nothing to test.
	FailStopped = "stopped"
	// FailCancelled: the user cancelled the test.
	FailCancelled = "cancelled"
)

var errCancelled = errors.New("cancelled")

// hopTimeoutError ends a test whose hop ran out of time.
type hopTimeoutError struct{ hop string }

func (e *hopTimeoutError) Error() string { return "timed out" }

// checkController is the part of ProxyController a CheckService uses.
type checkController interface {
	Snapshot() Status
	Subscribe(fn func(Status)) func()
	RunningConfig() *config.Config
	Router() upstream.Router
}

// RuleRef is a rule by its pattern, upstream and index in the config.
type RuleRef struct {
	Pattern   string `json:"pattern"`
	Upstream  string `json:"upstream"`
	RuleIndex int    `json:"ruleIndex"`
}

// RouteResult says where a host goes.
type RouteResult struct {
	// Invalid is set, and nothing else, when the input is not a target.
	Invalid string `json:"invalid,omitempty"`
	// ConfigError is set when the config file does not load.
	ConfigError string `json:"configError,omitempty"`
	Target      Target `json:"target"`
	// Rule is the matching rule; nil for direct.
	Rule *RuleRef `json:"rule,omitempty"`
	// UpstreamType is the rule's upstream's config type.
	UpstreamType string `json:"upstreamType,omitempty"`
	// Via is the upstream an ssh upstream reaches its bastion through.
	Via string `json:"via,omitempty"`
	// Shadowed are the later rules that match the host too and so never
	// apply to it.
	Shadowed []RuleRef `json:"shadowed,omitempty"`
	// FromFile is set when the proxy is stopped and the answer comes from
	// the config file.
	FromFile bool `json:"fromFile,omitempty"`
}

// PathView is one path in "Where traffic goes": an upstream and the rule
// patterns that send hosts through it, in rule order.
type PathView struct {
	Upstream string   `json:"upstream"`
	Type     string   `json:"type"`
	Patterns []string `json:"patterns"`
}

// CheckProgress reports which hop a test is on.
type CheckProgress struct {
	ID string `json:"id"`
	// Hop is the upstream being connected, or "" while reaching the target.
	Hop string `json:"hop,omitempty"`
	// Approval is set while Hop waits for the user to approve.
	Approval bool `json:"approval,omitempty"`
}

// TestResult is the outcome of a test.
type TestResult struct {
	ID     string `json:"id"`
	Target Target `json:"target"`
	// Upstream is the dialer's name; "direct" without a rule.
	Upstream string `json:"upstream"`
	OK       bool   `json:"ok"`
	// Ms is how long the test took.
	Ms int64 `json:"ms"`
	// Hop is the last hop: an upstream name, or "" for the target.
	Hop     string   `json:"hop,omitempty"`
	Failure *Failure `json:"failure,omitempty"`
	// At is when the test ended, as RFC 3339.
	At string `json:"at"`
}

// CheckService answers where a host goes and tests that it is reachable
// through the same dialer the proxy uses.
type CheckService struct {
	ctrl       checkController
	path       string
	emit       emitter
	hopTimeout time.Duration

	mu    sync.Mutex
	tests map[string]context.CancelCauseFunc
}

// NewCheckService returns the service for ctrl, whose config file is at
// path.
func NewCheckService(ctrl checkController, path string, e emitter) *CheckService {
	return &CheckService{ctrl: ctrl, path: path, emit: e, hopTimeout: HopTimeout, tests: map[string]context.CancelCauseFunc{}}
}

// Route says where the host in input goes: the running config's answer,
// or the file's while the proxy is stopped.
func (s *CheckService) Route(input string) RouteResult {
	t, err := ParseTarget(input)
	if err != nil {
		return RouteResult{Invalid: err.Error()}
	}

	res := RouteResult{Target: t}

	cfg, fromFile, err := s.config()
	res.FromFile = fromFile

	if err != nil {
		res.ConfigError = err.Error()
		return res
	}

	m, err := supervisor.Matcher(cfg)
	if err != nil {
		res.ConfigError = err.Error()
		return res
	}

	for i, idx := range m.Matches(t.Host) {
		r := RuleRef{Pattern: cfg.Rules[idx].Match, Upstream: cfg.Rules[idx].Upstream, RuleIndex: idx}
		if i > 0 {
			res.Shadowed = append(res.Shadowed, r)
			continue
		}

		res.Rule = &r
		u := cfg.Upstreams[r.Upstream]
		res.UpstreamType, res.Via = u.Type, u.Via
	}

	return res
}

// Paths groups the rules by upstream, in the order each upstream first
// appears: the running config's, or the file's while stopped.
func (s *CheckService) Paths() []PathView {
	cfg, _, err := s.config()
	if err != nil {
		return []PathView{}
	}

	out := []PathView{}
	at := map[string]int{}

	for _, r := range cfg.Rules {
		i, ok := at[r.Upstream]
		if !ok {
			i = len(out)
			at[r.Upstream] = i
			out = append(out, PathView{Upstream: r.Upstream, Type: cfg.Upstreams[r.Upstream].Type})
		}

		out[i].Patterns = append(out[i].Patterns, r.Match)
	}

	return out
}

// Test dials input through the proxy's route for it and closes the
// connection. With connect, a connection upstream that is down is brought
// up first, as its Connect button would. id names the test for Cancel and
// the check:progress events.
func (s *CheckService) Test(id, input string, connect bool) TestResult {
	t, err := ParseTarget(input)
	if err != nil {
		return s.done(TestResult{ID: id, Failure: &Failure{Kind: FailOther, Detail: err.Error()}})
	}

	res := TestResult{ID: id, Target: t, Upstream: "direct"}

	cfg := s.ctrl.RunningConfig()
	if cfg == nil {
		return s.done(TestResult{ID: id, Target: t, Failure: &Failure{Kind: FailStopped, Detail: "dockprox is stopped"}})
	}

	d := s.ctrl.Router().Route(t.Host)
	res.Upstream = d.Name()

	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)

	s.mu.Lock()
	s.tests[id] = cancel
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.tests, id)
		s.mu.Unlock()
	}()

	hops := make(chan string, 1)
	go s.watch(ctx, cancel, id, chain(cfg, res.Upstream), hops)

	start := time.Now()
	err = dialTest(ctx, d, t, connect)
	res.Ms = time.Since(start).Milliseconds()

	cancel(nil)

	res.Hop = <-hops

	if err == nil {
		res.OK = true
		return s.done(res)
	}

	var to *hopTimeoutError

	switch cause := context.Cause(ctx); {
	case errors.Is(cause, errCancelled):
		res.Failure = &Failure{Kind: FailCancelled, Detail: "cancelled"}
	case errors.As(cause, &to):
		res.Hop = to.hop
		res.Failure = &Failure{Kind: FailTimeout, Hop: to.hop, Detail: err.Error()}
	default:
		f := Classify(err)
		res.Failure = &f
	}

	return s.done(res)
}

// Cancel ends the test id; it returns as cancelled.
func (s *CheckService) Cancel(id string) {
	s.mu.Lock()
	cancel := s.tests[id]
	s.mu.Unlock()

	if cancel != nil {
		cancel(errCancelled)
	}
}

func (s *CheckService) done(res TestResult) TestResult {
	res.At = time.Now().Format(time.RFC3339)

	return res
}

// dialTest brings d up when asked and it holds a connection, then dials t.
func dialTest(ctx context.Context, d upstream.Dialer, t Target, connect bool) error {
	if cd, ok := d.(connDialer); ok && connect && cd.State() != sshclient.ConnConnected {
		if err := cd.Up(ctx); err != nil {
			return err
		}
	}

	conn, err := d.Dial(ctx, t.HostPort())
	if err != nil {
		return err
	}

	return conn.Close()
}

// hop is one connection on a test's path.
type hop struct {
	name, typ string
}

// chain lists the connection upstreams a dial through name brings up, in
// order: an ssh upstream's via first.
func chain(cfg *config.Config, name string) []hop {
	u, ok := cfg.Upstreams[name]
	if !ok {
		return nil
	}

	var out []hop

	if v, ok := cfg.Upstreams[u.Via]; ok && isConnType(v.Type) {
		out = append(out, hop{u.Via, v.Type})
	}

	if isConnType(u.Type) {
		out = append(out, hop{name, u.Type})
	}

	return out
}

// current returns the hop a test is on: the first hop that is not
// connected, or "" once all are and the target is next. It also reports
// whether the hop waits for an approval, and whether its time is paused:
// during an approval, which the hop timeout excludes, and during a VPN's
// whole connect, since it does not report its MFA wait apart.
func current(st Status, hops []hop) (string, bool, bool) {
	states := map[string]sshclient.ConnState{}
	for _, u := range st.Upstreams {
		states[u.Name] = u.ConnState
	}

	for _, h := range hops {
		switch cs := states[h.name]; cs {
		case sshclient.ConnConnected:
			continue
		case sshclient.ConnAwaitingApproval:
			return h.name, true, true
		default:
			return h.name, false, h.typ == config.UpstreamOpenConnect && cs == sshclient.ConnConnecting
		}
	}

	return "", false, false
}

// watch reports the test's hop as it changes and cancels the test when a
// hop runs out of time. It sends the last hop on last when ctx ends.
func (s *CheckService) watch(ctx context.Context, cancel context.CancelCauseFunc, id string, hops []hop, last chan<- string) {
	changed := make(chan struct{}, 1)
	unsubscribe := s.ctrl.Subscribe(func(Status) {
		select {
		case changed <- struct{}{}:
		default:
		}
	})

	defer unsubscribe()

	timer := time.NewTimer(s.hopTimeout)
	defer timer.Stop()

	name, approval, paused := current(s.ctrl.Snapshot(), hops)
	s.emit.Emit(EventCheckProgress, CheckProgress{ID: id, Hop: name, Approval: approval})

	if paused {
		timer.Stop()
	}

	for {
		select {
		case <-ctx.Done():
			last <- name
			return
		case <-timer.C:
			cancel(&hopTimeoutError{hop: name})
		case <-changed:
			n, a, p := current(s.ctrl.Snapshot(), hops)
			if n == name && a == approval && p == paused {
				continue
			}

			// A new hop, or the end of a wait, starts the hop's time anew.
			timer.Stop()

			if !p {
				timer.Reset(s.hopTimeout)
			}

			name, approval, paused = n, a, p
			s.emit.Emit(EventCheckProgress, CheckProgress{ID: id, Hop: name, Approval: approval})
		}
	}
}

// config returns the running config, or the file's while stopped.
func (s *CheckService) config() (cfg *config.Config, fromFile bool, err error) { //nolint:nonamedreturns // documents the pair
	if cfg := s.ctrl.RunningConfig(); cfg != nil {
		return cfg, false, nil
	}

	src, err := os.ReadFile(s.path)
	if err != nil {
		return nil, true, errors.Wrap(err, "read config")
	}

	raw, err := config.LoadRawBytes(src)
	if err != nil {
		return nil, true, err
	}

	return config.WithDefaults(raw), true, nil
}
