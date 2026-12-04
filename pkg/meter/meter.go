package meter

import (
	"maps"
	"net"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// Sample is a Counter's value at one moment.
type Sample struct {
	// In is the bytes read from the conns, Out the bytes written to them.
	In  uint64 `json:"in"`
	Out uint64 `json:"out"`
	// Open is the conns not closed yet; Conns all conns since Since.
	Open  int64  `json:"open"`
	Conns uint64 `json:"conns"`
	// Since is when the counter started or was last reset.
	Since time.Time `json:"since"`
}

// Counter counts the bytes of the conns it wraps. It is safe for
// concurrent use; the nil Counter counts nothing.
type Counter struct {
	in    atomic.Uint64
	out   atomic.Uint64
	open  atomic.Int64
	conns atomic.Uint64
	since atomic.Int64 // unix nanoseconds
	// off is the switch of the Set the counter belongs to, or nil.
	off *atomic.Bool
}

// New returns a Counter that starts now.
func New() *Counter {
	c := &Counter{}
	c.since.Store(time.Now().UnixNano())

	return c
}

// Reset zeroes the bytes and the conn total and restarts Since, such as
// when a connection starts a new session. Open conns stay counted.
func (c *Counter) Reset() {
	if c == nil {
		return
	}

	c.in.Store(0)
	c.out.Store(0)
	c.conns.Store(0)
	c.since.Store(time.Now().UnixNano())
}

// Store replaces the byte totals, for counts that come from elsewhere,
// such as a network interface.
func (c *Counter) Store(in, out uint64) {
	if c == nil {
		return
	}

	c.in.Store(in)
	c.out.Store(out)
}

// Add adds to the byte totals.
func (c *Counter) Add(in, out uint64) {
	if c == nil {
		return
	}

	c.in.Add(in)
	c.out.Add(out)
}

// Load returns the counter's current value; the zero Sample for nil.
func (c *Counter) Load() Sample {
	if c == nil {
		return Sample{}
	}

	return Sample{
		In:    c.in.Load(),
		Out:   c.out.Load(),
		Open:  c.open.Load(),
		Conns: c.conns.Load(),
		Since: time.Unix(0, c.since.Load()),
	}
}

// Conn returns nc counted by c, or nc itself when either is nil or c's
// Set is switched off.
func (c *Counter) Conn(nc net.Conn) net.Conn {
	if c == nil || nc == nil || (c.off != nil && c.off.Load()) {
		return nc
	}

	c.open.Add(1)
	c.conns.Add(1)

	return &conn{Conn: nc, c: c}
}

// conn adds what it reads to in and what it writes to out.
type conn struct {
	net.Conn

	c      *Counter
	closed atomic.Bool
}

func (m *conn) Read(p []byte) (int, error) {
	n, err := m.Conn.Read(p)
	if n > 0 {
		m.c.in.Add(uint64(n))
	}

	return n, err //nolint:wrapcheck // a net.Conn's errors pass through as they are
}

func (m *conn) Write(p []byte) (int, error) {
	n, err := m.Conn.Write(p)
	if n > 0 {
		m.c.out.Add(uint64(n))
	}

	return n, err //nolint:wrapcheck // a net.Conn's errors pass through as they are
}

// Close closes the conn; only the first call counts it closed.
func (m *conn) Close() error {
	if m.closed.CompareAndSwap(false, true) {
		m.c.open.Add(-1)
	}

	return m.Conn.Close() //nolint:wrapcheck // a net.Conn's errors pass through as they are
}

// CloseWrite half-closes the conn when it can, so counting does not hide
// it from callers that half-close (portforward); else it closes the conn.
func (m *conn) CloseWrite() error {
	if cw, ok := m.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite() //nolint:wrapcheck // a net.Conn's errors pass through as they are
	}

	return m.Close()
}

// Unwrap returns the counted conn.
func (m *conn) Unwrap() net.Conn { return m.Conn }

// Set holds Counters by key. It is safe for concurrent use; the nil Set
// hands out nil Counters, which count nothing. A Set switched off keeps its
// counters, which then leave new conns unwrapped.
type Set struct {
	mu  sync.Mutex
	m   map[string]*Counter
	off atomic.Bool
}

// NewSet returns an empty Set.
func NewSet() *Set { return &Set{m: map[string]*Counter{}} }

// SetEnabled switches counting on or off. Switching it on restarts every
// counter, so no total spans a time it was off. Conns counted when it is
// switched off are counted until they close.
func (s *Set) SetEnabled(on bool) {
	if s == nil {
		return
	}

	if !s.off.Swap(!on) || !on {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, c := range s.m {
		c.Reset()
	}
}

// Enabled reports whether the Set counts; the nil Set does not.
func (s *Set) Enabled() bool {
	return s != nil && !s.off.Load()
}

// Get returns the Counter for key, creating it on first use.
func (s *Set) Get(key string) *Counter {
	if s == nil {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	c, ok := s.m[key]
	if !ok {
		c = New()
		c.off = &s.off
		s.m[key] = c
	}

	return c
}

// Snapshot returns every counter's current value by key.
func (s *Set) Snapshot() map[string]Sample {
	if s == nil {
		return nil
	}

	cs := make(map[string]*Counter)

	s.mu.Lock()
	maps.Copy(cs, s.m)
	s.mu.Unlock()

	out := make(map[string]Sample, len(cs))
	for k, c := range cs {
		out[k] = c.Load()
	}

	return out
}

// Keys returns the keys in order.
func (s *Set) Keys() []string {
	if s == nil {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	keys := make([]string, 0, len(s.m))
	for k := range s.m {
		keys = append(keys, k)
	}

	sort.Strings(keys)

	return keys
}
