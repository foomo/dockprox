package supervisor

import (
	"sync/atomic"

	"github.com/foomo/dockprox/pkg/match"
	"github.com/foomo/dockprox/pkg/meter"
	"github.com/foomo/dockprox/pkg/upstream"
)

// Meter keys of the rule counters: RuleKey(pattern) for a rule, and
// RuleOtherKey for hosts no rule matches. Both start with RuleKeyPrefix.
const (
	RuleKeyPrefix = "rule:"
	RuleOtherKey  = RuleKeyPrefix + "*"
)

// RuleKey returns the meter key of the rule with pattern.
func RuleKey(pattern string) string { return RuleKeyPrefix + pattern }

// Routes implements upstream.Router over a snapshot of the matcher and the
// dialers that Store swaps atomically. A request reads the snapshot once,
// so it keeps the route it started with. The zero value routes everything
// direct.
type Routes struct {
	snap   atomic.Pointer[snapshot]
	meters atomic.Pointer[meter.Set]
}

// SetMeter counts the conns of each route in s, by rule (RuleKey,
// RuleOtherKey). Nil, the default, counts nothing.
func (r *Routes) SetMeter(s *meter.Set) { r.meters.Store(s) }

type snapshot struct {
	matcher *match.Matcher
	reg     *upstream.Registry
}

// direct serves the zero value and nil snapshots.
var direct = upstream.NewDirect("direct") //nolint:gochecknoglobals // stateless dialer shared by every empty Routes

// Store swaps in a new snapshot. The next Route call sees it.
func (r *Routes) Store(m *match.Matcher, reg *upstream.Registry) {
	r.snap.Store(&snapshot{matcher: m, reg: reg})
}

// Route returns the dialer of the first rule matching host, or direct when
// no rule matches or the rule's upstream is unknown. With a meter set, the
// dialer counts its conns under the rule.
func (r *Routes) Route(host string) upstream.Dialer {
	s := r.snap.Load()
	if s == nil || s.reg == nil {
		return upstream.Metered(direct, r.counter(RuleOtherKey))
	}

	if s.matcher != nil {
		if rule, ok := s.matcher.First(host); ok {
			key := RuleKey(rule.Pattern)
			if d, ok := s.reg.Get(rule.Upstream); ok {
				return upstream.Metered(d, r.counter(key))
			}

			return upstream.Metered(s.reg.Direct(), r.counter(key))
		}
	}

	return upstream.Metered(s.reg.Direct(), r.counter(RuleOtherKey))
}

// counter returns the meter of key, or nil without a meter set or while it
// is switched off, so the dialer is not wrapped at all.
func (r *Routes) counter(key string) *meter.Counter {
	s := r.meters.Load()
	if !s.Enabled() {
		return nil
	}

	return s.Get(key)
}
