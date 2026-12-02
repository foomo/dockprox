package match_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/foomo/dockprox/pkg/match"
)

func TestMatcher_First(t *testing.T) {
	tests := []struct {
		name      string
		rules     []match.Rule
		host      string
		wantRule  string
		wantFound bool
	}{
		{"exact hit", []match.Rule{{Pattern: "ghcr.io", Upstream: "jump"}}, "ghcr.io", "ghcr.io", true},
		{"suffix hit", []match.Rule{{Pattern: "*.azurecr.io", Upstream: "jump"}}, "foo.azurecr.io", "*.azurecr.io", true},
		{"suffix nested", []match.Rule{{Pattern: "*.azurecr.io", Upstream: "jump"}}, "a.b.azurecr.io", "*.azurecr.io", true},
		{"case insensitive", []match.Rule{{Pattern: "GHCR.io", Upstream: "jump"}}, "ghcr.IO", "GHCR.io", true},
		{"port stripped", []match.Rule{{Pattern: "ghcr.io", Upstream: "jump"}}, "ghcr.io:443", "ghcr.io", true},
		{"ipv6 port stripped", []match.Rule{{Pattern: "::1", Upstream: "jump"}}, "[::1]:443", "::1", true},
		{"no match", []match.Rule{{Pattern: "ghcr.io", Upstream: "jump"}}, "docker.io", "", false},
		{"order wins", []match.Rule{
			{Pattern: "*.azurecr.io", Upstream: "a"},
			{Pattern: "foo.azurecr.io", Upstream: "b"},
		}, "foo.azurecr.io", "*.azurecr.io", true},
	}

	known := map[string]struct{}{"jump": {}, "a": {}, "b": {}}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := match.New(tt.rules, known)
			if err != nil {
				t.Fatalf("New: %v", err)
			}

			got, ok := m.First(tt.host)
			if ok != tt.wantFound {
				t.Fatalf("found=%v want %v", ok, tt.wantFound)
			}

			if ok && got.Pattern != tt.wantRule {
				t.Fatalf("pattern=%q want %q", got.Pattern, tt.wantRule)
			}
		})
	}
}

func TestMatcher_Matches(t *testing.T) {
	rules := []match.Rule{
		{Pattern: "*.example.com", Upstream: "a"},      // 0
		{Pattern: "api.example.com", Upstream: "b"},    // 1
		{Pattern: "*.corp.example.com", Upstream: "b"}, // 2
		{Pattern: "API.example.com", Upstream: "a"},    // 3: duplicate exact
		{Pattern: "ghcr.io", Upstream: "a"},            // 4
		{Pattern: "::1", Upstream: "b"},                // 5
	}

	m, err := match.New(rules, map[string]struct{}{"a": {}, "b": {}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	tests := []struct {
		name string
		host string
		want []int
	}{
		{"exact plus suffix", "api.example.com", []int{0, 1, 3}},
		{"two suffixes", "x.corp.example.com", []int{0, 2}},
		{"case", "API.Example.COM", []int{0, 1, 3}},
		{"port", "api.example.com:443", []int{0, 1, 3}},
		{"single", "ghcr.io:443", []int{4}},
		{"ipv6", "[::1]:443", []int{5}},
		{"suffix needs a label", "example.com", nil},
		{"no match", "docker.io", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := m.Matches(tt.host)
			if !slices.Equal(got, tt.want) {
				t.Fatalf("Matches(%q)=%v want %v", tt.host, got, tt.want)
			}

			first, ok := m.First(tt.host)
			if ok != (len(got) > 0) || ok && *first != rules[got[0]] {
				t.Fatalf("First(%q)=%v,%v disagrees with Matches %v", tt.host, first, ok, got)
			}
		})
	}
}

func TestMatcher_NewValidation(t *testing.T) {
	known := map[string]struct{}{"jump": {}}

	cases := []struct {
		name  string
		rules []match.Rule
	}{
		{"empty pattern", []match.Rule{{Pattern: "", Upstream: "jump"}}},
		{"multi-star", []match.Rule{{Pattern: "*.foo.*", Upstream: "jump"}}},
		{"middle star", []match.Rule{{Pattern: "foo.*.bar", Upstream: "jump"}}},
		{"unknown upstream", []match.Rule{{Pattern: "ghcr.io", Upstream: "ghost"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := match.New(tc.rules, known); err == nil {
				t.Fatal("expected error, got nil")
			}
		})
	}
}

func FuzzMatcher_First(f *testing.F) {
	m, err := match.New([]match.Rule{
		{Pattern: "*.azurecr.io", Upstream: "jump"},
		{Pattern: "ghcr.io", Upstream: "jump"},
		{Pattern: "::1", Upstream: "jump"},
	}, map[string]struct{}{"jump": {}})
	if err != nil {
		f.Fatalf("New: %v", err)
	}

	for _, s := range []string{"ghcr.io", "foo.azurecr.io:443", "[::1]:443", "[::1", ":443", ""} {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, host string) {
		r, ok := m.First(host)
		if ok && !strings.Contains(strings.ToLower(host), strings.TrimPrefix(r.Pattern, "*")) {
			t.Fatalf("host %q matched unrelated pattern %q", host, r.Pattern)
		}
	})
}

func ExampleMatcher_First() {
	m, _ := match.New([]match.Rule{
		{Pattern: "*.azurecr.io", Upstream: "jump"},
		{Pattern: "ghcr.io", Upstream: "jump"},
	}, map[string]struct{}{"jump": {}})

	r, ok := m.First("foo.azurecr.io:443")
	fmt.Println(ok, r.Pattern, r.Upstream)
	// Output: true *.azurecr.io jump
}
