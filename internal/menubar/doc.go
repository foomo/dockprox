// Package menubar implements the macOS menu bar app that controls a
// dockprox proxy in-process.
package menubar

// The bindings generator needs no cgo with the server tag; CGO_ENABLED=0
// lets it run on Linux without GTK. Keep the version in step with go.mod.
//go:generate env CGO_ENABLED=0 go run github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0 generate bindings -f "-tags=safe,server" -ts -d frontend/bindings .
