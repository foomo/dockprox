package menubar

import (
	"embed"
	"io/fs"
	"net/http"
)

// dist holds the built frontend; without a build it holds only the
// placeholder.
//
//go:embed all:frontend/dist
var dist embed.FS

// distFS returns the built frontend and whether it has an index.html.
func distFS() (fs.FS, bool) {
	sub, err := fs.Sub(dist, "frontend/dist")
	if err != nil {
		return nil, false
	}

	_, err = fs.Stat(sub, "index.html")

	return sub, err == nil
}

// placeholderHandler serves placeholder.html for every path, so a build
// without the frontend says how to fix it.
func placeholderHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		b, err := dist.ReadFile("frontend/dist/placeholder.html")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(b)
	})
}
