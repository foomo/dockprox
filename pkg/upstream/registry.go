package upstream

import (
	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/secret"
	"github.com/pkg/errors"
)

// Registry holds the named Dialers built from a config.
type Registry struct {
	byName map[string]Dialer
	direct Dialer
}

// NewRegistry wraps dialers that were built elsewhere, keyed by upstream
// name, and adds the built-in direct dialer. It neither builds nor owns
// them: whoever built them closes them.
func NewRegistry(byName map[string]Dialer) *Registry {
	return &Registry{byName: byName, direct: NewDirect("direct")}
}

// Get returns the Dialer with the given name, or false if not found.
func (r *Registry) Get(name string) (Dialer, bool) {
	d, ok := r.byName[name]
	return d, ok
}

// Direct returns the built-in direct dialer.
func (r *Registry) Direct() Dialer { return r.direct }

// Build creates the Dialer for the upstream u named name. via is the dialer
// an ssh upstream reaches its bastion through, or nil; it is ignored for
// other types. Secret references are checked for their tool but not
// resolved, except an ssh keyFilePassphrase, which NewSSH resolves while
// it validates the key.
func Build(name string, u config.Upstream, via Dialer) (Dialer, error) {
	// Secrets resolve lazily; fail at startup at least when the tool for
	// one is missing.
	refs := []string{u.KeyFilePassphrase}
	if u.Auth != nil {
		refs = append(refs, u.Auth.Username, u.Auth.Password)
	}

	for _, ref := range refs {
		if err := secret.Check(ref); err != nil {
			return nil, err
		}
	}

	switch u.Type {
	case config.UpstreamDirect:
		return NewDirect(name), nil
	case config.UpstreamSocks5:
		return NewSocks5(name, u), nil
	case config.UpstreamHTTP:
		return NewHTTP(name, u)
	case config.UpstreamForward:
		return NewForward(name, u.Addr), nil
	case config.UpstreamSSH:
		return NewSSH(name, u, via)
	case config.UpstreamOpenConnect:
		return NewOpenConnect(name, u)
	default:
		return nil, errors.Errorf("unknown type %q", u.Type)
	}
}
