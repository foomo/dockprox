//go:build darwin

package menubar

import (
	"net/http"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/dock"
)

// AssetHandler serves the embedded frontend, or a placeholder page when the
// app was built without it.
func AssetHandler() http.Handler {
	if sub, ok := distFS(); ok {
		return application.AssetFileServerFS(sub)
	}

	return placeholderHandler()
}

// Window is the config window. It is created hidden once; closing it hides
// it and the app keeps running.
type Window struct {
	win     *application.WebviewWindow
	dock    *dock.DockService
	visible atomic.Bool
}

// NewWindow creates the hidden config window.
func NewWindow(app *application.App) *Window {
	w := &Window{dock: dock.New()}

	w.win = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:      "config",
		Title:     "Dockprox",
		Width:     960,
		Height:    680,
		MinWidth:  640,
		MinHeight: 420,
		Hidden:    true,
		URL:       "/",
		// A native settings window: the title bar is hidden and the traffic
		// lights sit over a translucent sidebar. The page leaves the
		// sidebar transparent and marks its top bar draggable.
		BackgroundType: application.BackgroundTypeTranslucent,
		Mac: application.MacWindow{
			Backdrop: application.MacBackdropTranslucent,
			TitleBar: application.MacTitleBarHiddenInset,
		},
	})

	w.win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		w.hide()
	})

	return w
}

// Show shows and focuses the window. The Dock icon shows while the window
// is visible, so the window can take focus and appears in Cmd-Tab. Safe to
// call on the UI thread: the work runs on a goroutine, because the Dock
// service and the window block on the main queue.
func (w *Window) Show() {
	w.visible.Store(true)

	go func() {
		w.dock.ShowAppIcon()
		w.win.Show()
		w.win.Focus()
		application.InvokeAsync(func() { _ = activateApp() })
	}()
}

// Visible reports whether the window is shown.
func (w *Window) Visible() bool {
	return w.visible.Load()
}

func (w *Window) hide() {
	w.visible.Store(false)

	go func() {
		w.win.Hide()
		w.dock.HideAppIcon()
	}()
}
