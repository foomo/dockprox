package config

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"maps"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/pkg/errors"
)

// Upstream type constants used by Upstream.Type.
const (
	UpstreamSocks5      = "socks5"
	UpstreamHTTP        = "http"
	UpstreamDirect      = "direct"
	UpstreamSSH         = "ssh"
	UpstreamForward     = "forward"
	UpstreamOpenConnect = "openconnect"
)

// Listener type constants used by Listener.Type. Empty means socks5.
const (
	ListenerSocks5 = "socks5"
	ListenerTCP    = "tcp"
)

// openConnectProtocols are the --protocol values openconnect accepts.
var openConnectProtocols = []string{"f5", "anyconnect", "nc", "gp", "pulse", "fortinet", "array"}

// IdentityAgentEnv is the sentinel identityAgent value meaning "read the
// socket path from $SSH_AUTH_SOCK", matching OpenSSH's directive.
const IdentityAgentEnv = "SSH_AUTH_SOCK"

// FieldError is one validation error and the path of the field it belongs
// to, so a form can show it next to that field.
type FieldError struct {
	// Path names the field, such as "listen", "upstreams.vpn.server" or
	// "rules[2].upstream". An error about a whole upstream has the
	// upstream's path, such as "upstreams.vpn".
	Path string `json:"path"`
	// Message describes the problem without the path.
	Message string `json:"message"`

	err error
}

// Error returns the text Validate returns for this error.
func (e FieldError) Error() string {
	return e.err.Error()
}

// Unwrap returns the underlying error.
func (e FieldError) Unwrap() error {
	return e.err
}

// upstreamField says which upstream types an Upstream field applies to. The
// schema marks each field with its types (x-types), so a form shows only
// the fields of the selected type.
type upstreamField struct {
	name  string
	types []string
	// reject makes Validate fail when the field is set on another type;
	// otherwise the field is ignored there.
	reject bool
	isSet  func(u Upstream) bool
}

// upstreamFields lists every Upstream field except type, which applies to
// all types. Validate reports rejected fields in this order.
var upstreamFields = []upstreamField{
	{"host", []string{UpstreamSSH}, true, func(u Upstream) bool { return u.Host != "" }},
	{"port", []string{UpstreamSSH}, true, func(u Upstream) bool { return u.Port != 0 }},
	{"user", []string{UpstreamSSH}, true, func(u Upstream) bool { return u.User != "" }},
	{"keyFile", []string{UpstreamSSH}, true, func(u Upstream) bool { return u.KeyFile != "" }},
	{"keyFilePassphrase", []string{UpstreamSSH}, true, func(u Upstream) bool { return u.KeyFilePassphrase != "" }},
	{"identityAgent", []string{UpstreamSSH}, true, func(u Upstream) bool { return u.IdentityAgent != "" }},
	{"hostKey", []string{UpstreamSSH}, true, func(u Upstream) bool { return u.HostKey != "" }},
	{"via", []string{UpstreamSSH}, true, func(u Upstream) bool { return u.Via != "" }},
	{"server", []string{UpstreamOpenConnect}, true, func(u Upstream) bool { return u.Server != "" }},
	{"protocol", []string{UpstreamOpenConnect}, true, func(u Upstream) bool { return u.Protocol != "" }},
	{"serverCert", []string{UpstreamOpenConnect}, true, func(u Upstream) bool { return u.ServerCert != "" }},
	{"tun", []string{UpstreamOpenConnect}, true, func(u Upstream) bool { return u.Tun }},
	{"addr", []string{UpstreamSocks5, UpstreamForward}, false, func(u Upstream) bool { return u.Addr != "" }},
	{"url", []string{UpstreamHTTP}, false, func(u Upstream) bool { return u.URL != "" }},
	{"tls", []string{UpstreamHTTP}, false, func(u Upstream) bool { return u.TLS != nil }},
	{"dns", []string{UpstreamSocks5}, false, func(u Upstream) bool { return u.DNS != "" }},
	{"auth", []string{UpstreamSocks5, UpstreamHTTP, UpstreamOpenConnect}, false, func(u Upstream) bool { return u.Auth != nil }},
}

// Validate checks that the configuration is internally consistent. It
// returns the first error ValidateAll reports. Errors are wrapped with the
// offending field's path.
func (c *Config) Validate() error {
	if errs := c.ValidateAll(); len(errs) > 0 {
		return errs[0].err
	}

	return nil
}

// ValidateAll runs every check and returns all errors in a fixed order:
// listen, logLevel, upstreams by name, rules, listeners, via references,
// then unreferenced upstreams.
func (c *Config) ValidateAll() []FieldError {
	var v validator

	if c.Listen == "" {
		v.fail("listen", "required")
	} else if _, _, err := net.SplitHostPort(c.Listen); err != nil {
		v.wrap("listen", err)
	}

	switch c.LogLevel {
	case "", "debug", "info", "warn", "error":
		// empty is accepted; the loader (Defaults) supplies "info".
	default:
		v.fail("logLevel", fmt.Sprintf("unknown value %q", c.LogLevel))
	}

	names := slices.Sorted(maps.Keys(c.Upstreams))

	for _, name := range names {
		for _, is := range c.Upstreams[name].issues() {
			v.add("upstreams."+name+"."+is.field, is.msg, errors.Wrapf(is.err, "upstreams.%s", name))
		}
	}

	referenced := make(map[string]struct{}, len(c.Rules))

	for i, r := range c.Rules {
		path := "rules[" + strconv.Itoa(i) + "]"

		stars := strings.Count(r.Match, "*")

		switch {
		case r.Match == "":
			v.fail(path+".match", "required")
		case stars > 1 || (stars == 1 && !strings.HasPrefix(r.Match, "*.")):
			v.fail(path+".match", fmt.Sprintf("invalid pattern %q", r.Match))
		}

		if _, ok := c.Upstreams[r.Upstream]; !ok {
			v.fail(path+".upstream", fmt.Sprintf("unknown upstream %q", r.Upstream))
		}

		referenced[r.Upstream] = struct{}{}
	}

	c.validateListeners(&v, referenced)

	for _, name := range names {
		via := c.Upstreams[name].Via
		if via == "" {
			continue
		}

		path := "upstreams." + name + ".via"

		target, ok := c.Upstreams[via]
		if !ok {
			v.fail(path, fmt.Sprintf("unknown upstream %q", via))
			continue
		}

		if target.Type == UpstreamSSH {
			v.fail(path, fmt.Sprintf("cannot chain through ssh upstream %q", via))
			continue
		}

		referenced[via] = struct{}{}
	}

	// ssh and openconnect upstreams hold a connection or process; one that
	// no rule, listener or via uses is a config mistake.
	for _, name := range names {
		if t := c.Upstreams[name].Type; t == UpstreamSSH || t == UpstreamOpenConnect {
			if _, ok := referenced[name]; !ok {
				v.fail("upstreams."+name, fmt.Sprintf("unreferenced %s upstream: no rule, listener or via uses it", t))
			}
		}
	}

	return v.errs
}

func (c *Config) validateListeners(v *validator, referenced map[string]struct{}) {
	seen := make(map[string]struct{})

	for i, l := range c.Listeners {
		path := "listeners[" + strconv.Itoa(i) + "]"

		if l.Listen == "" {
			v.fail(path+".listen", "required")
		} else if _, _, err := net.SplitHostPort(l.Listen); err != nil {
			v.wrap(path+".listen", err)
		} else if _, dup := seen[l.Listen]; dup {
			v.fail(path+".listen", fmt.Sprintf("duplicate %q", l.Listen))
		} else {
			seen[l.Listen] = struct{}{}
		}

		switch l.Type {
		case "", ListenerSocks5:
			if l.Target != "" {
				v.fail(path+".target", fmt.Sprintf("only valid on type %q", ListenerTCP))
			}
		case ListenerTCP:
			if host, _, err := net.SplitHostPort(l.Target); err != nil {
				v.wrap(path+".target", err)
			} else if host == "" {
				v.fail(path+".target", fmt.Sprintf("host required, got %q", l.Target))
			}
		default:
			v.fail(path+".type", fmt.Sprintf("unknown %q", l.Type))
		}

		if l.Upstream == "" {
			continue
		}

		if _, ok := c.Upstreams[l.Upstream]; !ok {
			v.fail(path+".upstream", fmt.Sprintf("unknown upstream %q", l.Upstream))
			continue
		}

		referenced[l.Upstream] = struct{}{}
	}
}

// validator collects FieldErrors.
type validator struct {
	errs []FieldError
}

func (v *validator) add(path, msg string, err error) {
	v.errs = append(v.errs, FieldError{Path: path, Message: msg, err: err})
}

// fail records "path: msg".
func (v *validator) fail(path, msg string) {
	v.add(path, msg, errors.New(path+": "+msg))
}

// wrap records err wrapped with path.
func (v *validator) wrap(path string, err error) {
	v.add(path, err.Error(), errors.Wrap(err, path))
}

// issue is one error inside an upstream.
type issue struct {
	// field is the path below the upstream, such as "host" or
	// "auth.username".
	field string
	// msg is the message without the field.
	msg string
	// err is the error below the upstream, such as "host: required for ssh".
	err error
}

func newIssue(field, msg string) issue {
	return issue{field: field, msg: msg, err: errors.New(field + ": " + msg)}
}

func wrapIssue(field string, err error) issue {
	return issue{field: field, msg: err.Error(), err: errors.Wrap(err, field)}
}

func (u Upstream) issues() []issue {
	var out []issue

	switch u.Type {
	case UpstreamSocks5:
		if u.Addr == "" {
			out = append(out, newIssue("addr", "required for socks5"))
		}
	case UpstreamHTTP:
		if u.URL == "" {
			out = append(out, newIssue("url", "required for http"))
		}
	case UpstreamForward:
		if u.Addr == "" {
			out = append(out, newIssue("addr", "required for forward"))
		} else if host, _, err := net.SplitHostPort(u.Addr); err != nil {
			out = append(out, wrapIssue("addr", err))
		} else if host == "" {
			out = append(out, newIssue("addr", fmt.Sprintf("host required, got %q", u.Addr)))
		}
	case UpstreamDirect:
		// no required fields
	case UpstreamSSH:
		out = append(out, u.sshIssues()...)
	case UpstreamOpenConnect:
		out = append(out, u.openConnectIssues()...)
	default:
		return []issue{newIssue("type", fmt.Sprintf("unknown %q", u.Type))}
	}

	// A field of another type fails loudly; it would otherwise be silently
	// ignored.
	for _, f := range upstreamFields {
		if f.reject && f.isSet(u) && !slices.Contains(f.types, u.Type) {
			out = append(out, newIssue(f.name, fmt.Sprintf("only valid on type %q", f.types[0])))
		}
	}

	if u.DNS != "" && u.DNS != "local" && u.DNS != "remote" {
		out = append(out, newIssue("dns", fmt.Sprintf("unknown %q", u.DNS)))
	}

	return out
}

func (u Upstream) sshIssues() []issue {
	var out []issue

	if u.Host == "" {
		out = append(out, newIssue("host", "required for ssh"))
	}

	if u.Port != 0 && (u.Port < 1 || u.Port > 65535) {
		out = append(out, newIssue("port", fmt.Sprintf("out of range %d", u.Port)))
	}

	if u.KeyFile == "" && u.IdentityAgent == "" {
		// Shown at keyFile; the text names both fields.
		const msg = "keyFile or identityAgent: at least one required for ssh"

		out = append(out, issue{field: "keyFile", msg: msg, err: errors.New(msg)})
	}

	if u.HostKey != "" {
		if err := validateFingerprint(u.HostKey); err != nil {
			out = append(out, wrapIssue("hostKey", err))
		}
	}

	return out
}

func (u Upstream) openConnectIssues() []issue {
	var out []issue

	if u.Server == "" {
		out = append(out, newIssue("server", "required for openconnect"))
	} else if parsed, err := url.Parse(u.Server); err != nil {
		out = append(out, wrapIssue("server", err))
	} else if parsed.Scheme != "https" || parsed.Host == "" {
		out = append(out, newIssue("server", fmt.Sprintf("expected https://host, got %q", u.Server)))
	}

	if u.Protocol != "" && !slices.Contains(openConnectProtocols, u.Protocol) {
		out = append(out, newIssue("protocol", fmt.Sprintf("unknown %q", u.Protocol)))
	}

	if u.Auth == nil || u.Auth.Username == "" {
		out = append(out, newIssue("auth.username", "required for openconnect"))
	}

	return out
}

// validateFingerprint checks the SHA256:<base64> form printed by
// `ssh-keygen -lf`.
func validateFingerprint(s string) error {
	raw, ok := strings.CutPrefix(s, "SHA256:")
	if !ok {
		return errors.Errorf("expected SHA256:<base64>, got %q", s)
	}

	sum, err := base64.RawStdEncoding.DecodeString(raw)
	if err != nil {
		return errors.Wrap(err, "decode base64")
	}

	if len(sum) != sha256.Size {
		return errors.Errorf("expected %d digest bytes, got %d", sha256.Size, len(sum))
	}

	return nil
}
