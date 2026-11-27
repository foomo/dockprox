package sshclient

import (
	"fmt"
	"net"
	"strconv"

	"github.com/pkg/errors"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// SourceHostKey is HostKeyMismatchError.Source for a pinned hostKey.
const SourceHostKey = "hostKey"

// HostKeyUnknownError is returned, wrapped, when ~/.ssh/known_hosts has no
// key for the host and no hostKey is pinned.
type HostKeyUnknownError struct {
	Host string
	Port int
	// Fingerprint is the presented key's SHA256 fingerprint.
	Fingerprint string
	KeyType     string

	err error
}

// Error returns the known_hosts error text.
func (e *HostKeyUnknownError) Error() string { return e.err.Error() }

// Unwrap returns the *knownhosts.KeyError.
func (e *HostKeyUnknownError) Unwrap() error { return e.err }

// HostKeyMismatchError is returned, possibly wrapped, when the host
// presents a key other than the pinned hostKey or the one known_hosts
// holds for it.
type HostKeyMismatchError struct {
	Host string
	Port int
	// Fingerprint is the presented key's SHA256 fingerprint.
	Fingerprint string
	KeyType     string
	// Want lists the SHA256 fingerprints that would have been accepted.
	Want []string
	// Source is SourceHostKey for a pin, else the known_hosts file and
	// line of the first wanted key ("path:line").
	Source string

	err error
}

// Error returns the known_hosts error text, or for a pin names both
// fingerprints.
func (e *HostKeyMismatchError) Error() string {
	if e.err != nil {
		return e.err.Error()
	}

	return fmt.Sprintf("host key mismatch for %s: presented %s, pinned %s", e.Host, e.Fingerprint, e.Want[0])
}

// Unwrap returns the *knownhosts.KeyError, or nil for a pin.
func (e *HostKeyMismatchError) Unwrap() error { return e.err }

// hostKeyCallback returns a strict verifier. There is no opt-out: an
// unverified host key would let anyone who can MITM the bastion read all
// tunnelled traffic.
func (t *Target) hostKeyCallback() (ssh.HostKeyCallback, error) {
	if t.HostKey != "" {
		want := t.HostKey

		return func(_ string, _ net.Addr, key ssh.PublicKey) error {
			if got := ssh.FingerprintSHA256(key); got != want {
				return &HostKeyMismatchError{
					Host: t.Host, Port: t.Port, Fingerprint: got, KeyType: key.Type(),
					Want: []string{want}, Source: SourceHostKey,
				}
			}

			return nil
		}, nil
	}

	path, err := knownHostsPath()
	if err != nil {
		return nil, err
	}

	cb, err := knownhosts.New(path)
	if err != nil {
		return nil, errors.Wrapf(err, "known_hosts %s", path)
	}

	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		if err := cb(hostname, remote, key); err != nil {
			return errors.Wrapf(t.hostKeyError(err, key),
				"host key %s for %s not trusted; run `ssh %s` once, or pin hostKey",
				ssh.FingerprintSHA256(key), t.Host, t.Host)
		}

		return nil
	}, nil
}

// hostKeyError types a known_hosts error: no key for the host is unknown,
// other keys are a mismatch. Any other error is returned as is.
func (t *Target) hostKeyError(err error, key ssh.PublicKey) error {
	var ke *knownhosts.KeyError
	if !errors.As(err, &ke) {
		return err
	}

	fp := ssh.FingerprintSHA256(key)

	if len(ke.Want) == 0 {
		return &HostKeyUnknownError{Host: t.Host, Port: t.Port, Fingerprint: fp, KeyType: key.Type(), err: err}
	}

	want := make([]string, len(ke.Want))
	for i, k := range ke.Want {
		want[i] = ssh.FingerprintSHA256(k.Key)
	}

	return &HostKeyMismatchError{
		Host: t.Host, Port: t.Port, Fingerprint: fp, KeyType: key.Type(),
		Want: want, Source: ke.Want[0].Filename + ":" + strconv.Itoa(ke.Want[0].Line), err: err,
	}
}
