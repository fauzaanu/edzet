package export

import (
	"encoding/base64"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"

	"fusedocs/internal/vault"

	"github.com/yuin/goldmark/util"
)

const (
	maxEmbeddedImage = 2 << 20
	maxEmbeddedMedia = 5 << 20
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

type embeddedMedia struct {
	disk      *vault.Disk
	remaining int
}

func (m *embeddedMedia) image(name string, media vault.MediaType) string {
	if media.Kind != "image" || media.MIME == "image/svg+xml" || m.remaining == 0 {
		return ""
	}
	file, _, err := m.disk.OpenMedia(name)
	if err != nil {
		return ""
	}
	defer file.Close()

	limit := min(m.remaining, maxEmbeddedImage)
	info, err := file.Stat()
	if err != nil || info.Size() > int64(limit) {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if err != nil || len(data) > limit || http.DetectContentType(data) != media.MIME {
		return ""
	}
	m.remaining -= len(data)
	return "data:" + media.MIME + ";base64," + base64.StdEncoding.EncodeToString(data)
}
