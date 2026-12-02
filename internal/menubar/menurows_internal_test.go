package menubar

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"testing"
	"time"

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
		{Status{State: StateRunning, ListenAddr: "127.0.0.1:8888"}, "Status: Running · 127.0.0.1:8888"},
		{
			Status{State: StateRunning, ListenAddr: "127.0.0.1:8888", ConfigError: errors.New("line 3")},
			"Status: Running · 127.0.0.1:8888 · ⚠︎ changes not applied",
		},
		{Status{State: StateStarting}, "Status: Starting…"},
		{Status{State: StateError, LastError: errors.New("boom")}, "Status: ⚠︎ Couldn't start"},
		{Status{State: StateStopped}, "Status: Stopped"},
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
		{UpstreamStatus{Name: "bastion", Type: "ssh"}, "○", "bastion (ssh)", true},
		{UpstreamStatus{Name: "bastion", Type: "ssh", ConnState: sshclient.ConnConnecting}, "⊙", "bastion (ssh)", false},
		{UpstreamStatus{Name: "bastion", Type: "ssh", ConnState: sshclient.ConnAwaitingApproval}, "☎︎", "bastion (ssh)", false},
		{UpstreamStatus{Name: "bastion", Type: "ssh", ConnState: sshclient.ConnDisconnected}, "⚠︎", "bastion (ssh)", true},
		{UpstreamStatus{Name: "vpn", Type: "openconnect", ConnState: sshclient.ConnConnected}, "◉", "vpn (openconnect)", false},
		{UpstreamStatus{Name: "vpn", Type: "openconnect", ConnState: sshclient.ConnConnecting}, "⊙", "vpn (openconnect)", false},
	} {
		t.Run(tc.wantGlyph+" "+tc.wantLabel, func(t *testing.T) {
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

func TestUpstreamNotes(t *testing.T) {
	up := func(name, typ string, s sshclient.ConnState, err error) UpstreamStatus {
		return UpstreamStatus{Name: name, Type: typ, Target: name + ".example.com", ConnState: s, Err: err}
	}

	for _, tc := range []struct {
		name      string
		prev, cur UpstreamStatus
		want      []string // kind, title
	}{
		{"vpn asks for approval", up("vpn", "openconnect", sshclient.ConnUnknown, nil), up("vpn", "openconnect", sshclient.ConnConnecting, nil), []string{noteProgress, "vpn is connecting"}},
		{"ssh connecting is quiet", up("b", "ssh", sshclient.ConnUnknown, nil), up("b", "ssh", sshclient.ConnConnecting, nil), nil},
		{"agent approval", up("b", "ssh", sshclient.ConnConnecting, nil), up("b", "ssh", sshclient.ConnAwaitingApproval, nil), []string{noteProgress, "b waits for approval"}},
		{"connected", up("b", "ssh", sshclient.ConnConnecting, nil), up("b", "ssh", sshclient.ConnConnected, nil), []string{noteResult, "b connected"}},
		{"dropped", up("vpn", "openconnect", sshclient.ConnConnected, nil), up("vpn", "openconnect", sshclient.ConnDisconnected, nil), []string{noteResult, "vpn disconnected"}},
		{"failed", up("b", "ssh", sshclient.ConnConnecting, nil), up("b", "ssh", sshclient.ConnDisconnected, errors.New("boom")), []string{noteFailure, "Couldn't connect b"}},
		{"disconnected by the user", up("b", "ssh", sshclient.ConnConnected, nil), up("b", "ssh", sshclient.ConnUnknown, nil), nil},
		{"unchanged", up("b", "ssh", sshclient.ConnConnected, nil), up("b", "ssh", sshclient.ConnConnected, nil), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			notes := upstreamNotes([]UpstreamStatus{tc.prev}, []UpstreamStatus{tc.cur})

			var got []string
			for _, n := range notes {
				got = append(got, n.kind, n.title)
			}

			if !slices.Equal(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}

	if n := upstreamNotes(nil, []UpstreamStatus{up("new", "ssh", sshclient.ConnConnected, nil)}); n != nil {
		t.Fatalf("a new upstream notified: %v", n)
	}
}

// addrInUse returns an address another listener holds and the error of
// a second listen on it.
func addrInUse(t *testing.T) (string, error) {
	t.Helper()

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = ln.Close() })

	_, err = (&net.ListenConfig{}).Listen(t.Context(), "tcp", ln.Addr().String())
	if err == nil {
		t.Fatal("second listen succeeded")
	}

	return ln.Addr().String(), err
}

func TestStatusNotes(t *testing.T) {
	now := time.Now()
	running := Status{State: StateRunning}
	inUseAddr, inUse := addrInUse(t)

	for _, tc := range []struct {
		name      string
		prev, cur Status
		want      []string // id, kind, title, body
	}{
		{
			"start failed on a taken port",
			Status{State: StateStarting},
			Status{State: StateError, LastError: fmt.Errorf("server: %w", inUse)},
			[]string{"dockprox-start", noteAlert, "Dockprox couldn't start", inUseAddr + " is already in use by another app."},
		},
		{
			"config not applied",
			running,
			Status{State: StateRunning, ConfigError: errors.New("load config: yaml: line 3\nmore")},
			[]string{"dockprox-config", noteAlert, "Changes in the config aren't applied", "load config: yaml: line 3"},
		},
		{"same config error again", Status{State: StateRunning, ConfigError: errors.New("x")}, Status{State: StateRunning, ConfigError: errors.New("x")}, nil},
		{
			"applied from the file",
			running,
			Status{State: StateRunning, LastApply: ApplyResult{At: now, Source: "watch", Summary: "1 route changed", Items: []ItemResult{{}}}},
			[]string{"dockprox-config", noteResult, "Config applied", "1 route changed · 1 failed"},
		},
		{"applied from the window", running, Status{State: StateRunning, LastApply: ApplyResult{At: now, Source: "window", Summary: "x"}}, nil},
		{
			"port taken",
			running,
			Status{State: StateRunning, Tunnels: []TunnelStatus{{Name: "127.0.0.1:5432", Err: inUse}}},
			[]string{"port-127.0.0.1:5432", noteAlert, "Couldn't listen on 127.0.0.1:5432", "The address is in use by another app."},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, n := range statusNotes(tc.prev, tc.cur) {
				got = append(got, n.id, n.kind, n.title, n.body)
			}

			if !slices.Equal(got, tc.want) {
				t.Fatalf("got %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestNoteSection(t *testing.T) {
	for id, want := range map[string]string{"upstream-vpn": "connections", "port-127.0.0.1:1080": "ports", "dockprox-start": "overview"} {
		if got := noteSection(id); got != want {
			t.Errorf("noteSection(%q) = %q, want %q", id, got, want)
		}
	}
}
