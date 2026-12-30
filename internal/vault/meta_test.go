package vault

import (
	"reflect"
	"strings"
	"testing"
)

func TestFileMetaRoundTripAndIsolation(t *testing.T) {
	t.Parallel()
	raw := `---
edzet: 1
kind: presentation
title: Quarterly Deck
custom_unknown_key: keep-me
---

# Slide 1
`
	f, err := Parse("deck.edzet", []byte(raw))
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if got := f.Meta("slides"); got != nil {
		t.Fatalf("expected nil meta before set, got %v", got)
	}
	if got := f.AllMeta(); got != nil {
		t.Fatalf("expected nil AllMeta before set, got %v", got)
	}

	if err := f.SetMeta("slides", map[string]any{"theme": "dark", "ratio": "16:9"}); err != nil {
		t.Fatalf("SetMeta failed: %v", err)
	}
	if err := f.SetMeta("org.example:tags", map[string]any{"pinned": true}); err != nil {
		t.Fatalf("SetMeta second namespace failed: %v", err)
	}

	data, err := f.Bytes()
	if err != nil {
		t.Fatalf("Bytes failed: %v", err)
	}
	reparsed, err := Parse("deck.edzet", data)
	if err != nil {
		t.Fatalf("re-Parse failed: %v", err)
	}

	// Core and opaque unknown keys are preserved untouched.
	if reparsed.String("kind") != "presentation" {
		t.Fatalf("kind lost: %q", reparsed.String("kind"))
	}
	if reparsed.String("title") != "Quarterly Deck" {
		t.Fatalf("title lost: %q", reparsed.String("title"))
	}
	if reparsed.String("custom_unknown_key") != "keep-me" {
		t.Fatalf("opaque unknown key lost: %q", reparsed.String("custom_unknown_key"))
	}
	if strings.TrimSpace(reparsed.Body) != "# Slide 1" {
		t.Fatalf("body changed: %q", reparsed.Body)
	}

	slidesMeta := reparsed.Meta("slides")
	wantSlides := map[string]any{"theme": "dark", "ratio": "16:9"}
	if !reflect.DeepEqual(slidesMeta, wantSlides) {
		t.Fatalf("slides meta = %#v, want %#v", slidesMeta, wantSlides)
	}

	// Merge update and nil-value deletion.
	if err := reparsed.SetMeta("slides", map[string]any{"theme": "light", "ratio": nil}); err != nil {
		t.Fatalf("SetMeta merge failed: %v", err)
	}
	wantMerged := map[string]any{"theme": "light"}
	if !reflect.DeepEqual(reparsed.Meta("slides"), wantMerged) {
		t.Fatalf("merged slides meta = %#v, want %#v", reparsed.Meta("slides"), wantMerged)
	}

	// DeleteMeta single key removes namespace when empty.
	if err := reparsed.DeleteMeta("slides", "theme"); err != nil {
		t.Fatalf("DeleteMeta key failed: %v", err)
	}
	if reparsed.Meta("slides") != nil {
		t.Fatalf("expected slides namespace removed, got %#v", reparsed.Meta("slides"))
	}
	if reparsed.Meta("org.example:tags") == nil {
		t.Fatalf("expected sibling namespace to remain")
	}

	// DeleteMeta entire namespace removes top-level meta key cleanly.
	if err := reparsed.DeleteMeta("org.example:tags", ""); err != nil {
		t.Fatalf("DeleteMeta namespace failed: %v", err)
	}
	if reparsed.Has("meta") {
		t.Fatalf("expected top-level meta key to be deleted when empty")
	}
	if reparsed.AllMeta() != nil {
		t.Fatalf("expected AllMeta nil when empty")
	}
}

func TestFileMetaValidation(t *testing.T) {
	t.Parallel()
	var f File
	invalid := []string{
		"",
		"Uppercase",
		"-leading-dash",
		"has space",
		"has/slash",
		strings.Repeat("a", 65),
		"edzet",
		"kind",
		"style_id",
		"custom_type_id",
		"html_css",
		"direction",
		"title",
	}
	for _, ns := range invalid {
		if err := f.SetMeta(ns, map[string]any{"k": "v"}); err == nil {
			t.Errorf("SetMeta(%q) succeeded, expected error", ns)
		}
		if err := f.DeleteMeta(ns, "k"); err == nil {
			t.Errorf("DeleteMeta(%q) succeeded, expected error", ns)
		}
	}
}
