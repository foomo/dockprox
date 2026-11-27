package menubar

import (
	"context"
)

// control is the part of ProxyController the window operates.
type control interface {
	Start() error
	Stop() error
	ConnectUpstream(name string) error
	DisconnectUpstream(name string) error
	StartTunnel(name string) error
	StopTunnel(name string) error
	Snapshot() Status
}

// ControlService is the window's access to the controller's operations,
// the ones the menu offers. The status event reports their outcome.
type ControlService struct {
	ctrl control
}

// NewControlService returns the service for ctrl.
func NewControlService(ctrl control) *ControlService {
	return &ControlService{ctrl: ctrl}
}

// Start starts the proxy; see ProxyController.Start.
func (s *ControlService) Start() error { return s.ctrl.Start() }

// Stop stops the proxy; see ProxyController.Stop.
func (s *ControlService) Stop() error { return s.ctrl.Stop() }

// ConnectUpstream opens the named connection in the background; see
// ProxyController.ConnectUpstream.
func (s *ControlService) ConnectUpstream(name string) error { return s.ctrl.ConnectUpstream(name) }

// DisconnectUpstream closes the named connection and keeps it closed; see
// ProxyController.DisconnectUpstream.
func (s *ControlService) DisconnectUpstream(name string) error {
	return s.ctrl.DisconnectUpstream(name)
}

// StartTunnel starts the listener keyed by its listen address; see
// ProxyController.StartTunnel.
func (s *ControlService) StartTunnel(name string) error { return s.ctrl.StartTunnel(name) }

// StopTunnel stops the listener keyed by its listen address; see
// ProxyController.StopTunnel.
func (s *ControlService) StopTunnel(name string) error { return s.ctrl.StopTunnel(name) }

// ProbeForwards reports which of the running config's forwards accept a
// TCP connection, keyed by upstream name; empty while stopped.
func (s *ControlService) ProbeForwards(ctx context.Context) map[string]bool {
	return ProbeForwards(ctx, s.ctrl.Snapshot().Forwards)
}
