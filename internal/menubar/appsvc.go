package menubar

import (
	"slices"

	"github.com/pkg/errors"
)

// AppService is the window's access to the app's own preferences, which
// live in the settings file, not in the config.
type AppService struct {
	path  string
	apply func(mode string)
}

// NewAppService returns the service for the settings file at path. apply
// makes an appearance mode take effect.
func NewAppService(path string, apply func(mode string)) *AppService {
	return &AppService{path: path, apply: apply}
}

// Appearance returns "system", "light" or "dark".
func (s *AppService) Appearance() (string, error) {
	st, err := LoadSettings(s.path)

	return st.AppearanceMode(), err
}

// SetAppearance saves and applies mode: "system", "light" or "dark".
func (s *AppService) SetAppearance(mode string) error {
	if !slices.Contains([]string{AppearanceSystem, AppearanceLight, AppearanceDark}, mode) {
		return errors.Errorf("appearance %q: want system, light or dark", mode)
	}

	if err := UpdateSettings(s.path, func(st *Settings) { st.Appearance = mode }); err != nil {
		return err
	}

	s.apply(mode)

	return nil
}
