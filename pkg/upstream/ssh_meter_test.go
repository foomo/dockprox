package upstream_test

import (
	"io"
	"net"
	"strconv"
	"testing"

	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/meter"
	"github.com/foomo/dockprox/pkg/upstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSSHDialer_Meter(t *testing.T) {
	sshAddr, hostFP, _ := startSSHServer(t)
	echoAddr := echoServer(t)
	key := writeTestKey(t)

	host, portStr, err := net.SplitHostPort(sshAddr)
	require.NoError(t, err)
	port, err := strconv.Atoi(portStr)
	require.NoError(t, err)

	d, err := upstream.NewSSH("bastion", config.Upstream{
		Type: config.UpstreamSSH, Host: host, Port: port,
		User: "tester", KeyFile: key, HostKey: hostFP,
	}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })

	hop := meter.New()
	d.SetMeter(hop)

	rule := meter.New()
	c, err := upstream.Metered(d, rule).Dial(t.Context(), echoAddr)
	require.NoError(t, err)

	payload := make([]byte, 64<<10)
	go func() { _, _ = c.Write(payload) }()

	_, err = io.ReadFull(c, make([]byte, len(payload)))
	require.NoError(t, err)
	require.NoError(t, c.Close())

	r := rule.Load()
	assert.Equal(t, uint64(len(payload)), r.In, "the rule counts the channel's payload")
	assert.Equal(t, uint64(len(payload)), r.Out)

	h := hop.Load()
	assert.Greater(t, h.In, r.In, "the hop counts the wire, SSH framing included")
	assert.Greater(t, h.Out, r.Out)
	assert.Equal(t, uint64(1), h.Conns, "every channel shares one connection")
}
