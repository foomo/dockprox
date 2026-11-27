//go:build darwin

package menubar

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
)

// RevealInFinder opens the macOS Finder with the given path selected.
// Returns nil if the launch was started (does not wait for completion).
func RevealInFinder(ctx context.Context, path string) error {
	return buildRevealCommand(ctx, path).Start()
}

// privacySettingsURL opens System Settings → Privacy & Security → Full
// Disk Access.
const privacySettingsURL = "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles"

// OpenPrivacySettings opens System Settings → Privacy & Security → Full
// Disk Access. Returns nil if the launch was started (does not wait for
// completion).
func OpenPrivacySettings(ctx context.Context) error {
	return exec.CommandContext(ctx, "open", privacySettingsURL).Start()
}

// HasFullDiskAccess reports whether macOS grants the app Full Disk Access.
// The user's TCC database opens only with it. Full Disk Access is what
// lets an ad-hoc signed Dockprox read 1Password's data: macOS does not
// keep the narrower "data from other apps" grant for such a signature.
func HasFullDiskAccess() bool {
	f, err := os.Open(filepath.Join(homeDir(), "Library", "Application Support", "com.apple.TCC", "TCC.db"))
	if err != nil {
		return false
	}

	_ = f.Close()

	return true
}

// releasesURL is the GitHub releases page for this project.
const releasesURL = "https://github.com/foomo/dockprox/releases"

// openReleases opens the GitHub releases page in the default browser.
// Returns nil if the launch was started (does not wait for completion).
func openReleases() error {
	return exec.CommandContext(context.Background(), "open", releasesURL).Start()
}

func buildRevealCommand(ctx context.Context, path string) *exec.Cmd {
	return exec.CommandContext(ctx, "open", "-R", path)
}
