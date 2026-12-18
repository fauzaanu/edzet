//go:build darwin

package convert

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func legacyDocument(ctx context.Context, extension string, data []byte) (string, error) {
	var parts map[string]*zip.File
	if extension == ".odt" {
		var err error
		if parts, err = archiveParts(data); err != nil {
			return "", err
		}
		if parts["content.xml"] == nil {
			return "", fmt.Errorf("ODT is missing its document content")
		}
	}
	dir, err := os.MkdirTemp("", "edzet-import-")
	if err != nil {
		return "", err
	}
	defer os.Remove(dir)
	source := filepath.Join(dir, "document"+extension)
	defer os.Remove(source)
	if err := writeSource(source, data, parts); err != nil {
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

// writeSource writes the document textutil will read to an owner-only file.
func writeSource(source string, data []byte, parts map[string]*zip.File) error {
	file, err := os.OpenFile(source, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if parts == nil {
		_, err = file.Write(data)
	} else {
		// Rebuild from verified entries so textutil reads the same names and
		// bytes we validated, including when local ZIP headers disagree.
		buffered := bufio.NewWriterSize(file, 64<<10)
		if err = writeVerifiedODT(buffered, parts); err == nil {
			err = buffered.Flush()
		}
	}
	return errors.Join(err, file.Close())
}

// writeVerifiedODT streams the verified entries to dst as a new archive.
// Entries are stored, not deflated: textutil reads the file once and it is
// then deleted, so compressing it again would only cost time.
func writeVerifiedODT(dst io.Writer, parts map[string]*zip.File) error {
	writer := zip.NewWriter(dst)
	copyPart := func(entry *zip.File) error {
		reader, err := entry.Open()
		if err != nil {
			return err
		}
		defer reader.Close()
		target, err := writer.CreateHeader(&zip.FileHeader{Name: entry.Name, Method: zip.Store})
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
		if err := copyPart(mimetype); err != nil {
			return err
		}
	}
	for name, entry := range parts {
		if name == "mimetype" || entry.Mode().IsDir() {
			continue
		}
		if err := copyPart(entry); err != nil {
			return err
		}
	}
	return writer.Close()
}

type limitedOutput struct{ buffer bytes.Buffer }

func (out *limitedOutput) Write(data []byte) (int, error) {
	if out.buffer.Len()+len(data) > MaxSourceBytes {
		return 0, fmt.Errorf("native conversion output exceeds 16 MiB")
	}
	return out.buffer.Write(data)
}

func legacyAvailable(ext string) bool { return true }
