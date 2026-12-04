package meter_test

import (
	"io"
	"net"
	"sync"
	"testing"

	"github.com/foomo/dockprox/pkg/meter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCounter_Conn(t *testing.T) {
	c := meter.New()
	a, b := net.Pipe()

	ca := c.Conn(a)

	go func() {
		_, _ = b.Write([]byte("hello"))
		buf := make([]byte, 3)
		_, _ = io.ReadFull(b, buf)
		_ = b.Close()
	}()

	buf := make([]byte, 5)
	_, err := io.ReadFull(ca, buf)
	require.NoError(t, err)
	_, err = ca.Write([]byte("abc"))
	require.NoError(t, err)

	s := c.Load()
	assert.Equal(t, uint64(5), s.In)
	assert.Equal(t, uint64(3), s.Out)
	assert.Equal(t, int64(1), s.Open)
	assert.Equal(t, uint64(1), s.Conns)

	require.NoError(t, ca.Close())
	_ = ca.Close()

	assert.Equal(t, int64(0), c.Load().Open, "a second Close does not count twice")
}

func TestCounter_Nil(t *testing.T) {
	var c *meter.Counter

	a, b := net.Pipe()
	defer b.Close()

	assert.Same(t, a, c.Conn(a), "a nil counter leaves the conn as it is")
	assert.Equal(t, meter.Sample{}, c.Load())
	c.Reset()
	c.Add(1, 1)

	var s *meter.Set
	assert.Nil(t, s.Get("x"))
	assert.Nil(t, s.Snapshot())
}

func TestCounter_Reset(t *testing.T) {
	c := meter.New()
	c.Add(10, 20)
	before := c.Load().Since

	c.Reset()

	s := c.Load()
	assert.Zero(t, s.In)
	assert.Zero(t, s.Out)
	assert.False(t, s.Since.Before(before))

	c.Store(7, 8)
	assert.Equal(t, uint64(7), c.Load().In)
	assert.Equal(t, uint64(8), c.Load().Out)
}

type halfConn struct {
	net.Conn

	closedWrite bool
}

func (h *halfConn) CloseWrite() error {
	h.closedWrite = true

	return nil
}

func TestConn_CloseWrite(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()

	h := &halfConn{Conn: a}
	cw, ok := meter.New().Conn(h).(interface{ CloseWrite() error })
	require.True(t, ok)
	require.NoError(t, cw.CloseWrite())
	assert.True(t, h.closedWrite, "CloseWrite reaches the counted conn")
}

func TestSet(t *testing.T) {
	s := meter.NewSet()

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { s.Get("rule:a").Add(1, 2) })
	}

	wg.Wait()

	a := s.Get("rule:a")
	assert.Same(t, a, s.Get("rule:a"), "a key has one counter")
	snap := s.Snapshot()
	assert.Equal(t, uint64(8), snap["rule:a"].In)
	assert.Equal(t, uint64(16), snap["rule:a"].Out)
	assert.Equal(t, []string{"rule:a"}, s.Keys())
}

func TestSet_Enabled(t *testing.T) {
	s := meter.NewSet()
	c := s.Get("rule:a")
	assert.True(t, s.Enabled())

	a, b := net.Pipe()
	defer b.Close()

	s.SetEnabled(false)
	assert.False(t, s.Enabled())
	assert.Same(t, a, c.Conn(a), "a switched off set leaves new conns as they are")

	c.Add(5, 5)
	s.SetEnabled(true)
	assert.Zero(t, c.Load().In, "switching on restarts the totals")
	assert.NotSame(t, a, c.Conn(a))

	s.SetEnabled(true)

	var nilSet *meter.Set
	assert.False(t, nilSet.Enabled())
	nilSet.SetEnabled(true)
}
