package menubar

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// EventTraffic carries a TrafficView every trafficInterval while the
	// map watches and the window is visible.
	EventTraffic = "traffic"

	// trafficInterval is how often the map gets a sample: a live rate is
	// the difference of two.
	trafficInterval = time.Second
)

// trafficSource samples the traffic counters; the ProxyController.
type trafficSource interface {
	Traffic() TrafficView
}

// TrafficHooks are the Go-side hooks of a TrafficService. They are values,
// not methods, so the window cannot call them.
type TrafficHooks struct {
	// SetVisible tells the service whether the window is visible; samples
	// are sent only while it is.
	SetVisible func(visible func() bool)
}

// TrafficService sends the map samples of the traffic counters. It runs
// only while the map watches, so an app whose map is closed never wakes
// up for it; counting itself runs all the time and costs nothing here.
type TrafficService struct {
	src      trafficSource
	emit     emitter
	interval time.Duration
	visible  atomic.Pointer[func() bool]

	mu   sync.Mutex
	base context.Context //nolint:containedctx // service lifetime, set by ServiceStartup
	stop context.CancelFunc
}

// NewTrafficService returns the service and its hooks.
func NewTrafficService(src trafficSource, e emitter) (*TrafficService, TrafficHooks) {
	t := &TrafficService{src: src, emit: e, interval: trafficInterval, base: context.Background()}

	return t, TrafficHooks{
		SetVisible: func(fn func() bool) { t.visible.Store(&fn) },
	}
}

// Watch starts sending samples while on, stops when off, and returns one
// sample now so the map can draw before the first event.
func (t *TrafficService) Watch(on bool) TrafficView {
	t.mu.Lock()

	switch {
	case on && t.stop == nil && t.base.Err() == nil:
		ctx, cancel := context.WithCancel(t.base)
		t.stop = cancel

		go t.run(ctx)
	case !on && t.stop != nil:
		t.stop()
		t.stop = nil
	}

	t.mu.Unlock()

	return t.src.Traffic()
}

// start sets the service's lifetime: Watch runs under ctx.
func (t *TrafficService) start(ctx context.Context) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.base = ctx
}

// shutdown stops sending.
func (t *TrafficService) shutdown() {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.stop != nil {
		t.stop()
		t.stop = nil
	}
}

// run sends a sample every interval until ctx ends.
func (t *TrafficService) run(ctx context.Context) {
	tick := time.NewTicker(t.interval)
	defer tick.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			t.send()
		}
	}
}

// send samples the counters and sends them while the window is visible.
func (t *TrafficService) send() {
	if fn := t.visible.Load(); fn == nil || !(*fn)() {
		return
	}

	t.emit.Emit(EventTraffic, t.src.Traffic())
}
