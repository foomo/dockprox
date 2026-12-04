package menubar_test

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/foomo/dockprox/internal/menubar"
	"github.com/foomo/dockprox/pkg/sshclient"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestController_Traffic(t *testing.T) {
	dir := t.TempDir()
	sshAddr, hostFP := startTestSSHServer(t)
	listen := freePort(t)
	ctrl := menubar.New(writeReachableTunnelConfig(t, dir, sshAddr, hostFP, listen), newTestLogger())

	t.Cleanup(func() { _ = ctrl.Stop() })

	require.NoError(t, ctrl.Start())
	waitUntil(t, menubar.StateRunning, ctrl)
	require.NoError(t, ctrl.StartTunnel(listen))
	waitUpstreamConn(t, ctrl, "jump", sshclient.ConnConnected)
	waitTunnel(t, ctrl, listen, menubar.TunnelListening)

	assert.Equal(t, "jump", ctrl.Router().Route("a.internal.invalid").Name(), "a metered route keeps its dialer")
	ctrl.Router().Route("example.com")

	v := ctrl.Traffic()

	hop, ok := v.Hops["jump"]
	require.True(t, ok, "the ssh upstream counts its connection")
	assert.Equal(t, uint64(1), hop.Conns)
	assert.Positive(t, hop.In, "the handshake crossed the connection")
	assert.Positive(t, hop.Out)
	assert.Positive(t, hop.Since)

	assert.Contains(t, v.Rules, "*.internal.invalid")
	assert.Contains(t, v.Rules, "*", "hosts no rule matches count under *")
	assert.Contains(t, v.Ports, listen)
	assert.Positive(t, v.At)
}

// TestController_TrafficWildcardRule sends a CONNECT for a subdomain
// through the proxy and checks the bytes land on the wildcard rule.
func TestController_TrafficWildcardRule(t *testing.T) {
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = echo.Close() })

	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}

			go func() {
				defer c.Close()

				_, _ = io.Copy(c, c)
			}()
		}
	}()

	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(fmt.Sprintf(`version: 1
listen: %s
log_level: error
upstreams:
  fwd:
    type: forward
    addr: %s
rules:
  - match: "*.example.com"
    upstream: fwd
`, freePort(t), echo.Addr())), 0o600))

	ctrl := menubar.New(path, newTestLogger())

	t.Cleanup(func() { _ = ctrl.Stop() })

	require.NoError(t, ctrl.Start())
	waitUntil(t, menubar.StateRunning, ctrl)

	c, err := net.Dial("tcp", ctrl.Snapshot().ListenAddr)
	require.NoError(t, err)

	defer c.Close()

	_, err = fmt.Fprintf(c, "CONNECT asd.example.com:443 HTTP/1.1\r\nHost: asd.example.com:443\r\n\r\n")
	require.NoError(t, err)

	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, nil)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	require.Equal(t, http.StatusOK, resp.StatusCode)

	_, err = c.Write([]byte("hello"))
	require.NoError(t, err)

	buf := make([]byte, 5)
	_, err = io.ReadFull(br, buf)
	require.NoError(t, err)

	r := ctrl.Traffic().Rules["*.example.com"]
	assert.Equal(t, uint64(5), r.In, "the echo came back through the wildcard rule")
	assert.Equal(t, uint64(5), r.Out)
	assert.Equal(t, int64(1), r.Open)
}

func TestController_TrafficOff(t *testing.T) {
	ctrl := menubar.New(writeTestConfig(t, t.TempDir()), newTestLogger())
	t.Cleanup(func() { _ = ctrl.Stop() })

	assert.True(t, ctrl.TrafficOn(), "on by default")
	ctrl.Router().Route("example.com")

	ctrl.SetTraffic(false)
	assert.False(t, ctrl.TrafficOn())

	v := ctrl.Traffic()
	assert.False(t, v.Enabled)
	assert.Empty(t, v.Rules, "nothing is reported while off")

	ctrl.SetTraffic(true)
	v = ctrl.Traffic()
	assert.True(t, v.Enabled)
	assert.Contains(t, v.Rules, "*")
}
