package menubar

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

// alertMaxLen caps the raw error text an alert shows; the log has all of it.
const alertMaxLen = 400

// secretRefRe finds the op:// or keychain:// reference an error names.
var secretRefRe = regexp.MustCompile(`\b(?:op|keychain)://[^\s:"']+`)

// alert is the dialog for a failed menu action.
type alert struct {
	// title names the action: "Couldn't connect vpn".
	title string
	// message says what went wrong in the window's words.
	message string
	// privacy is set when System Settings → Privacy & Security has the fix.
	privacy bool
}

// failureAlert words the alert for a menu action ("connect vpn",
// "restart") that failed. It reports false for failures the user caused
// (a cancel, a connection held down), which need no alert.
func failureAlert(action string, err error) (alert, bool) {
	if err == nil || errors.Is(err, context.Canceled) {
		return alert{}, false
	}

	f := Classify(err)
	title := "Couldn't " + action

	var message string

	switch f.Kind {
	case FailPathDown:
		return alert{}, false
	case FailAppDataBlocked:
		message = "macOS keeps Dockprox from 1Password's data. Give Dockprox Full Disk Access in " +
			"System Settings → Privacy & Security, then quit and reopen it."
		if strings.Contains(f.Detail, "op://") {
			message += " If it has access, turn on 1Password → Settings → Developer → Integrate with 1Password CLI."
		}

		return alert{title, message, true}, true
	case FailSecret:
		ref := secretRefRe.FindString(f.Detail)
		if ref == "" {
			return alert{title, "Dockprox couldn't read a secret.", false}, true
		}

		message = "Dockprox couldn't read " + ref + "."
		if strings.HasPrefix(ref, "op:") {
			message += " Is 1Password unlocked?"
		}

		return alert{title, message, false}, true
	}

	message = f.Detail
	if len(message) > alertMaxLen {
		cut := alertMaxLen
		for cut > 0 && !utf8.RuneStart(message[cut]) {
			cut--
		}

		message = message[:cut] + "…"
	}

	return alert{title, message, false}, true
}
