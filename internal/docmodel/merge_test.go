package docmodel

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestMergeFieldParsing(t *testing.T) {
	t.Parallel()
	body := strings.Join([]string{
		"Bare {{name}} and trimmed {{  Full Name  }} and Thaana {{ނަން}} and snake {{recipient_name}}.",
		`Modifiers: {{d1 | date:iso}} {{d2 | date:long}} {{d3 | date:dv}} {{d4 | format=date:dv}}.`,
		`Numbers: {{c1 | currency:mvr}} {{c2 | currency:USD}} {{c3 | currency:ABCDEF}} {{n1 | number}} {{n2 | number:0}} {{n3 | number:6}} {{p1 | percent}} {{p2 | percent:2}}.`,
		`All attrs: {{amt | format="currency:EUR" | dir=ltr | default="No \"value\" \\ yet" | sample="EUR 10.00"}}.`,
		`Escaped: \{{literal}} and {{{wrapped}}}.`,
	}, "\n\n") + "\n"

	doc := Parse(body, d2, Options{})
	if len(doc.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %+v", doc.Warnings)
	}

	fields := ExtractMergeFields(doc)
	wantNames := []string{
		"name", "Full Name", "ނަން", "recipient_name",
		"d1", "d2", "d3", "d4",
		"c1", "c2", "c3", "n1", "n2", "n3", "p1", "p2",
		"amt", "wrapped",
	}
	gotNames := make([]string, len(fields))
	byName := map[string]MergeFieldInfo{}
	for i, f := range fields {
		gotNames[i] = f.Name
		byName[f.Name] = f
	}
	if !reflect.DeepEqual(gotNames, wantNames) {
		t.Fatalf("names:\n got: %v\nwant: %v", gotNames, wantNames)
	}
	if byName["d1"].Format != "date:iso" || byName["d2"].Format != "date:long" || byName["d3"].Format != "date:dv" || byName["d4"].Format != "date:dv" {
		t.Errorf("date formats: %+v %+v %+v %+v", byName["d1"], byName["d2"], byName["d3"], byName["d4"])
	}
	if byName["c1"].Format != "currency:MVR" || byName["c2"].Format != "currency:USD" || byName["c3"].Format != "currency:ABCDEF" {
		t.Errorf("currency formats: %+v %+v %+v", byName["c1"], byName["c2"], byName["c3"])
	}
	if byName["n1"].Format != "number" || byName["n2"].Format != "number:0" || byName["n3"].Format != "number:6" {
		t.Errorf("number formats: %+v %+v %+v", byName["n1"], byName["n2"], byName["n3"])
	}
	if byName["p1"].Format != "percent" || byName["p2"].Format != "percent:2" {
		t.Errorf("percent formats: %+v %+v", byName["p1"], byName["p2"])
	}
	amt := byName["amt"]
	if amt.Format != "currency:EUR" || amt.Dir != "ltr" || amt.Default != `No "value" \ yet` || amt.Sample != "EUR 10.00" {
		t.Errorf("amt mismatch: %+v", amt)
	}

	// Verify escaped \{{literal}} stayed literal text and {{{wrapped}}} kept surrounding braces.
	lastPara := doc.Blocks[len(doc.Blocks)-1]
	if got := PlainText(lastPara.Inlines); got != "Escaped: {{literal}} and {{{wrapped}}}." {
		t.Errorf("escaped plain text: got %q", got)
	}
}

func TestMergeFieldEdgeCasesAndMalformedModifiers(t *testing.T) {
	t.Parallel()
	tooLong := strings.Repeat("a", 101)
	maxOK := strings.Repeat("ނ", 100)

	body := strings.Join([]string{
		"Empty {{}} and spaces {{   }} and unclosed {{open and multiline {{a\nb}} and too long {{" + tooLong + "}}.",
		"Max 100 runes: {{" + maxOK + "}}.",
		"Malformed mods: {{a | bogus}} {{b | dir=sideways}} {{c | format=unknown}} {{d | currency:123}} {{e | number:7}} {{f | }} {{g | default=two words}} {{h | date:dv | unknown=1}}.",
	}, "\n\n") + "\n"

	doc := Parse(body, d2, Options{})
	fields := ExtractMergeFields(doc)
	got := map[string]MergeFieldInfo{}
	for _, f := range fields {
		got[f.Name] = f
	}
	if _, ok := got[tooLong]; ok {
		t.Error("101-rune field name should not parse as merge field")
	}
	if _, ok := got[maxOK]; !ok {
		t.Error("100-rune Thaana field name should parse as merge field")
	}
	if got["h"].Format != "date:dv" {
		t.Errorf("valid modifier alongside invalid modifier should still apply, got %+v", got["h"])
	}
	badCount := 0
	for _, w := range doc.Warnings {
		if w.Code == WarnBadValue {
			badCount++
		}
	}
	if badCount != 8 {
		t.Errorf("expected 8 WarnBadValue warnings for malformed modifiers, got %d: %+v", badCount, doc.Warnings)
	}
}

func TestMergeFieldDialect1AndUpgrade(t *testing.T) {
	t.Parallel()
	src := "Hello {{name}} and {{amount | currency:MVR}} and {{page}}.\n"
	d1Doc := Parse(src, Layout{Dialect: 1}, Options{})
	if len(ExtractMergeFields(d1Doc)) != 0 {
		t.Fatalf("dialect 1 must not parse merge fields: %+v", ExtractMergeFields(d1Doc))
	}
	upgraded, changes := Upgrade(src)
	if len(changes) == 0 {
		t.Fatal("upgrade must escape dialect-1 {{...}} tokens")
	}
	before := RenderedText(Parse(src, Layout{Dialect: 1}, Options{}))
	after := RenderedText(Parse(upgraded, d2, Options{}))
	if before != after {
		t.Fatalf("upgrade changed rendered text:\nbefore: %q\nafter:  %q\nupgraded: %q", before, after, upgraded)
	}
	if len(ExtractMergeFields(Parse(upgraded, d2, Options{}))) != 0 {
		t.Fatalf("upgraded dialect-1 tokens should stay literal text: %q", upgraded)
	}
}

func TestFormatMergeTokenAndRoundTrip(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		attrs Props
		want  string
	}{
		{"ނަން", nil, "{{ނަން}}"},
		{"  Full Name  ", Props{}, "{{Full Name}}"},
		{"date", Props{"format": "date:dv", "dir": "rtl"}, "{{date | date:dv | dir=rtl}}"},
		{"amount", Props{"format": "currency:mvr", "dir": "ltr", "default": `0 "MVR" \`, "sample": "MVR 1,200.00"},
			`{{amount | currency:MVR | dir=ltr | default="0 \"MVR\" \\" | sample="MVR 1,200.00"}}`},
	}
	for _, c := range cases {
		tok := FormatMergeToken(c.name, c.attrs)
		if tok != c.want {
			t.Errorf("FormatMergeToken(%q, %v) = %q, want %q", c.name, c.attrs, tok, c.want)
		}
		doc := Parse(tok+"\n", d2, Options{})
		if len(doc.Warnings) != 0 {
			t.Errorf("round-trip warnings for %q: %+v", tok, doc.Warnings)
		}
		if len(doc.Blocks) != 1 || len(doc.Blocks[0].Inlines) != 1 {
			t.Fatalf("round-trip parse failed for %q", tok)
		}
		in := doc.Blocks[0].Inlines[0]
		if in.Kind != InlineField || in.Field != "merge" || in.Arg != strings.TrimSpace(c.name) {
			t.Fatalf("round-trip inline mismatch: %+v", in)
		}
		if got := FormatMergeToken(in.Arg, in.Attrs); got != c.want {
			t.Errorf("second round-trip = %q, want %q", got, c.want)
		}
	}
}

func TestFormatMergeValue(t *testing.T) {
	t.Parallel()
	cases := []struct {
		raw, format, want string
	}{
		{"2026-01-15", "date:iso", "2026-01-15"},
		{"2026-01-15", "date:long", "15 January 2026"},
		{"2026-01-15", "date:dv", "15 ޖަނަވަރީ 2026"},
		{"2026-01-15T09:30:00Z", "date:long", "15 January 2026"},
		{"not-a-date", "date:dv", "not-a-date"},
		{"1250", "currency:MVR", "MVR 1,250.00"},
		{"1234567.895", "currency:USD", "$1,234,567.90"},
		{"-100", "currency:USD", "-$100.00"},
		{"100", "currency:EUR", "EUR 100.00"},
		{"-42.5", "currency:MVR", "-MVR 42.50"},
		{"-0.001", "currency:MVR", "MVR 0.00"},
		{"1,234,567.8", "number", "1,234,567.8"},
		{"1234.567", "number:2", "1,234.57"},
		{"99.999", "number:2", "100.00"},
		{"1234.5", "number:0", "1,235"},
		{"15", "percent", "15%"},
		{"1250", "percent", "1250%"},
		{"15.5%", "percent:2", "15.50%"},
		{"-0.004", "percent:2", "0.00%"},
		{"abc", "currency:MVR", "abc"},
		{"abc", "number:2", "abc"},
		{"abc", "percent:1", "abc"},
	}
	for _, c := range cases {
		if got := FormatMergeValue(c.raw, c.format); got != c.want {
			t.Errorf("FormatMergeValue(%q, %q) = %q, want %q", c.raw, c.format, got, c.want)
		}
	}
}

func TestExtractMergeFieldsAllLocations(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("testdata/mail-merge.edzet")
	if err != nil {
		t.Fatal(err)
	}
	in := splitCase(t, data)
	layout, _ := ParseLayoutJSON(in.Layout)
	doc := Parse(in.Body, layout, Options{Direction: in.Direction})

	fields := ExtractMergeFields(doc)
	byName := map[string]MergeFieldInfo{}
	for _, f := range fields {
		byName[f.Name] = f
	}
	checks := map[string]string{
		"މައުޟޫޢު":      "body",
		"ނަން":          "body",
		"Full Name":     "body",
		"ތާރީޚް":        "body",
		"item":          "table",
		"qty":           "table",
		"amount":        "table",
		"discount":      "table",
		"recipient_name": "list",
		"email":         "list",
		"note":          "callout",
		"approver":      "footnote:fn1",
		"ref_no":        "header:default",
		"issue_date":    "header:default",
		"organization":  "footer:default",
		"recipient_id":  "watermark",
	}
	for name, wantLoc := range checks {
		f, ok := byName[name]
		if !ok {
			t.Errorf("missing extracted field %q", name)
			continue
		}
		if f.Count != 1 {
			t.Errorf("field %q count = %d, want 1", name, f.Count)
		}
		if !reflect.DeepEqual(f.Locations, []string{wantLoc}) {
			t.Errorf("field %q locations = %v, want [%s]", name, f.Locations, wantLoc)
		}
	}
	if _, ok := byName["not_a_field"]; ok {
		t.Error("escaped \\{{not_a_field}} must not be extracted")
	}

	// Test block-based header slot + duplicate occurrences across locations.
	layout2, _ := ParseLayoutJSON(json.RawMessage(`{
		"dialect": 2,
		"headers": {"first": {"center": {"blocks": "Header {{shared | sample=\"S\"}}\n"}}},
		"footers": {"default": {"start": "Footer {{shared}}"}},
		"watermark": {"text": "WM {{shared}}"}
	}`))
	doc2 := Parse("Body {{shared | dir=ltr}}.\n\n| A |\n|---|\n| {{shared}} |\n", layout2, Options{})
	f2 := ExtractMergeFields(doc2)
	if len(f2) != 1 {
		t.Fatalf("expected 1 unique field, got %+v", f2)
	}
	if f2[0].Count != 5 {
		t.Errorf("count = %d, want 5", f2[0].Count)
	}
	wantLocs := []string{"body", "table", "header:first", "footer:default", "watermark"}
	if !reflect.DeepEqual(f2[0].Locations, wantLocs) {
		t.Errorf("locations = %v, want %v", f2[0].Locations, wantLocs)
	}
	if f2[0].Dir != "ltr" || f2[0].Sample != "S" {
		t.Errorf("merged metadata mismatch: %+v", f2[0])
	}
}

func TestHTMLMergeRenderingAndBands(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("testdata/mail-merge.edzet")
	if err != nil {
		t.Fatal(err)
	}
	in := splitCase(t, data)
	layout, _ := ParseLayoutJSON(in.Layout)
	doc := Parse(in.Body, layout, Options{Direction: in.Direction})
	res := Resolve(doc, ResolveBase{})

	// 1. Template mode with WarnUnresolvedMerge=true emits warnings for all fields in body + headers/footers.
	chipHTML, chipWarns := HTML(res, HTMLOptions{Title: in.Title, Date: "2026-01-15", Bands: true, WarnUnresolvedMerge: true})
	if !strings.Contains(chipHTML, `class="ez-merge-field"`) || !strings.Contains(chipHTML, `data-ez-merge="ref_no"`) {
		t.Errorf("expected merge chips in body and header bands:\n%s", chipHTML)
	}
	unresolvedCount := 0
	for _, w := range chipWarns {
		if w.Code == WarnUnresolvedMerge {
			unresolvedCount++
		}
	}
	if unresolvedCount != 15 { // 12 in body/footnote + 2 in header + 1 in footer (watermark isn't in HTML)
		t.Errorf("expected 15 unresolved warnings in template mode with bands, got %d", unresolvedCount)
	}

	// 2. Resolved mode with values (including multiline, XSS attempt, date:dv, currency:MVR, missing with default, missing without default).
	values := map[string]string{
		"މައުޟޫޢު":    "ރަސްމީ ސިޓީ",
		"ނަން":        "އައިޝަތު <script>alert(1)</script>",
		"Full Name":   "Aishath\nMohamed",
		"ތާރީޚް":      "2026-01-15",
		"item":        "Laptop",
		"qty":         "1200.4",
		"amount":      "15250.5",
		"discount":    "12.5",
		"ref_no":      "GOV/2026/001",
		"issue_date":  "2026-02-20",
		"approver":    "ޑިރެކްޓަރ",
		// recipient_name intentionally omitted (no default -> unresolved)
		// email, note, organization intentionally omitted (have defaults -> resolved via default)
	}
	mergedHTML, mergedWarns := HTML(res, HTMLOptions{
		Title:               in.Title,
		Date:                "2026-01-15",
		Bands:               true,
		MergeValues:         values,
		WarnUnresolvedMerge: true,
	})
	if strings.Contains(mergedHTML, "ez-merge-field") {
		t.Errorf("resolved HTML should not contain template chips:\n%s", mergedHTML)
	}
	if strings.Contains(mergedHTML, "<script>") {
		t.Errorf("XSS payload was not escaped:\n%s", mergedHTML)
	}
	for _, want := range []string{
		`<bdi><span class="ez-th" lang="dv">އައިޝަތު</span> &lt;script&gt;alert(1)&lt;/script&gt;</bdi>`,
		`<bdi dir="ltr">Aishath<br>Mohamed</bdi>`,
		`<bdi>15 <span class="ez-th" lang="dv">ޖަނަވަރީ</span> 2026</bdi>`,
		`<bdi dir="ltr">1,200</bdi>`,
		`<bdi dir="ltr">MVR 15,250.50</bdi>`,
		`<bdi dir="ltr">12.5%</bdi>`,
		`<bdi dir="ltr">info@example.org</bdi>`,
		`<bdi>&quot;Quoted&quot; \ note</bdi>`,
		// Header & footer bands resolved!
		`<bdi dir="ltr">GOV/2026/001</bdi>`,
		`<bdi>20 <span class="ez-th" lang="dv">ފެބްރުއަރީ</span> 2026</bdi>`,
		`<bdi><span class="ez-th" lang="dv">މިސާލު އިދާރާ</span></bdi>`,
	} {
		if !strings.Contains(mergedHTML, want) {
			t.Errorf("merged HTML missing %q\nHTML:\n%s", want, mergedHTML)
		}
	}
	if len(mergedWarns) != 1 || mergedWarns[0].Code != WarnUnresolvedMerge || !strings.Contains(mergedWarns[0].Message, "recipient_name") {
		t.Errorf("expected 1 unresolved warning for recipient_name, got %+v", mergedWarns)
	}
}

func TestApplyMergeValuesAndResolveMergeText(t *testing.T) {
	t.Parallel()
	layout, lw := ParseLayoutJSON(json.RawMessage(`{
		"dialect": 2,
		"headers": {"default": {"start": "Ref: {{ref | dir=ltr}}"}},
		"watermark": {"text": "CONFIDENTIAL - {{client}}"}
	}`))
	if len(lw) != 0 {
		t.Fatalf("unexpected layout warnings: %+v", lw)
	}
	doc := Parse("Hello {{name}}.\n\nTotal: {{total | currency:MVR | dir=ltr}}.\n\n[^1]: Note for {{name}}.\n", layout, Options{})
	values := map[string]string{
		"ref":    "INV-99",
		"client": "Acme",
		"name":   "Ali\nHassan",
		"total":  "500",
	}
	applied := ApplyMergeValues(doc, values)

	// Original document must not be mutated.
	if len(ExtractMergeFields(doc)) != 4 {
		t.Fatalf("original doc was mutated: %+v", ExtractMergeFields(doc))
	}
	if len(ExtractMergeFields(applied)) != 0 {
		t.Fatalf("applied doc still has merge fields: %+v", ExtractMergeFields(applied))
	}
	if applied.Layout.Watermark.Text != "CONFIDENTIAL - Acme" {
		t.Errorf("watermark = %q", applied.Layout.Watermark.Text)
	}
	if got := PlainText(applied.Blocks[0].Inlines); got != "Hello Ali\nHassan." {
		t.Errorf("body text = %q", got)
	}
	if got := PlainText(applied.Blocks[1].Inlines); got != "Total: MVR 500.00." {
		t.Errorf("total text = %q", got)
	}
	if got := PlainText(applied.Layout.Headers["default"].Start.Inlines); got != "Ref: INV-99" {
		t.Errorf("header text = %q", got)
	}

	txt, warns := ResolveMergeText(`Hi {{a}}, literal \{{keep}}, escaped \\{{a}}, triple \\\{{keep}}, path \\server\share {{a}}, missing {{missing}}`, map[string]string{"a": "World"})
	wantTxt := `Hi World, literal {{keep}}, escaped \World, triple \{{keep}}, path \\server\share World, missing `
	if txt != wantTxt || len(warns) != 1 || warns[0].Code != WarnUnresolvedMerge {
		t.Errorf("ResolveMergeText = %q (want %q), %+v", txt, wantTxt, warns)
	}
}

func TestPlainMarkdownWithMerge(t *testing.T) {
	t.Parallel()
	doc := Parse("Hello **{{recipient_name}}**, total {{amount | currency:MVR | default=\"0\"}}.\n", d2, Options{})
	unmerged := PlainMarkdown(doc)
	if unmerged != "Hello **{{recipient_name}}**, total {{amount}}.\n" {
		t.Errorf("PlainMarkdown = %q", unmerged)
	}
	merged := PlainMarkdownWithMerge(doc, map[string]string{"recipient_name": "Ali_B", "amount": "1200"})
	if merged != "Hello **Ali\\_B**, total MVR 1,200.00.\n" {
		t.Errorf("PlainMarkdownWithMerge = %q", merged)
	}
	withDefault := PlainMarkdownWithMerge(doc, map[string]string{"recipient_name": "Ali"})
	if withDefault != "Hello **Ali**, total 0.\n" {
		t.Errorf("PlainMarkdownWithMerge with default = %q", withDefault)
	}

	// Untrusted cell values cannot inject newlines, record dividers, headings,
	// blockquotes, lists, or images into exported Markdown.
	injDoc := Parse("{{a}}\n\n{{b}}\n\n{{c}}\n\n{{d}}\n\n{{e}}\n\n{{f}}\n\n{{g}}\n\nPhone: {{phone}}\n", d2, Options{})
	injMD := PlainMarkdownWithMerge(injDoc, map[string]string{
		"a":     "Hello\n\n---\n\n# Injected",
		"b":     "# Heading",
		"c":     "> Blockquote",
		"d":     "---",
		"e":     "- bullet",
		"f":     "1. ordered",
		"g":     "![alt](https://evil.example/x.png)",
		"phone": "+960 777-1234",
	})
	if strings.Contains(injMD, "\n---\n") || strings.Contains(injMD, "\n# ") || strings.Contains(injMD, "\n> ") || strings.Contains(injMD, "\n- ") || strings.Contains(injMD, "\n1. ") || strings.Contains(injMD, "![alt]") {
		t.Fatalf("Markdown injection was not neutralized:\n%s", injMD)
	}
	for _, want := range []string{
		"Hello  ---  # Injected",
		`\# Heading`,
		`\> Blockquote`,
		`\---`,
		`\- bullet`,
		`1\. ordered`,
		`\!\[alt\](https://evil.example/x.png)`,
		"Phone: +960 777-1234",
	} {
		if !strings.Contains(injMD, want) {
			t.Errorf("PlainMarkdownWithMerge missing %q in:\n%s", want, injMD)
		}
	}
}

func TestEditBlocksMakeMergeField(t *testing.T) {
	t.Parallel()
	body := "Dear Aishath, your invoice INV-001 for 1500 is due on 2026-01-15. Contact Aishath for help.\n"
	pRef := refOf(t, body, byText("Dear Aishath"))

	out, warns, err := EditBlocks(body, d2, []EditOp{
		{Op: "make_merge_field", Ref: pRef, Match: "Aishath", Occurrence: 1, Field: "ނަން"},
		{Op: "make_merge_field", Ref: pRef, Match: "INV-001", Field: "invoice_no", Attrs: map[string]any{"dir": "ltr", "sample": "INV-001"}},
		{Op: "make_merge_field", Ref: pRef, Match: "1500", Field: "amount", Attrs: map[string]any{"format": "currency:MVR", "dir": "ltr", "default": "MVR 0.00"}},
		{Op: "make_merge_field", Ref: pRef, Match: "2026-01-15", Field: "due_date", Attrs: map[string]any{"format": "date:dv"}},
		{Op: "make_merge_field", Ref: pRef, Match: "Aishath", Occurrence: 2, Field: "contact_name"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(warns) != 0 {
		t.Fatalf("unexpected warnings: %+v", warns)
	}
	want := `Dear {{ނަން}}, your invoice {{invoice_no | dir=ltr | sample="INV-001"}} for {{amount | currency:MVR | dir=ltr | default="MVR 0.00"}} is due on {{due_date | date:dv}}. Contact {{contact_name}} for help.` + "\n"
	if out != want {
		t.Fatalf("make_merge_field:\n got: %q\nwant: %q", out, want)
	}

	// Rejections: bad field, bad format, bad dir, unknown attr, missing match, multiline match, overlap.
	badOps := [][]EditOp{
		{{Op: "make_merge_field", Ref: pRef, Match: "Aishath", Field: ""}},
		{{Op: "make_merge_field", Ref: pRef, Match: "Aishath", Field: "bad|name"}},
		{{Op: "make_merge_field", Ref: pRef, Match: "Aishath", Field: "bad{name}"}},
		{{Op: "make_merge_field", Ref: pRef, Match: "Aishath", Field: strings.Repeat("x", 101)}},
		{{Op: "make_merge_field", Ref: pRef, Match: "Aishath", Field: "name", Attrs: map[string]any{"format": "bogus"}}},
		{{Op: "make_merge_field", Ref: pRef, Match: "Aishath", Field: "name", Attrs: map[string]any{"dir": "up"}}},
		{{Op: "make_merge_field", Ref: pRef, Match: "Aishath", Field: "name", Attrs: map[string]any{"onclick": "evil"}}},
		{{Op: "make_merge_field", Ref: pRef, Match: "Aishath", Field: "name", Attrs: map[string]any{"default": "line1\nline2"}}},
		{{Op: "make_merge_field", Ref: pRef, Match: "missing", Field: "name"}},
		{{Op: "make_merge_field", Ref: pRef, Match: "Aishath", Occurrence: 3, Field: "name"}},
		{{Op: "make_merge_field", Ref: pRef, Match: "a\nb", Field: "name"}},
		{
			{Op: "make_merge_field", Ref: pRef, Match: "Dear Aishath", Field: "greeting"},
			{Op: "make_merge_field", Ref: pRef, Match: "Aishath", Field: "name"},
		},
	}
	for i, ops := range badOps {
		gotBody, _, err := EditBlocks(body, d2, ops)
		var problems Problems
		if err == nil || !errors.As(err, &problems) {
			t.Errorf("case %d: expected Problems error, got %v", i, err)
		}
		if gotBody != body {
			t.Errorf("case %d: body mutated on rejection", i)
		}
	}

	// make_merge_field must skip existing {{...}} tokens (including quote-aware
	// "}}" inside quotes), inline code spans, and {...} attribute lists.
	syntaxBody := "Keep {{old | default=\"a}}b\" | sample=\"Ahmed\"}}, `Ahmed`, [Hi]{color=#333 index=\"Ahmed\"} and replace Ahmed.\n"
	syntaxRef := refOf(t, syntaxBody, byText("Keep"))
	syntaxOut, syntaxWarns, err := EditBlocks(syntaxBody, d2, []EditOp{
		{Op: "make_merge_field", Ref: syntaxRef, Match: "Ahmed", Occurrence: 1, Field: "name"},
	})
	if err != nil {
		t.Fatalf("syntax-aware make_merge_field failed: %v", err)
	}
	if len(syntaxWarns) != 0 {
		t.Fatalf("unexpected warnings: %+v", syntaxWarns)
	}
	wantSyntax := "Keep {{old | default=\"a}}b\" | sample=\"Ahmed\"}}, `Ahmed`, [Hi]{color=#333 index=\"Ahmed\"} and replace {{name}}.\n"
	if syntaxOut != wantSyntax {
		t.Fatalf("syntax-aware make_merge_field:\n got: %q\nwant: %q", syntaxOut, wantSyntax)
	}
}

func TestSyntaxReferenceIncludesMerge(t *testing.T) {
	t.Parallel()
	topics := SyntaxTopics()
	found := false
	for _, topic := range topics {
		if topic == "merge" {
			found = true
		}
	}
	if !found {
		t.Fatalf("SyntaxTopics() missing \"merge\": %v", topics)
	}
	mergeRef, err := SyntaxReference("merge")
	if err != nil || !strings.Contains(mergeRef, "make_merge_field") || !strings.Contains(mergeRef, "date:dv") {
		t.Fatalf("SyntaxReference(\"merge\") invalid: %v\n%s", err, mergeRef)
	}
	spansRef, err := SyntaxReference("spans")
	if err != nil || !strings.Contains(spansRef, "Merge fields") {
		t.Fatalf("SyntaxReference(\"spans\") should mention merge fields: %v\n%s", err, spansRef)
	}
}
