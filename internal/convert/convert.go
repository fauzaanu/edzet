// Package convert translates supported document formats into portable vault notes.
package convert

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"fusedocs/internal/vault"
)

const (
	MaxSourceBytes    = 16 << 20
	maxArchiveBytes   = 32 << 20
	maxArchiveEntries = 1024
	maxMarkupNodes    = 250_000
	maxMarkupDepth    = 64
)

var extensions = []string{".pdf", ".docx", ".doc", ".rtf", ".odt", ".webarchive", ".html", ".htm", ".md", ".markdown", ".txt", vault.Extension, vault.LegacyExtension}

func FileFilter() string { return "*" + strings.Join(extensions, ";*") }

// AssetSaver takes a validated raster image and returns its vault-relative URL.
type AssetSaver func(filename string, data []byte) (string, error)

func Supported(filename string) bool {
	ext := strings.ToLower(filepath.Ext(filename))
	for _, candidate := range extensions {
		if ext == candidate {
			return true
		}
	}
	return false
}

func Document(ctx context.Context, filename string, data []byte, saveAsset AssetSaver) (vault.File, error) {
	if err := ctx.Err(); err != nil {
		return vault.File{}, err
	}
	if !Supported(filename) || !utf8.ValidString(filename) || len(filename) > 255 || strings.ContainsAny(filename, "/\\:") || strings.ContainsFunc(filename, unicode.IsControl) {
		return vault.File{}, fmt.Errorf("unsupported document filename")
	}
	if len(data) > MaxSourceBytes {
		return vault.File{}, fmt.Errorf("document exceeds 16 MiB")
	}

	var file vault.File
	var err error
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".md", ".markdown", ".txt", vault.Extension, vault.LegacyExtension:
		file, err = textFile(filename, data)
	case ".docx":
		file.Body, err = docx(data, saveAsset)
	case ".html", ".htm":
		file.Body, err = htmlMarkdown(data)
	case ".pdf":
		file.Body, err = pdf(ctx, data)
	case ".odt", ".doc", ".rtf", ".webarchive":
		file.Body, err = legacyDocument(ctx, filepath.Ext(strings.ToLower(filename)), data)
	}
	if err != nil {
		return vault.File{}, err
	}
	if len(file.Body) > MaxSourceBytes || !utf8.ValidString(file.Body) {
		return vault.File{}, fmt.Errorf("converted document exceeds the size limit or is not UTF-8")
	}
	if err := ctx.Err(); err != nil {
		return vault.File{}, err
	}
	if err := setMetadata(&file, filename); err != nil {
		return vault.File{}, err
	}
	return file, nil
}

func archiveParts(data []byte) (map[string]*zip.File, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("invalid document archive: %w", err)
	}
	if len(z.File) > maxArchiveEntries {
		return nil, fmt.Errorf("document archive has too many entries")
	}
	parts := make(map[string]*zip.File, len(z.File))
	remaining := uint64(maxArchiveBytes)
	for _, entry := range z.File {
		name := strings.TrimSuffix(entry.Name, "/")
		if !filepath.IsLocal(name) || name == "." || path.Clean(name) != name || strings.ContainsAny(name, "\\:") || !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) {
			return nil, fmt.Errorf("invalid document archive path")
		}
		if _, exists := parts[name]; exists || !(entry.Mode().IsRegular() || entry.Mode().IsDir()) {
			return nil, fmt.Errorf("duplicate or special document archive entry")
		}
		if entry.UncompressedSize64 > remaining {
			return nil, fmt.Errorf("expanded document archive exceeds 32 MiB")
		}
		remaining -= entry.UncompressedSize64
		parts[name] = entry
	}
	return parts, nil
}

func partBytes(entry *zip.File) ([]byte, error) {
	if entry == nil || !entry.Mode().IsRegular() {
		return nil, fmt.Errorf("missing document archive part")
	}
	r, err := entry.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, int64(entry.UncompressedSize64)+1))
	if err != nil || uint64(len(data)) != entry.UncompressedSize64 {
		return nil, fmt.Errorf("invalid expanded document archive entry")
	}
	return data, nil
}
