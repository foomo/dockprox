package menubar

import (
	"context"
	"os"
	"slices"

	"github.com/pkg/errors"
)

// AppHooks are the platform parts of an AppService; main sets them.
type AppHooks struct {
	// Version is the app's version.
	Version string
	// LogPath is the log file Settings reveals.
	LogPath string
	// SudoersPath is tun mode's sudoers drop-in.
	SudoersPath string
	// Appearance makes an appearance mode take effect.
	Appearance func(mode string)
	// LoginItem reports whether the app starts at login; SetLoginItem
	// changes it.
	LoginItem    func() (bool, error)
	SetLoginItem func(on bool) error
	// Reveal shows a file in Finder.
	Reveal func(path string) error
	// InstallSudoers installs the sudoers drop-in, asking for an
	// administrator password.
	InstallSudoers func(ctx context.Context) error
	// ConfigPath is the config file Settings reveals.
	ConfigPath string
	// LaunchChrome opens the isolated Chrome that uses the proxy.
	LaunchChrome func(ctx context.Context) error
	// OpenPrivacySettings opens System Settings → Privacy & Security →
	// Full Disk Access.
	OpenPrivacySettings func() error
	// FullDiskAccess reports whether the app has Full Disk Access.
	FullDiskAccess func() bool
}

// autoconnecter is the part of ProxyController an AppService uses.
type autoconnecter interface {
	Autoconnect() bool
	SetAutoconnect(on bool)
	TrafficOn() bool
	SetTraffic(on bool)
}

// AppPrefs are the app's preferences as Settings shows them.
type AppPrefs struct {
	Version     string `json:"version"`
	Appearance  string `json:"appearance"`
	Autoconnect bool   `json:"autoconnect"`
	// Traffic is set while the map's traffic is counted.
	Traffic      bool   `json:"traffic"`
	StartAtLogin bool   `json:"startAtLogin"`
	LogPath      string `json:"logPath"`
	SudoersPath  string `json:"sudoersPath"`
	// SudoersInstalled is set when the sudoers drop-in exists.
	SudoersInstalled bool `json:"sudoersInstalled"`
	// FullDiskAccess is set when macOS grants the app Full Disk Access,
	// which lets it read 1Password's data (op://, the SSH agent).
	FullDiskAccess bool `json:"fullDiskAccess"`
}

// AppService is the window's access to the app's own preferences, which
// live in the settings file, not in the config, and to app actions.
type AppService struct {
	path  string
	ctrl  autoconnecter
	hooks AppHooks
}

// NewAppService returns the service for the settings file at path.
func NewAppService(path string, ctrl autoconnecter, hooks AppHooks) *AppService {
	return &AppService{path: path, ctrl: ctrl, hooks: hooks}
}

// Prefs returns the preferences.
func (s *AppService) Prefs() (AppPrefs, error) {
	st, err := LoadSettings(s.path)

	p := AppPrefs{
		Version:     s.hooks.Version,
		Appearance:  st.AppearanceMode(),
		Autoconnect: s.ctrl.Autoconnect(),
		Traffic:     s.ctrl.TrafficOn(),
		LogPath:     s.hooks.LogPath,
		SudoersPath: s.hooks.SudoersPath,
	}

	if s.hooks.SudoersPath != "" {
		_, statErr := os.Stat(s.hooks.SudoersPath)
		p.SudoersInstalled = statErr == nil
	}

	if s.hooks.FullDiskAccess != nil {
		p.FullDiskAccess = s.hooks.FullDiskAccess()
	}

	if s.hooks.LoginItem != nil {
		on, lerr := s.hooks.LoginItem()
		p.StartAtLogin = on

		if err == nil {
			err = lerr
		}
	}

	return p, err
}

// SetAppearance saves and applies mode: "system", "light" or "dark".
func (s *AppService) SetAppearance(mode string) error {
	if !slices.Contains([]string{AppearanceSystem, AppearanceLight, AppearanceDark}, mode) {
		return errors.Errorf("appearance %q: want system, light or dark", mode)
	}

	if err := UpdateSettings(s.path, func(st *Settings) { st.Appearance = mode }); err != nil {
		return err
	}

	if s.hooks.Appearance != nil {
		s.hooks.Appearance(mode)
	}

	return nil
}

// SetAutoconnect saves and applies whether connections open on demand.
func (s *AppService) SetAutoconnect(on bool) error {
	if err := UpdateSettings(s.path, func(st *Settings) { st.Autoconnect = &on }); err != nil {
		return err
	}

	s.ctrl.SetAutoconnect(on)

	return nil
}

// SetTraffic saves and applies whether the map's traffic is counted.
func (s *AppService) SetTraffic(on bool) error {
	if err := UpdateSettings(s.path, func(st *Settings) { st.Traffic = &on }); err != nil {
		return err
	}

	s.ctrl.SetTraffic(on)

	return nil
}

// SetStartAtLogin adds or removes the app as a login item.
func (s *AppService) SetStartAtLogin(on bool) error {
	if s.hooks.SetLoginItem == nil {
		return errors.New("start at login is not available")
	}

	return s.hooks.SetLoginItem(on)
}

// RevealLog shows the log file in Finder.
func (s *AppService) RevealLog() error { return s.reveal(s.hooks.LogPath) }

// RevealConfig shows the config file in Finder.
func (s *AppService) RevealConfig() error { return s.reveal(s.hooks.ConfigPath) }

// LaunchChrome opens an isolated Chrome profile that uses the proxy.
func (s *AppService) LaunchChrome(ctx context.Context) error {
	if s.hooks.LaunchChrome == nil {
		return errors.New("Chrome is not available")
	}

	return s.hooks.LaunchChrome(ctx)
}

// RevealSudoers shows the sudoers drop-in in Finder.
func (s *AppService) RevealSudoers() error { return s.reveal(s.hooks.SudoersPath) }

// InstallSudoers installs tun mode's sudoers drop-in; macOS asks for an
// administrator password.
func (s *AppService) InstallSudoers(ctx context.Context) error {
	if s.hooks.InstallSudoers == nil {
		return errors.New("installing the sudoers file is not available")
	}

	return s.hooks.InstallSudoers(ctx)
}

// OpenPrivacySettings opens System Settings → Privacy & Security, where
// the app is allowed data from other apps such as 1Password.
func (s *AppService) OpenPrivacySettings() error {
	if s.hooks.OpenPrivacySettings == nil {
		return errors.New("opening System Settings is not available")
	}

	return s.hooks.OpenPrivacySettings()
}

func (s *AppService) reveal(path string) error {
	if s.hooks.Reveal == nil || path == "" {
		return errors.New("reveal is not available")
	}

	return s.hooks.Reveal(path)
}
