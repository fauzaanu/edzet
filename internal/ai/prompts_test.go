package ai

import (
	"strings"
	"testing"

	"edzet/internal/model"
)

func TestChatPromptStatesActiveFolderAndWorkspaceRules(t *testing.T) {
	folder := &ActiveFolder{Name: "dhivehi letter", Path: "/Users/writer/Documents/dhivehi letter"}
	blank := ChatPrompt(WritingContext{Folder: folder, HTMLDesign: true}, Scope{ProjectID: "project-1"}, "Write a letter")
	for _, want := range []string{
		"Scope: project=project-1 document=none",
		`Active folder: "dhivehi letter" (project=project-1)`,
		`Working directory: "/Users/writer/Documents/dhivehi letter"`,
		"Open document: none.",
		"in project=project-1 with Edzet MCP tools",
		"edzet_create_document", "edzet_update_document_design",
		"NEVER write standalone .html",
		"NEVER create folders or write files outside the user's Edzet folders",
		"edzet_list_projects",
		`edzet_call_tool {"name":"edzet_...","arguments":{...}}`,
	} {
		if !strings.Contains(blank, want) {
			t.Errorf("blank folder prompt lacks %q:\n%s", want, blank)
		}
	}

	open := ChatPrompt(WritingContext{Folder: folder, Open: &OpenItem{ID: "doc-1", Title: "Letter"}},
		Scope{ProjectID: "project-1", DocumentID: "doc-1"}, "Polish it")
	if !strings.Contains(open, `Open document: id=doc-1 title="Letter"`) || strings.Contains(open, "Open document: none") {
		t.Errorf("open document prompt:\n%s", open)
	}
	if strings.Contains(open, "edzet_update_document_design") {
		t.Errorf("prompt names HTML Design tools while the plugin is off:\n%s", open)
	}

	hostile := ChatPrompt(WritingContext{Folder: &ActiveFolder{Name: "a\nb", Path: "/x/a\nb"}}, Scope{ProjectID: "p"}, "Hi")
	if !strings.Contains(hostile, `Active folder: "a b"`) || !strings.Contains(hostile, `Working directory: "/x/a b"`) {
		t.Errorf("folder name added prompt lines:\n%s", hostile)
	}
}

func TestHTMLDesignPromptExplainsCSSRestrictions(t *testing.T) {
	prompt := HTMLDesignPrompt(WritingContext{}, model.DocumentNote, "Report", "Make it readable")
	for _, want := range []string{"UTF-8", "64 KiB", "<", "backslashes", "controls", "@import", "javascript:", "url()", "local/data", "src()", "image()", "image-set()"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("missing restriction %q", want)
		}
	}
}
