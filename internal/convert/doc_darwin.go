//go:build darwin

package convert

import (
	"archive/zip"
	"context"
	"fmt"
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

func legacyAvailable(ext string) bool { return true }
