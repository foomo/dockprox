package menubar

import (
	"sync"
)

// EventWake carries the wake time (RFC 3339) after the Mac woke from
// sleep: connection states may be stale until the next keepalive.
const EventWake = "system:wake"

// EventCheckHost asks the window to focus Check a host.
const EventCheckHost = "window:check"

// EventNavigate asks the window to open a section, such as "connections".
const EventNavigate = "window:navigate"

// emitter sends an event to the window.
type emitter interface {
	Emit(name string, data ...any)
}

// Emitter sends events to the window once the app exists. It is not a
// service: the services take it before the app is created, and main binds
// it to the app's event manager afterwards.
type Emitter struct {
	mu   sync.Mutex
	emit func(name string, data ...any) bool
}

// NewEmitter returns an Emitter that drops events until Bind.
func NewEmitter() *Emitter {
	return &Emitter{}
}

// Bind connects the Emitter to emit, such as app.Event.Emit.
func (e *Emitter) Bind(emit func(name string, data ...any) bool) {
	e.mu.Lock()
	e.emit = emit
	e.mu.Unlock()
}

// Emit sends an event, or drops it before Bind.
func (e *Emitter) Emit(name string, data ...any) {
	e.mu.Lock()
	emit := e.emit
	e.mu.Unlock()

	if emit != nil {
		emit(name, data...)
	}
}
