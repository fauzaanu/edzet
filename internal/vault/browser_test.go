package vault

import (
	"strings"
	"testing"

	"edzet/internal/browser/trail"
)

func TestBrowserFrontmatterRoundTripPreservesOpaqueKeys(t *testing.T) {
	t.Parallel()
	raw := `---
edzet: 1
kind: browser
title: Energy Storage Research
active_node: n4
zoom: 1.25
appearance: dark
viewport: tablet
tags:
  - energy
  - research
external_tool: keep-me
---

## Trail

- [n1] [Energy Storage](https://en.wikipedia.org/wiki/Energy_storage) *(active)*
`
	f, err := Parse("research.edzet", []byte(raw))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if f.String("kind") != "browser" {
		t.Fatalf("kind = %q, want browser", f.String("kind"))
	}
	meta := f.BrowserMeta()
	if meta.ActiveNode != "n4" || meta.Zoom != 1.25 || meta.Appearance != "dark" || meta.Viewport != "tablet" {
		t.Fatalf("BrowserMeta = %+v", meta)
	}

	meta.ActiveNode = "n1"
	meta.Zoom = 1.5
	meta.Appearance = "light"
	meta.Viewport = "desktop"
	if err := f.SetBrowserMeta(meta); err != nil {
		t.Fatalf("SetBrowserMeta: %v", err)
	}

	data, err := f.Bytes()
	if err != nil {
		t.Fatalf("Bytes: %v", err)
	}
	reparsed, err := Parse("research.edzet", data)
	if err != nil {
		t.Fatalf("re-Parse: %v", err)
	}
	gotMeta := reparsed.BrowserMeta()
	if gotMeta != meta {
		t.Fatalf("round-trip BrowserMeta = %+v, want %+v", gotMeta, meta)
	}
	if reparsed.String("external_tool") != "keep-me" {
		t.Fatalf("opaque frontmatter key lost: %q", reparsed.String("external_tool"))
	}
	var tags []string
	if ok, err := reparsed.Decode("tags", &tags); !ok || err != nil || len(tags) != 2 {
		t.Fatalf("tags lost: ok=%v err=%v tags=%v", ok, err, tags)
	}

	// Clearing active_node removes the key cleanly.
	meta.ActiveNode = ""
	if err := reparsed.SetBrowserMeta(meta); err != nil {
		t.Fatalf("SetBrowserMeta empty active_node: %v", err)
	}
	if reparsed.Has(trail.FrontmatterActiveNode) {
		t.Fatal("expected active_node to be removed when empty")
	}
	outBytes, err := reparsed.Bytes()
	if err != nil {
		t.Fatalf("Bytes: %v", err)
	}
	if strings.Contains(string(outBytes), "active_node:") {
		t.Fatalf("active_node still serialized:\n%s", string(outBytes))
	}
}
