package sshclient

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func testSigner(t *testing.T) ssh.Signer {
	t.Helper()

	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	s, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}

	return s
}

func TestHostKeyCallback_Pinned(t *testing.T) {
	good := testSigner(t)
	other := testSigner(t)

	tgt := &Target{Host: "b.example.com", Port: 22, HostKey: ssh.FingerprintSHA256(good.PublicKey())}

	cb, err := tgt.hostKeyCallback()
	if err != nil {
		t.Fatal(err)
	}

	addr := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 22}

	if err := cb("b.example.com:22", addr, good.PublicKey()); err != nil {
		t.Fatalf("matching key rejected: %v", err)
	}

	err = cb("b.example.com:22", addr, other.PublicKey())
	if err == nil {
		t.Fatal("mismatched key accepted")
	}

	if !strings.Contains(err.Error(), "SHA256:") {
		t.Fatalf("error should name both fingerprints: %v", err)
	}
}

func TestClient_HostKeyErrorsAreTyped(t *testing.T) {
	addr, hostFP := startHandshakeOnlyServer(t)
	wrongFP := ssh.FingerprintSHA256(testSigner(t).PublicKey())

	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}

	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatal(err)
	}

	// knownHosts points HOME at a dir whose known_hosts holds lines.
	knownHosts := func(t *testing.T, lines ...string) string {
		t.Helper()

		home := t.TempDir()
		t.Setenv("HOME", home)

		path := filepath.Join(home, ".ssh", "known_hosts")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		return path
	}

	get := func(t *testing.T, pin string) error {
		t.Helper()

		tgt := testTarget(t, addr, pin)

		_, err := NewClient(tgt).Get(t.Context())
		if err == nil {
			t.Fatal("Get succeeded")
		}

		return err
	}

	t.Run("pinned mismatch", func(t *testing.T) {
		err := get(t, wrongFP)

		var me *HostKeyMismatchError
		if !errors.As(err, &me) {
			t.Fatalf("errors.As(%v) found no HostKeyMismatchError", err)
		}

		want := HostKeyMismatchError{
			Host: host, Port: port, Fingerprint: hostFP, KeyType: ssh.KeyAlgoED25519,
			Want: []string{wrongFP}, Source: SourceHostKey,
		}
		if !reflect.DeepEqual(*me, want) {
			t.Fatalf("got %+v, want %+v", *me, want)
		}

		if !strings.Contains(err.Error(), "host key mismatch for "+host+": presented "+hostFP+", pinned "+wrongFP) {
			t.Fatalf("message changed: %v", err)
		}
	})

	t.Run("known_hosts unknown", func(t *testing.T) {
		knownHosts(t)

		err := get(t, "")

		var ue *HostKeyUnknownError
		if !errors.As(err, &ue) {
			t.Fatalf("errors.As(%v) found no HostKeyUnknownError", err)
		}

		if ue.Host != host || ue.Port != port || ue.Fingerprint != hostFP || ue.KeyType != ssh.KeyAlgoED25519 {
			t.Fatalf("got %+v", *ue)
		}

		if !strings.Contains(err.Error(), "host key "+hostFP+" for "+host+" not trusted; run `ssh "+host+"` once, or pin hostKey: knownhosts: key is unknown") {
			t.Fatalf("message changed: %v", err)
		}
	})

	t.Run("known_hosts mismatch", func(t *testing.T) {
		other := testSigner(t).PublicKey()
		path := knownHosts(t, "# comment", knownhosts.Line([]string{knownhosts.Normalize(addr)}, other))

		err := get(t, "")

		var me *HostKeyMismatchError
		if !errors.As(err, &me) {
			t.Fatalf("errors.As(%v) found no HostKeyMismatchError", err)
		}

		if me.Fingerprint != hostFP || !reflect.DeepEqual(me.Want, []string{ssh.FingerprintSHA256(other)}) ||
			me.Source != path+":2" {
			t.Fatalf("got %+v", *me)
		}

		if !strings.Contains(err.Error(), "not trusted; run `ssh "+host+"` once, or pin hostKey: knownhosts: key mismatch") {
			t.Fatalf("message changed: %v", err)
		}
	})
}
