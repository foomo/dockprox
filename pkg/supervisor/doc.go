// Package supervisor computes what a config change affects and holds the
// runtime state that can be swapped without a restart: the routing
// snapshot (Routes) and the upstream dialers (Pool).
//
// Diff compares two configs and returns a Plan. Pool builds the dialers a
// plan adds or replaces, and installs them in one step. Routes answers
// "which dialer for this host" from an atomically swapped snapshot of the
// matcher and the dialers, so servers see a new config on their next
// request.
//
// The package starts no goroutines and binds no sockets; callers own the
// lifecycle of servers and listeners.
package supervisor
