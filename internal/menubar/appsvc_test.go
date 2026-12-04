package menubar_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/foomo/dockprox/internal/menubar"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeAuto struct{ on, traffic bool }

func (f *fakeAuto) Autoconnect() bool      { return f.on }
func (f *fakeAuto) SetAutoconnect(on bool) { f.on = on }
func (f *fakeAuto) TrafficOn() bool        { return f.traffic }
func (f *fakeAuto) SetTraffic(on bool)     { f.traffic = on }

func newAppSvc(t *testing.T) (*menubar.AppService, string, *fakeAuto, *[]string) {
	t.Helper()

	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	sudoers := filepath.Join(dir, "sudoers")
	auto := &fakeAuto{on: true, traffic: true}
	login := false

	var calls []string

	svc := menubar.NewAppService(path, auto, menubar.AppHooks{
		Version:      "v1.2.3",
		LogPath:      filepath.Join(dir, "dockprox.log"),
		SudoersPath:  sudoers,
		Appearance:   func(m string) { calls = append(calls, "appearance "+m) },
		LoginItem:    func() (bool, error) { return login, nil },
		SetLoginItem: func(on bool) error { login = on; return nil },
		Reveal:       func(p string) error { calls = append(calls, "reveal "+filepath.Base(p)); return nil },
		InstallSudoers: func(context.Context) error {
			calls = append(calls, "install")
			return os.WriteFile(sudoers, nil, 0o600)
		},
		OpenPrivacySettings: func() error { calls = append(calls, "privacy"); return nil },
		FullDiskAccess:      func() bool { return true },
	})

	return svc, path, auto, &calls
}

func TestAppService_Prefs(t *testing.T) {
	svc, path, auto, calls := newAppSvc(t)

	p, err := svc.Prefs()
	require.NoError(t, err)
	assert.Equal(t, "v1.2.3", p.Version)
	assert.Equal(t, "system", p.Appearance)
	assert.True(t, p.Autoconnect)
	assert.True(t, p.Traffic)
	assert.False(t, p.StartAtLogin)
	assert.False(t, p.SudoersInstalled)
	assert.True(t, p.FullDiskAccess)

	require.NoError(t, svc.SetAppearance("dark"))
	require.Error(t, svc.SetAppearance("purple"))
	require.NoError(t, svc.SetAutoconnect(false))
	require.NoError(t, svc.SetTraffic(false))
	require.NoError(t, svc.SetStartAtLogin(true))
	require.NoError(t, svc.InstallSudoers(t.Context()))
	require.NoError(t, svc.RevealLog())
	require.NoError(t, svc.RevealSudoers())
	require.NoError(t, svc.OpenPrivacySettings())

	p, err = svc.Prefs()
	require.NoError(t, err)
	assert.Equal(t, "dark", p.Appearance)
	assert.False(t, p.Autoconnect)
	assert.False(t, auto.on)
	assert.False(t, p.Traffic)
	assert.False(t, auto.traffic)
	assert.True(t, p.StartAtLogin)
	assert.True(t, p.SudoersInstalled)
	assert.Equal(t, []string{"appearance dark", "install", "reveal dockprox.log", "reveal sudoers", "privacy"}, *calls)

	st, err := menubar.LoadSettings(path)
	require.NoError(t, err)
	assert.Equal(t, "dark", st.Appearance, "both preferences are kept")
	assert.False(t, st.AutoconnectOn())
	assert.False(t, st.TrafficOn())
}
