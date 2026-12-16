package model

import (
	"slices"
	"testing"
)

func TestDocumentBrowserKind(t *testing.T) {
	if DocumentBrowser != "browser" {
		t.Fatalf("DocumentBrowser = %q, want %q", DocumentBrowser, "browser")
	}
	if !slices.Contains(BuiltinDocumentKinds, DocumentBrowser) {
		t.Fatalf("BuiltinDocumentKinds missing %q: %v", DocumentBrowser, BuiltinDocumentKinds)
	}
	if !IsValidDocumentKind(string(DocumentBrowser)) {
		t.Fatalf("IsValidDocumentKind(%q) = false, want true", DocumentBrowser)
	}
	if got := NormalizeDocumentKind("  BROWSER "); got != DocumentBrowser {
		t.Fatalf("NormalizeDocumentKind = %q, want %q", got, DocumentBrowser)
	}
}
