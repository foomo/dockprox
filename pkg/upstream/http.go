package upstream

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"sync"

	"github.com/foomo/dockprox/pkg/config"
	"github.com/pkg/errors"
)

// HTTPDialer dials targets through an HTTP CONNECT upstream proxy.
type HTTPDialer struct {
	name string
	url  *url.URL
	cfg  config.Upstream
	// tls builds the TLS config on first use and keeps it, so the CA file
	// is read once and sessions resume across dials.
	tls func() (*tls.Config, error)
}

// NewHTTP returns an HTTPDialer.
func NewHTTP(name string, u config.Upstream) (*HTTPDialer, error) {
	parsed, err := url.Parse(u.URL)
	if err != nil {
		return nil, errors.Wrap(err, "parse url")
	}

	if parsed.Host == "" {
		return nil, errors.New("url: host required")
	}

	d := &HTTPDialer{name: name, url: parsed, cfg: u}
	d.tls = sync.OnceValues(d.tlsConfig)

	return d, nil
}

// Name implements Dialer.
func (d *HTTPDialer) Name() string { return d.name }

// Dial implements Dialer.
func (d *HTTPDialer) Dial(ctx context.Context, hostPort string) (net.Conn, error) {
	username, password, err := resolveAuth(ctx, d.cfg.Auth)
	if err != nil {
		return nil, err
	}

	dialer := &net.Dialer{}

	var c net.Conn

	if d.url.Scheme == "https" {
		tlsCfg, e := d.tls()
		if e != nil {
			return nil, e
		}

		c, err = (&tls.Dialer{NetDialer: dialer, Config: tlsCfg}).DialContext(ctx, "tcp", d.url.Host)
	} else {
		c, err = dialer.DialContext(ctx, "tcp", d.url.Host)
	}

	if err != nil {
		return nil, errors.Wrap(err, "dial upstream")
	}

	ok := false
	defer func() {
		if !ok {
			_ = c.Close()
		}
	}()

	req := fmt.Sprintf("CONNECT %s HTTP/1.1\r\nHost: %s\r\n", hostPort, hostPort)

	if d.cfg.Auth != nil {
		token := base64.StdEncoding.EncodeToString(
			[]byte(username + ":" + password))
		req += "Proxy-Authorization: Basic " + token + "\r\n"
	}

	req += "\r\n"
	if _, err := c.Write([]byte(req)); err != nil {
		return nil, err
	}

	br := bufio.NewReader(c)

	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		return nil, errors.Wrap(err, "read response")
	}
	defer resp.Body.Close()

	if resp.StatusCode/100 != 2 {
		return nil, errors.Errorf("upstream CONNECT failed: %s", resp.Status)
	}

	ok = true

	// The reader may hold bytes the server sent after the reply, such as
	// an SSH greeting; hand them on before reading the socket again.
	if br.Buffered() > 0 {
		return bufConn{Conn: c, r: br}, nil
	}

	return c, nil
}

// bufConn is a net.Conn whose reads drain r first.
type bufConn struct {
	net.Conn

	r *bufio.Reader
}

func (c bufConn) Read(p []byte) (int, error) { return c.r.Read(p) }

// CloseWrite half-closes the conn when it can, so wrapping does not hide
// it from callers that half-close (portforward); else it closes the conn.
func (c bufConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}

	return c.Close()
}

func (d *HTTPDialer) tlsConfig() (*tls.Config, error) {
	cfg := &tls.Config{ServerName: d.url.Hostname(), ClientSessionCache: tls.NewLRUClientSessionCache(0)}
	if d.cfg.TLS != nil {
		cfg.InsecureSkipVerify = d.cfg.TLS.InsecureSkipVerify
		if d.cfg.TLS.CAFile != "" {
			pem, err := os.ReadFile(d.cfg.TLS.CAFile)
			if err != nil {
				return nil, errors.Wrap(err, "read ca")
			}

			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(pem) {
				return nil, errors.New("invalid CA pem")
			}

			cfg.RootCAs = pool
		}
	}

	return cfg, nil
}
