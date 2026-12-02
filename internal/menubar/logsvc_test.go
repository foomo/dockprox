package menubar_test

import (
	"fmt"
	"io"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/foomo/dockprox/internal/menubar"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newLogs(t *testing.T, visible bool) (*menubar.LogService, io.Writer, *fakeEmitter) {
	t.Helper()

	e := &fakeEmitter{}
	l, hooks := menubar.NewLogService(e)
	hooks.SetVisible(func() bool { return visible })

	return l, hooks.Writer, e
}

func writeLines(t *testing.T, w io.Writer, from, to int) {
	t.Helper()

	for i := from; i < to; i++ {
		_, err := fmt.Fprintf(w, "line %d\n", i)
		require.NoError(t, err)
	}
}

func TestLogService_PartialWrites(t *testing.T) {
	l, w, _ := newLogs(t, true)

	for _, s := range []string{"one ", "two\r\nthr", "ee\nfour"} {
		_, err := io.WriteString(w, s)
		require.NoError(t, err)
	}

	assert.Equal(t, []string{"one two", "three"}, l.Tail(0), "the unfinished line waits")

	_, err := io.WriteString(w, "\n")
	require.NoError(t, err)
	assert.Equal(t, []string{"one two", "three", "four"}, l.Tail(0))
}

func TestLogService_RingKeepsLast(t *testing.T) {
	l, w, _ := newLogs(t, true)

	writeLines(t, w, 0, 2500)

	all := l.Tail(0)
	require.Len(t, all, 2000)
	assert.Equal(t, "line 500", all[0])
	assert.Equal(t, "line 2499", all[1999])

	assert.Equal(t, []string{"line 2497", "line 2498", "line 2499"}, l.Tail(3))
	assert.Len(t, l.Tail(5000), 2000)
}

func TestLogService_TailShort(t *testing.T) {
	l, w, _ := newLogs(t, true)

	assert.Empty(t, l.Tail(10))

	writeLines(t, w, 0, 3)
	assert.Equal(t, []string{"line 0", "line 1", "line 2"}, l.Tail(10))
}

func TestLogService_BurstIsOneBatch(t *testing.T) {
	l, w, e := newLogs(t, true)

	writeLines(t, w, 0, 50)
	menubar.FlushLogsForTest(l)
	menubar.FlushLogsForTest(l)

	evs := e.named(menubar.EventLogLines)
	require.Len(t, evs, 1)
	assert.Len(t, evs[0], 50)

	writeLines(t, w, 50, 52)
	menubar.FlushLogsForTest(l)

	evs = e.named(menubar.EventLogLines)
	require.Len(t, evs, 2)
	assert.Equal(t, []string{"line 50", "line 51"}, evs[1])
}

func TestLogService_HiddenSendsNothing(t *testing.T) {
	e := &fakeEmitter{}
	l, hooks := menubar.NewLogService(e)

	writeLines(t, hooks.Writer, 0, 5)
	menubar.FlushLogsForTest(l) // no visibility func yet

	var mu sync.Mutex

	visible := false

	hooks.SetVisible(func() bool {
		mu.Lock()
		defer mu.Unlock()

		return visible
	})

	writeLines(t, hooks.Writer, 5, 10)
	menubar.FlushLogsForTest(l)
	assert.Empty(t, e.named(menubar.EventLogLines))

	mu.Lock()
	visible = true
	mu.Unlock()

	menubar.FlushLogsForTest(l)
	assert.Empty(t, e.named(menubar.EventLogLines), "lines from while hidden come from Tail")

	writeLines(t, hooks.Writer, 10, 11)
	menubar.FlushLogsForTest(l)
	assert.Equal(t, []any{[]string{"line 10"}}, e.named(menubar.EventLogLines))
}

func TestLogService_Run(t *testing.T) {
	l, w, e := newLogs(t, true)

	stop := menubar.StartLogsForTest(l)
	defer stop()

	writeLines(t, w, 0, 1)

	assert.Eventually(t, func() bool { return len(e.named(menubar.EventLogLines)) == 1 }, 2*time.Second, 10*time.Millisecond)
}

func TestLogService_Concurrent(t *testing.T) {
	l, w, e := newLogs(t, true)

	var wg sync.WaitGroup

	for g := range 4 {
		wg.Go(func() {
			for i := range 500 {
				_, _ = io.WriteString(w, strconv.Itoa(g)+":"+strconv.Itoa(i)+"\n")
			}
		})
	}

	wg.Go(func() {
		for range 50 {
			menubar.FlushLogsForTest(l)
			_ = l.Tail(10)
		}
	})

	wg.Wait()
	menubar.FlushLogsForTest(l)

	n := 0
	for _, ev := range e.named(menubar.EventLogLines) {
		n += len(ev.([]string)) //nolint:forcetypeassert // fails the test either way
	}

	assert.Equal(t, 2000, n)
	assert.Len(t, l.Tail(0), 2000)
}
