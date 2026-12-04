package menubar

import (
	"context"
	"time"
)

// CloseProxyListenerForTest closes the running proxy's listener while the
// run's context is live, so its Serve returns an accept error: an
// unexpected proxy exit.
func CloseProxyListenerForTest(c *ProxyController) {
	c.mu.Lock()
	inst := c.proxy
	c.mu.Unlock()

	if inst != nil {
		_ = inst.srv.Close()
	}
}

// SetBeforeProxyBindForTest makes Commit call fn right before it binds the
// proxy on an address an old holder just freed.
func SetBeforeProxyBindForTest(c *ProxyController, fn func(addr string)) {
	c.opMu.Lock()
	c.beforeProxyBind = fn
	c.opMu.Unlock()
}

// SetBeforeRoutesStoreForTest makes Commit call fn right before it
// publishes the new routes.
func SetBeforeRoutesStoreForTest(c *ProxyController, fn func()) {
	c.opMu.Lock()
	c.beforeRoutesStore = fn
	c.opMu.Unlock()
}

// FlushLogsForTest sends the log lines written since the last batch, as
// the batch ticker does.
func FlushLogsForTest(l *LogService) { l.flush() }

// StartLogsForTest starts the batch ticker; the returned function stops it.
func StartLogsForTest(l *LogService) func() {
	l.start(context.Background())

	return l.shutdown
}

// SetHopTimeoutForTest shortens a CheckService's hop timeout.
func SetHopTimeoutForTest(s *CheckService, d time.Duration) { s.hopTimeout = d }

// StartTrafficForTest sets t's lifetime to ctx, as ServiceStartup does;
// the returned function stops it, as ServiceShutdown does.
func StartTrafficForTest(t *TrafficService, ctx context.Context) func() {
	t.start(ctx)

	return t.shutdown
}

// SetTrafficIntervalForTest makes t send samples every d, before Watch.
func SetTrafficIntervalForTest(t *TrafficService, d time.Duration) {
	t.interval = d
}

// MeterKeysForTest returns the keys of c's traffic counters.
func MeterKeysForTest(c *ProxyController) []string {
	return c.traffic.Keys()
}
