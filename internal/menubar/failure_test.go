package menubar_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/foomo/dockprox/internal/menubar"
	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/openconnect"
	"github.com/foomo/dockprox/pkg/sshclient"
	"github.com/foomo/dockprox/pkg/upstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

// sshUpstream returns an ssh upstream config for the server at addr.
func sshUpstream(t *testing.T, addr, hostKey string) config.Upstream {
	t.Helper()

	host, portStr, err := net.SplitHostPort(addr)
	require.NoError(t, err)

	port, err := strconv.Atoi(portStr)
	require.NoError(t, err)

	return config.Upstream{
		Type: config.UpstreamSSH, Host: host, Port: port, User: "tester",
		KeyFile: writeTestKey(t, t.TempDir()), HostKey: hostKey,
	}
}

// upErr builds an ssh dialer for u and returns the error of Up.
func upErr(t *testing.T, u config.Upstream) error {
	t.Helper()

	d, err := upstream.NewSSH("bastion", u, nil)
	require.NoError(t, err)

	t.Cleanup(func() { _ = d.Close() })

	err = d.Up(t.Context())
	require.Error(t, err)

	return err
}

// startRejectingSSHServer runs an SSH server that refuses every login.
func startRejectingSSHServer(t *testing.T) (addr, hostFP string) { //nolint:nonamedreturns
	t.Helper()

	_, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	signer, err := ssh.NewSignerFromKey(priv)
	require.NoError(t, err)

	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) {
			return nil, errors.New("no")
		},
	}
	cfg.AddHostKey(signer)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		for {
			raw, err := ln.Accept()
			if err != nil {
				return
			}

			go func() {
				_, _, _, _ = ssh.NewServerConn(raw, cfg)
				_ = raw.Close()
			}()
		}
	}()

	return ln.Addr().String(), ssh.FingerprintSHA256(signer.PublicKey())
}

// emptyKnownHosts points HOME at a dir with an empty known_hosts.
func emptyKnownHosts(t *testing.T) {
	t.Helper()

	home := t.TempDir()
	t.Setenv("HOME", home)

	require.NoError(t, os.MkdirAll(filepath.Join(home, ".ssh"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(home, ".ssh", "known_hosts"), nil, 0o600))
}

func TestClassify(t *testing.T) {
	wrongFP := "SHA256:" + strings.Repeat("A", 43)

	tests := []struct {
		name string
		err  func(t *testing.T) error
		kind string
		hop  string
	}{
		{"path down", func(t *testing.T) error {
			t.Helper()

			d, err := upstream.NewSSH("bastion", sshUpstream(t, "127.0.0.1:1", fixedFingerprint()), nil)
			require.NoError(t, err)
			d.Down()

			_, err = d.Dial(t.Context(), "db.internal:5432")

			return err
		}, menubar.FailPathDown, ""},
		{"path down via", func(t *testing.T) error {
			t.Helper()

			via, err := upstream.NewSSH("corp", sshUpstream(t, "127.0.0.1:1", fixedFingerprint()), nil)
			require.NoError(t, err)
			via.Down()

			d, err := upstream.NewSSH("bastion", sshUpstream(t, "127.0.0.1:2", fixedFingerprint()), via)
			require.NoError(t, err)

			_, err = d.Dial(t.Context(), "db.internal:5432")

			return err
		}, menubar.FailPathDown, "corp"},
		{"host key unknown", func(t *testing.T) error {
			t.Helper()

			addr, _ := startTestSSHServer(t)
			emptyKnownHosts(t)

			return upErr(t, sshUpstream(t, addr, ""))
		}, menubar.FailHostKeyUnknown, ""},
		{"host key changed", func(t *testing.T) error {
			t.Helper()

			addr, _ := startTestSSHServer(t)

			return upErr(t, sshUpstream(t, addr, wrongFP))
		}, menubar.FailHostKeyChanged, ""},
		{"auth refused", func(t *testing.T) error {
			t.Helper()

			addr, fp := startRejectingSSHServer(t)

			return upErr(t, sshUpstream(t, addr, fp))
		}, menubar.FailAuthRefused, ""},
		{"agent missing", func(t *testing.T) error {
			t.Helper()

			sock := filepath.Join(t.TempDir(), "agent.sock")
			require.NoError(t, os.WriteFile(sock, nil, 0o600))

			u := sshUpstream(t, "127.0.0.1:1", fixedFingerprint())
			u.KeyFile, u.IdentityAgent = "", sock

			d, err := upstream.NewSSH("bastion", u, nil)
			require.NoError(t, err)
			require.NoError(t, os.Remove(sock))

			return d.Up(t.Context())
		}, menubar.FailAgentMissing, ""},
		{"agent blocked by app data protection", func(t *testing.T) error {
			t.Helper()

			dir := filepath.Join(t.TempDir(), "Group Containers", "2BUA8C4S2C.com.1password", "t")
			require.NoError(t, os.MkdirAll(dir, 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "agent.sock"), nil, 0o600))

			u := sshUpstream(t, "127.0.0.1:1", fixedFingerprint())
			u.KeyFile, u.IdentityAgent = "", filepath.Join(dir, "agent.sock")

			d, err := upstream.NewSSH("bastion", u, nil)
			require.NoError(t, err)

			// macOS denies the access as a permission error.
			require.NoError(t, os.Chmod(dir, 0))
			t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

			return d.Up(t.Context())
		}, menubar.FailAppDataBlocked, ""},
		{"op cannot reach the 1Password app", func(*testing.T) error {
			// As logged by the menubar app with app data access off.
			ref := "op://Employee/jr3g6ph33hutfmk7ddmflyn46q/password"

			return &upstream.ViaError{Name: "manor", Err: fmt.Errorf("password: secret %s: %w", ref, errors.New(
				"could not read secret '"+ref+"': error initializing client: You are not currently signed in. "+
					"Please run `op signin --help` for instructions: exit status 1"))}
		}, menubar.FailAppDataBlocked, "manor"},
		{"secret", func(*testing.T) error {
			return errors.New("password: secret op://work/vpn/password: exit status 1")
		}, menubar.FailSecret, ""},
		{"keychain secret", func(*testing.T) error {
			return errors.New("password: secret keychain://vpn/me: exit status 44")
		}, menubar.FailSecret, ""},
		{"vpn login", func(*testing.T) error {
			// openconnect.Client's error for an early exit; producing it
			// needs the package's re-exec test binary.
			return errors.New("openconnect exited (exit status 1): POST https://vpn.example.com/ | Login failed.")
		}, menubar.FailVPNLogin, ""},
		{"vpn tool missing", func(*testing.T) error {
			return errors.New("openconnect not found in $PATH or [/opt/homebrew/bin /usr/local/bin] (brew install openconnect ocproxy)")
		}, menubar.FailVPNToolMissing, ""},
		{"tun needs sudo", func(*testing.T) error {
			return &upstream.ViaError{Name: "corp-vpn", Err: fmt.Errorf("%w: run \"dockprox tun install\"", openconnect.ErrSudoers)}
		}, menubar.FailTunNeedsSudo, "corp-vpn"},
		{"dns local", func(*testing.T) error {
			return &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "db.invalid", IsNotFound: true}}
		}, menubar.FailDNS, ""},
		{"dns remote", func(*testing.T) error {
			// As sshclient.Client.DialContext wraps the bastion's refusal.
			return fmt.Errorf("ssh dial db.invalid:5432: %w", &ssh.OpenChannelError{
				Reason: ssh.ConnectionFailed, Message: "dial tcp: lookup db.invalid: no such host",
			})
		}, menubar.FailDNS, ""},
		{"refused", func(t *testing.T) error {
			t.Helper()

			addr := freePort(t)

			_, err := upstream.NewDirect("direct").Dial(t.Context(), addr)

			return err
		}, menubar.FailRefused, ""},
		{"refused remote", func(*testing.T) error {
			return &ssh.OpenChannelError{Reason: ssh.ConnectionFailed, Message: "dial tcp 10.0.0.1:443: connect: connection refused"}
		}, menubar.FailRefused, ""},
		{"timeout", func(t *testing.T) error {
			t.Helper()

			ctx, cancel := context.WithTimeout(t.Context(), 0)
			defer cancel()

			_, err := upstream.NewDirect("direct").Dial(ctx, "192.0.2.1:443")

			return err
		}, menubar.FailTimeout, ""},
		{"proxy 407", func(t *testing.T) error {
			t.Helper()

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusProxyAuthRequired)
			}))
			t.Cleanup(srv.Close)

			d, err := upstream.NewHTTP("corp-proxy", config.Upstream{Type: config.UpstreamHTTP, URL: srv.URL})
			require.NoError(t, err)

			_, err = d.Dial(t.Context(), "example.com:443")

			return err
		}, menubar.FailProxyRefused, ""},
		{"offline", func(*testing.T) error {
			return &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ENETUNREACH)}
		}, menubar.FailOffline, ""},
		{"other", func(*testing.T) error { return errors.New("boom") }, menubar.FailOther, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.err(t)
			require.Error(t, err)

			f := menubar.Classify(err)
			assert.Equal(t, tt.kind, f.Kind, "error: %v", err)
			assert.Equal(t, tt.hop, f.Hop)
			assert.Equal(t, err.Error(), f.Detail)
		})
	}
}

func TestClassify_HostKey(t *testing.T) {
	addr, hostFP := startTestSSHServer(t)
	host, portStr, err := net.SplitHostPort(addr)
	require.NoError(t, err)

	port, err := strconv.Atoi(portStr)
	require.NoError(t, err)

	wrongFP := "SHA256:" + strings.Repeat("A", 43)

	f := menubar.Classify(upErr(t, sshUpstream(t, addr, wrongFP)))
	assert.Equal(t, &menubar.HostKeyView{
		Host: host, Port: port, Fingerprint: hostFP, KeyType: ssh.KeyAlgoED25519,
		Want: []string{wrongFP}, Source: sshclient.SourceHostKey,
	}, f.HostKey)

	emptyKnownHosts(t)

	f = menubar.Classify(upErr(t, sshUpstream(t, addr, "")))
	assert.Equal(t, &menubar.HostKeyView{Host: host, Port: port, Fingerprint: hostFP, KeyType: ssh.KeyAlgoED25519}, f.HostKey)

	assert.Nil(t, menubar.Classify(errors.New("boom")).HostKey)
}
