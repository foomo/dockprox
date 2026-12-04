package supervisor_test

import (
	"context"
	"net"
	"testing"

	"github.com/foomo/dockprox/pkg/meter"
	"github.com/foomo/dockprox/pkg/supervisor"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pipeDialer dials one end of a pipe whose other end writes "hi".
type pipeDialer struct{ name string }

func (p pipeDialer) Name() string { return p.name }

func (p pipeDialer) Dial(context.Context, string) (net.Conn, error) {
	a, b := net.Pipe()

	go func() {
		_, _ = b.Write([]byte("hi"))
		_ = b.Close()
	}()

	return a, nil
}

func TestRoutes_Meter(t *testing.T) {
	var r supervisor.Routes

	set := meter.NewSet()
	r.SetMeter(set)
	r.Store(routesTo(t, "*.test", pipeDialer{name: "jump"}))

	read := func(host string) {
		t.Helper()

		c, err := r.Route(host).Dial(t.Context(), host+":443")
		require.NoError(t, err)

		buf := make([]byte, 2)
		_, err = c.Read(buf)
		require.NoError(t, err)
		require.NoError(t, c.Close())
	}

	read("a.test")
	read("b.test")

	s := set.Snapshot()[supervisor.RuleKey("*.test")]
	assert.Equal(t, uint64(4), s.In, "both hosts count under their rule")
	assert.Equal(t, uint64(2), s.Conns)
	assert.Zero(t, s.Open)

	assert.Equal(t, "direct", r.Route("x.other").Name(), "a metered route keeps its dialer's name")
	assert.Contains(t, set.Keys(), supervisor.RuleOtherKey)
}
