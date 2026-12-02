package menubar

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/foomo/dockprox/pkg/openconnect"
	"github.com/foomo/dockprox/pkg/secret"
)

func TestFailureAlert(t *testing.T) {
	blocked := fmt.Errorf("password: %w", &secret.Error{
		Ref: "op://Employee/x/password", Err: errors.New("could not read secret: error initializing client: You are not currently signed in"),
	})

	for _, tc := range []struct {
		name    string
		err     error
		ok      bool
		privacy bool
		want    string
	}{
		{"nil", nil, false, false, ""},
		{"cancel", fmt.Errorf("start: %w", context.Canceled), false, false, ""},
		{"held down", openconnect.ErrDisconnected, false, false, ""},
		{"app data", blocked, true, true, "Full Disk Access"},
		{"secret", fmt.Errorf("password: %w", &secret.Error{Ref: "op://Employee/x/password", Err: errors.New("item not found")}), true, false, "couldn't read op://Employee/x/password. Is 1Password unlocked?"},
		{"other", errors.New("boom"), true, false, "boom"},
		{"long", errors.New(strings.Repeat("x", alertMaxLen+10)), true, false, "…"},
		{"long multi-byte", errors.New(strings.Repeat("x", alertMaxLen-1) + "→" + strings.Repeat("x", 10)), true, false, "…"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, ok := failureAlert("connect vpn", tc.err)
			if ok != tc.ok || a.privacy != tc.privacy || !strings.Contains(a.message, tc.want) || !utf8.ValidString(a.message) {
				t.Fatalf("got %+v ok=%v", a, ok)
			}

			if ok && a.title != "Couldn't connect vpn" {
				t.Fatalf("title %q", a.title)
			}
		})
	}
}
