package api

import (
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// SPAHandler serves the built dashboard from root and falls back to index.html
// for client-side routes. Asset paths that do not exist return 404 instead of
// an HTML document so a missing bundle is visible instead of silently broken.
type SPAHandler struct {
	root  string
	files http.Handler
	index []byte
}

// NewSPAHandler creates a dashboard handler. It returns an error when the web
// root has no index.html, which means the frontend was never built.
func NewSPAHandler(root string) (*SPAHandler, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	index, err := os.ReadFile(filepath.Join(abs, "index.html"))
	if err != nil {
		return nil, err
	}
	return &SPAHandler{
		root:  abs,
		files: http.FileServer(http.Dir(abs)),
		index: index,
	}, nil
}

// ServeHTTP implements http.Handler.
func (h *SPAHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	cleaned := path.Clean("/" + r.URL.Path)
	rel := strings.TrimPrefix(cleaned, "/")
	if rel != "" && rel != "." {
		full := filepath.Join(h.root, filepath.FromSlash(rel))
		if info, err := os.Stat(full); err == nil && info.Mode().IsRegular() {
			if strings.HasPrefix(cleaned, "/assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			h.files.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(cleaned, "/assets/") || hasAssetExtension(rel) {
			http.NotFound(w, r)
			return
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(h.index)
	}
}

func hasAssetExtension(rel string) bool {
	switch strings.ToLower(filepath.Ext(rel)) {
	case ".js", ".mjs", ".css", ".map", ".json", ".svg", ".png", ".jpg", ".jpeg", ".webp", ".ico", ".woff", ".woff2", ".ttf":
		return true
	}
	return false
}

var _ fs.FS = os.DirFS(".")
