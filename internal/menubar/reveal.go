//go:build darwin

package menubar

import (
	"context"
	"os/exec"
)

// RevealInFinder opens the macOS Finder with the given path selected.
// Returns nil if the launch was started (does not wait for completion).
func RevealInFinder(ctx context.Context, path string) error {
	return buildRevealCommand(ctx, path).Start()
}

// privacySettingsURL opens System Settings → Privacy & Security.
const privacySettingsURL = "x-apple.systempreferences:com.apple.preference.security?Privacy"

// OpenPrivacySettings opens System Settings → Privacy & Security. Returns
// nil if the launch was started (does not wait for completion).
func OpenPrivacySettings(ctx context.Context) error {
	return exec.CommandContext(ctx, "open", privacySettingsURL).Start()
}

func buildRevealCommand(ctx context.Context, path string) *exec.Cmd {
	return exec.CommandContext(ctx, "open", "-R", path)
}
