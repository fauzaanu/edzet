package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"edzet/internal/ai"
	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/skills"
	"edzet/internal/testutil"
)

func TestRunScopedReadAttachment(t *testing.T) {
	testutil.RequireDesktopSession(t)
	dir := t.TempDir()
	w, exports, _ := testWorkspace(t, dir)
	loop, err := StartLoopback(w, exports, plugins.NewManager(dir, nil), skills.NewManager(dir, w.OpenVaultPath, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer loop.Close()
	bin := t.TempDir()
	fakeName, fakeScript := "codex", "#!/bin/sh\nexit 0\n"
	if runtime.GOOS == "windows" {
		fakeName, fakeScript = "codex.cmd", "@exit /b 0\r\n"
	}
	if err := os.WriteFile(filepath.Join(bin, fakeName), []byte(fakeScript), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	grants := make(chan ai.Access, 1)
	release := make(chan struct{})
	runner := ai.NewRunner(dir, func(ctx context.Context, readOnly bool, files []ai.AttachedFile, emit func(ai.Event)) (ai.Access, func()) {
		access, revoke := loop.Grant(ctx, readOnly, files, emit)
		grants <- access
		select {
		case <-release:
		case <-ctx.Done():
		}
		return access, revoke
	}, nil, nil)
	defer runner.Close()
	defer close(release)

	source := export.Document{Title: "Research", Language: "en", Direction: "ltr",
		Blocks: []export.Block{{Text: "Research attachment body"}}}
	docx, err := export.Render(t.Context(), source, model.ExportDOCX)
	if err != nil {
		t.Fatal(err)
	}
	inputs := map[string][]byte{"research.docx": docx, "research.html": []byte("<p>Research <b>attachment</b> body</p><script>Ignored</script>")}
	if runtime.GOOS == "darwin" {
		pdf, err := export.Render(t.Context(), source, model.ExportPDF)
		if err != nil {
			t.Fatal(err)
		}
		inputs["research.pdf"] = pdf
	}
	pointers := make([]ai.ChatAttachment, 0, len(inputs))
	for name, data := range inputs {
		pointer, err := runner.StageAttachmentBytes(name, base64.StdEncoding.EncodeToString(data))
		if err != nil {
			t.Fatal(err)
		}
		pointers = append(pointers, pointer)
	}
	other, err := runner.StageAttachmentBytes("other.txt", base64.StdEncoding.EncodeToString([]byte("Unattached output")))
	if err != nil {
		t.Fatal(err)
	}
	_, err = runner.Start(ai.Request{Harness: "codex", ReadOnly: true, Prompt: "Read the attachments", Attachments: pointers})
	if err != nil {
		t.Fatal(err)
	}
	var access ai.Access
	select {
	case access = <-grants:
	case <-time.After(3 * time.Second):
		t.Fatal("run did not receive an MCP grant")
	}
	session := overHTTP(t, access.URL+"?mode=full", access.Token)
	tools := catalog(t, session)
	if !strings.Contains(tools["edzet_read_attachment"], `"readOnlyHint":true`) || tools["edzet_update_document"] != "" {
		t.Fatal("unexpected read-only run catalog")
	}
	root := overHTTP(t, loop.URL+"?mode=full", loop.Token)
	if catalog(t, root)["edzet_read_attachment"] != "" {
		t.Fatal("attachment tool appeared in the external catalog")
	}
	for _, pointer := range pointers {
		args, _ := json.Marshal(attachmentInput{Path: pointer.Path})
		result := successful(t, session, "read_attachment", string(args))
		var content attachmentText
		if json.Unmarshal(result, &content) != nil || !strings.Contains(strings.ReplaceAll(content.Markdown, "**", ""), "Research attachment body") ||
			strings.Contains(content.Markdown, "Ignored") {
			t.Fatalf("%s returned %s", pointer.Name, result)
		}
	}
	for _, path := range []string{other.Path, "/etc/passwd", pointers[0].Path + "/../" + filepath.Base(pointers[0].Path)} {
		args, _ := json.Marshal(attachmentInput{Path: path})
		if result := call(t, session, "read_attachment", string(args)); !result.IsError {
			t.Fatalf("served an unattached path %q", path)
		}
	}
}
