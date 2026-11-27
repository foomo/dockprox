package menubar_test

import (
	"testing"

	"github.com/foomo/dockprox/internal/menubar"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseTarget(t *testing.T) {
	tests := []struct {
		in   string
		want menubar.Target
	}{
		{"ghcr.io", menubar.Target{Host: "ghcr.io", Port: 443, DefaultPort: true}},
		{"  GHCR.io. ", menubar.Target{Host: "ghcr.io", Port: 443, DefaultPort: true}},
		{"ghcr.io:5000", menubar.Target{Host: "ghcr.io", Port: 5000}},
		{"ghcr.io/v2/foo", menubar.Target{Host: "ghcr.io", Port: 443, DefaultPort: true}},
		{"https://myregistry.azurecr.io/v2/", menubar.Target{Host: "myregistry.azurecr.io", Port: 443, DefaultPort: true}},
		{"http://example.com/x", menubar.Target{Host: "example.com", Port: 80}},
		{"https://example.com:8443", menubar.Target{Host: "example.com", Port: 8443}},
		{"10.0.0.1:22", menubar.Target{Host: "10.0.0.1", Port: 22}},
		{"::1", menubar.Target{Host: "::1", Port: 443, DefaultPort: true}},
		{"[::1]", menubar.Target{Host: "::1", Port: 443, DefaultPort: true}},
		{"[::1]:8080", menubar.Target{Host: "::1", Port: 8080}},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := menubar.ParseTarget(tt.in)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}

	for _, in := range []string{"", "   ", "host:0", "host:99999", "host:http", "a b", "user@host", "https://", "fe80::1::2"} {
		t.Run("invalid "+in, func(t *testing.T) {
			_, err := menubar.ParseTarget(in)
			assert.EqualError(t, err, "Enter a host name, host:port or URL.")
		})
	}

	assert.Equal(t, "[::1]:443", menubar.Target{Host: "::1", Port: 443}.HostPort())
}
