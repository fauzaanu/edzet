package export

import (
	"strings"
	"testing"
)

func TestSanitizeHTML(t *testing.T) {
	t.Parallel()
	input := `<div class="callout" dir="rtl" lang="dv" data-callout="note" onclick="alert(1)">
<p>Safe text</p>
<script>evil()</script>
<iframe src="https://evil.example"></iframe>
<object data="x"></object>
<embed src="x">
<form action="https://evil.example"><input type="text"><button>Send</button></form>
<a href="javascript:alert(1)">bad link</a>
<a href="vbscript:msgbox(1)">vb link</a>
<a href="https://edzet.com">good link</a>
<img src="data:image/png;base64,AAAA" onerror="alert(2)">
<img src="data:text/html,<script>x</script>">
<ul><li><input type="checkbox" checked onclick="bad()"> Done</li></ul>
<table><tr><th colspan="2">H</th></tr><tr><td>A</td><td>B</td></tr></table>
</div>`

	got := SanitizeHTML(input)
	for _, forbidden := range []string{"<script", "<iframe", "<object", "<embed", "<form", "<button", "onclick", "onerror", "javascript:", "vbscript:", "data:text/html"} {
		if strings.Contains(strings.ToLower(got), forbidden) {
			t.Errorf("SanitizeHTML leaked %q in output:\n%s", forbidden, got)
		}
	}
	for _, required := range []string{`class="callout"`, `dir="rtl"`, `lang="dv"`, `data-callout="note"`, `Safe text`, `https://edzet.com`, `data:image/png;base64,AAAA`, `type="checkbox"`, `disabled=""`, `<table>`, `colspan="2"`} {
		if !strings.Contains(got, required) {
			t.Errorf("SanitizeHTML dropped safe content %q in output:\n%s", required, got)
		}
	}
}

func TestHTMLUsesSanitizedRenderedHTML(t *testing.T) {
	t.Parallel()
	doc := Document{
		Title:        "Custom Rendered",
		Language:     "en",
		Direction:    "ltr",
		RenderedHTML: `<section class="custom-block" data-plugin="slides"><p>Slide 1</p><script>alert(1)</script></section>`,
		Blocks:       []Block{{Text: "raw markdown that should not be rendered"}},
	}
	out, err := HTML(doc)
	if err != nil {
		t.Fatalf("HTML failed: %v", err)
	}
	text := string(out)
	if !strings.Contains(text, `class="custom-block"`) || !strings.Contains(text, `Slide 1`) {
		t.Fatalf("expected RenderedHTML in output:\n%s", text)
	}
	if strings.Contains(text, "<script>") {
		t.Fatalf("script tag not stripped:\n%s", text)
	}
	if strings.Contains(text, "raw markdown that should not be rendered") {
		t.Fatalf("raw markdown block should be bypassed when RenderedHTML is set:\n%s", text)
	}
}

func TestSanitizeHTMLKeepsDocmodelMarkup(t *testing.T) {
	t.Parallel()
	input := `<p class="ez-p ez-style-Quote" id="intro" data-ez-tabs="720tw:end:dot" style="text-align:center;color:#ff0000;background:url(https://x.example/a.png);font-family:'MV Faseyha'">Text <a class="ez-pageref" data-ez-pageref="sec" href="#sec"></a></p>` +
		`<span style="width:expression(alert(1))">x</span><div style="color:red;behavior:url(x.htc)">y</div><div style="color:\72 ed">z</div>` +
		`<math display="block"><mfrac><mi>a</mi><mn>2</mn></mfrac></math>`
	got := SanitizeHTML(input)
	for _, want := range []string{`class="ez-p ez-style-Quote"`, `id="intro"`, `data-ez-tabs="720tw:end:dot"`, `data-ez-pageref="sec"`,
		`text-align:center`, `color:#ff0000`, `font-family:&#39;MV Faseyha&#39;`, `<math display="block">`, `<mfrac>`, `<mi>a</mi>`, `style="color:red"`} {
		if !strings.Contains(got, want) {
			t.Errorf("dropped %q:\n%s", want, got)
		}
	}
	for _, bad := range []string{"url(", "expression", "behavior", `\72`} {
		if strings.Contains(got, bad) {
			t.Errorf("kept %q:\n%s", bad, got)
		}
	}
}
