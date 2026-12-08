package ai

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"edzet/internal/model"
)

func TestAttachmentPointerValidation(t *testing.T) {
	runner := NewRunner(t.TempDir(), nil, nil, nil)
	defer runner.Close()
	encoded := base64.StdEncoding.EncodeToString([]byte("hello"))
	for _, name := range []string{"../report.txt", "folder/report.txt", "tool.sh", "file\n.md", "image.png"} {
		if _, err := runner.StageAttachmentBytes(name, encoded); !errors.Is(err, model.ErrValidation) {
			t.Errorf("invalid attachment %q: %v", name, err)
		}
	}
	if _, err := runner.StageAttachmentBytes("report.txt", "*invalid*"); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("invalid base64: %v", err)
	}
	source := filepath.Join(t.TempDir(), "report.txt")
	if err := os.WriteFile(source, []byte("selected document"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link.txt")
	if err := os.Symlink(source, link); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.StageAttachmentFile(link); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("picker accepted a symlink: %v", err)
	}
	pointer, err := runner.StageAttachmentFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if pointer.Path == source || pointer.Name != "report.txt" || pointer.Kind != "document" {
		t.Fatalf("invalid staged pointer: %+v", pointer)
	}
	if info, err := os.Stat(pointer.Path); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0600) {
		t.Fatalf("staged file permissions: %v, %v", info, err)
	}
	files, err := runner.resolveAttachments([]ChatAttachment{pointer})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("edited in Finder"), 0600); err != nil {
		t.Fatal(err)
	}
	body, _, err := files[0].Markdown(t.Context(), 0)
	if err != nil || !strings.Contains(body, "selected document") {
		t.Fatalf("staged copy did not preserve selected contents: %q, %v", body, err)
	}
	other := ChatAttachment{Path: source, Name: pointer.Name, Kind: pointer.Kind}
	spoofed := ChatAttachment{Path: pointer.Path, Name: "other.txt", Kind: pointer.Kind}
	for _, pointers := range [][]ChatAttachment{{other}, {spoofed}, {pointer, pointer}, make([]ChatAttachment, MaxChatAttachments+1)} {
		if _, err := runner.resolveAttachments(pointers); !errors.Is(err, model.ErrValidation) {
			t.Fatalf("accepted invalid pointers: %+v", pointers)
		}
	}
	if err := os.Remove(pointer.Path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(source, pointer.Path); err != nil {
		t.Fatal(err)
	}
	if _, _, err := files[0].Markdown(t.Context(), 0); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("read a replaced symlink: %v", err)
	}
}

func TestOpenRouterAttachmentParts(t *testing.T) {
	const pixelPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jLNsAAAAASUVORK5CYII="
	runner := NewRunner(t.TempDir(), nil, nil, nil)
	defer runner.Close()
	image, err := runner.StageAttachmentBytes("pixel.png", pixelPNG)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := runner.StageAttachmentBytes("note.html", base64.StdEncoding.EncodeToString([]byte("<h1>Attachment heading</h1>")))
	if err != nil {
		t.Fatal(err)
	}
	files, err := runner.resolveAttachments([]ChatAttachment{image, doc})
	if err != nil {
		t.Fatal(err)
	}
	content, err := openRouterContent(context.Background(), Request{Prompt: "Read the files", attachmentFiles: files})
	if err != nil {
		t.Fatal(err)
	}
	parts, ok := content.([]openRouterPart)
	if !ok || len(parts) != 4 || parts[0].Text != "Read the files" || parts[2].Type != "image_url" ||
		parts[2].ImageURL.URL != "data:image/png;base64,"+pixelPNG || !strings.Contains(parts[3].Text, "# Attachment heading") ||
		strings.Contains(parts[3].Text, doc.Path) {
		t.Fatalf("unexpected multimodal payload: %+v", content)
	}
	inputs := codexInputs("Read the files", files)
	if len(inputs) != 2 || inputs[1]["type"] != "localImage" || inputs[1]["path"] != image.Path {
		t.Fatalf("Codex image inputs did not match the selected images: %v", inputs)
	}
}
