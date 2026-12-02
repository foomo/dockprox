package menubar

import (
	"bytes"
	"context"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// EventLogLines carries the []string of log lines written since the
	// last batch.
	EventLogLines = "log:lines"

	// logRingSize is how many log lines the window can show.
	logRingSize = 2000
	// logBatchInterval is how often new lines are sent to the window, so a
	// burst of debug output does not send one event per line.
	logBatchInterval = 100 * time.Millisecond
)

// LogHooks are the Go-side hooks of a LogService. They are values, not
// methods, so the window cannot call them.
type LogHooks struct {
	// Writer feeds the ring; main tees the log writer into it.
	Writer io.Writer
	// SetVisible tells the service whether the window is visible; lines
	// are sent only while it is.
	SetVisible func(visible func() bool)
}

// LogService keeps the last log lines for the window's log page.
type LogService struct {
	emit    emitter
	visible atomic.Pointer[func() bool]
	stop    context.CancelFunc // set by start
	wake    chan struct{}      // 1 slot; write signals new lines to run

	mu    sync.Mutex
	part  []byte   // an unfinished line
	ring  []string // logRingSize slots
	next  int      // the slot the next line goes to
	count int      // lines in the ring
	seq   uint64   // lines written since the start
	sent  uint64   // seq at the last batch
}

// NewLogService returns the service and its hooks.
func NewLogService(e emitter) (*LogService, LogHooks) {
	l := &LogService{emit: e, ring: make([]string, logRingSize), wake: make(chan struct{}, 1)}

	return l, LogHooks{
		Writer:     logWriter{l},
		SetVisible: func(fn func() bool) { l.visible.Store(&fn) },
	}
}

// Tail returns the newest n lines, oldest first; all of them when n is
// not positive or above the number of lines kept.
func (l *LogService) Tail(n int) []string {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.tailLocked(n)
}

func (l *LogService) tailLocked(n int) []string {
	if n <= 0 || n > l.count {
		n = l.count
	}

	out := make([]string, n)
	for i := range n {
		out[i] = l.ring[(l.next-n+i+logRingSize)%logRingSize]
	}

	return out
}

// write splits b into lines and adds the whole ones to the ring.
func (l *LogService) write(b []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.part = append(l.part, b...)

	for {
		i := bytes.IndexByte(l.part, '\n')
		if i < 0 {
			break
		}

		line := strings.TrimSuffix(string(l.part[:i]), "\r")
		l.part = l.part[i+1:]

		l.ring[l.next] = line
		l.next = (l.next + 1) % logRingSize
		l.count = min(l.count+1, logRingSize)
		l.seq++
	}

	if len(l.part) == 0 {
		l.part = nil // let a long line's buffer go
	}

	if l.seq != l.sent {
		select {
		case l.wake <- struct{}{}:
		default:
		}
	}
}

// start runs run until shutdown or ctx ends.
func (l *LogService) start(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	l.stop = cancel

	go l.run(ctx)
}

// shutdown stops run.
func (l *LogService) shutdown() {
	if l.stop != nil {
		l.stop()
	}
}

// run sends new lines until ctx ends: it waits for a write, then gathers
// lines for logBatchInterval, so an idle app does not wake up.
func (l *LogService) run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-l.wake:
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(logBatchInterval):
			l.flush()
		}
	}
}

// flush sends the lines written since the last batch while the window is
// visible. Lines written while it is hidden are not sent later: the log
// page calls Tail when it opens.
func (l *LogService) flush() {
	vis := false
	if fn := l.visible.Load(); fn != nil {
		vis = (*fn)()
	}

	l.mu.Lock()
	n := l.seq - l.sent
	l.sent = l.seq

	var lines []string
	if vis && n > 0 {
		lines = l.tailLocked(int(min(n, logRingSize)))
	}
	l.mu.Unlock()

	if len(lines) > 0 {
		l.emit.Emit(EventLogLines, lines)
	}
}

// logWriter is the io.Writer of a LogService. It is a separate type so the
// window cannot call Write.
type logWriter struct{ l *LogService }

func (w logWriter) Write(b []byte) (int, error) {
	w.l.write(b)

	return len(b), nil
}
