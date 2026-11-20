package supervisor

import (
	"io"
	"maps"
	"sync"

	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/upstream"
	"github.com/pkg/errors"
)

// BuildFunc creates the dialer for one upstream. It has the signature of
// upstream.Build, which is the default; tests pass a fake.
type BuildFunc func(name string, u config.Upstream, via upstream.Dialer) (upstream.Dialer, error)

// Pool owns the upstream dialers of a running config, by name. Prepare
// builds what a Plan adds or replaces without touching the pool; Commit
// installs it in one step. A mutex guards the maps; it is never held while
// calling a dialer.
type Pool struct {
	build BuildFunc

	mu     sync.Mutex
	byName map[string]entry
}

type entry struct {
	key string // Fingerprint of the config the dialer was built from
	d   upstream.Dialer
}

// Pending holds the dialers Prepare built, until Commit installs them.
type Pending struct {
	built  map[string]entry
	remove []string
}

// NewPool returns an empty Pool. A nil build means upstream.Build.
func NewPool(build BuildFunc) *Pool {
	if build == nil {
		build = upstream.Build
	}

	return &Pool{build: build, byName: map[string]entry{}}
}

// Get returns the current dialer for the upstream name.
func (p *Pool) Get(name string) (upstream.Dialer, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	e, ok := p.byName[name]

	return e.d, ok
}

// Has reports whether d is still the current dialer for name. Dialer hooks
// use it to ignore events from a dialer that a later Commit released.
func (p *Pool) Has(name string, d upstream.Dialer) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	e, ok := p.byName[name]

	return ok && e.d == d
}

// Prepare builds the dialers that plan adds or replaces in cfg: non-ssh
// first, then ssh, so a replaced via exists before the ssh upstream that
// uses it. An ssh upstream finds its via among the dialers built here
// first, then in the pool. On error it closes everything it built and the
// pool is unchanged.
func (p *Pool) Prepare(cfg *config.Config, plan Plan) (*Pending, error) {
	pd := &Pending{built: map[string]entry{}}

	for _, c := range plan.Upstreams {
		if c.Action == Remove {
			pd.remove = append(pd.remove, c.Name)
		}
	}

	for _, sshPass := range []bool{false, true} {
		for _, c := range plan.Upstreams {
			if c.Action != Add && c.Action != Replace {
				continue
			}

			u := cfg.Upstreams[c.Name]
			if (u.Type == config.UpstreamSSH) != sshPass {
				continue
			}

			var via upstream.Dialer

			if u.Type == config.UpstreamSSH && u.Via != "" {
				if e, ok := pd.built[u.Via]; ok {
					via = e.d
				} else {
					via, _ = p.Get(u.Via)
				}
			}

			d, err := p.build(c.Name, u, via)
			if err != nil {
				_ = closeAll(slicesOf(pd.built))
				return nil, errors.Wrapf(err, "upstream %q", c.Name)
			}

			pd.built[c.Name] = entry{key: Fingerprint(cfg, c.Name), d: d}
		}
	}

	return pd, nil
}

// Commit installs the dialers of pd. It returns a registry over every
// current dialer, for Routes.Store, and the dialers it replaced or removed,
// which the caller must close. The registry does not own the dialers.
func (p *Pool) Commit(pd *Pending) (*upstream.Registry, []upstream.Dialer) {
	p.mu.Lock()
	defer p.mu.Unlock()

	var released []upstream.Dialer

	for _, name := range pd.remove {
		if e, ok := p.byName[name]; ok {
			released = append(released, e.d)

			delete(p.byName, name)
		}
	}

	for name, e := range pd.built {
		if old, ok := p.byName[name]; ok {
			released = append(released, old.d)
		}

		p.byName[name] = e
	}

	byName := make(map[string]upstream.Dialer, len(p.byName))
	for name, e := range p.byName {
		byName[name] = e.d
	}

	return upstream.NewRegistryFrom(byName), released
}

// Discard closes the dialers that Prepare built into pd without installing
// them, for an apply that fails or is abandoned after a successful
// Prepare. A nil pd does nothing.
func (p *Pool) Discard(pd *Pending) {
	if pd == nil {
		return
	}

	_ = closeAll(slicesOf(pd.built))
}

// Clear empties the pool and returns every dialer for the caller to
// close.
func (p *Pool) Clear() []upstream.Dialer {
	p.mu.Lock()
	all := slicesOf(p.byName)
	p.byName = map[string]entry{}
	p.mu.Unlock()

	return all
}

// Close closes and removes every dialer. It returns the first error.
func (p *Pool) Close() error {
	return closeAll(p.Clear())
}

func slicesOf(m map[string]entry) []upstream.Dialer {
	out := make([]upstream.Dialer, 0, len(m))
	for e := range maps.Values(m) {
		out = append(out, e.d)
	}

	return out
}

// closeAll closes every dialer holding a connection or process, as
// upstream.Registry.Close does, and returns the first error.
func closeAll(ds []upstream.Dialer) error {
	var first error

	for _, d := range ds {
		if c, ok := d.(io.Closer); ok {
			if err := c.Close(); err != nil && first == nil {
				first = err
			}
		}
	}

	return first
}
