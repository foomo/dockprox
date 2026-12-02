package menubar

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"strings"
	"syscall"

	"github.com/foomo/dockprox/pkg/openconnect"
	"github.com/foomo/dockprox/pkg/secret"
	"github.com/foomo/dockprox/pkg/sshclient"
	"github.com/foomo/dockprox/pkg/upstream"
	"golang.org/x/crypto/ssh"
)

// Failure kinds, one per next step the window offers.
const (
	// FailPathDown: the connection is held down or autoconnect is off.
	FailPathDown = "pathDown"
	// FailHostKeyUnknown: the ssh host key is not trusted yet.
	FailHostKeyUnknown = "hostKeyUnknown"
	// FailHostKeyChanged: the ssh host presented a key other than the
	// pinned or known one.
	FailHostKeyChanged = "hostKeyChanged"
	// FailAuthRefused: the ssh server or SOCKS5 proxy refused the login.
	FailAuthRefused = "authRefused"
	// FailAppDataBlocked: macOS keeps the app from another app's data, as
	// 1Password's group container that holds the op CLI's link to the
	// 1Password app and its SSH agent socket. See System Settings →
	// Privacy & Security.
	FailAppDataBlocked = "appDataBlocked"
	// FailSecret: an op:// or keychain:// secret could not be read.
	FailSecret = "secret"
	// FailAgentMissing: the ssh agent socket is unset, missing or not
	// answering.
	FailAgentMissing = "agentMissing"
	// FailVPNLogin: openconnect exited before the tunnel came up.
	FailVPNLogin = "vpnLogin"
	// FailVPNToolMissing: openconnect or ocproxy is not installed.
	FailVPNToolMissing = "vpnToolMissing"
	// FailTunNeedsSudo: tun mode lacks passwordless sudo.
	FailTunNeedsSudo = "tunNeedsSudo"
	// FailDNS: the host name did not resolve, locally or at the far end.
	FailDNS = "dns"
	// FailRefused: the destination refused the connection.
	FailRefused = "refused"
	// FailTimeout: a connect or dial ran out of time.
	FailTimeout = "timeout"
	// FailProxyRefused: an HTTP upstream answered CONNECT with an error
	// status, such as 403 or 407.
	FailProxyRefused = "proxyRefused"
	// FailOffline: there is no network route at all.
	FailOffline = "offline"
	// FailAddrInUse: another app holds the local address; Addr names it.
	FailAddrInUse = "addrInUse"
	// FailConfig: the config file does not load.
	FailConfig = "config"
	// FailOther: none of the above; Detail has the raw text.
	FailOther = "other"
)

// Failure is a classified connect or dial error.
type Failure struct {
	Kind string `json:"kind"`
	// Hop is the via upstream that failed, or "" when the failure is the
	// dialed upstream's own (or a direct dial's).
	Hop string `json:"hop,omitempty"`
	// Detail is the full error text.
	Detail string `json:"detail"`
	// HostKey is set for FailHostKeyUnknown and FailHostKeyChanged.
	HostKey *HostKeyView `json:"hostKey,omitempty"`
	// Ref is the op:// or keychain:// reference that failed, if any.
	Ref string `json:"ref,omitempty"`
	// Owner is the app whose data macOS blocks, for FailAppDataBlocked:
	// "1Password" or "another app".
	Owner string `json:"owner,omitempty"`
	// Addr is the local address in use, for FailAddrInUse.
	Addr string `json:"addr,omitempty"`
	// Status is the HTTP status of a refused CONNECT, for FailProxyRefused.
	Status string `json:"status,omitempty"`
}

// HostKeyView is what the host-key review sheet shows.
type HostKeyView struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Fingerprint string `json:"fingerprint"`
	KeyType     string `json:"keyType"`
	// Want lists the accepted fingerprints; empty for an unknown key.
	Want []string `json:"want,omitempty"`
	// Source is sshclient.SourceHostKey for a pin, else the known_hosts
	// file and line; empty for an unknown key.
	Source string `json:"source,omitempty"`
}

// Classify maps err to a Failure by the typed errors it wraps. Only text
// from outside dockprox is matched: the op CLI's and a bastion's. An error
// it does not recognize is FailOther.
func Classify(err error) Failure {
	f := Failure{Kind: classify(err), Detail: err.Error()}

	if se, ok := errors.AsType[*secret.Error](err); ok && isSecretRef(se.Ref) {
		f.Ref = se.Ref
	}

	if f.Kind == FailAppDataBlocked {
		f.Owner = "another app"
		if strings.HasPrefix(f.Ref, "op:") || strings.Contains(f.Detail, ".com.1password") {
			f.Owner = "1Password"
		}
	}

	if ce, ok := errors.AsType[*upstream.ConnectStatusError](err); ok {
		f.Status = ce.Status
	}

	if oe, ok := errors.AsType[*net.OpError](err); ok && f.Kind == FailAddrInUse && oe.Addr != nil {
		f.Addr = oe.Addr.String()
	}

	// The innermost via is the hop that failed.
	for e := err; ; {
		var ve *upstream.ViaError
		if !errors.As(e, &ve) {
			break
		}

		f.Hop, e = ve.Name, ve.Err
	}

	if unknown, ok := errors.AsType[*sshclient.HostKeyUnknownError](err); ok {
		f.HostKey = &HostKeyView{
			Host: unknown.Host, Port: unknown.Port, Fingerprint: unknown.Fingerprint, KeyType: unknown.KeyType,
		}
	}

	if changed, ok := errors.AsType[*sshclient.HostKeyMismatchError](err); ok {
		f.HostKey = &HostKeyView{
			Host: changed.Host, Port: changed.Port, Fingerprint: changed.Fingerprint, KeyType: changed.KeyType,
			Want: changed.Want, Source: changed.Source,
		}
	}

	return f
}

// classify returns err's kind. The order matters where kinds nest: a host
// key error happens inside a handshake that also times out or fails auth.
func classify(err error) string {
	var (
		cfgErr  *configLoadError
		unknown *sshclient.HostKeyUnknownError
		changed *sshclient.HostKeyMismatchError
		tool    *openconnect.ToolMissingError
		secErr  *secret.Error
		agent   *sshclient.AgentError
		status  *upstream.ConnectStatusError
		reply   *upstream.Socks5ReplyError
		dnsErr  *net.DNSError
		chanErr *ssh.OpenChannelError
	)

	switch {
	case errors.As(err, &cfgErr):
		return FailConfig
	case errors.Is(err, sshclient.ErrDisconnected), errors.Is(err, openconnect.ErrDisconnected):
		return FailPathDown
	case errors.As(err, &unknown):
		return FailHostKeyUnknown
	case errors.As(err, &changed):
		return FailHostKeyChanged
	case errors.Is(err, openconnect.ErrSudoers):
		return FailTunNeedsSudo
	case errors.As(err, &tool):
		return FailVPNToolMissing
	case errors.Is(err, openconnect.ErrExited):
		return FailVPNLogin
	case appDataBlocked(err):
		return FailAppDataBlocked
	case errors.As(err, &secErr) && isSecretRef(secErr.Ref):
		return FailSecret
	case errors.As(err, &agent):
		return FailAgentMissing
	case strings.Contains(err.Error(), "ssh: unable to authenticate"), errors.Is(err, upstream.ErrSocks5AuthRejected):
		return FailAuthRefused
	case errors.As(err, &status):
		return FailProxyRefused
	case errors.Is(err, syscall.EADDRINUSE):
		return FailAddrInUse
	case errors.As(err, &dnsErr):
		return FailDNS
	case errors.As(err, &chanErr):
		return openChannelKind(chanErr)
	case errors.Is(err, syscall.ECONNREFUSED), errors.As(err, &reply) && reply.Code == 5:
		return FailRefused
	case errors.Is(err, syscall.ENETUNREACH):
		return FailOffline
	case isTimeout(err), errors.Is(err, openconnect.ErrTunnelNotUp):
		return FailTimeout
	default:
		return FailOther
	}
}

// appDataBlocked reports an error macOS's app data protection causes. The
// op CLI then cannot reach the 1Password app and says it is not signed in;
// the same text appears when the app's CLI integration is off. An agent
// socket in another app's group container fails with a permission error.
func appDataBlocked(err error) bool {
	if se, ok := errors.AsType[*secret.Error](err); ok &&
		strings.HasPrefix(se.Ref, "op://") && strings.Contains(se.Err.Error(), "not currently signed in") {
		return true
	}

	ae, ok := errors.AsType[*sshclient.AgentError](err)

	return ok && strings.Contains(ae.Error(), "/Group Containers/") && errors.Is(err, fs.ErrPermission)
}

// isSecretRef reports a reference to a secret store, as opposed to a cmd:
// reference, which may embed the secret and is never shown.
func isSecretRef(ref string) bool {
	return strings.HasPrefix(ref, "op://") || strings.HasPrefix(ref, "keychain://")
}

// configLoadError is a config file that does not load at Start.
type configLoadError struct{ err error }

func (e *configLoadError) Error() string { return "load config: " + e.err.Error() }

func (e *configLoadError) Unwrap() error { return e.err }

// openChannelKind classifies a bastion's refusal to open a channel to the
// target by the dial error it reports.
func openChannelKind(e *ssh.OpenChannelError) string {
	switch m := e.Message; {
	case strings.Contains(m, "no such host"), strings.Contains(m, "lookup "):
		return FailDNS
	case strings.Contains(m, "connection refused"):
		return FailRefused
	case strings.Contains(m, "timed out"), strings.Contains(m, "timeout"):
		return FailTimeout
	case strings.Contains(m, "network is unreachable"):
		return FailOffline
	default:
		return FailOther
	}
}

func isTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}

	var ne net.Error

	return errors.As(err, &ne) && ne.Timeout()
}
