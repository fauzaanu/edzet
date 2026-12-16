package trail

import (
	"reflect"
	"strings"
	"testing"
)

const issue127Sample = `## Trail

- [n1] [Wikipedia: Energy Storage](https://en.wikipedia.org/wiki/Energy_storage)
  - [n2] [Page 1: Grid-Scale Batteries](https://en.wikipedia.org/wiki/Battery_storage_power_station)
    - [n3] [Page 1B: LFP Chemistry](https://en.wikipedia.org/wiki/Lithium_iron_phosphate_battery)
  - [n4] [Page 2: Pumped Hydro](https://en.wikipedia.org/wiki/Pumped-storage_hydroelectricity) *(active)*

## Annotations

### [n2] Page 1: Grid-Scale Batteries
> "Grid-scale battery installations doubled globally in 2025."
<!-- edzet-anchor: {"id":"c1","node":"n2","selector":"main p:nth-of-type(4)","exact":"Grid-scale battery installations doubled globally in 2025.","prefix":"According to IEA, ","suffix":" across utility grids","color":"amber"} -->
Use this stat in the intro paragraph of our report.
`

func TestParseAndSerializeLosslessIssue127Format(t *testing.T) {
	doc, err := ParseMarkdown(issue127Sample)
	if err != nil {
		t.Fatalf("ParseMarkdown failed: %v", err)
	}
	if doc.Meta.ActiveNode != "n4" {
		t.Fatalf("ActiveNode = %q, want n4", doc.Meta.ActiveNode)
	}
	if len(doc.Nodes) != 4 {
		t.Fatalf("len(Nodes) = %d, want 4", len(doc.Nodes))
	}
	wantParents := map[string]string{"n1": "", "n2": "n1", "n3": "n2", "n4": "n1"}
	for _, n := range doc.Nodes {
		if n.ParentID != wantParents[n.ID] {
			t.Errorf("node %s ParentID = %q, want %q", n.ID, n.ParentID, wantParents[n.ID])
		}
		if (n.ID == "n4") != n.Active {
			t.Errorf("node %s Active = %v", n.ID, n.Active)
		}
	}
	if len(doc.Annotations) != 1 {
		t.Fatalf("len(Annotations) = %d, want 1", len(doc.Annotations))
	}
	ann := doc.Annotations[0]
	if ann.ID != "c1" || ann.NodeID != "n2" || ann.Color != "amber" ||
		ann.Selector != "main p:nth-of-type(4)" ||
		ann.Exact != "Grid-scale battery installations doubled globally in 2025." ||
		ann.Prefix != "According to IEA, " ||
		ann.Suffix != " across utility grids" ||
		ann.Quote != "Grid-scale battery installations doubled globally in 2025." ||
		ann.Body != "Use this stat in the intro paragraph of our report." {
		t.Fatalf("unexpected annotation: %+v", ann)
	}

	got := doc.SerializeMarkdown()
	if got != issue127Sample {
		t.Fatalf("round-trip mismatch:\ngot:\n%s\nwant:\n%s", got, issue127Sample)
	}
}

func TestSpecialCharsInTitlesAndURLsAndMultilineAnnotations(t *testing.T) {
	doc := NewDocument()
	n1 := doc.AddRoot("https://en.wikipedia.org/wiki/Mercury_(planet)", `Mercury [Planet] \ Overview`)
	if _, err := doc.AddAnnotation(Annotation{
		NodeID:       n1.ID,
		ElementLabel: "Infobox Table [2025]",
		Selector:     "table.infobox",
		Rect:         &AnchorRect{X: 0.25, Y: 0.5},
		Color:        "blue",
		Body:         "First paragraph.\n\n> Quoted inside body note.\n\nSecond paragraph.",
	}); err != nil {
		t.Fatalf("AddAnnotation element: %v", err)
	}
	if _, err := doc.AddAnnotation(Annotation{
		NodeID:    n1.ID,
		PageLevel: true,
		Color:     "violet",
		Body:      "General page observation.",
	}); err != nil {
		t.Fatalf("AddAnnotation page note: %v", err)
	}
	if _, err := doc.AddAnnotation(Annotation{
		NodeID:     n1.ID,
		Exact:      "Line one\nLine two",
		Quote:      "Line one\nLine two",
		Color:      "rose",
		Unanchored: true,
		Body:       "Needs re-anchoring.",
	}); err != nil {
		t.Fatalf("AddAnnotation multiline quote: %v", err)
	}

	md := doc.SerializeMarkdown()
	if !strings.Contains(md, `> [Element: Infobox Table [2025]]`) {
		t.Fatalf("missing element placeholder:\n%s", md)
	}
	if !strings.Contains(md, `> [Page note]`) {
		t.Fatalf("missing page note placeholder:\n%s", md)
	}

	reparsed, err := ParseMarkdown(md)
	if err != nil {
		t.Fatalf("ParseMarkdown failed: %v\nmarkdown:\n%s", err, md)
	}
	if !reflect.DeepEqual(doc.Nodes, reparsed.Nodes) {
		t.Fatalf("nodes mismatch:\ngot:  %+v\nwant: %+v", reparsed.Nodes, doc.Nodes)
	}
	if !reflect.DeepEqual(doc.Annotations, reparsed.Annotations) {
		t.Fatalf("annotations mismatch:\ngot:  %+v\nwant: %+v", reparsed.Annotations, doc.Annotations)
	}
}

func TestEmptyTrailAndAnnotations(t *testing.T) {
	doc, err := Parse("")
	if err != nil {
		t.Fatalf("Parse empty: %v", err)
	}
	if len(doc.Nodes) != 0 || len(doc.Annotations) != 0 {
		t.Fatalf("expected empty doc, got %+v", doc)
	}
	if doc.Meta.Zoom != 1 || doc.Meta.Appearance != "system" || doc.Meta.Viewport != "responsive" {
		t.Fatalf("unexpected default meta: %+v", doc.Meta)
	}
	md := doc.SerializeMarkdown()
	if md != "## Trail\n" {
		t.Fatalf("empty SerializeMarkdown = %q, want %q", md, "## Trail\n")
	}
	reparsed, err := ParseMarkdown(md)
	if err != nil || len(reparsed.Nodes) != 0 || len(reparsed.Annotations) != 0 {
		t.Fatalf("reparse empty failed: %v %+v", err, reparsed)
	}
}

func TestTrailOperationsBranchingDedupRemoveExtract(t *testing.T) {
	doc := NewDocument()
	n1 := doc.AddRoot("https://example.com/start", "Start")
	n2, err := doc.NavigateFrom(n1.ID, "https://example.com/a", "Page A")
	if err != nil {
		t.Fatal(err)
	}
	n3, err := doc.NavigateFrom(n2.ID, "https://example.com/a/deep", "Page A Deep")
	if err != nil {
		t.Fatal(err)
	}
	// Reload on current node deduplicates in place.
	reloaded, err := doc.NavigateFrom(n3.ID, "https://example.com/a/deep", "Page A Deep v2")
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.ID != n3.ID || reloaded.Title != "Page A Deep v2" || len(doc.Nodes) != 3 {
		t.Fatalf("reload did not dedup cleanly: %+v (len=%d)", reloaded, len(doc.Nodes))
	}
	// Branch from earlier node n1 without erasing n2/n3.
	n4, err := doc.NavigateFrom(n1.ID, "https://example.com/b", "Page B")
	if err != nil {
		t.Fatal(err)
	}
	if n4.ID != "n4" || n4.ParentID != n1.ID || len(doc.Nodes) != 4 {
		t.Fatalf("branch failed: %+v (len=%d)", n4, len(doc.Nodes))
	}
	// Navigating from n1 to existing child n2's URL activates n2 without duplicating.
	revisited, err := doc.NavigateFrom(n1.ID, "https://example.com/a", "")
	if err != nil {
		t.Fatal(err)
	}
	if revisited.ID != n2.ID || doc.Meta.ActiveNode != n2.ID || len(doc.Nodes) != 4 {
		t.Fatalf("child URL dedup failed: %+v active=%q len=%d", revisited, doc.Meta.ActiveNode, len(doc.Nodes))
	}
	// Add parallel root branch.
	n5 := doc.AddRoot("https://other.org/", "Other Root")
	if n5.ID != "n5" || n5.ParentID != "" || doc.Meta.ActiveNode != "n5" {
		t.Fatalf("AddRoot failed: %+v", n5)
	}
	if len(doc.Tree()) != 2 {
		t.Fatalf("expected 2 root branches, got %d", len(doc.Tree()))
	}

	// UpdateNodeMeta
	updated, err := doc.UpdateNodeMeta(n2.ID, "https://example.com/a-canonical", "Page A Canonical")
	if err != nil || updated.URL != "https://example.com/a-canonical" || updated.Title != "Page A Canonical" {
		t.Fatalf("UpdateNodeMeta failed: %v %+v", err, updated)
	}

	// Add annotations to n2 and n3.
	c1, err := doc.AddAnnotation(Annotation{NodeID: n2.ID, Exact: "Quote A", Body: "Note A"})
	if err != nil {
		t.Fatal(err)
	}
	c2, err := doc.AddAnnotation(Annotation{NodeID: n3.ID, Exact: "Quote Deep", Body: "Note Deep"})
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.AnnotationsForNode(n2.ID)) != 1 || doc.AnnotationsForNode(n2.ID)[0].ID != c1.ID {
		t.Fatalf("AnnotationsForNode(%s) mismatch", n2.ID)
	}

	// ExtractSingleNode remaps to n1 and copies only that node's annotations.
	doc.Meta.Zoom = 1.25
	doc.Meta.Appearance = "dark"
	doc.Meta.Viewport = "tablet"
	extracted, err := doc.ExtractSingleNode(n2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(extracted.Nodes) != 1 || extracted.Nodes[0].ID != "n1" || extracted.Nodes[0].ParentID != "" ||
		extracted.Nodes[0].URL != "https://example.com/a-canonical" || !extracted.Nodes[0].Active ||
		extracted.Meta.ActiveNode != "n1" || extracted.Meta.Zoom != 1.25 || extracted.Meta.Appearance != "dark" || extracted.Meta.Viewport != "tablet" {
		t.Fatalf("ExtractSingleNode node/meta mismatch: %+v", extracted)
	}
	if len(extracted.Annotations) != 1 || extracted.Annotations[0].NodeID != "n1" || extracted.Annotations[0].Body != "Note A" {
		t.Fatalf("ExtractSingleNode annotations mismatch: %+v", extracted.Annotations)
	}

	// RemoveNode re-parents children (n3 -> n1) and picks sane next active node.
	if err := doc.ActivateNode(n2.ID); err != nil {
		t.Fatal(err)
	}
	if err := doc.RemoveNode(n2.ID); err != nil {
		t.Fatal(err)
	}
	if doc.FindNode(n2.ID) != nil {
		t.Fatal("removed node still present")
	}
	reparented := doc.FindNode(n3.ID)
	if reparented == nil || reparented.ParentID != n1.ID {
		t.Fatalf("expected n3 to be reparented to n1, got %+v", reparented)
	}
	if doc.Meta.ActiveNode != n3.ID || !reparented.Active {
		t.Fatalf("expected active node to fall through to reparented child n3, got %q", doc.Meta.ActiveNode)
	}
	if len(doc.AnnotationsForNode(n2.ID)) != 0 || len(doc.AnnotationsForNode(n3.ID)) != 1 || doc.AnnotationsForNode(n3.ID)[0].ID != c2.ID {
		t.Fatalf("annotations after RemoveNode unexpected: %+v", doc.Annotations)
	}
}

func TestAnnotationCRUDAndHealing(t *testing.T) {
	doc := NewDocument()
	n1 := doc.AddRoot("https://example.com", "Example")
	ann, err := doc.AddAnnotation(Annotation{
		NodeID:   n1.ID,
		Selector: "article p:nth-of-type(2)",
		Exact:    "Hello world",
		Color:    "invalid-color",
		Body:     "Initial",
	})
	if err != nil {
		t.Fatal(err)
	}
	if ann.ID != "c1" || ann.Color != "amber" || ann.Quote != "Hello world" {
		t.Fatalf("AddAnnotation defaults failed: %+v", ann)
	}

	newBody := "Updated body"
	newColor := "green"
	updated, err := doc.UpdateAnnotation(ann.ID, AnnotationPatch{Body: &newBody, Color: &newColor})
	if err != nil || updated.Body != newBody || updated.Color != "green" {
		t.Fatalf("UpdateAnnotation failed: %v %+v", err, updated)
	}

	unanchored, err := doc.SetAnnotationUnanchored(ann.ID, true)
	if err != nil || !unanchored.Unanchored {
		t.Fatalf("SetAnnotationUnanchored failed: %v %+v", err, unanchored)
	}

	healed, err := doc.HealAnnotationSelector(ann.ID, "main p:nth-of-type(3)")
	if err != nil || healed.Selector != "main p:nth-of-type(3)" || healed.Unanchored {
		t.Fatalf("HealAnnotationSelector failed: %v %+v", err, healed)
	}

	pageNote, err := doc.ConvertToPageNote(ann.ID)
	if err != nil || !pageNote.PageLevel || pageNote.Unanchored || pageNote.Selector != "" || pageNote.Exact != "" {
		t.Fatalf("ConvertToPageNote failed: %v %+v", err, pageNote)
	}

	if err := doc.DeleteAnnotation(ann.ID); err != nil {
		t.Fatalf("DeleteAnnotation failed: %v", err)
	}
	if len(doc.Annotations) != 0 {
		t.Fatalf("expected 0 annotations, got %d", len(doc.Annotations))
	}
}

func TestFrontmatterAndStoredRoundTrip(t *testing.T) {
	extra := map[string]any{
		"tags":        []string{"research"},
		"active_node": "n2",
		"zoom":        1.5,
		"appearance":  "dark",
		"viewport":    "mobile",
	}
	meta := ParseMetaFromFrontmatter(extra)
	if meta.ActiveNode != "n2" || meta.Zoom != 1.5 || meta.Appearance != "dark" || meta.Viewport != "mobile" {
		t.Fatalf("ParseMetaFromFrontmatter = %+v", meta)
	}

	out := map[string]any{"custom_key": "keep"}
	WriteMetaToFrontmatter(out, BrowserSettingsMeta{ActiveNode: "", Zoom: 0, Appearance: "unknown", Viewport: ""})
	if _, exists := out["active_node"]; exists {
		t.Fatal("expected empty active_node to be omitted")
	}
	if out["zoom"] != 1.0 || out["appearance"] != "system" || out["viewport"] != "responsive" || out["custom_key"] != "keep" {
		t.Fatalf("WriteMetaToFrontmatter unexpected: %+v", out)
	}

	doc, err := ParseMarkdown(issue127Sample)
	if err != nil {
		t.Fatal(err)
	}
	doc.Meta.Zoom = 1.25
	doc.Meta.Appearance = "light"
	doc.Meta.Viewport = "desktop"
	stored := SerializeStored(doc)
	parsed, err := Parse(stored)
	if err != nil {
		t.Fatalf("Parse(SerializeStored) failed: %v", err)
	}
	if !reflect.DeepEqual(doc, parsed) {
		t.Fatalf("stored round-trip mismatch:\ngot:  %+v\nwant: %+v", parsed, doc)
	}
}
