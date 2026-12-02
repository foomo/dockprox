package supervisor_test

import (
	"testing"

	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/supervisor"
)

func sshViaConfig() *config.Config {
	return &config.Config{Upstreams: map[string]config.Upstream{
		"jump": {Type: config.UpstreamSocks5, Addr: "127.0.0.1:1080"},
		"bastion": {
			Type: config.UpstreamSSH, Host: "bastion.example.com", Port: 22,
			KeyFile: "/k", Via: "jump",
		},
	}}
}

func TestFingerprint(t *testing.T) {
	a, b := sshViaConfig(), sshViaConfig()

	if supervisor.Fingerprint(a, "bastion") != supervisor.Fingerprint(b, "bastion") {
		t.Fatal("equal configs give different fingerprints")
	}

	if supervisor.Fingerprint(a, "missing") != "" {
		t.Fatal("missing upstream has a fingerprint")
	}

	changed := sshViaConfig()
	u := changed.Upstreams["bastion"]
	u.Port = 2222
	changed.Upstreams["bastion"] = u

	if supervisor.Fingerprint(a, "bastion") == supervisor.Fingerprint(changed, "bastion") {
		t.Fatal("changing a field keeps the fingerprint")
	}

	renamed := &config.Config{Upstreams: map[string]config.Upstream{"jump2": a.Upstreams["jump"]}}
	if supervisor.Fingerprint(a, "jump") == supervisor.Fingerprint(renamed, "jump2") {
		t.Fatal("renaming keeps the fingerprint")
	}

	viaChanged := sshViaConfig()
	j := viaChanged.Upstreams["jump"]
	j.Addr = "127.0.0.1:1081"
	viaChanged.Upstreams["jump"] = j

	if supervisor.Fingerprint(a, "bastion") == supervisor.Fingerprint(viaChanged, "bastion") {
		t.Fatal("changing the via upstream keeps the ssh fingerprint")
	}
}

func TestFingerprint_NilAndEmptyAuthDiffer(t *testing.T) {
	// Upstream.Auth is omitempty, so nil is left out; UpstreamAuth's fields
	// are not, so an empty struct serializes as {"username":"","password":""}.
	nilAuth := &config.Config{Upstreams: map[string]config.Upstream{"s": {Type: config.UpstreamSocks5}}}
	emptyAuth := &config.Config{Upstreams: map[string]config.Upstream{
		"s": {Type: config.UpstreamSocks5, Auth: &config.UpstreamAuth{}},
	}}

	if supervisor.Fingerprint(nilAuth, "s") == supervisor.Fingerprint(emptyAuth, "s") {
		t.Fatal("nil and empty Auth give the same fingerprint")
	}
}
