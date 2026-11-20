package menubar_test

import (
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/foomo/dockprox/internal/menubar"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// quiet is longer than the watcher's 300 ms debounce: no report within it
// means none is coming.
const quiet = 800 * time.Millisecond

type watchRecorder struct {
	changes chan string
	errs    chan error
}

// startWatcher runs a Watcher on path until the test ends.
func startWatcher(t *testing.T, path string) (*menubar.Watcher, watchRecorder) {
	t.Helper()

	r := watchRecorder{changes: make(chan string, 16), errs: make(chan error, 16)}

	w, err := menubar.NewWatcher(path,
		func(b []byte) { r.changes <- string(b) },
		func(err error) { r.errs <- err },
	)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() {
		defer close(done)

		w.Run(ctx)
	}()

	t.Cleanup(func() {
		cancel()
		<-done
	})

	// Let Run record the initial hash and the watch settle.
	time.Sleep(100 * time.Millisecond)

	return w, r
}

func (r watchRecorder) next(t *testing.T) string {
	t.Helper()

	select {
	case s := <-r.changes:
		return s
	case err := <-r.errs:
		t.Fatalf("watch error: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("no change reported")
	}

	return ""
}

func (r watchRecorder) none(t *testing.T) {
	t.Helper()

	select {
	case s := <-r.changes:
		t.Fatalf("unexpected change reported: %q", s)
	case err := <-r.errs:
		t.Fatalf("unexpected watch error: %v", err)
	case <-time.After(quiet):
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func TestWatcher_InitialContentNotReported(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeFile(t, path, "one")

	_, r := startWatcher(t, path)
	r.none(t)
}

func TestWatcher_InPlaceWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeFile(t, path, "one")

	_, r := startWatcher(t, path)

	writeFile(t, path, "two")
	assert.Equal(t, "two", r.next(t))
	r.none(t)
}

func TestWatcher_RenameOverKeepsWatching(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	writeFile(t, path, "one")

	_, r := startWatcher(t, path)

	for _, content := range []string{"two", "three"} {
		tmp := filepath.Join(dir, ".config.yaml.swp")
		writeFile(t, tmp, content)
		require.NoError(t, os.Rename(tmp, path))
		assert.Equal(t, content, r.next(t))
	}

	r.none(t)
}

func TestWatcher_BurstReportsOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeFile(t, path, "one")

	_, r := startWatcher(t, path)

	for _, content := range []string{"a", "b", "c"} {
		writeFile(t, path, content)
		time.Sleep(30 * time.Millisecond)
	}

	assert.Equal(t, "c", r.next(t))
	r.none(t)
}

func TestWatcher_IdenticalBytesNotReported(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeFile(t, path, "one")

	_, r := startWatcher(t, path)

	writeFile(t, path, "one")
	r.none(t)
}

func TestWatcher_SetHashSuppressesOwnWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeFile(t, path, "one")

	w, r := startWatcher(t, path)

	w.SetHash(sha256.Sum256([]byte("mine")))
	writeFile(t, path, "mine")
	r.none(t)
}

func TestWatcher_SymlinkedConfig(t *testing.T) {
	linkDir, targetDir := t.TempDir(), t.TempDir()
	target := filepath.Join(targetDir, "real.yaml")
	link := filepath.Join(linkDir, "config.yaml")

	writeFile(t, target, "one")
	require.NoError(t, os.Symlink(target, link))

	_, r := startWatcher(t, link)

	writeFile(t, target, "two")
	assert.Equal(t, "two", r.next(t))
}

func TestWatcher_DeletedFileReportsErrorAndRestoreReports(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeFile(t, path, "one")

	_, r := startWatcher(t, path)

	require.NoError(t, os.Remove(path))

	select {
	case err := <-r.errs:
		require.Error(t, err)
	case s := <-r.changes:
		t.Fatalf("change reported for a deleted file: %q", s)
	case <-time.After(3 * time.Second):
		t.Fatal("no error for a deleted file")
	}

	// Restoring the same content is reported, so the app can clear the
	// error it showed.
	writeFile(t, path, "one")
	assert.Equal(t, "one", r.next(t))
}
