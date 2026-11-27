//go:build darwin

package convert

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func legacyDocument(ctx context.Context, extension string, data []byte) (string, error) {
	if extension == ".odt" {
		parts, err := archiveParts(data)
		if err != nil {
			return "", err
		}
		if parts["content.xml"] == nil {
			return "", fmt.Errorf("ODT is missing its document content")
		}
		// Rebuild from verified entries so textutil reads the same names and
		// bytes we validated, including when local ZIP headers disagree.
		data, err = verifiedODT(parts)
		if err != nil {
			return "", err
		}
	}
	dir, err := os.MkdirTemp("", "fusedocs-import-")
	if err != nil {
		return "", err
	}
	defer os.Remove(dir)
	source := filepath.Join(dir, "document"+extension)
	defer os.Remove(source)
	if err := os.WriteFile(source, data, 0600); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/textutil", "-convert", "html", "-stdout",
		"-encoding", "UTF-8", "-noload", "-nostore", "--", source)
	cmd.Env = []string{"TMPDIR=" + dir}
	var out limitedOutput
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("textutil could not convert the %s document: %w", extension, err)
	}
	if out.buffer.Len() == 0 {
		return "", fmt.Errorf("textutil returned no HTML for the %s document", extension)
	}
	return htmlMarkdown(out.buffer.Bytes())
}

func verifiedODT(parts map[string]*zip.File) ([]byte, error) {
	var data bytes.Buffer
	writer := zip.NewWriter(&data)
	copyPart := func(entry *zip.File, method uint16) error {
		reader, err := entry.Open()
		if err != nil {
			return err
		}
		defer reader.Close()
		target, err := writer.CreateHeader(&zip.FileHeader{Name: entry.Name, Method: method})
		if err != nil {
			return err
		}
		size, err := io.Copy(target, io.LimitReader(reader, int64(entry.UncompressedSize64)+1))
		if err != nil || uint64(size) != entry.UncompressedSize64 {
			return fmt.Errorf("invalid expanded ODT archive entry")
		}
		return nil
	}
	if mimetype := parts["mimetype"]; mimetype != nil && mimetype.Mode().IsRegular() {
		if err := copyPart(mimetype, zip.Store); err != nil {
			return nil, err
		}
	}
	for name, entry := range parts {
		if name == "mimetype" || entry.Mode().IsDir() {
			continue
		}
		if err := copyPart(entry, zip.Deflate); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return data.Bytes(), nil
}

type limitedOutput struct{ buffer bytes.Buffer }

func (out *limitedOutput) Write(data []byte) (int, error) {
	if out.buffer.Len()+len(data) > MaxSourceBytes {
		return 0, fmt.Errorf("native conversion output exceeds 16 MiB")
	}
	return out.buffer.Write(data)
}
