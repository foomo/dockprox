package upstream

// ViaError is a failure of the via upstream Name while it was brought up
// for an ssh upstream that reaches its bastion through it.
type ViaError struct {
	Name string
	Err  error
}

// Error returns "via <Name>: <Err>".
func (e *ViaError) Error() string { return "via " + e.Name + ": " + e.Err.Error() }

// Unwrap returns Err.
func (e *ViaError) Unwrap() error { return e.Err }
