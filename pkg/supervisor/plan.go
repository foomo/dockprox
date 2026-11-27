package supervisor

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/foomo/dockprox/pkg/config"
)

// Action is what applying a Plan does to one upstream or listener.
type Action string

const (
	// Keep leaves the item running as it is.
	Keep Action = "keep"
	// Add creates the item.
	Add Action = "add"
	// Replace builds a new dialer for an upstream and releases the old one.
	Replace Action = "replace"
	// Remove releases the item.
	Remove Action = "remove"
	// Rebind closes a listener and binds it again on the same address.
	Rebind Action = "rebind"
)

// UpstreamChange is the action for one upstream, by name.
type UpstreamChange struct {
	Name   string
	Action Action
	// Reason is "config" or "via" for Replace, else "".
	Reason string
}

// ListenerChange is the action for one listener, keyed by its listen
// address.
type ListenerChange struct {
	Listen string
	Action Action
	// Reason is "type", "target", "pin" or "upstream replaced" for Rebind,
	// else "".
	Reason string
}

// ProxyListen is the main proxy listen address before and after. Old and
// New are equal when it did not change.
type ProxyListen struct {
	Old, New string
}

// Changed reports whether the address changed.
func (p ProxyListen) Changed() bool { return p.Old != p.New }

// Plan is the difference between two configs. It is computed without side
// effects and does not know which connections are up.
type Plan struct {
	// Upstreams holds one change per upstream in either config, sorted by
	// name.
	Upstreams []UpstreamChange
	// Listeners holds one change per listener in either config, sorted by
	// listen address.
	Listeners   []ListenerChange
	ProxyListen ProxyListen
	// Reused lists addresses that move between the proxy listen address
	// and a listener in this change. Their old holder must close before the
	// new one binds.
	Reused []string

	RulesChanged   bool
	LevelChanged   bool
	LogFileChanged bool
	ChromeChanged  bool
}

// Diff computes the Plan that turns old into new. Either may be nil: old
// is nil at start, new is nil to tear everything down.
//
// An upstream absent in old is Add, absent in new is Remove, and present in
// both with different fingerprints is Replace (Reason "via" when only its
// via upstream changed). A listener is Rebind when its type, target or
// pinned upstream differs, or when its pinned upstream is replaced.
func Diff(old, new *config.Config) Plan { //nolint:predeclared // mirrors the doc's old/new wording
	if old == nil {
		old = &config.Config{}
	}

	if new == nil {
		new = &config.Config{}
	}

	var p Plan

	replaced := map[string]bool{}

	for _, name := range unionKeys(old.Upstreams, new.Upstreams) {
		c := UpstreamChange{Name: name, Action: Keep}

		ou, inOld := old.Upstreams[name]
		nu, inNew := new.Upstreams[name]

		switch {
		case !inOld:
			c.Action = Add
		case !inNew:
			c.Action = Remove
		case Fingerprint(old, name) != Fingerprint(new, name):
			c.Action, c.Reason = Replace, "config"
			if ownFingerprint(ou, name) == ownFingerprint(nu, name) {
				c.Reason = "via"
			}

			replaced[name] = true
		}

		p.Upstreams = append(p.Upstreams, c)
	}

	oldL, newL := ListenersByAddr(old), ListenersByAddr(new)

	for _, addr := range unionKeys(oldL, newL) {
		c := ListenerChange{Listen: addr, Action: Keep}

		ol, inOld := oldL[addr]
		nl, inNew := newL[addr]

		switch {
		case !inOld:
			c.Action = Add
		case !inNew:
			c.Action = Remove
		case listenerType(ol) != listenerType(nl):
			c.Action, c.Reason = Rebind, "type"
		case ol.Target != nl.Target:
			c.Action, c.Reason = Rebind, "target"
		case ol.Upstream != nl.Upstream:
			c.Action, c.Reason = Rebind, "pin"
		case nl.Upstream != "" && replaced[nl.Upstream]:
			c.Action, c.Reason = Rebind, "upstream replaced"
		}

		p.Listeners = append(p.Listeners, c)
	}

	p.ProxyListen = ProxyListen{Old: old.Listen, New: new.Listen}
	if p.ProxyListen.Changed() {
		if _, ok := oldL[new.Listen]; ok && new.Listen != "" {
			if _, still := newL[new.Listen]; !still {
				p.Reused = append(p.Reused, new.Listen)
			}
		}

		if _, ok := newL[old.Listen]; ok && old.Listen != "" {
			if _, before := oldL[old.Listen]; !before {
				p.Reused = append(p.Reused, old.Listen)
			}
		}

		slices.Sort(p.Reused)
	}

	p.RulesChanged = !slices.Equal(old.Rules, new.Rules)
	p.LevelChanged = old.LogLevel != new.LogLevel
	p.LogFileChanged = old.LogFile != new.LogFile
	p.ChromeChanged = !reflect.DeepEqual(old.Chrome, new.Chrome)

	return p
}

// Empty reports whether applying p changes nothing.
func (p Plan) Empty() bool {
	for _, c := range p.Upstreams {
		if c.Action != Keep {
			return false
		}
	}

	for _, c := range p.Listeners {
		if c.Action != Keep {
			return false
		}
	}

	return !p.ProxyListen.Changed() && !p.RulesChanged && !p.LevelChanged &&
		!p.LogFileChanged && !p.ChromeChanged
}

// Summary describes p in one line, for example "rules changed, upstream vpn
// replaced". Parts appear in this order and only when they apply: rules
// changed; upstream NAME added|replaced|removed; listener ADDR
// added|rebound|removed; proxy listen OLD -> NEW; log level changed;
// logFile ignored by the menubar; chrome changed. It is "" for an empty
// plan.
func (p Plan) Summary() string {
	var parts []string

	if p.RulesChanged {
		parts = append(parts, "rules changed")
	}

	for _, c := range p.Upstreams {
		if c.Action != Keep {
			parts = append(parts, fmt.Sprintf("upstream %s %s", c.Name, pastTense(c.Action)))
		}
	}

	for _, c := range p.Listeners {
		if c.Action != Keep {
			parts = append(parts, fmt.Sprintf("listener %s %s", c.Listen, pastTense(c.Action)))
		}
	}

	if p.ProxyListen.Changed() {
		parts = append(parts, fmt.Sprintf("proxy listen %s -> %s", p.ProxyListen.Old, p.ProxyListen.New))
	}

	if p.LevelChanged {
		parts = append(parts, "log level changed")
	}

	if p.LogFileChanged {
		parts = append(parts, "logFile ignored by the menubar")
	}

	if p.ChromeChanged {
		parts = append(parts, "chrome changed")
	}

	return strings.Join(parts, ", ")
}

func pastTense(a Action) string {
	switch a {
	case Add:
		return "added"
	case Replace:
		return "replaced"
	case Remove:
		return "removed"
	case Rebind:
		return "rebound"
	default:
		return "kept"
	}
}

// ListenersByAddr returns the listeners of cfg keyed by listen address.
func ListenersByAddr(cfg *config.Config) map[string]config.Listener {
	out := make(map[string]config.Listener, len(cfg.Listeners))
	for _, l := range cfg.Listeners {
		out[l.Listen] = l
	}

	return out
}

// listenerType treats the empty type as socks5, its default.
func listenerType(l config.Listener) string {
	if l.Type == "" {
		return config.ListenerSocks5
	}

	return l.Type
}

func unionKeys[V1, V2 any](a map[string]V1, b map[string]V2) []string {
	keys := slices.Collect(maps.Keys(a))
	for k := range b {
		if _, ok := a[k]; !ok {
			keys = append(keys, k)
		}
	}

	slices.Sort(keys)

	return keys
}
