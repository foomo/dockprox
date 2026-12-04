package upstream

import (
	"context"
	"net"
	"sync/atomic"
	"time"

	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/meter"
	"github.com/foomo/dockprox/pkg/openconnect"
	"github.com/foomo/dockprox/pkg/sshclient"
)

// OpenConnectDialer dials targets through a rootless openconnect VPN: the
// SOCKS5 port of the ocproxy it runs. The VPN is started lazily on first
// Dial; hostnames are resolved by the VPN's DNS. In tun mode (Upstream.Tun)
// the VPN is a kernel tun instead and targets are dialed direct, resolved
// with the VPN's nameservers: the kernel routes them, the system resolver
// stays untouched.
type OpenConnectDialer struct {
	name  string
	cli   *openconnect.Client
	meter atomic.Pointer[meter.Counter]
	// session is the VPN session the meter counts; a new one resets it.
	session atomic.Uint64
}

// NewOpenConnect returns an OpenConnectDialer for the given openconnect
// upstream. It fails when openconnect or ocproxy is not installed.
func NewOpenConnect(name string, u config.Upstream) (*OpenConnectDialer, error) {
	cli, err := openconnect.New(u)
	if err != nil {
		return nil, err
	}

	return &OpenConnectDialer{name: name, cli: cli}, nil
}

// Name implements Dialer.
func (d *OpenConnectDialer) Name() string { return d.name }

// Dial implements Dialer.
func (d *OpenConnectDialer) Dial(ctx context.Context, hostPort string) (net.Conn, error) {
	addr, err := d.cli.Get(ctx)
	if err != nil {
		return nil, err
	}

	var conn net.Conn

	// Tun mode: the kernel routes the dial, the VPN's nameservers resolve
	// it (see openconnect.Client.Resolver).
	if addr == "" {
		conn, err = (&net.Dialer{Resolver: d.cli.Resolver()}).DialContext(ctx, "tcp", hostPort)
	} else {
		conn, err = NewSocks5(d.name, config.Upstream{Addr: addr, DNS: "remote"}).Dial(ctx, hostPort)
	}

	if err != nil {
		return nil, err
	}

	return d.count(conn), nil
}

// SetMeter counts the bytes of the conns dialed through the VPN with c,
// per session: a new tunnel restarts the count. In tun mode other apps can
// use the VPN too; Interface names the tun whose counters have them all.
// Nil stops counting new conns.
func (d *OpenConnectDialer) SetMeter(c *meter.Counter) { d.meter.Store(c) }

// Interface returns the VPN's kernel tun interface in tun mode while it is
// up, else "".
func (d *OpenConnectDialer) Interface() string { return d.cli.Interface() }

// UpSince returns when the current tunnel came up, or the zero time.
func (d *OpenConnectDialer) UpSince() time.Time { return d.cli.UpSince() }

// Connect brings the VPN up without dialing a target. Idempotent.
func (d *OpenConnectDialer) Connect(ctx context.Context) error {
	_, err := d.cli.Get(ctx)
	return err
}

// Up connects the VPN on demand, undoing a Down. Blocks like Connect.
func (d *OpenConnectDialer) Up(ctx context.Context) error { return d.cli.Up(ctx) }

// Down disconnects the VPN and keeps it down until Up: Dial and Connect
// fail with openconnect.ErrDisconnected meanwhile.
func (d *OpenConnectDialer) Down() { d.cli.Down() }

// SetAutoconnect sets whether Dial and Connect start the VPN on demand (the
// default). With it off, they only use a running one.
func (d *OpenConnectDialer) SetAutoconnect(on bool) { d.cli.SetAutoconnect(on) }

// Close stops the VPN.
func (d *OpenConnectDialer) Close() error { return d.cli.Close() }

// State returns the last known state of the VPN process.
func (d *OpenConnectDialer) State() sshclient.ConnState { return d.cli.State() }

// LastError returns the error of the last failed connect, or nil.
func (d *OpenConnectDialer) LastError() error { return d.cli.LastError() }

// OnStateChange registers fn to run whenever State changes.
func (d *OpenConnectDialer) OnStateChange(fn func()) { d.cli.OnStateChange(fn) }

// OnDrop registers fn to run when the VPN exits on its own. See
// openconnect.Client.OnDrop.
func (d *OpenConnectDialer) OnDrop(fn func()) { d.cli.OnDrop(fn) }

// count wraps conn with the meter, resetting it first for a new session.
func (d *OpenConnectDialer) count(conn net.Conn) net.Conn {
	c := d.meter.Load()
	if c == nil {
		return conn
	}

	if s := d.cli.Session(); d.session.Swap(s) != s {
		c.Reset()
	}

	return c.Conn(conn)
}
