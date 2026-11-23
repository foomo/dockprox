package yamledit_test

import (
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/config/yamledit"
	"gopkg.in/yaml.v3"
)

// apply loads src, edits a copy with mutate, runs Apply and checks that
// the result loads back as the edited config.
func apply(t *testing.T, src string, mutate func(c *config.Config), renames map[string]string) string {
	t.Helper()

	old := load(t, src)
	edited := load(t, src)
	mutate(edited)

	out, err := yamledit.Apply([]byte(src), old, edited, renames)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if got, want := marshal(t, load(t, string(out))), marshal(t, edited); got != want {
		t.Fatalf("round trip:\n%s\nwant:\n%s\nfile:\n%s", got, want, out)
	}

	return string(out)
}

func load(t *testing.T, src string) *config.Config {
	t.Helper()

	c, err := config.LoadRawBytes([]byte(src))
	if err != nil {
		t.Fatalf("LoadRawBytes: %v\n%s", err, src)
	}

	return c
}

func marshal(t *testing.T, c *config.Config) string {
	t.Helper()

	b, err := yaml.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}

	return string(b)
}

func check(t *testing.T, got, want string) {
	t.Helper()

	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestApply_Unchanged(t *testing.T) {
	src, err := os.ReadFile("../../../dockprox.example.yaml")
	if err != nil {
		t.Fatal(err)
	}

	check(t, apply(t, string(src), func(*config.Config) {}, nil), string(src))
}

const spliceSrc = `version: 1 # format

# upstreams
upstreams:
  jump:
    type: socks5
    addr: 127.0.0.1:1080   # local tunnel
    auth:
      username: 'op://vault/jump/username'
      password: "op://vault/jump/password"

  corp: { type: http, url: "http://proxy:3128" }
rules:
  - match: example.com
    upstream: jump
`

func TestApply_SpliceKeepsStyleAndComments(t *testing.T) {
	out := apply(t, spliceSrc, func(c *config.Config) {
		u := c.Upstreams["jump"]
		u.Addr = "127.0.0.1:1081"
		u.Auth.Username = "it's me"
		u.Auth.Password = "pa\"ss"
		c.Upstreams["jump"] = u

		u = c.Upstreams["corp"]
		u.URL = "http://proxy:8080"
		c.Upstreams["corp"] = u
	}, nil)

	check(t, out, `version: 1 # format

# upstreams
upstreams:
  jump:
    type: socks5
    addr: 127.0.0.1:1081   # local tunnel
    auth:
      username: 'it''s me'
      password: "pa\"ss"

  corp: { type: http, url: "http://proxy:8080" }
rules:
  - match: example.com
    upstream: jump
`)
}

func TestApply_SpliceQuotesPlainWhenNeeded(t *testing.T) {
	out := apply(t, spliceSrc, func(c *config.Config) {
		c.Rules[0].Match = "*.example.com"
	}, nil)

	check(t, out, `version: 1 # format

# upstreams
upstreams:
  jump:
    type: socks5
    addr: 127.0.0.1:1080   # local tunnel
    auth:
      username: 'op://vault/jump/username'
      password: "op://vault/jump/password"

  corp: { type: http, url: "http://proxy:3128" }
rules:
  - match: "*.example.com"
    upstream: jump
`)
}

func TestApply_Rename(t *testing.T) {
	out := apply(t, spliceSrc, func(c *config.Config) {
		c.Upstreams["tunnel"] = c.Upstreams["jump"]
		delete(c.Upstreams, "jump")
		c.Rules[0].Upstream = "tunnel"
	}, map[string]string{"jump": "tunnel"})

	check(t, out, `version: 1 # format

# upstreams
upstreams:
  tunnel:
    type: socks5
    addr: 127.0.0.1:1080   # local tunnel
    auth:
      username: 'op://vault/jump/username'
      password: "op://vault/jump/password"

  corp: { type: http, url: "http://proxy:3128" }
rules:
  - match: example.com
    upstream: tunnel
`)
}

func TestApply_BlockScalarReencodes(t *testing.T) {
	src := `version: 1

upstreams:
  b:
    type: ssh
    host: >-
      bastion
`
	out := apply(t, src, func(c *config.Config) {
		u := c.Upstreams["b"]
		u.Host = "jump"
		c.Upstreams["b"] = u
	}, nil)

	// The blank line is dropped by the re-encode.
	check(t, out, `version: 1
upstreams:
  b:
    type: ssh
    host: >-
      jump
`)
}

const structSrc = `# head
version: 1
listen: 127.0.0.1:8888 # proxy
upstreams:
  # the jump host
  jump:
    type: socks5
    addr: 127.0.0.1:1080
    dns: remote
  old:
    type: direct
rules:
  # first
  - match: a.com
    upstream: jump
  # second
  - match: b.com
    upstream: old
`

func TestApply_ZeroRemovesKey(t *testing.T) {
	out := apply(t, structSrc, func(c *config.Config) {
		u := c.Upstreams["jump"]
		u.DNS = ""
		c.Upstreams["jump"] = u
	}, nil)

	check(t, out, `# head
version: 1
listen: 127.0.0.1:8888 # proxy
upstreams:
  # the jump host
  jump:
    type: socks5
    addr: 127.0.0.1:1080
  old:
    type: direct
rules:
  # first
  - match: a.com
    upstream: jump
  # second
  - match: b.com
    upstream: old
`)
}

func TestApply_UpstreamAddedAndRemoved(t *testing.T) {
	out := apply(t, structSrc, func(c *config.Config) {
		delete(c.Upstreams, "old")
		c.Upstreams["corp"] = config.Upstream{Type: "http", URL: "http://proxy:3128"}
		c.Rules[1].Upstream = "corp"
	}, nil)

	check(t, out, `# head
version: 1
listen: 127.0.0.1:8888 # proxy
upstreams:
  # the jump host
  jump:
    type: socks5
    addr: 127.0.0.1:1080
    dns: remote
  corp:
    type: http
    url: http://proxy:3128
rules:
  # first
  - match: a.com
    upstream: jump
  # second
  - match: b.com
    upstream: corp
`)
}

func TestApply_RulesReorderedKeepComments(t *testing.T) {
	out := apply(t, structSrc, func(c *config.Config) {
		slices.Reverse(c.Rules)
	}, nil)

	check(t, out, `# head
version: 1
listen: 127.0.0.1:8888 # proxy
upstreams:
  # the jump host
  jump:
    type: socks5
    addr: 127.0.0.1:1080
    dns: remote
  old:
    type: direct
rules:
  # second
  - match: b.com
    upstream: old
  # first
  - match: a.com
    upstream: jump
`)
}

func TestApply_NewNestedSection(t *testing.T) {
	out := apply(t, structSrc, func(c *config.Config) {
		u := c.Upstreams["jump"]
		u.Auth = &config.UpstreamAuth{Username: "u", Password: "op://v/i/p"}
		c.Upstreams["jump"] = u
	}, nil)

	check(t, out, `# head
version: 1
listen: 127.0.0.1:8888 # proxy
upstreams:
  # the jump host
  jump:
    type: socks5
    addr: 127.0.0.1:1080
    dns: remote
    auth:
      username: u
      password: op://v/i/p
  old:
    type: direct
rules:
  # first
  - match: a.com
    upstream: jump
  # second
  - match: b.com
    upstream: old
`)
}

func TestApply_NewTopLevelFieldAndSection(t *testing.T) {
	out := apply(t, structSrc, func(c *config.Config) {
		c.LogLevel = "debug"
		c.Chrome = &config.Chrome{Flags: []string{"--incognito"}}
	}, nil)

	check(t, out, `# head
version: 1
listen: 127.0.0.1:8888 # proxy
logLevel: debug
upstreams:
  # the jump host
  jump:
    type: socks5
    addr: 127.0.0.1:1080
    dns: remote
  old:
    type: direct
rules:
  # first
  - match: a.com
    upstream: jump
  # second
  - match: b.com
    upstream: old
chrome:
  flags:
    - --incognito
`)
}

func TestApply_KeepsFourSpaceIndent(t *testing.T) {
	src := `version: 1
upstreams:
    jump:
        type: socks5
        addr: 127.0.0.1:1080
`
	out := apply(t, src, func(c *config.Config) {
		u := c.Upstreams["jump"]
		u.DNS = "remote"
		c.Upstreams["jump"] = u
	}, nil)

	check(t, out, `version: 1
upstreams:
    jump:
        type: socks5
        addr: 127.0.0.1:1080
        dns: remote
`)
}

func TestApply_EmptyFile(t *testing.T) {
	out, err := yamledit.Apply(nil, nil, &config.Config{Version: 1, Listen: ":8888"}, nil)
	if err != nil {
		t.Fatal(err)
	}

	check(t, string(out), "version: 1\nlisten: :8888\n")
}

func TestApply_RefusesAnchors(t *testing.T) {
	src := `version: 1
upstreams:
  a: &s
    type: socks5
    addr: 127.0.0.1:1080
  b: *s
`
	old := load(t, src)
	edited := load(t, src)
	edited.Listen = ":1"

	if _, err := yamledit.Apply([]byte(src), old, edited, nil); !errors.Is(err, yamledit.ErrAnchors) {
		t.Fatalf("err = %v, want ErrAnchors", err)
	}
}
