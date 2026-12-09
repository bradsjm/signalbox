package httpserver

import (
	"bytes"
	"compress/gzip"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

// compressibleExts lists the file extensions of text-like UI files that
// the handler gzips; fonts, images, and other binaries are already dense.
var compressibleExts = map[string]bool{
	".js": true, ".css": true, ".html": true, ".svg": true, ".json": true,
	".txt": true, ".map": true, ".webmanifest": true,
}

// uiFile holds the gzip variant of one embedded file. The embedded files
// never change while the process runs, so it is computed once.
type uiFile struct {
	// once guards the one-time compression.
	once sync.Once
	// gz holds the compressed bytes; it is nil when compression does not make the file smaller.
	gz []byte
	// modTime is the modification time of the original file.
	modTime time.Time
	// contentType is the media type of the original file name.
	contentType string
}

// gzipCache compresses embedded files lazily, once each. It compresses
// on first request because a typical session never asks for most files
// (source maps, unused chunks), so a startup pass would spend CPU and
// memory on them.
type gzipCache struct {
	// ui is the embedded web app.
	ui fs.FS
	// mu guards files.
	mu sync.Mutex
	// files maps a file name to its entry; only names of existing files are added.
	files map[string]*uiFile
}

// get returns the gzip entry for name, or nil when the variant is not
// usable: name is not compressible, cannot be read, or does not shrink.
func (c *gzipCache) get(name string) *uiFile {
	if !isCompressible(name) {
		return nil
	}
	c.mu.Lock()
	// f is the entry of name, created on first use.
	f := c.files[name]
	if f == nil {
		f = &uiFile{}
		c.files[name] = f
	}
	c.mu.Unlock()
	f.once.Do(func() {
		// raw holds the original bytes; info holds their modification time.
		raw, err := fs.ReadFile(c.ui, name)
		if err != nil {
			return
		}
		if info, err := fs.Stat(c.ui, name); err == nil {
			f.modTime = info.ModTime()
		}
		// buf receives the compressed stream.
		var buf bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		if _, err := zw.Write(raw); err != nil || zw.Close() != nil || buf.Len() >= len(raw) {
			return
		}
		f.gz = buf.Bytes()
		f.contentType = mime.TypeByExtension(path.Ext(name))
		if f.contentType == "" {
			f.contentType = "application/octet-stream"
		}
	})
	if f.gz == nil {
		return nil
	}
	return f
}

// isCompressible reports whether name has a text-like extension.
func isCompressible(name string) bool {
	return compressibleExts[strings.ToLower(path.Ext(name))]
}

// acceptsGzip reports whether the Accept-Encoding header lists gzip with a
// quality above zero.
func acceptsGzip(h http.Header) bool {
	for _, part := range strings.Split(strings.Join(h.Values("Accept-Encoding"), ","), ",") {
		// coding is the content coding name; params holds its parameters.
		coding, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(coding), "gzip") {
			continue
		}
		// q is the weight; a missing weight means 1.
		q := 1.0
		if k, v, ok := strings.Cut(strings.TrimSpace(params), "="); ok && strings.EqualFold(strings.TrimSpace(k), "q") {
			if parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
				q = parsed
			}
		}
		return q > 0
	}
	return false
}

// serveGzip writes the gzip variant of f; a Content-Type already set by the
// caller wins. ServeContent handles HEAD and conditional requests. It skips
// Content-Length when Content-Encoding is set, so the length is set here;
// callers must not pass Range requests, which would make that length wrong.
func serveGzip(w http.ResponseWriter, r *http.Request, f *uiFile) {
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", f.contentType)
	}
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Set("Content-Length", strconv.Itoa(len(f.gz)))
	http.ServeContent(w, r, "", f.modTime, bytes.NewReader(f.gz))
}

// uiHandler serves the built web app from ui. Existing files are served
// as they are, other paths get index.html so the client router handles
// them, and API and MCP paths that match no route stay 404 instead of
// returning HTML. Text-like files are gzipped for clients that accept it.
func uiHandler(ui fs.FS) http.Handler {
	// cache holds the gzip variants of the files of ui.
	cache := &gzipCache{ui: ui, files: map[string]*uiFile{}}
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
		// gzipOK reports whether to send a gzip body: the client accepts gzip and
		// sends no Range header (a range request gets the uncompressed file, so
		// byte offsets match the file the client knows).
		gzipOK := acceptsGzip(r.Header) && r.Header.Get("Range") == ""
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
				if isCompressible(name) {
					w.Header().Set("Vary", "Accept-Encoding")
					if gzipOK {
						if f := cache.get(name); f != nil {
							serveGzip(w, r, f)
							return
						}
					}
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
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Vary", "Accept-Encoding")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if gzipOK {
			if f := cache.get("index.html"); f != nil {
				serveGzip(w, r, f)
				return
			}
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(index)
	})
}
