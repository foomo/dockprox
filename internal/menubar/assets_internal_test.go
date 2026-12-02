package menubar

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlaceholderHandler(t *testing.T) {
	for _, path := range []string{"/", "/index.html", "/assets/app.js"} {
		rec := httptest.NewRecorder()
		placeholderHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))

		assert.Equal(t, http.StatusOK, rec.Code, path)
		assert.Contains(t, rec.Body.String(), "make build.frontend", path)
	}
}

func TestDistFS(t *testing.T) {
	sub, _ := distFS()
	require.NotNil(t, sub)

	_, err := sub.Open("placeholder.html")
	require.NoError(t, err)
}
