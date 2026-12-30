package vault

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"edzet/internal/legacy"
	"github.com/google/uuid"
)

const (
	MediaPrefix = "/edzet-media/"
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
	if err := d.root.Mkdir(MediaDir, 0755); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	assets, err := d.openAssets()
	if err != nil {
		return "", err
	}
	defer assets.Close()

	temp := ".edzet-media-" + uuid.NewString()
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
			return MediaDir + "/" + name, nil
		}
	}
}

func (d *Disk) OpenMedia(name string) (*os.File, MediaType, error) {
	file, _, media, err := d.OpenMediaWithInfo(name)
	return file, media, err
}

// OpenMediaWithInfo opens a confined regular media file and returns its already-statted
// fs.FileInfo so HTTP handlers do not need a redundant file.Stat syscall.
func (d *Disk) OpenMediaWithInfo(name string) (*os.File, fs.FileInfo, MediaType, error) {
	media, ok := MediaPath(name)
	if !ok {
		return nil, nil, MediaType{}, os.ErrNotExist
	}
	if strings.HasPrefix(name, MediaDir+"/") || strings.HasPrefix(name, BrowserAssetsDir+"/") {
		dir, base, valid := assetDirAndName(name)
		if !valid {
			return nil, nil, MediaType{}, os.ErrNotExist
		}
		assets, err := d.openAssetDir(dir)
		if err != nil {
			return nil, nil, MediaType{}, os.ErrNotExist
		}
		defer assets.Close()
		info, err := assets.Lstat(base)
		if err != nil || !info.Mode().IsRegular() {
			return nil, nil, MediaType{}, os.ErrNotExist
		}
		file, err := assets.Open(base)
		if err != nil {
			return nil, nil, MediaType{}, err
		}
		actual, err := file.Stat()
		if err != nil || !os.SameFile(info, actual) {
			file.Close()
			return nil, nil, MediaType{}, os.ErrNotExist
		}
		return file, actual, media, nil
	}
	info, err := d.checked(name)
	if err != nil || !info.Mode().IsRegular() {
		return nil, nil, MediaType{}, os.ErrNotExist
	}
	file, err := d.root.Open(filepath.FromSlash(name))
	if err != nil {
		return nil, nil, MediaType{}, err
	}
	actual, err := file.Stat()
	if err != nil || !os.SameFile(info, actual) {
		file.Close()
		return nil, nil, MediaType{}, os.ErrNotExist
	}
	return file, actual, media, nil
}

func mediaETag(vaultPath, name string, info fs.FileInfo) string {
	h := sha256.New()
	h.Write([]byte(vaultPath))
	h.Write([]byte{0})
	h.Write([]byte(name))
	h.Write([]byte{0})
	var numBuf [32]byte
	h.Write(strconv.AppendInt(numBuf[:0], info.Size(), 10))
	h.Write([]byte{0})
	h.Write(strconv.AppendInt(numBuf[:0], info.ModTime().UnixNano(), 10))
	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	return fmt.Sprintf("\"%x\"", sum[:16])
}

func serveMediaRequest(w http.ResponseWriter, r *http.Request, name string, openFile func(name string) (*os.File, fs.FileInfo, MediaType, string, error)) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	file, info, media, vaultPath, err := openFile(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", media.MIME)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("ETag", mediaETag(vaultPath, name, info))
	if media.MIME == "image/svg+xml" {
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	}
	http.ServeContent(w, r, path.Base(name), info.ModTime(), file)
}

func cutMediaRequest(urlPath string) (string, bool) {
	if name, ok := strings.CutPrefix(urlPath, MediaPrefix); ok {
		return name, true
	}
	return strings.CutPrefix(urlPath, legacy.MediaPrefix)
}

func MediaMiddleware(open func() (*Disk, error), next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, mediaRequest := cutMediaRequest(r.URL.Path)
		if !mediaRequest {
			next.ServeHTTP(w, r)
			return
		}
		serveMediaRequest(w, r, name, func(name string) (*os.File, fs.FileInfo, MediaType, string, error) {
			disk, err := open()
			if err != nil {
				return nil, nil, MediaType{}, "", err
			}
			defer disk.Close()
			file, info, media, err := disk.OpenMediaWithInfo(name)
			if err != nil {
				return nil, nil, MediaType{}, "", err
			}
			return file, info, media, disk.Path, nil
		})
	})
}

// MediaMiddlewareWithOpener serves vault media using a caller-supplied opener
// that can reuse a persistent, RWMutex-guarded *Disk handle without taking
// workspace write locks or calling os.OpenRoot on every request.
func MediaMiddlewareWithOpener(openFile func(name string) (*os.File, fs.FileInfo, MediaType, string, error), next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, mediaRequest := cutMediaRequest(r.URL.Path)
		if !mediaRequest {
			next.ServeHTTP(w, r)
			return
		}
		serveMediaRequest(w, r, name, openFile)
	})
}

// MediaDir is the vault folder that holds imported document media.
const MediaDir = "assets"

// BrowserAssetsDir is the vault folder that holds browser-downloaded assets
// (PDFs, images, archives, data files, etc.) without cluttering the vault root.
const BrowserAssetsDir = ".edzet-assets"

// MediaFile is one supported media file directly inside the assets folder.
type MediaFile struct {
	Path    string
	Name    string
	Size    int64
	Kind    string
	MIME    string
	ModTime time.Time
}

// assetDirAndName validates a flat vault-relative asset path under assets/ or
// .edzet-assets/, rejecting traversal, nested paths, hidden files, and unsafe
// characters.
func assetDirAndName(relative string) (dir, name string, ok bool) {
	switch {
	case strings.HasPrefix(relative, MediaDir+"/"):
		dir = MediaDir
		name = strings.TrimPrefix(relative, MediaDir+"/")
	case strings.HasPrefix(relative, BrowserAssetsDir+"/"):
		dir = BrowserAssetsDir
		name = strings.TrimPrefix(relative, BrowserAssetsDir+"/")
	default:
		return "", "", false
	}
	if name == "" || strings.HasPrefix(name, ".") || path.Base(name) != name || strings.ContainsAny(name, "/\\:\x00") {
		return "", "", false
	}
	return dir, name, true
}

// openAssetDir opens an asset folder (assets or .edzet-assets) as its own
// confined os.Root after confirming that it is a real directory, not a symlink,
// inside the vault.
func (d *Disk) openAssetDir(dir string) (*os.Root, error) {
	if dir != MediaDir && dir != BrowserAssetsDir {
		return nil, errors.New("unsupported asset directory")
	}
	info, err := d.checked(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s must be a real directory inside the vault", dir)
	}
	assets, err := d.root.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	if actual, err := assets.Stat("."); err != nil || !os.SameFile(info, actual) {
		_ = assets.Close()
		return nil, fmt.Errorf("%s directory changed", dir)
	}
	return assets, nil
}

// openAssets opens the assets folder as its own root after confirming that it
// is a real directory, not a symlink, inside the vault.
func (d *Disk) openAssets() (*os.Root, error) {
	return d.openAssetDir(MediaDir)
}

// ListMedia reports the supported media files in the assets folder, sorted by
// name. Hidden files, folders, symlinks and other file types are skipped.
func (d *Disk) ListMedia() ([]MediaFile, error) {
	assets, err := d.openAssets()
	if errors.Is(err, fs.ErrNotExist) {
		return []MediaFile{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer assets.Close()
	entries, err := fs.ReadDir(assets.FS(), ".")
	if err != nil {
		return nil, err
	}
	files := []MediaFile{}
	for _, entry := range entries {
		name := entry.Name()
		media, ok := MediaPath(name)
		if !ok || strings.HasPrefix(name, ".") || !entry.Type().IsRegular() {
			continue
		}
		info, err := assets.Lstat(name)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		files = append(files, MediaFile{Path: MediaDir + "/" + name, Name: name, Size: info.Size(),
			Kind: media.Kind, MIME: media.MIME, ModTime: info.ModTime()})
	}
	slices.SortFunc(files, func(a, b MediaFile) int { return strings.Compare(a.Name, b.Name) })
	return files, nil
}

// MediaName validates a vault-relative media path such as assets/photo.png or
// .edzet-assets/photo.png and returns the file name. Paths outside assets/ and
// .edzet-assets/, nested paths, traversal, hidden files and unsupported types
// are rejected.
func MediaName(relative string) (string, error) {
	_, name, ok := assetDirAndName(relative)
	if !ok {
		return "", errors.New("media path must name a file directly inside assets/ or .edzet-assets/")
	}
	if _, ok := MediaPath(name); !ok {
		return "", errors.New("unsupported media type")
	}
	return name, nil
}

// DeleteMedia removes one regular media file from assets/ or .edzet-assets/.
// The removal goes through the confined asset root, so a symlink is never followed.
func (d *Disk) DeleteMedia(relative string) error {
	dir, name, ok := assetDirAndName(relative)
	if !ok {
		return errors.New("media path must name a file directly inside assets/ or .edzet-assets/")
	}
	if _, ok := MediaPath(name); !ok {
		return errors.New("unsupported media type")
	}
	assets, err := d.openAssetDir(dir)
	if err != nil {
		return err
	}
	defer assets.Close()
	info, err := assets.Lstat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("only regular media files can be deleted")
	}
	return assets.Remove(name)
}

// MediaReferences lists the spellings a Markdown body may use for a media
// file: the raw path and its percent-encoded forms.
func MediaReferences(relative string) []string {
	encoded := MediaURL(relative)
	unescapedParens := strings.NewReplacer("%28", "(", "%29", ")").Replace(encoded)
	forms := []string{relative, encoded, unescapedParens}
	slices.Sort(forms)
	return slices.Compact(forms)
}

// MediaURL percent-encodes a vault media path the way the editor writes it
// into Markdown.
func MediaURL(relative string) string {
	if name, ok := strings.CutPrefix(relative, BrowserAssetsDir+"/"); ok {
		return BrowserAssetsDir + "/" + uriComponent(name)
	}
	return MediaDir + "/" + uriComponent(strings.TrimPrefix(relative, MediaDir+"/"))
}

// uriComponent matches the editor's encodeMediaPath: JavaScript's
// encodeURIComponent with parentheses also escaped.
func uriComponent(value string) string {
	var out strings.Builder
	for _, b := range []byte(value) {
		if 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z' || '0' <= b && b <= '9' || strings.IndexByte("-_.!~*'", b) >= 0 {
			out.WriteByte(b)
		} else {
			fmt.Fprintf(&out, "%%%02X", b)
		}
	}
	return out.String()
}
