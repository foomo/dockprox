package ifstat

import "errors"

// ErrUnsupported is returned by Read where counters cannot be read.
var ErrUnsupported = errors.New("ifstat: unsupported on this platform")

// Counters are an interface's byte totals since it came up.
type Counters struct {
	// In is the bytes received, Out the bytes sent.
	In  uint64
	Out uint64
}
