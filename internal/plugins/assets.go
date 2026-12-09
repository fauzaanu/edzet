package plugins

import (
	"bytes"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"edzet/internal/legacy"
)

// AssetPrefix is the webview route for plugin files:
// /edzet-plugins/<id>/<relative path>.
const AssetPrefix = "/edzet-plugins/"

// Code, data, images, fonts, WebAssembly and plain text are served.
var assetTypes = map[string]string{
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".json":  "application/json; charset=utf-8",
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".gif":   "image/gif",
	".webp":  "image/webp",
	".wasm":  "application/wasm",
	".woff2": "font/woff2",
	".ttf":   "font/ttf",
	".otf":   "font/otf",
	".txt":   "text/plain; charset=utf-8",
	".csv":   "text/csv; charset=utf-8",
	".html":  "text/html; charset=utf-8",
	".svg":   "image/svg+xml",
}

// activeAssetPolicy is sent with SVG and HTML files, which can carry script.
// Opened directly, such a file runs no script, loads nothing from the network
// and embeds no frame: a plugin's code runs only through the plugin loader.
const activeAssetPolicy = "default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'"

// activeAssets are the file types that get activeAssetPolicy.
var activeAssets = map[string]bool{".svg": true, ".html": true}

// Middleware serves files of enabled plugins and passes every other request on.
// Each file is opened through an os.Root for its plugin folder, so neither a
// crafted path nor a symlink can read outside that folder. Bundled plugins are
// served from the files embedded in the binary.
func (m *Manager) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rest, ok := strings.CutPrefix(r.URL.Path, AssetPrefix)
		if !ok {
			rest, ok = strings.CutPrefix(r.URL.Path, legacy.PluginPrefix)
		}
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		id, name, _ := strings.Cut(rest, "/")
		ext := strings.ToLower(path.Ext(name))
		mime, typed := assetTypes[ext]
		if !ValidID(id) || !typed || !validAssetPath(name) || skillAsset(name) {
			http.NotFound(w, r)
			return
		}
		plugin, enabled := m.enabled(id)
		if !enabled {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		// A reload must always see the file that is on disk now.
		w.Header().Set("Cache-Control", "no-store")
		if activeAssets[ext] {
			w.Header().Set("Content-Security-Policy", activeAssetPolicy)
		}
		if plugin.Source == SourceBundled {
			data, err := m.bundled.read(id, name)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", mime)
			http.ServeContent(w, r, path.Base(name), time.Time{}, bytes.NewReader(data))
			return
		}
		root, err := os.OpenRoot(plugin.Path)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer root.Close()
		file, err := openRegular(root, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", mime)
		http.ServeContent(w, r, path.Base(name), info.ModTime(), file)
	})
}
