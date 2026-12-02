package menubar_test

import (
	"errors"
	"net"
	"testing"

	"github.com/foomo/dockprox/internal/menubar"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeControl records the operations a ControlService forwards.
type fakeControl struct {
	calls []string
	snap  menubar.Status
}

func (f *fakeControl) Start() error                      { return f.op("start") }
func (f *fakeControl) Stop() error                       { return f.op("stop") }
func (f *fakeControl) ConnectUpstream(n string) error    { return f.op("connect " + n) }
func (f *fakeControl) DisconnectUpstream(n string) error { return f.op("disconnect " + n) }
func (f *fakeControl) StartTunnel(n string) error        { return f.op("start tunnel " + n) }
func (f *fakeControl) StopTunnel(n string) error         { return f.op("stop tunnel " + n) }
func (f *fakeControl) Snapshot() menubar.Status          { return f.snap }

func (f *fakeControl) op(name string) error {
	f.calls = append(f.calls, name)

	return errors.New(name + " failed")
}

func TestControlService_Forwards(t *testing.T) {
	f := &fakeControl{}
	s := menubar.NewControlService(f)

	require.EqualError(t, s.Start(), "start failed")
	require.EqualError(t, s.Stop(), "stop failed")
	require.EqualError(t, s.ConnectUpstream("bastion"), "connect bastion failed")
	require.EqualError(t, s.DisconnectUpstream("bastion"), "disconnect bastion failed")
	require.EqualError(t, s.StartTunnel("127.0.0.1:1080"), "start tunnel 127.0.0.1:1080 failed")
	require.EqualError(t, s.StopTunnel("127.0.0.1:1080"), "stop tunnel 127.0.0.1:1080 failed")

	assert.Equal(t, []string{
		"start", "stop", "connect bastion", "disconnect bastion",
		"start tunnel 127.0.0.1:1080", "stop tunnel 127.0.0.1:1080",
	}, f.calls)
}

func TestControlService_ProbeForwards(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	t.Cleanup(func() { _ = ln.Close() })

	f := &fakeControl{snap: menubar.Status{Forwards: []menubar.ForwardStatus{
		{Name: "up", Addr: ln.Addr().String()},
		{Name: "down", Addr: freePort(t)},
	}}}

	got := menubar.NewControlService(f).ProbeForwards(t.Context())
	assert.Equal(t, map[string]bool{"up": true, "down": false}, got)

	assert.Empty(t, menubar.NewControlService(&fakeControl{}).ProbeForwards(t.Context()))
}
