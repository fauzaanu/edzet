package export

import (
	"bytes"
	"encoding/base64"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"

	"edzet/internal/vault"

	"github.com/yuin/goldmark/util"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	maxEmbeddedImage = 2 << 20
	maxEmbeddedMedia = 5 << 20
	// PDF exports carry larger images: a print-quality page needs them.
	maxPDFImage = 8 << 20
	maxPDFMedia = 32 << 20
	// Remote mobile PDFs cap oversized raster images at 1440px to save bandwidth.
	remoteImageMaxEdge = 1440
	remoteJPEGQuality  = 82
)

func markdownMedia(destination []byte) (string, vault.MediaType) {
	name, err := url.PathUnescape(string(util.URLEscape(destination, true)))
	if err == nil {
		for strings.HasPrefix(name, "./") {
			name = strings.TrimPrefix(name, "./")
		}
		if media, ok := vault.MediaPath(name); ok {
			return name, media
		}
	}
	return "", vault.MediaType{}
}

func mediaCaption(name, label string) string {
	filename := path.Base(name)
	if label == "" || label == filename || label == strings.TrimSuffix(filename, path.Ext(filename)) {
		return filename
	}
	return label + " (" + filename + ")"
}

// embeddedMediaShared caches encoded image data URIs across records in a
// mail-merge batch so shared logos/letterheads are read from disk and
// base64-encoded once instead of N times. Per-record budgets are still
// enforced by each embeddedMedia instance.
type embeddedMediaShared struct {
	mu      sync.RWMutex
	entries map[embeddedMediaKey]embeddedImage
}

type embeddedMediaKey struct {
	name     string
	perImage int
	maxEdge  int
}

func newEmbeddedMediaShared() *embeddedMediaShared {
	return &embeddedMediaShared{entries: make(map[embeddedMediaKey]embeddedImage)}
}

// embeddedMedia inlines the vault images of one export as data URIs.
type embeddedMedia struct {
	disk      *vault.Disk
	remaining int
	// perImage caps one image; zero means maxEmbeddedImage.
	perImage int
	// chargeOnce charges each unique vault path against remaining only once
	// (used by combined mail merge so a repeated letterhead logo across many
	// records does not silently drop on later records).
	chargeOnce bool
	// maxEdge, when positive, downscales oversized raster images so their
	// longest side fits within maxEdge (JPEG q=82 for opaque, PNG for alpha).
	maxEdge int
	// cache holds each embedded image by name, so an image the document
	// shows more than once is read and encoded once. Every occurrence is
	// still charged to the budget unless chargeOnce is true.
	cache map[string]embeddedImage
	// shared optionally reuses encoded data URIs across records in a batch.
	shared *embeddedMediaShared
}

type embeddedImage struct {
	uri  string
	size int
}

func (m *embeddedMedia) image(name string, media vault.MediaType) string {
	if media.Kind != "image" || media.MIME == "image/svg+xml" {
		return ""
	}
	if cached, seen := m.cache[name]; seen {
		if m.chargeOnce {
			return cached.uri
		}
		if cached.size > m.remaining {
			return ""
		}
		m.remaining -= cached.size
		return cached.uri
	}
	if m.shared != nil {
		key := embeddedMediaKey{name: name, perImage: m.perImage, maxEdge: m.maxEdge}
		m.shared.mu.RLock()
		entry, ok := m.shared.entries[key]
		m.shared.mu.RUnlock()
		if ok {
			if entry.uri == "" || entry.size > m.remaining {
				return ""
			}
			m.remaining -= entry.size
			if m.cache == nil {
				m.cache = map[string]embeddedImage{}
			}
			m.cache[name] = entry
			return entry.uri
		}
	}
	before := m.remaining
	uri := m.embed(name, media)
	if uri == "" {
		return ""
	}
	entry := embeddedImage{uri: uri, size: before - m.remaining}
	if m.cache == nil {
		m.cache = map[string]embeddedImage{}
	}
	m.cache[name] = entry
	if m.shared != nil {
		key := embeddedMediaKey{name: name, perImage: m.perImage, maxEdge: m.maxEdge}
		m.shared.mu.Lock()
		m.shared.entries[key] = entry
		m.shared.mu.Unlock()
	}
	return uri
}

func (m *embeddedMedia) embed(name string, media vault.MediaType) string {
	if m.remaining == 0 {
		return ""
	}
	file, _, err := m.disk.OpenMedia(name)
	if err != nil {
		return ""
	}
	defer file.Close()

	per := m.perImage
	if per <= 0 {
		per = maxEmbeddedImage
	}
	limit := min(m.remaining, per)
	info, err := file.Stat()
	if err != nil || info.Size() < 0 || info.Size() > int64(limit) {
		return ""
	}
	data := make([]byte, info.Size())
	if _, err := io.ReadFull(file, data); err != nil {
		return ""
	}
	// A file that grew since Stat is over the size that was checked.
	if n, _ := file.Read(make([]byte, 1)); n != 0 {
		return ""
	}
	if http.DetectContentType(data) != media.MIME {
		return ""
	}
	mime := media.MIME
	if m.maxEdge > 0 {
		data, mime = downscaleRemoteImage(data, mime, m.maxEdge)
	}
	if len(data) > m.remaining {
		return ""
	}
	m.remaining -= len(data)
	prefix := "data:" + mime + ";base64,"
	var uri strings.Builder
	uri.Grow(len(prefix) + base64.StdEncoding.EncodedLen(len(data)))
	uri.WriteString(prefix)
	encoder := base64.NewEncoder(base64.StdEncoding, &uri)
	_, _ = encoder.Write(data)
	_ = encoder.Close()
	return uri.String()
}

// downscaleRemoteImage shrinks oversized raster images for mobile remote PDFs.
// Opaque images encode as JPEG (q=82); images with transparency encode as PNG.
// If decoding fails or the image is already small, the original bytes are kept.
func downscaleRemoteImage(data []byte, mime string, maxEdge int) ([]byte, string) {
	if maxEdge <= 0 || mime == "image/svg+xml" {
		return data, mime
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return data, mime
	}
	// Guard against decompression bombs (max 64 megapixels).
	if int64(cfg.Width)*int64(cfg.Height) > 64<<20 {
		return data, mime
	}
	longest := max(cfg.Width, cfg.Height)
	needsResize := longest > maxEdge
	// Also compress large opaque PNGs (>256 KiB) to JPEG even if within maxEdge.
	largePNG := mime == "image/png" && len(data) > 256<<10
	if !needsResize && !largePNG {
		return data, mime
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return data, mime
	}
	if needsResize {
		w := max(1, cfg.Width*maxEdge/longest)
		h := max(1, cfg.Height*maxEdge/longest)
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
		img = dst
	}
	opaque := imageIsOpaque(img)
	var buf bytes.Buffer
	outMIME := "image/png"
	if opaque {
		outMIME = "image/jpeg"
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: remoteJPEGQuality})
	} else {
		err = png.Encode(&buf, img)
	}
	if err != nil || (!needsResize && buf.Len() >= len(data)) {
		return data, mime
	}
	return buf.Bytes(), outMIME
}

func imageIsOpaque(img image.Image) bool {
	if o, ok := img.(interface{ Opaque() bool }); ok {
		return o.Opaque()
	}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			_, _, _, a := img.At(x, y).RGBA()
			if a != 0xffff {
				return false
			}
		}
	}
	return true
}
