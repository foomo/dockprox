package menubar

import (
	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/sshclient"
)

// menuStatus is the menu's status line, as the window's status card
// words it.
func menuStatus(st Status) string {
	switch st.State {
	case StateRunning:
		line := "dockprox · Running · " + st.ListenAddr
		if st.ConfigError != nil {
			return "⚠︎ " + line + " · changes not applied"
		}

		return line
	case StateStarting:
		return "dockprox · Starting…"
	case StateError:
		return "⚠︎ dockprox · Couldn't start"
	default:
		return "dockprox · Stopped"
	}
}

// upstreamRow decides how one ssh or openconnect upstream's row is
// presented ("<name> (<type>): <state>") and what a click does: connect
// when it is down, disconnect when it is up or connecting (which aborts the
// attempt, e.g. an MFA push nobody will approve).
//
//	○  disconnected            (click connects)
//	⊙  connecting              (click aborts)
//	☎︎  waiting on an approval  (click aborts)
//	⚠︎  last attempt failed or the connection dropped  (click connects)
//	◉  connected               (click disconnects)
func upstreamRow(us UpstreamStatus) (glyph, label string, connect bool) { //nolint:nonamedreturns // named for the doc comment's sake
	prefix := us.Name + " (" + us.Type + "): "

	switch us.ConnState {
	case sshclient.ConnConnected:
		return "◉", prefix + "connected", false
	case sshclient.ConnConnecting:
		if us.Type == config.UpstreamOpenConnect {
			// The VPN login waits on the user's MFA device.
			return "⊙", prefix + "connecting (approve on your device)", false
		}

		return "⊙", prefix + "connecting", false
	case sshclient.ConnAwaitingApproval:
		return "☎︎", prefix + "awaiting approval", false
	case sshclient.ConnDisconnected:
		return "⚠︎", prefix + "failed", true
	case sshclient.ConnUnknown:
	}

	return "○", prefix + "disconnected", true
}

// upstreamConnecting reports whether the proxy is running and any upstream
// is mid-connect, which makes the tray icon blink.
func upstreamConnecting(st Status) bool {
	if st.State != StateRunning {
		return false
	}

	for _, us := range st.Upstreams {
		if us.ConnState == sshclient.ConnConnecting || us.ConnState == sshclient.ConnAwaitingApproval {
			return true
		}
	}

	return false
}
