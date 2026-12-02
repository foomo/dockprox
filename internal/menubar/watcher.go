package menubar

import (
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/pkg/errors"
)

// watchDebounce is how long the config must stay quiet after an event
// before it is read: editors save in bursts (truncate and write, or write a
// temp file and rename it over the original).
const watchDebounce = 300 * time.Millisecond

// Watcher reports changes to the config file. It watches the directory,
// not the file, so a save that renames a temp file over the config keeps
// the watch alive; for a symlinked config it watches both the symlink's
// directory and its target's. It reports only content that differs from
// what it last saw, so rewriting identical bytes, or a save the app made
// itself (see SetHash), does nothing.
type Watcher struct {
	path     string
	onChange func([]byte)
	onError  func(error)
	fsw      *fsnotify.Watcher

	mu      sync.Mutex
	dirs    map[string]bool
	names   map[string]bool
	hash    [32]byte
	hasHash bool
}

// NewWatcher returns a Watcher for the config at path. onChange gets the
// new content; onError gets a read failure, such as a deleted file. Both
// run on the Run goroutine.
func NewWatcher(path string, onChange func([]byte), onError func(error)) (*Watcher, error) {
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, errors.Wrap(err, "fsnotify")
	}

	abs, err := filepath.Abs(path)
	if err != nil {
		_ = fsw.Close()
		return nil, errors.Wrap(err, "config path")
	}

	w := &Watcher{
		path:     abs,
		onChange: onChange,
		onError:  onError,
		fsw:      fsw,
		dirs:     map[string]bool{},
		names:    map[string]bool{},
	}

	if err := w.track(); err != nil {
		_ = fsw.Close()
		return nil, err
	}

	return w, nil
}

// SetHash records sum as the content last seen, so a write of exactly that
// content is not reported. The app calls it before writing the file
// itself.
func (w *Watcher) SetHash(sum [32]byte) {
	w.mu.Lock()
	w.hash, w.hasHash = sum, true
	w.mu.Unlock()
}

// Run reads the file once and records its hash without reporting it, then
// reports changes until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	defer w.fsw.Close()

	if b, err := os.ReadFile(w.path); err == nil {
		w.SetHash(sha256.Sum256(b))
	} else {
		w.onError(errors.Wrap(err, "read config"))
	}

	timer := time.NewTimer(watchDebounce)
	timer.Stop()

	for {
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case ev, ok := <-w.fsw.Events:
			if !ok {
				return
			}

			if w.relevant(ev.Name) {
				timer.Reset(watchDebounce)
			}
		case err, ok := <-w.fsw.Errors:
			if !ok {
				return
			}

			w.onError(errors.Wrap(err, "watch config"))
		case <-timer.C:
			w.check()
		}
	}
}

// relevant reports whether an event for name concerns the config: the
// symlink itself or its target.
func (w *Watcher) relevant(name string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()

	return w.names[filepath.Base(name)]
}

// check re-resolves the symlink, reads the file and reports it when its
// content changed. A failure is reported and forgets the hash, so restoring
// the same content reports it again and clears the error.
func (w *Watcher) check() {
	if err := w.track(); err != nil {
		w.forget()
		w.onError(err)

		return
	}

	b, err := os.ReadFile(w.path)
	if err != nil {
		w.forget()
		w.onError(errors.Wrap(err, "read config"))

		return
	}

	sum := sha256.Sum256(b)

	w.mu.Lock()
	same := w.hasHash && sum == w.hash
	w.hash, w.hasHash = sum, true
	w.mu.Unlock()

	if !same {
		w.onChange(b)
	}
}

func (w *Watcher) forget() {
	w.mu.Lock()
	w.hasHash = false
	w.mu.Unlock()
}

// track watches the directory of the config path and, for a symlink, the
// directory of its current target, and records the base names that concern
// the config. A target that moved to another directory gets that directory
// added.
func (w *Watcher) track() error {
	paths := []string{w.path}

	if resolved, err := filepath.EvalSymlinks(w.path); err == nil {
		paths = append(paths, resolved)
	} else if !os.IsNotExist(err) {
		return errors.Wrap(err, "resolve config")
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	for _, p := range paths {
		w.names[filepath.Base(p)] = true

		dir := filepath.Dir(p)
		if w.dirs[dir] {
			continue
		}

		if err := w.fsw.Add(dir); err != nil {
			return errors.Wrapf(err, "watch %s", dir)
		}

		w.dirs[dir] = true
	}

	return nil
}
