package supervisor

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/foomo/dockprox/pkg/config"
)

// Fingerprint identifies the dialer the upstream named name in cfg needs:
// equal fingerprints mean an existing dialer can be kept. It hashes the
// name, then the upstream serialized with encoding/json (struct field
// order is fixed; the Auth and TLS pointers serialize by content; empty
// fields are omitted by their omitempty tags), then, for an ssh upstream
// with via, the via upstream's fingerprint. Secret references are compared
// as strings and never resolved. It returns "" when cfg has no such
// upstream.
func Fingerprint(cfg *config.Config, name string) string {
	if cfg == nil {
		return ""
	}

	u, ok := cfg.Upstreams[name]
	if !ok {
		return ""
	}

	h := sha256.New()
	h.Write([]byte(ownFingerprint(u, name)))

	if u.Type == config.UpstreamSSH && u.Via != "" {
		h.Write([]byte{0})
		h.Write([]byte(Fingerprint(cfg, u.Via)))
	}

	return hex.EncodeToString(h.Sum(nil))
}

// ownFingerprint hashes the name and the upstream's own config, without
// its via upstream. Diff uses it to tell a via-only change apart.
func ownFingerprint(u config.Upstream, name string) string {
	b, err := json.Marshal(u)
	if err != nil {
		// config.Upstream holds only strings, ints, bools and pointers to
		// such structs, so Marshal cannot fail.
		panic(err)
	}

	h := sha256.New()
	h.Write([]byte(name))
	h.Write([]byte{0})
	h.Write(b)

	return hex.EncodeToString(h.Sum(nil))
}
