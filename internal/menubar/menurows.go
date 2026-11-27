package menubar

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/openconnect"
	"github.com/foomo/dockprox/pkg/sshclient"
)

// menuStatus is the menu's status line, as the window's status card
// words it.
func menuStatus(st Status) string {
	switch st.State {
	case StateRunning:
		line := "Status: Running · " + st.ListenAddr
		if st.ConfigError != nil {
			return line + " · ⚠︎ changes not applied"
		}

		return line
	case StateStarting:
		return "Status: Starting…"
	case StateError:
		return "Status: ⚠︎ Couldn't start"
	default:
		return "Status: Stopped"
	}
}

// upstreamRow decides how one ssh or openconnect upstream's row is
// presented ("<name> (<type>)", the glyph showing the state) and what a
// click does: connect
// when it is down, disconnect when it is up or connecting (which aborts the
// attempt, e.g. an MFA push nobody will approve).
//
//	○  disconnected            (click connects)
//	⊙  connecting              (click aborts)
//	☎︎  waiting on an approval  (click aborts)
//	⚠︎  last attempt failed or the connection dropped  (click connects)
//	◉  connected               (click disconnects)
func upstreamRow(us UpstreamStatus) (glyph, label string, connect bool) { //nolint:nonamedreturns // named for the doc comment's sake
	label = us.Name + " (" + us.Type + ")"

	switch us.ConnState {
	case sshclient.ConnConnected:
		return "◉", label, false
	case sshclient.ConnConnecting:
		return "⊙", label, false
	case sshclient.ConnAwaitingApproval:
		return "☎︎", label, false
	case sshclient.ConnDisconnected:
		return "⚠︎", label, true
	case sshclient.ConnUnknown:
	}

	return "○", label, true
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

// Kinds of note, which decide when the tray skips one.
const (
	// noteProgress asks the user for something: approve a login.
	noteProgress = "progress"
	// noteResult reports a change the window shows too: a connect, a
	// drop, a config applied from the file.
	noteResult = "result"
	// noteFailure reports a failed connect.
	noteFailure = "failure"
	// noteAlert reports something that needs a fix and that nothing else
	// pushes at the user: Dockprox not starting, a config not applied, a
	// local port not listening.
	noteAlert = "alert"
)

// Note id prefixes; noteSection maps them to the window section a click
// opens.
const (
	noteUpstream = "upstream-"
	notePort     = "port-"
	noteDockprox = "dockprox-"
)

// note is a notification. id keys what it is about, so a newer note
// replaces an older one.
type note struct {
	id, kind, title, body string
}

// noteSection is the window section a click on the note with id opens.
func noteSection(id string) string {
	switch {
	case strings.HasPrefix(id, noteUpstream):
		return "connections"
	case strings.HasPrefix(id, notePort):
		return "ports"
	default:
		return "overview"
	}
}

// statusNotes words what changed between two snapshots: Dockprox failing
// to start, a config applied from an edit outside the app or not applied
// at all, a local port that cannot listen, and each upstream's state (see
// upstreamNotes).
func statusNotes(prev, cur Status) []note {
	var notes []note

	if cur.State == StateError && prev.State != StateError && cur.LastError != nil {
		notes = append(notes, note{
			id: noteDockprox + "start", kind: noteAlert,
			title: "Dockprox couldn't start", body: startReason(cur.LastError),
		})
	}

	if cur.ConfigError != nil && cur.State != StateError && errText(cur.ConfigError) != errText(prev.ConfigError) {
		notes = append(notes, note{
			id: noteDockprox + "config", kind: noteAlert,
			title: "Changes in the config aren't applied", body: firstLine(cur.ConfigError.Error()),
		})
	}

	if a := cur.LastApply; a.Source == "watch" && !a.At.IsZero() && !a.At.Equal(prev.LastApply.At) {
		body := a.Summary
		if n := len(a.Items); n > 0 {
			body += fmt.Sprintf(" · %d failed", n)
		}

		notes = append(notes, note{id: noteDockprox + "config", kind: noteResult, title: "Config applied", body: body})
	}

	was := make(map[string]string, len(prev.Tunnels))
	for _, t := range prev.Tunnels {
		was[t.Name] = errText(t.Err)
	}

	for _, t := range cur.Tunnels {
		if t.Err == nil || errText(t.Err) == was[t.Name] {
			continue
		}

		body := firstLine(t.Err.Error())
		if strings.Contains(body, "address already in use") {
			body = "The address is in use by another app."
		}

		notes = append(notes, note{id: notePort + t.Name, kind: noteAlert, title: "Couldn't listen on " + t.Name, body: body})
	}

	return append(notes, upstreamNotes(prev.Upstreams, cur.Upstreams)...)
}

// bindRe finds the address of a failed listen.
var bindRe = regexp.MustCompile(`listen tcp (\S+): bind: address already in use`)

// startReason words why Dockprox did not start, as Overview does.
func startReason(err error) string {
	if m := bindRe.FindStringSubmatch(err.Error()); m != nil {
		return m[1] + " is already in use by another app."
	}

	if errors.Is(err, openconnect.ErrSudoers) {
		return "A VPN in tun mode needs the sudoers file. Install it in Dockprox."
	}

	if a, ok := failureAlert("start", err); ok {
		return firstLine(a.message)
	}

	return firstLine(err.Error())
}

func errText(err error) string {
	if err == nil {
		return ""
	}

	return err.Error()
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")

	return strings.TrimSpace(line)
}

// upstreamNotes words what changed between two snapshots' upstreams: the
// states the menu rows show only as a glyph. An upstream that is new in
// cur, or that the user disconnected (back to ConnUnknown), gets none.
func upstreamNotes(prev, cur []UpstreamStatus) []note {
	was := make(map[string]sshclient.ConnState, len(prev))
	for _, u := range prev {
		was[u.Name] = u.ConnState
	}

	var notes []note

	for _, u := range cur {
		old, ok := was[u.Name]
		if !ok || old == u.ConnState {
			continue
		}

		n := note{id: noteUpstream + u.Name}

		switch u.ConnState {
		case sshclient.ConnConnected:
			n.kind, n.title, n.body = noteResult, u.Name+" connected", u.Target
		case sshclient.ConnConnecting:
			if u.Type != config.UpstreamOpenConnect {
				continue
			}

			n.kind, n.title, n.body = noteProgress, u.Name+" is connecting", "Approve the login on your device."
		case sshclient.ConnAwaitingApproval:
			n.kind, n.title, n.body = noteProgress, u.Name+" waits for approval", "Approve the SSH key request in 1Password."
		case sshclient.ConnDisconnected:
			if u.Err == nil {
				n.kind, n.title, n.body = noteResult, u.Name+" disconnected", "The connection dropped."

				break
			}

			a, show := failureAlert("connect "+u.Name, u.Err)
			if !show {
				continue
			}

			n.kind, n.title, n.body = noteFailure, a.title, a.message
		case sshclient.ConnUnknown:
			continue
		}

		notes = append(notes, n)
	}

	return notes
}
