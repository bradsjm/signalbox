package httpserver

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// uiHandler serves the built web app from ui. Existing files are served
// as they are, other paths get index.html so the client router handles
// them, and API and MCP paths that match no route stay 404 instead of
// returning HTML.
func uiHandler(ui fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// p holds the request path without query.
		p := r.URL.Path
		// Unknown API and MCP paths stay 404 for every method, as before the UI existed.
		if p == "/api" || strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/mcp/") {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		// name holds the cleaned path relative to the root of ui.
		name := strings.TrimPrefix(path.Clean(p), "/")
		if name != "" && name != "index.html" && fs.ValidPath(name) {
			// info reports whether name is a regular file; err reports a missing name.
			if info, err := fs.Stat(ui, name); err == nil && info.Mode().IsRegular() {
				if strings.HasPrefix(name, "assets/") {
					// Hashed asset names never change content, so browsers keep them.
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				http.ServeFileFS(w, r, ui, name)
				return
			}
		}
		// index holds the app entry page; err reports a missing build.
		index, err := fs.ReadFile(ui, "index.html")
		if err != nil {
			http.Error(w, `Web UI not built. Run "bun run build" in web/.`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(index)
	})
}
