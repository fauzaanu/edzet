package export

import (
	"encoding/base64"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"

	"edzet/internal/vault"

	"github.com/yuin/goldmark/util"
)

const (
	maxEmbeddedImage = 2 << 20
	maxEmbeddedMedia = 5 << 20
	// PDF exports carry larger images: a print-quality page needs them.
	maxPDFImage = 8 << 20
	maxPDFMedia = 32 << 20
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
	// cache holds each embedded image by name, so an image the document
	// shows more than once is read and encoded once. Every occurrence is
	// still charged to the budget unless chargeOnce is true.
	cache map[string]embeddedImage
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
	before := m.remaining
	uri := m.embed(name, media)
	if uri == "" {
		return ""
	}
	if m.cache == nil {
		m.cache = map[string]embeddedImage{}
	}
	m.cache[name] = embeddedImage{uri: uri, size: before - m.remaining}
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
	m.remaining -= len(data)
	prefix := "data:" + media.MIME + ";base64,"
	var uri strings.Builder
	uri.Grow(len(prefix) + base64.StdEncoding.EncodedLen(len(data)))
	uri.WriteString(prefix)
	encoder := base64.NewEncoder(base64.StdEncoding, &uri)
	_, _ = encoder.Write(data)
	_ = encoder.Close()
	return uri.String()
}
