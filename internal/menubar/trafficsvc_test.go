package menubar_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/foomo/dockprox/internal/menubar"
	"github.com/stretchr/testify/assert"
)

type fakeTraffic struct{ n atomic.Int64 }

func (f *fakeTraffic) Traffic() menubar.TrafficView {
	return menubar.TrafficView{At: f.n.Add(1)}
}

func TestTrafficService_Watch(t *testing.T) {
	src := &fakeTraffic{}
	e := &fakeEmitter{}
	svc, hooks := menubar.NewTrafficService(src, e)
	menubar.SetTrafficIntervalForTest(svc, 10*time.Millisecond)

	var mu sync.Mutex

	visible := true

	hooks.SetVisible(func() bool {
		mu.Lock()
		defer mu.Unlock()

		return visible
	})

	first := svc.Watch(true)
	assert.Equal(t, int64(1), first.At, "Watch returns a sample at once")

	assert.Eventually(t, func() bool { return len(e.named(menubar.EventTraffic)) >= 2 }, 2*time.Second, 5*time.Millisecond)

	mu.Lock()
	visible = false
	mu.Unlock()

	time.Sleep(30 * time.Millisecond)

	n := len(e.named(menubar.EventTraffic))

	time.Sleep(50 * time.Millisecond)
	assert.Len(t, e.named(menubar.EventTraffic), n, "nothing is sent while the window is hidden")

	mu.Lock()
	visible = true
	mu.Unlock()

	svc.Watch(false)
	time.Sleep(30 * time.Millisecond)

	n = len(e.named(menubar.EventTraffic))

	time.Sleep(50 * time.Millisecond)
	assert.Len(t, e.named(menubar.EventTraffic), n, "nothing is sent once the map stops watching")
}

func TestTrafficService_Lifetime(t *testing.T) {
	e := &fakeEmitter{}
	svc, hooks := menubar.NewTrafficService(&fakeTraffic{}, e)
	menubar.SetTrafficIntervalForTest(svc, 10*time.Millisecond)
	hooks.SetVisible(func() bool { return true })

	ctx, cancel := context.WithCancel(t.Context())
	stop := menubar.StartTrafficForTest(svc, ctx)

	svc.Watch(true)
	assert.Eventually(t, func() bool { return len(e.named(menubar.EventTraffic)) >= 1 }, 2*time.Second, 5*time.Millisecond)

	stop()
	time.Sleep(30 * time.Millisecond)

	n := len(e.named(menubar.EventTraffic))

	time.Sleep(50 * time.Millisecond)
	assert.Len(t, e.named(menubar.EventTraffic), n, "shutdown stops the samples")

	cancel()
	svc.Watch(true)
	time.Sleep(50 * time.Millisecond)
	assert.Len(t, e.named(menubar.EventTraffic), n, "Watch starts nothing once the app is gone")
}
