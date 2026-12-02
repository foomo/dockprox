//go:build darwin

package menubar

// version is injected via -ldflags at build time (see Makefile build.menubar).
var version = "dev"

// Version returns the app's version.
func Version() string { return version }
