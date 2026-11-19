package supervisor

import (
	"sync/atomic"

	"github.com/foomo/dockprox/pkg/match"
	"github.com/foomo/dockprox/pkg/upstream"
)

// Routes implements upstream.Router over a snapshot of the matcher and the
// dialers that Store swaps atomically. A request reads the snapshot once,
// so it keeps the route it started with. The zero value routes everything
// direct.
type Routes struct {
	snap atomic.Pointer[snapshot]
}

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
// no rule matches or the rule's upstream is unknown.
func (r *Routes) Route(host string) upstream.Dialer {
	s := r.snap.Load()
	if s == nil || s.reg == nil {
		return direct
	}

	if s.matcher != nil {
		if rule, ok := s.matcher.First(host); ok {
			if d, ok := s.reg.Get(rule.Upstream); ok {
				return d
			}
		}
	}

	return s.reg.Direct()
}
