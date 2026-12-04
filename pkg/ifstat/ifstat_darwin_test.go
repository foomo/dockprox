//go:build darwin

package ifstat_test

import (
	"net"
	"testing"

	"github.com/foomo/dockprox/pkg/ifstat"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRead_Loopback(t *testing.T) {
	before, err := ifstat.Read("lo0")
	require.NoError(t, err)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	defer ln.Close()

	go func() {
		c, err := ln.Accept()
		if err == nil {
			buf := make([]byte, 1<<20)
			for {
				if _, err := c.Read(buf); err != nil {
					break
				}
			}

			_ = c.Close()
		}
	}()

	c, err := net.Dial("tcp", ln.Addr().String())
	require.NoError(t, err)
	_, err = c.Write(make([]byte, 1<<20))
	require.NoError(t, err)
	require.NoError(t, c.Close())

	after, err := ifstat.Read("lo0")
	require.NoError(t, err)
	assert.GreaterOrEqual(t, after.Out-before.Out, uint64(1<<20), "a MiB over loopback shows up")
	assert.GreaterOrEqual(t, after.In-before.In, uint64(1<<20))
}

func TestRead_Unknown(t *testing.T) {
	_, err := ifstat.Read("nope0")
	assert.Error(t, err)
}
