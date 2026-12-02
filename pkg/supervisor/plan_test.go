package supervisor_test

import (
	"reflect"
	"testing"

	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/supervisor"
)

func baseConfig() *config.Config {
	return &config.Config{
		Listen:   "127.0.0.1:8888",
		LogLevel: "info",
		Upstreams: map[string]config.Upstream{
			"jump": {Type: config.UpstreamSocks5, Addr: "127.0.0.1:1080"},
			"vpn":  {Type: config.UpstreamHTTP, URL: "http://127.0.0.1:3128"},
			"bastion": {
				Type: config.UpstreamSSH, Host: "bastion.example.com", KeyFile: "/k", Via: "jump",
			},
		},
		Rules: []config.Rule{
			{Match: "*.corp.test", Upstream: "vpn"},
			{Match: "db.corp.test", Upstream: "bastion"},
		},
		Listeners: []config.Listener{
			{Listen: "127.0.0.1:1081", Upstream: "bastion"},
			{Listen: "127.0.0.1:1082"},
			{Type: config.ListenerTCP, Listen: "127.0.0.1:5432", Target: "db.corp.test:5432"},
		},
	}
}

func upstreamActions(p supervisor.Plan) map[string]string {
	out := map[string]string{}

	for _, c := range p.Upstreams {
		if c.Action != supervisor.Keep {
			out[c.Name] = string(c.Action) + "/" + c.Reason
		}
	}

	return out
}

func listenerActions(p supervisor.Plan) map[string]string {
	out := map[string]string{}

	for _, c := range p.Listeners {
		if c.Action != supervisor.Keep {
			out[c.Listen] = string(c.Action) + "/" + c.Reason
		}
	}

	return out
}

func TestDiff(t *testing.T) {
	for _, tc := range []struct {
		name      string
		old       *config.Config
		edit      func(*config.Config) *config.Config
		upstreams map[string]string
		listeners map[string]string
		check     func(*testing.T, supervisor.Plan)
	}{
		{
			name: "nil to config adds everything",
			old:  nil,
			edit: func(c *config.Config) *config.Config { return c },
			upstreams: map[string]string{
				"jump": "add/", "vpn": "add/", "bastion": "add/",
			},
			listeners: map[string]string{
				"127.0.0.1:1081": "add/", "127.0.0.1:1082": "add/", "127.0.0.1:5432": "add/",
			},
			check: func(t *testing.T, p supervisor.Plan) {
				t.Helper()

				if p.ProxyListen != (supervisor.ProxyListen{Old: "", New: "127.0.0.1:8888"}) {
					t.Fatalf("ProxyListen = %+v", p.ProxyListen)
				}
			},
		},
		{
			name: "config to nil removes everything",
			old:  baseConfig(),
			edit: func(*config.Config) *config.Config { return nil },
			upstreams: map[string]string{
				"jump": "remove/", "vpn": "remove/", "bastion": "remove/",
			},
			listeners: map[string]string{
				"127.0.0.1:1081": "remove/", "127.0.0.1:1082": "remove/", "127.0.0.1:5432": "remove/",
			},
		},
		{
			name: "identical configs",
			old:  baseConfig(),
			edit: func(c *config.Config) *config.Config { return c },
			check: func(t *testing.T, p supervisor.Plan) {
				t.Helper()

				if !p.Empty() || p.Summary() != "" {
					t.Fatalf("Empty=%v Summary=%q", p.Empty(), p.Summary())
				}
			},
		},
		{
			name: "rule added",
			old:  baseConfig(),
			edit: func(c *config.Config) *config.Config {
				c.Rules = append(c.Rules, config.Rule{Match: "x.test", Upstream: "vpn"})
				return c
			},
			check: rulesOnly,
		},
		{
			name: "rule edited",
			old:  baseConfig(),
			edit: func(c *config.Config) *config.Config {
				c.Rules[0].Upstream = "jump"
				return c
			},
			check: rulesOnly,
		},
		{
			name: "rules reordered",
			old:  baseConfig(),
			edit: func(c *config.Config) *config.Config {
				c.Rules[0], c.Rules[1] = c.Rules[1], c.Rules[0]
				return c
			},
			check: rulesOnly,
		},
		{
			name: "upstream added",
			old:  baseConfig(),
			edit: func(c *config.Config) *config.Config {
				c.Upstreams["new"] = config.Upstream{Type: config.UpstreamDirect}
				return c
			},
			upstreams: map[string]string{"new": "add/"},
		},
		{
			name: "upstream removed",
			old:  baseConfig(),
			edit: func(c *config.Config) *config.Config {
				delete(c.Upstreams, "vpn")
				c.Rules = c.Rules[1:]

				return c
			},
			upstreams: map[string]string{"vpn": "remove/"},
		},
		{
			name: "upstream config changed",
			old:  baseConfig(),
			edit: func(c *config.Config) *config.Config {
				u := c.Upstreams["vpn"]
				u.URL = "http://127.0.0.1:3129"
				c.Upstreams["vpn"] = u

				return c
			},
			upstreams: map[string]string{"vpn": "replace/config"},
		},
		{
			name: "upstream renamed",
			old:  baseConfig(),
			edit: func(c *config.Config) *config.Config {
				c.Upstreams["vpn2"] = c.Upstreams["vpn"]
				delete(c.Upstreams, "vpn")
				c.Rules[0].Upstream = "vpn2"

				return c
			},
			upstreams: map[string]string{"vpn": "remove/", "vpn2": "add/"},
		},
		{
			name: "via target changed",
			old:  baseConfig(),
			edit: func(c *config.Config) *config.Config {
				u := c.Upstreams["jump"]
				u.Addr = "127.0.0.1:1090"
				c.Upstreams["jump"] = u

				return c
			},
			upstreams: map[string]string{"jump": "replace/config", "bastion": "replace/via"},
			listeners: map[string]string{"127.0.0.1:1081": "rebind/upstream replaced"},
		},
		{
			name: "listener added and removed",
			old:  baseConfig(),
			edit: func(c *config.Config) *config.Config {
				c.Listeners[1] = config.Listener{Listen: "127.0.0.1:1083"}
				return c
			},
			listeners: map[string]string{"127.0.0.1:1082": "remove/", "127.0.0.1:1083": "add/"},
		},
		{
			name: "listener type changed",
			old:  baseConfig(),
			edit: func(c *config.Config) *config.Config {
				c.Listeners[1] = config.Listener{Type: config.ListenerTCP, Listen: "127.0.0.1:1082", Target: "a.test:1"}
				return c
			},
			listeners: map[string]string{"127.0.0.1:1082": "rebind/type"},
		},
		{
			name: "listener empty type equals socks5",
			old:  baseConfig(),
			edit: func(c *config.Config) *config.Config {
				c.Listeners[1].Type = config.ListenerSocks5
				return c
			},
		},
		{
			name: "listener target changed",
			old:  baseConfig(),
			edit: func(c *config.Config) *config.Config {
				c.Listeners[2].Target = "db.corp.test:5433"
				return c
			},
			listeners: map[string]string{"127.0.0.1:5432": "rebind/target"},
		},
		{
			name: "listener pin changed",
			old:  baseConfig(),
			edit: func(c *config.Config) *config.Config {
				c.Listeners[0].Upstream = "vpn"
				return c
			},
			listeners: map[string]string{"127.0.0.1:1081": "rebind/pin"},
		},
		{
			name: "proxy listen changed",
			old:  baseConfig(),
			edit: func(c *config.Config) *config.Config {
				c.Listen = "127.0.0.1:9999"
				return c
			},
			check: func(t *testing.T, p supervisor.Plan) {
				t.Helper()

				if !p.ProxyListen.Changed() || len(p.Reused) != 0 {
					t.Fatalf("ProxyListen=%+v Reused=%v", p.ProxyListen, p.Reused)
				}

				if got := p.Summary(); got != "proxy listen 127.0.0.1:8888 -> 127.0.0.1:9999" {
					t.Fatalf("Summary = %q", got)
				}
			},
		},
		{
			name: "address moves from the proxy to a listener",
			old:  baseConfig(),
			edit: func(c *config.Config) *config.Config {
				c.Listen = "127.0.0.1:9999"
				c.Listeners = append(c.Listeners, config.Listener{Listen: "127.0.0.1:8888"})

				return c
			},
			listeners: map[string]string{"127.0.0.1:8888": "add/"},
			check:     reused("127.0.0.1:8888"),
		},
		{
			name: "address moves from a listener to the proxy",
			old:  baseConfig(),
			edit: func(c *config.Config) *config.Config {
				c.Listen = "127.0.0.1:1082"
				c.Listeners = append(c.Listeners[:1], c.Listeners[2])

				return c
			},
			listeners: map[string]string{"127.0.0.1:1082": "remove/"},
			check:     reused("127.0.0.1:1082"),
		},
		{
			name: "logLevel, logFile and chrome changed",
			old:  baseConfig(),
			edit: func(c *config.Config) *config.Config {
				c.LogLevel = "debug"
				c.LogFile = "/tmp/x.log"
				c.Chrome = &config.Chrome{App: "Chromium"}

				return c
			},
			check: func(t *testing.T, p supervisor.Plan) {
				t.Helper()

				want := "log level changed, logFile ignored by the menubar, chrome changed"
				if got := p.Summary(); got != want {
					t.Fatalf("Summary = %q, want %q", got, want)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := supervisor.Diff(tc.old, tc.edit(baseConfig()))

			want := tc.upstreams
			if want == nil {
				want = map[string]string{}
			}

			if got := upstreamActions(p); !reflect.DeepEqual(got, want) {
				t.Fatalf("upstreams = %v, want %v", got, want)
			}

			want = tc.listeners
			if want == nil {
				want = map[string]string{}
			}

			if got := listenerActions(p); !reflect.DeepEqual(got, want) {
				t.Fatalf("listeners = %v, want %v", got, want)
			}

			if tc.check != nil {
				tc.check(t, p)
			}
		})
	}
}

func rulesOnly(t *testing.T, p supervisor.Plan) {
	t.Helper()

	if !p.RulesChanged || p.Empty() || p.Summary() != "rules changed" {
		t.Fatalf("RulesChanged=%v Summary=%q", p.RulesChanged, p.Summary())
	}
}

func reused(addr string) func(*testing.T, supervisor.Plan) {
	return func(t *testing.T, p supervisor.Plan) {
		t.Helper()

		if !reflect.DeepEqual(p.Reused, []string{addr}) {
			t.Fatalf("Reused = %v, want [%s]", p.Reused, addr)
		}
	}
}
