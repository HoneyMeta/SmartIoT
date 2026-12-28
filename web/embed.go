// Package webui serves the built web pages from the executable.
package webui

import (
	"bytes"
	"compress/gzip"
	"embed"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed all:dist
var files embed.FS

type asset struct {
	raw, gz []byte
	mod     time.Time
}

type handler struct {
	fs    fs.FS
	own   string
	cache sync.Map // path → *asset
}

// Handler serves the pages. Unknown paths outside /api give the start page, because the pages do their own routing. The *.txt files in the directory own
// are served at the root of the site: WeChat and others ask for one there as a proof that the domain is yours.
func Handler(own string) http.Handler {
	d, err := fs.Sub(files, "dist")
	if err != nil {
		panic(err)
	}
	return &handler{fs: d, own: own}
}

func (h *handler) load(p string) *asset {
	if v, ok := h.cache.Load(p); ok {
		return v.(*asset)
	}
	b, err := fs.ReadFile(h.fs, p)
	if err != nil {
		return nil
	}
	a := &asset{raw: b}
	switch path.Ext(p) {
	case ".js", ".css", ".html", ".svg", ".json", ".txt":
		var z bytes.Buffer
		w, _ := gzip.NewWriterLevel(&z, gzip.BestCompression)
		_, _ = w.Write(b)
		if w.Close() == nil && z.Len() < len(b) {
			a.gz = z.Bytes()
		}
	}
	h.cache.Store(p, a)
	return a
}

var types = map[string]string{".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".html": "text/html; charset=utf-8",
	".svg": "image/svg+xml", ".json": "application/json", ".png": "image/png", ".jpg": "image/jpeg", ".webp": "image/webp", ".ico": "image/x-icon",
	".woff2": "font/woff2", ".wasm": "application/wasm", ".txt": "text/plain; charset=utf-8"}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if strings.HasPrefix(p, "api/") || strings.HasPrefix(p, "d/") {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"没有这个接口"}`))
		return
	}
	a := h.load(p)
	if a == nil && path.Ext(p) == ".txt" && filepath.IsLocal(p) && filepath.Base(p) == p {
		if b, err := os.ReadFile(filepath.Join(h.own, p)); err == nil {
			w.Header().Set("Content-Type", types[".txt"])
			w.Header().Set("X-Content-Type-Options", "nosniff")
			_, _ = w.Write(b)
			return
		}
	}
	if p == "" || a == nil {
		if path.Ext(p) != "" && p != "index.html" {
			http.NotFound(w, r)
			return
		}
		p = "index.html"
		if a = h.load(p); a == nil {
			http.Error(w, "The web pages are not part of this build. Run `npm run build` in web/ first.", http.StatusNotFound)
			return
		}
	}
	hd := w.Header()
	if t := types[path.Ext(p)]; t != "" {
		hd.Set("Content-Type", t)
	}
	hd.Set("X-Content-Type-Options", "nosniff")
	if strings.HasPrefix(p, "assets/") {
		hd.Set("Cache-Control", "public, max-age=31536000, immutable") // names contain a hash
	} else {
		hd.Set("Cache-Control", "no-cache")
	}
	b := a.raw
	if a.gz != nil {
		hd.Set("Vary", "Accept-Encoding")
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			hd.Set("Content-Encoding", "gzip")
			b = a.gz
		}
	}
	http.ServeContent(w, r, "", a.mod, bytes.NewReader(b))
}
