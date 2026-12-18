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

	"edzet/internal/vault"
)

const (
	MaxSourceBytes    = 16 << 20
	MaxBinaryBytes    = 64 << 20
	maxArchiveBytes   = 128 << 20
	maxArchiveEntries = 1024
	maxMarkupNodes    = 250_000
	maxMarkupDepth    = 64
)

// SourceLimit keeps large binary inputs separate from text and output budgets.
func SourceLimit(filename string) int {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".docx", ".pdf", ".pptx", ".odt", ".doc":
		return MaxBinaryBytes
	}
	return MaxSourceBytes
}

func FileFilter() string { return DefaultRegistry.FileFilter() }

// AssetSaver takes a validated raster image and returns its vault-relative URL.
type AssetSaver func(filename string, data []byte) (string, error)

// Available additionally checks dependencies installed on this machine.
func Available(filename string) bool {
	if !Supported(filename) {
		return false
	}
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".pdf":
		return pdfAvailable()
	case ".doc", ".odt", ".rtf", ".webarchive":
		return legacyAvailable(ext)
	}
	return true
}

func Supported(filename string) bool { return DefaultRegistry.Supports(filename) }

func Document(ctx context.Context, filename string, data []byte, saveAsset AssetSaver) (vault.File, error) {
	return DefaultRegistry.Convert(ctx, filename, data, saveAsset)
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
			return nil, fmt.Errorf("expanded document archive exceeds 128 MiB")
		}
		remaining -= entry.UncompressedSize64
		parts[name] = entry
	}
	return parts, nil
}

// openPart opens a regular archive entry whose declared size archiveParts
// has already checked against the archive limit.
func openPart(entry *zip.File) (io.ReadCloser, error) {
	if entry == nil || !entry.Mode().IsRegular() || entry.UncompressedSize64 > maxArchiveBytes {
		return nil, fmt.Errorf("missing document archive part")
	}
	return entry.Open()
}

// partBytes reads an entry into one buffer of its declared size and rejects
// an entry that expands to fewer or more bytes.
func partBytes(entry *zip.File) ([]byte, error) {
	r, err := openPart(entry)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data := make([]byte, entry.UncompressedSize64)
	if _, err := io.ReadFull(r, data); err != nil {
		return nil, fmt.Errorf("invalid expanded document archive entry")
	}
	// The archive reader reports a wrong size or checksum at the end.
	if n, err := r.Read(make([]byte, 1)); n != 0 || err != io.EOF {
		return nil, fmt.Errorf("invalid expanded document archive entry")
	}
	return data, nil
}

// countingReader passes through at most limit bytes and counts them, so a
// streamed entry can be held to its declared size without buffering it.
type countingReader struct {
	reader io.Reader
	limit  int64
	read   int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	if c.read >= c.limit {
		return 0, io.EOF
	}
	if int64(len(p)) > c.limit-c.read {
		p = p[:c.limit-c.read]
	}
	n, err := c.reader.Read(p)
	c.read += int64(n)
	return n, err
}
