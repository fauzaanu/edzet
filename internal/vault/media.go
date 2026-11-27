package vault

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/uuid"
)

const (
	MediaPrefix = "/fusedocs-media/"
	// Keep the base64 Wails call below its maximum request size.
	MaxMediaBytes = 16 << 20
)

type MediaType struct {
	Kind string
	MIME string
}

var mediaTypes = map[string]MediaType{
	".png":  {"image", "image/png"},
	".jpg":  {"image", "image/jpeg"},
	".jpeg": {"image", "image/jpeg"},
	".webp": {"image", "image/webp"},
	".gif":  {"image", "image/gif"},
	".svg":  {"image", "image/svg+xml"},
	".mp4":  {"video", "video/mp4"},
	".webm": {"video", "video/webm"},
	".mov":  {"video", "video/quicktime"},
	".m4v":  {"video", "video/x-m4v"},
	".mp3":  {"audio", "audio/mpeg"},
	".wav":  {"audio", "audio/wav"},
	".m4a":  {"audio", "audio/mp4"},
	".ogg":  {"audio", "audio/ogg"},
	".flac": {"audio", "audio/flac"},
	".aac":  {"audio", "audio/aac"},
}

func MediaPath(name string) (MediaType, bool) {
	if !filepath.IsLocal(name) || strings.ContainsAny(name, "\\:\x00") || name != path.Clean(name) {
		return MediaType{}, false
	}
	media, ok := mediaTypes[strings.ToLower(path.Ext(name))]
	return media, ok
}

func MediaFilter(kind string) string {
	var patterns []string
	for ext, media := range mediaTypes {
		if media.Kind == kind {
			patterns = append(patterns, "*"+ext)
		}
	}
	slices.Sort(patterns)
	return strings.Join(patterns, ";")
}

func (d *Disk) ImportMediaBytes(filename, encoded string) (string, error) {
	if len(encoded) > base64.StdEncoding.EncodedLen(MaxMediaBytes) {
		return "", errors.New("media exceeds 16 MiB")
	}
	reader := base64.NewDecoder(base64.StdEncoding.Strict(), strings.NewReader(encoded))
	return d.importMedia(filename, io.LimitReader(reader, MaxMediaBytes+1), MaxMediaBytes)
}

func (d *Disk) ImportMediaFile(filename, kind string) (string, error) {
	name := filepath.Base(filename)
	if media, ok := MediaPath(name); !ok || media.Kind != kind {
		return "", errors.New("unsupported media type")
	}
	info, err := os.Lstat(filename)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("a regular media file is required")
	}
	source, err := os.Open(filename)
	if err != nil {
		return "", err
	}
	defer source.Close()
	if actual, err := source.Stat(); err != nil || !os.SameFile(info, actual) {
		return "", errors.New("selected media file changed")
	}
	return d.importMedia(name, source, 0)
}

func (d *Disk) importMedia(filename string, source io.Reader, limit int64) (string, error) {
	if _, ok := MediaPath(filename); !ok || path.Base(filename) != filename {
		return "", errors.New("unsupported media filename")
	}
	ext := path.Ext(filename)
	base := SafeName(strings.TrimSuffix(filename, ext), "media")
	if err := d.root.Mkdir("assets", 0755); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	info, err := d.checked("assets")
	if err != nil || !info.IsDir() {
		return "", errors.New("assets must be a real directory inside the vault")
	}
	assets, err := d.root.OpenRoot("assets")
	if err != nil {
		return "", err
	}
	defer assets.Close()
	if actual, err := assets.Stat("."); err != nil || !os.SameFile(info, actual) {
		return "", errors.New("assets directory changed")
	}

	temp := ".fusedocs-media-" + uuid.NewString()
	file, err := assets.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	defer assets.Remove(temp)
	size, err := io.Copy(file, source)
	if limit > 0 && size > limit {
		err = errors.New("media exceeds 16 MiB")
	} else if size == 0 && err == nil {
		err = errors.New("media file is empty")
	}
	if err == nil {
		err = file.Sync()
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return "", err
	}
	for suffix := 1; ; suffix++ {
		name := base + strings.ToLower(ext)
		if suffix > 1 {
			name = fmt.Sprintf("%s %d%s", base, suffix, strings.ToLower(ext))
		}
		err := assets.Link(temp, name)
		if !errors.Is(err, os.ErrExist) {
			if err != nil {
				return "", err
			}
			return "assets/" + name, nil
		}
	}
}

func (d *Disk) OpenMedia(name string) (*os.File, MediaType, error) {
	media, ok := MediaPath(name)
	if !ok {
		return nil, MediaType{}, os.ErrNotExist
	}
	info, err := d.checked(name)
	if err != nil || !info.Mode().IsRegular() {
		return nil, MediaType{}, os.ErrNotExist
	}
	file, err := d.root.Open(name)
	if err != nil {
		return nil, MediaType{}, err
	}
	if actual, err := file.Stat(); err != nil || !os.SameFile(info, actual) {
		file.Close()
		return nil, MediaType{}, os.ErrNotExist
	}
	return file, media, nil
}

func MediaMiddleware(open func() (*Disk, error), next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, mediaRequest := strings.CutPrefix(r.URL.Path, MediaPrefix)
		if !mediaRequest {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		disk, err := open()
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer disk.Close()
		file, media, err := disk.OpenMedia(name)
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
		w.Header().Set("Content-Type", media.MIME)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		if media.MIME == "image/svg+xml" {
			w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
		}
		http.ServeContent(w, r, path.Base(name), info.ModTime(), file)
	})
}
