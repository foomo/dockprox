//go:build !darwin

package ifstat

// Read returns ErrUnsupported.
func Read(string) (Counters, error) { return Counters{}, ErrUnsupported }
