package menubar

import (
	"errors"
	"testing"

	"github.com/foomo/dockprox/pkg/sshclient"
)

var allConnStates = []sshclient.ConnState{
	sshclient.ConnUnknown,
	sshclient.ConnConnected,
	sshclient.ConnDisconnected,
	sshclient.ConnConnecting,
	sshclient.ConnAwaitingApproval,
}

func TestMenuStatus(t *testing.T) {
	for _, tc := range []struct {
		st   Status
		want string
	}{
		{Status{State: StateRunning, ListenAddr: "127.0.0.1:8888"}, "dockprox · Running · 127.0.0.1:8888"},
		{
			Status{State: StateRunning, ListenAddr: "127.0.0.1:8888", ConfigError: errors.New("line 3")},
			"⚠︎ dockprox · Running · 127.0.0.1:8888 · changes not applied",
		},
		{Status{State: StateStarting}, "dockprox · Starting…"},
		{Status{State: StateError, LastError: errors.New("boom")}, "⚠︎ dockprox · Couldn't start"},
		{Status{State: StateStopped}, "dockprox · Stopped"},
	} {
		if got := menuStatus(tc.st); got != tc.want {
			t.Errorf("menuStatus(%v) = %q, want %q", tc.st.State, got, tc.want)
		}
	}
}

func TestUpstreamRow(t *testing.T) {
	for _, tc := range []struct {
		status      UpstreamStatus
		wantGlyph   string
		wantLabel   string
		wantConnect bool
	}{
		{UpstreamStatus{Name: "bastion", Type: "ssh"}, "○", "bastion (ssh): disconnected", true},
		{UpstreamStatus{Name: "bastion", Type: "ssh", ConnState: sshclient.ConnConnecting}, "⊙", "bastion (ssh): connecting", false},
		{UpstreamStatus{Name: "bastion", Type: "ssh", ConnState: sshclient.ConnAwaitingApproval}, "☎︎", "bastion (ssh): awaiting approval", false},
		{UpstreamStatus{Name: "bastion", Type: "ssh", ConnState: sshclient.ConnDisconnected}, "⚠︎", "bastion (ssh): failed", true},
		{UpstreamStatus{Name: "vpn", Type: "openconnect", ConnState: sshclient.ConnConnected}, "◉", "vpn (openconnect): connected", false},
		{UpstreamStatus{Name: "vpn", Type: "openconnect", ConnState: sshclient.ConnConnecting}, "⊙", "vpn (openconnect): connecting (approve on your device)", false},
	} {
		t.Run(tc.wantLabel, func(t *testing.T) {
			glyph, label, connect := upstreamRow(tc.status)
			if glyph != tc.wantGlyph || label != tc.wantLabel || connect != tc.wantConnect {
				t.Fatalf("upstreamRow = %q, %q, %v; want %q, %q, %v",
					glyph, label, connect, tc.wantGlyph, tc.wantLabel, tc.wantConnect)
			}
		})
	}
}

// TestUpstreamRow_GlyphAgreesWithAction pins that only a row reading down
// (○, ⚠︎) connects on click, for every state.
func TestUpstreamRow_GlyphAgreesWithAction(t *testing.T) {
	for _, s := range allConnStates {
		glyph, _, connect := upstreamRow(UpstreamStatus{Name: "x", Type: "ssh", ConnState: s})

		down := glyph == "○" || glyph == "⚠︎"
		if down != connect {
			t.Fatalf("state %s: glyph %q but connect=%v", s, glyph, connect)
		}
	}
}

func TestUpstreamConnecting(t *testing.T) {
	up := func(cs ...sshclient.ConnState) []UpstreamStatus {
		out := make([]UpstreamStatus, 0, len(cs))
		for _, c := range cs {
			out = append(out, UpstreamStatus{Name: "u", ConnState: c})
		}

		return out
	}

	for _, tc := range []struct {
		name   string
		status Status
		want   bool
	}{
		{"no upstreams", Status{State: StateRunning}, false},
		{"connected only", Status{State: StateRunning, Upstreams: up(sshclient.ConnConnected, sshclient.ConnUnknown)}, false},
		{"one connecting", Status{State: StateRunning, Upstreams: up(sshclient.ConnConnected, sshclient.ConnConnecting)}, true},
		{"awaiting approval", Status{State: StateRunning, Upstreams: up(sshclient.ConnAwaitingApproval)}, true},
		{"connecting but stopped", Status{State: StateStopped, Upstreams: up(sshclient.ConnConnecting)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := upstreamConnecting(tc.status); got != tc.want {
				t.Errorf("upstreamConnecting() = %v, want %v", got, tc.want)
			}
		})
	}
}
