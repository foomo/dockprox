package menubar

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/ifstat"
	"github.com/foomo/dockprox/pkg/meter"
	"github.com/foomo/dockprox/pkg/supervisor"
	"github.com/foomo/dockprox/pkg/upstream"
)

// Meter keys of the controller's traffic counters: a hop by its upstream
// name, a local port by its listen address. Rules use supervisor.RuleKey.
const (
	hopKeyPrefix  = "hop:"
	portKeyPrefix = "port:"
)

// HopKey returns the meter key of the upstream name.
func HopKey(name string) string { return hopKeyPrefix + name }

// PortKey returns the meter key of the local port listening on listen.
func PortKey(listen string) string { return portKeyPrefix + listen }

// TrafficCount is the traffic through one hop, rule or local port.
type TrafficCount struct {
	// In is the bytes received through it, Out the bytes sent.
	In  uint64 `json:"in"`
	Out uint64 `json:"out"`
	// Open is the connections open now; Conns all since Since.
	Open  int64  `json:"open"`
	Conns uint64 `json:"conns"`
	// Since is when counting started, in unix milliseconds: when a hop
	// connected, else when Dockprox started.
	Since int64 `json:"since"`
	// Iface is the tun interface of a VPN whose counters are In and Out;
	// they then include other apps, and Own is Dockprox's share.
	Iface string        `json:"iface,omitempty"`
	Own   *TrafficCount `json:"own,omitempty"`
}

// TrafficView is one sample of every counter the map shows.
type TrafficView struct {
	// At is when it was taken, in unix milliseconds.
	At int64 `json:"at"`
	// Enabled is set while traffic is counted; off, the maps are empty.
	Enabled bool `json:"enabled"`
	// Hops are by upstream name, Rules by pattern ("*" for hosts no rule
	// matches), Ports by listen address.
	Hops  map[string]TrafficCount `json:"hops"`
	Rules map[string]TrafficCount `json:"rules"`
	Ports map[string]TrafficCount `json:"ports"`
}

// meteredBuild wraps build so the dialers that hold a connection count
// it under their HopKey.
func (c *ProxyController) meteredBuild(build supervisor.BuildFunc) supervisor.BuildFunc {
	if build == nil {
		build = upstream.Build
	}

	return func(name string, u config.Upstream, via upstream.Dialer) (upstream.Dialer, error) {
		d, err := build(name, u, via)
		if err != nil {
			return nil, err
		}

		if m, ok := d.(interface{ SetMeter(c *meter.Counter) }); ok {
			m.SetMeter(c.traffic.Get(HopKey(name)))
		}

		return d, nil
	}
}

// SetTraffic switches traffic counting on or off. Off, new connections
// are not counted and no interface is read; on again, the totals restart.
func (c *ProxyController) SetTraffic(on bool) { c.traffic.SetEnabled(on) }

// TrafficOn reports whether traffic is counted.
func (c *ProxyController) TrafficOn() bool { return c.traffic.Enabled() }

// Traffic samples every counter. A VPN in tun mode reports its interface's
// counters, which include other apps, with Dockprox's own share in Own.
// With counting off it is empty.
func (c *ProxyController) Traffic() TrafficView {
	v := TrafficView{
		At:      time.Now().UnixMilli(),
		Enabled: c.traffic.Enabled(),
		Hops:    map[string]TrafficCount{},
		Rules:   map[string]TrafficCount{},
		Ports:   map[string]TrafficCount{},
	}
	if !v.Enabled {
		return v
	}

	snap := c.traffic.Snapshot()
	for _, key := range slices.Sorted(maps.Keys(snap)) {
		tc := trafficCount(snap[key])

		switch {
		case strings.HasPrefix(key, hopKeyPrefix):
			name := strings.TrimPrefix(key, hopKeyPrefix)
			v.Hops[name] = c.hopTraffic(name, tc)
		case strings.HasPrefix(key, supervisor.RuleKeyPrefix):
			v.Rules[strings.TrimPrefix(key, supervisor.RuleKeyPrefix)] = tc
		case strings.HasPrefix(key, portKeyPrefix):
			v.Ports[strings.TrimPrefix(key, portKeyPrefix)] = tc
		}
	}

	return v
}

// hopTraffic completes the count of the hop name from its dialer: when its
// VPN came up, and the interface counters of a tun.
func (c *ProxyController) hopTraffic(name string, tc TrafficCount) TrafficCount {
	d, _ := c.pool.Get(name)

	if s, ok := d.(interface{ UpSince() time.Time }); ok {
		if t := s.UpSince(); !t.IsZero() {
			tc.Since = t.UnixMilli()
		}
	}

	i, ok := d.(interface{ Interface() string })
	if !ok {
		return tc
	}

	iface := i.Interface()
	if iface == "" {
		return tc
	}

	ic, err := ifstat.Read(iface)
	if err != nil {
		return tc
	}

	own := tc
	tc.In, tc.Out, tc.Iface, tc.Own = ic.In, ic.Out, iface, &own

	return tc
}

func trafficCount(s meter.Sample) TrafficCount {
	return TrafficCount{In: s.In, Out: s.Out, Open: s.Open, Conns: s.Conns, Since: s.Since.UnixMilli()}
}
