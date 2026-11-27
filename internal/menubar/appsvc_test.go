package menubar_test

import (
	"path/filepath"
	"testing"

	"github.com/foomo/dockprox/internal/menubar"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAppService_Appearance(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	on := false
	require.NoError(t, menubar.SaveSettings(path, menubar.Settings{Autoconnect: &on}))

	var applied []string

	svc := menubar.NewAppService(path, func(m string) { applied = append(applied, m) })

	got, err := svc.Appearance()
	require.NoError(t, err)
	assert.Equal(t, "system", got)

	require.NoError(t, svc.SetAppearance("dark"))
	require.Error(t, svc.SetAppearance("purple"))

	got, err = svc.Appearance()
	require.NoError(t, err)
	assert.Equal(t, "dark", got)
	assert.Equal(t, []string{"dark"}, applied)

	st, err := menubar.LoadSettings(path)
	require.NoError(t, err)
	assert.False(t, st.AutoconnectOn(), "other preferences are kept")
}
