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

// Only code, data and raster images are served. SVG is left out because it can
// carry script.
var assetTypes = map[string]string{
	".js":   "text/javascript; charset=utf-8",
	".mjs":  "text/javascript; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".json": "application/json; charset=utf-8",
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
}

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
		mime, typed := assetTypes[strings.ToLower(path.Ext(name))]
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
