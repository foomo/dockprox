package menubar

import (
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/pkg/errors"
)

// errBadTarget is ParseTarget's error; its text is the window's message.
var errBadTarget = errors.New("Enter a host name, host:port or URL.")

// Target is a host and port to check.
type Target struct {
	Host string `json:"host"`
	Port int    `json:"port"`
	// DefaultPort is set when the input named no port.
	DefaultPort bool `json:"defaultPort,omitempty"`
}

// HostPort returns "host:port", bracketing an IPv6 host.
func (t Target) HostPort() string {
	return net.JoinHostPort(t.Host, strconv.Itoa(t.Port))
}

// ParseTarget reads a host name, host:port, [IPv6]:port, a bare IPv6
// address or a URL. Without a port it uses the URL scheme's (http 80) or
// 443. The host is lowercased, without a trailing dot.
func ParseTarget(input string) (Target, error) {
	s := strings.TrimSpace(input)

	var host, port string

	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil {
			return Target{}, errBadTarget
		}

		host, port = u.Hostname(), u.Port()
		if port == "" && u.Scheme == "http" {
			port = "80"
		}
	} else {
		if i := strings.IndexAny(s, "/?#"); i >= 0 {
			s = s[:i]
		}

		if h, p, err := net.SplitHostPort(s); err == nil {
			host, port = h, p
		} else {
			host = strings.TrimSuffix(strings.TrimPrefix(s, "["), "]")
		}
	}

	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" || strings.ContainsAny(host, " \t/@") {
		return Target{}, errBadTarget
	}

	if strings.Contains(host, ":") && net.ParseIP(host) == nil {
		return Target{}, errBadTarget
	}

	t := Target{Host: host, Port: 443}

	if port == "" {
		t.DefaultPort = true

		return t, nil
	}

	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return Target{}, errBadTarget
	}

	t.Port = n

	return t, nil
}
