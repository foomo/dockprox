package menubar

import (
	"testing"

	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/sshclient"
	"github.com/stretchr/testify/assert"
)

func TestCurrentHop(t *testing.T) {
	hops := []hop{{"vpn", config.UpstreamOpenConnect}, {"bastion", config.UpstreamSSH}}

	status := func(vpn, bastion sshclient.ConnState) Status {
		return Status{Upstreams: []UpstreamStatus{{Name: "vpn", ConnState: vpn}, {Name: "bastion", ConnState: bastion}}}
	}

	tests := []struct {
		name               string
		st                 Status
		hop                string
		approval, isPaused bool
	}{
		{"nothing up", status(sshclient.ConnUnknown, sshclient.ConnUnknown), "vpn", false, false},
		{"vpn connecting counts as approval time", status(sshclient.ConnConnecting, sshclient.ConnUnknown), "vpn", false, true},
		{"bastion connecting", status(sshclient.ConnConnected, sshclient.ConnConnecting), "bastion", false, false},
		{"bastion awaiting approval", status(sshclient.ConnConnected, sshclient.ConnAwaitingApproval), "bastion", true, true},
		{"all up: reaching the target", status(sshclient.ConnConnected, sshclient.ConnConnected), "", false, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name, approval, paused := current(tt.st, hops)
			assert.Equal(t, tt.hop, name)
			assert.Equal(t, tt.approval, approval)
			assert.Equal(t, tt.isPaused, paused)
		})
	}
}

func TestChain(t *testing.T) {
	cfg := &config.Config{Upstreams: map[string]config.Upstream{
		"vpn":     {Type: config.UpstreamOpenConnect},
		"socks":   {Type: config.UpstreamSocks5},
		"bastion": {Type: config.UpstreamSSH, Via: "vpn"},
		"inner":   {Type: config.UpstreamSSH, Via: "socks"},
	}}

	assert.Equal(t, []hop{{"vpn", config.UpstreamOpenConnect}, {"bastion", config.UpstreamSSH}}, chain(cfg, "bastion"))
	assert.Equal(t, []hop{{"inner", config.UpstreamSSH}}, chain(cfg, "inner"))
	assert.Empty(t, chain(cfg, "socks"))
	assert.Empty(t, chain(cfg, "direct"))
}
