package supervisor

import (
	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/match"
	"github.com/pkg/errors"
)

// Matcher compiles cfg's rules. Rules may only name upstreams defined in
// cfg.
func Matcher(cfg *config.Config) (*match.Matcher, error) {
	known := make(map[string]struct{}, len(cfg.Upstreams))
	for n := range cfg.Upstreams {
		known[n] = struct{}{}
	}

	rules := make([]match.Rule, 0, len(cfg.Rules))
	for _, r := range cfg.Rules {
		rules = append(rules, match.Rule{Pattern: r.Match, Upstream: r.Upstream})
	}

	m, err := match.New(rules, known)
	if err != nil {
		return nil, errors.Wrap(err, "matcher")
	}

	return m, nil
}

// Build builds every upstream of cfg into a new Pool and returns Routes
// over them. It is the one-shot startup path for callers without reload,
// such as dockprox serve. The caller closes the pool.
func Build(cfg *config.Config) (*Routes, *Pool, error) {
	m, err := Matcher(cfg)
	if err != nil {
		return nil, nil, err
	}

	pool := NewPool(nil)

	pd, err := pool.Prepare(cfg, Diff(nil, cfg))
	if err != nil {
		return nil, nil, errors.Wrap(err, "registry")
	}

	reg, _ := pool.Commit(pd)

	routes := &Routes{}
	routes.Store(m, reg)

	return routes, pool, nil
}
