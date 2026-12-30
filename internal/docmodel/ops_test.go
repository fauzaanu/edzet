package docmodel

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

var d2 = Layout{Dialect: 2}

func refOf(t *testing.T, body string, match func(*Block) bool) string {
	t.Helper()
	doc := Parse(body, d2, Options{})
	var ref string
	eachBlock(doc.Blocks, func(b *Block) {
		if ref == "" && match(b) {
			ref = b.Ref
		}
	})
	if ref == "" {
		t.Fatal("block not found")
	}
	return ref
}

func byText(text string) func(*Block) bool {
	return func(b *Block) bool { return b.Kind != KindListItem && strings.Contains(PlainText(b.Inlines), text) }
}

func TestEditBlocks(t *testing.T) {
	t.Parallel()
	body := "# Title\n\nFirst paragraph.\n\n{align=center}\nSecond paragraph.\n\n- item one\n- item two\n\n> quoted text\n"
	first := refOf(t, body, byText("First"))
	second := refOf(t, body, byText("Second"))
	quoted := refOf(t, body, byText("quoted"))
	cases := []struct {
		name string
		ops  []EditOp
		want string
	}{
		{"set attrs on bare paragraph", []EditOp{{Op: "set_attributes", Ref: first, Attrs: map[string]any{"align": "justify", "spaceAfter": "12pt"}}},
			"# Title\n\n{align=justify spaceAfter=12pt}\nFirst paragraph."},
		{"merge attrs on attr line", []EditOp{{Op: "set_attributes", Ref: second, Attrs: map[string]any{"align": nil, "style": "Quote"}}},
			"{.Quote}\nSecond paragraph."},
		{"remove attr line", []EditOp{{Op: "set_attributes", Ref: second, Attrs: map[string]any{"align": nil}}},
			"First paragraph.\n\nSecond paragraph."},
		{"replace", []EditOp{{Op: "replace", Ref: first, Markdown: "New text."}}, "# Title\n\nNew text.\n\n{align"},
		{"insert after and before", []EditOp{{Op: "insert_after", Ref: first, Markdown: "After."}, {Op: "insert_before", Ref: first, Markdown: "Before."}},
			"Before.\n\nFirst paragraph.\n\nAfter.\n\n{align"},
		{"delete", []EditOp{{Op: "delete", Ref: first}}, "# Title\n\n{align=center}"},
		{"format text", []EditOp{{Op: "format_text", Ref: first, Match: "paragraph", Attrs: map[string]any{"bold": true}}}, "First [paragraph]{bold=true}."},
		{"wrap", []EditOp{{Op: "wrap", From: first, To: second, Container: "callout", Attrs: map[string]any{"type": "note"}}},
			":::callout{type=note}\nFirst paragraph.\n\n{align=center}\nSecond paragraph.\n:::"},
		{"insert in quote keeps prefix", []EditOp{{Op: "insert_after", Ref: quoted, Markdown: "more"}}, "> quoted text\n>\n> more"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, _, err := EditBlocks(body, d2, c.ops)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out, c.want) {
				t.Fatalf("got:\n%s\nwant to contain:\n%s", out, c.want)
			}
		})
	}
}

func TestEditBlocksRejects(t *testing.T) {
	t.Parallel()
	body := "First.\n\nSecond.\n\n- a\n- b\n"
	first := refOf(t, body, byText("First"))
	item := refOf(t, body, func(b *Block) bool { return b.Kind == KindListItem })
	bad := [][]EditOp{
		{{Op: "replace", Ref: "b1:00000000", Markdown: "x"}},
		{{Op: "set_attributes", Ref: first, Attrs: map[string]any{"onclick": "x"}}},
		{{Op: "set_attributes", Ref: first, Attrs: map[string]any{"size": "9999pt"}}},
		{{Op: "set_attributes", Ref: item, Attrs: map[string]any{"align": "center"}}},
		{{Op: "replace", Ref: first, Markdown: "x"}, {Op: "delete", Ref: first}},
		{{Op: "format_text", Ref: first, Match: "missing", Attrs: map[string]any{"bold": true}}},
		{{Op: "explode", Ref: first}},
		{{Op: "replace", Ref: first, Markdown: "ok"}, {Op: "replace", Ref: "stale", Markdown: "x"}},
	}
	for i, ops := range bad {
		out, _, err := EditBlocks(body, d2, ops)
		var problems Problems
		if err == nil || !errors.As(err, &problems) && i != 0 {
			t.Errorf("case %d: expected a rejection, got %v", i, err)
		}
		if out != body {
			t.Errorf("case %d: body changed on rejection", i)
		}
	}
	if _, _, err := EditBlocks(body, Layout{Dialect: 1}, []EditOp{{Op: "delete", Ref: first}}); err == nil {
		t.Error("dialect 1 must be rejected")
	}
	many := make([]EditOp, 65)
	if _, _, err := EditBlocks(body, d2, many); err == nil {
		t.Error("more than 64 operations must be rejected")
	}
}

func TestRefsAreStable(t *testing.T) {
	t.Parallel()
	a := Parse("One.\n\nTwo.\n", d2, Options{})
	b := Parse("One.\n\nTwo changed.\n", d2, Options{})
	if a.Blocks[0].Ref != b.Blocks[0].Ref || a.Blocks[1].Ref == b.Blocks[1].Ref {
		t.Fatalf("refs: %s %s / %s %s", a.Blocks[0].Ref, a.Blocks[1].Ref, b.Blocks[0].Ref, b.Blocks[1].Ref)
	}
	if !strings.HasPrefix(a.Blocks[0].Ref, "b1:") || len(a.Blocks[0].Ref) != 11 {
		t.Fatalf("ref format %q", a.Blocks[0].Ref)
	}
}

func TestPatchLayout(t *testing.T) {
	t.Parallel()
	current := json.RawMessage(`{"dialect":2,"page":{"size":"A4"},"x-custom":{"keep":true},"styles":{"Lead":{"size":"13pt"}}}`)
	out, err := PatchLayout(current, json.RawMessage(`{"page":{"orientation":"landscape"},"styles":{"Lead":null,"Body":{"align":"justify"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	_ = json.Unmarshal(out, &got)
	if got["x-custom"] == nil || got["page"].(map[string]any)["size"] != "A4" || got["page"].(map[string]any)["orientation"] != "landscape" {
		t.Fatalf("patch result %s", out)
	}
	styles := got["styles"].(map[string]any)
	if _, ok := styles["Lead"]; ok || styles["Body"] == nil {
		t.Fatalf("styles %v", styles)
	}
	for _, bad := range []string{`{"page":{"size":"Huge"}}`, `{"styles":{"A":{"basedOn":"B"},"B":{"basedOn":"A"}}}`, `{"defaults":{"size":"-4pt"}}`, `{"dialect":3}`} {
		if _, err := PatchLayout(current, json.RawMessage(bad)); err == nil {
			t.Errorf("patch %s should fail", bad)
		}
	}
}

func TestUpgradeKeepsText(t *testing.T) {
	t.Parallel()
	sources := []string{
		"Cost $5 and $x$ here {page} [^1] and {a=b}\n",
		"    code\n    more\n\ntext\n",
		"> quote $q$\n>\n>     code in quote\n",
		"- item {tab}\n\n      code in item\n",
		"\tTabbed paragraph\twith tabs\t\n",
		":::callout\n$$\n[^n]: x\n",
		"Already \\$ escaped and `code $x$` and <https://x.y/{a}>\n",
	}
	for _, src := range sources {
		up, _ := Upgrade(src)
		before := RenderedText(Parse(src, Layout{Dialect: 1}, Options{}))
		after := RenderedText(Parse(up, d2, Options{}))
		if before != after {
			t.Errorf("upgrade of %q changed text\nupgraded: %q\nbefore: %q\nafter:  %q", src, up, before, after)
		}
	}
}

func TestReport(t *testing.T) {
	t.Parallel()
	body := "# One\n\n{size=14pt color=red}\nA\n\n{size=14pt color=red}\nB\n\n{size=14pt color=red}\nC\n\n## Two\n\n[x]{font=\"Missing Font\"}\n"
	doc := Parse(body, d2, Options{})
	r := Report(doc, ResolveBase{}, map[string]FontCoverage{"Source Serif 4": {Latin: true}, "Faruma": {Thaana: true}})
	if len(r.Outline) != 2 || r.Outline[1].Text != "Two" {
		t.Errorf("outline %+v", r.Outline)
	}
	if len(r.Suggestions) != 1 || len(r.Suggestions[0].Refs) != 3 {
		t.Errorf("suggestions %+v", r.Suggestions)
	}
	if len(r.MissingFonts) != 1 || r.MissingFonts[0] != "Missing Font" {
		t.Errorf("missing fonts %v", r.MissingFonts)
	}
}

func TestSyntaxReference(t *testing.T) {
	t.Parallel()
	for _, topic := range append(SyntaxTopics(), "") {
		text, err := SyntaxReference(topic)
		if err != nil || len(text) < 200 {
			t.Errorf("topic %q: %v", topic, err)
		}
	}
	if _, err := SyntaxReference("nope"); err == nil {
		t.Error("unknown topic must fail")
	}
}

func TestPresets(t *testing.T) {
	t.Parallel()
	for _, name := range Presets() {
		raw, _, ok := Preset(name)
		if !ok || Dialect(raw) != 2 {
			t.Errorf("preset %s", name)
		}
		if w := ValidateLayout(mustAny(raw)); len(w) != 0 {
			t.Errorf("preset %s invalid: %v", name, w)
		}
	}
}

func mustAny(raw json.RawMessage) any {
	var v any
	_ = json.Unmarshal(raw, &v)
	return v
}

func TestMath(t *testing.T) {
	t.Parallel()
	out, err := RenderMath(`\frac{1}{2}`, false)
	if err != nil || !strings.Contains(out, "<math") || !strings.Contains(out, "<mfrac>") {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := RenderMath(`\frac{1}{`, false); err == nil {
		t.Fatal("broken formula must fail")
	}
	if out, _ := RenderMath(`\href{javascript:alert(1)}{x}`, false); strings.Contains(out, "javascript:") {
		t.Fatal("trust must stay off")
	}
}

// The Go engine runs the same Temml build the frontend bundles.
func TestTemmlMatchesFrontend(t *testing.T) {
	t.Parallel()
	vendored, _ := assets.ReadFile("assets/temml.min.js")
	frontend, err := os.ReadFile("../../frontend/node_modules/temml/dist/temml.min.js")
	if err != nil {
		t.Skip("frontend dependencies are not installed")
	}
	if string(vendored) != string(frontend) {
		t.Fatal("internal/docmodel/assets/temml.min.js differs from the frontend temml package")
	}
	pkg, _ := os.ReadFile("../../frontend/package.json")
	if !strings.Contains(string(pkg), `"temml": "`+TemmlVersion+`"`) {
		t.Fatalf("frontend/package.json does not pin temml %s", TemmlVersion)
	}
}
