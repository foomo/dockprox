package config_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/foomo/dockprox/pkg/config"
)

type schemaProp struct {
	XTypes  []string `json:"x-types"`
	XRef    string   `json:"x-ref"`
	XSecret bool     `json:"x-secret"`
}

func schemaDefs(t *testing.T) map[string]map[string]schemaProp {
	t.Helper()

	buf, err := json.Marshal(config.Schema())
	if err != nil {
		t.Fatal(err)
	}

	var s struct {
		Defs map[string]struct {
			Properties map[string]schemaProp `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(buf, &s); err != nil {
		t.Fatal(err)
	}

	out := make(map[string]map[string]schemaProp, len(s.Defs))
	for name, d := range s.Defs {
		out[name] = d.Properties
	}

	return out
}

func TestSchema_XTypes(t *testing.T) {
	ups := schemaDefs(t)["Upstream"]

	for name, p := range ups {
		if name == "type" {
			if p.XTypes != nil {
				t.Errorf("type: x-types=%v, want none", p.XTypes)
			}

			continue
		}

		if len(p.XTypes) == 0 {
			t.Errorf("%s: no x-types", name)
		}
	}

	want := map[string][]string{
		"host":   {"ssh"},
		"server": {"openconnect"},
		"addr":   {"socks5", "forward"},
		"url":    {"http"},
		"auth":   {"socks5", "http", "openconnect"},
	}
	for name, types := range want {
		if got := ups[name].XTypes; !slices.Equal(got, types) {
			t.Errorf("%s: x-types=%v, want %v", name, got, types)
		}
	}
}

func TestSchema_RejectedFieldsMatchXTypes(t *testing.T) {
	// An ssh or openconnect field set on another type is rejected; the
	// schema must say so with x-types.
	cases := map[string]config.Upstream{
		"host":   {Type: "socks5", Addr: "127.0.0.1:1", Host: "h"},
		"tun":    {Type: "socks5", Addr: "127.0.0.1:1", Tun: true},
		"server": {Type: "socks5", Addr: "127.0.0.1:1", Server: "https://v"},
	}
	ups := schemaDefs(t)["Upstream"]

	for field, u := range cases {
		c := cfgWith(map[string]config.Upstream{"j": u})
		if err := c.Validate(); err == nil {
			t.Errorf("%s on socks5: no error", field)
		}

		if slices.Contains(ups[field].XTypes, "socks5") {
			t.Errorf("%s: x-types include socks5 but Validate rejects it there", field)
		}
	}
}

func TestSchema_RefsAndSecrets(t *testing.T) {
	defs := schemaDefs(t)

	refs := []schemaProp{defs["Rule"]["upstream"], defs["Listener"]["upstream"], defs["Upstream"]["via"]}
	for i, p := range refs {
		if p.XRef != "upstreams" {
			t.Errorf("ref %d: x-ref=%q", i, p.XRef)
		}
	}

	secrets := []schemaProp{
		defs["UpstreamAuth"]["username"], defs["UpstreamAuth"]["password"], defs["Upstream"]["keyFilePassphrase"],
	}
	for i, p := range secrets {
		if !p.XSecret {
			t.Errorf("secret %d: x-secret not set", i)
		}
	}
}
