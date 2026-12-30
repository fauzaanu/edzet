package export

import (
	"strings"
	"testing"

	"edzet/internal/model"
)

func TestSanitizeHeadHTML(t *testing.T) {
	t.Parallel()
	input := `<meta name="description" content="A &quot;quoted&quot; summary">
<meta property="og:title" content="ހެލޯ" onload="alert(1)">
<meta charset="utf-8">
<link rel="canonical" href="https://edzet.com/post" onerror="alert(2)">
<link rel="alternate" hreflang="dv" href="https://edzet.com/dv">
<LINK REL="Icon" HREF="https://edzet.com/icon.png" sizes="32x32">
<script>alert(3)</script>
<script src="https://evil.example/x.js"></script>
<style>body { display: none }</style>
<iframe src="https://evil.example"></iframe>
<base href="https://evil.example/">
<title>Other</title>
<meta http-equiv="refresh" content="0; url=https://evil.example">
<meta http-equiv="Content-Security-Policy" content="default-src *">
<meta name="viewport" content="width=1">
<meta name="referrer" content="unsafe-url">
<meta charset="utf-7">
<meta name="empty">
<link rel="stylesheet" href="https://evil.example/x.css">
<link rel="canonical stylesheet" href="https://evil.example/y.css">
<link rel="preload" as="script" href="https://evil.example/z.js">
<link rel="modulepreload" href="https://evil.example/m.js">
<link rel="canonical" href="javascript:alert(4)">
<link rel="canonical" href="java&#10;script:alert(5)">
<link rel="icon" href="data:image/svg+xml,<svg onload=alert(6)>">
<link rel="canonical" href="/relative">
<link href="https://edzet.com/no-rel">
<div><meta name="nested" content="inside a div"></div>
<noscript><meta name="nested2" content="x"></noscript>
<img src=x onerror="alert(7)">
</head><body onload="alert(8)"><p>Body text</p>`

	got := SanitizeHeadHTML(input)
	lower := strings.ToLower(got)
	for _, forbidden := range []string{"<script", "<style", "<iframe", "<base", "<title", "<div", "<img", "<body", "<p>", "<noscript",
		"onload", "onerror", "alert", "javascript:", "http-equiv", "evil.example", "viewport", "referrer", "utf-7", "stylesheet",
		"preload", "data:", "/relative", "no-rel", "nested", "body text", "display"} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("SanitizeHeadHTML leaked %q:\n%s", forbidden, got)
		}
	}
	want := []string{
		`<meta name="description" content="A &#34;quoted&#34; summary"/>`,
		`<meta property="og:title" content="ހެލޯ"/>`,
		`<meta charset="utf-8"/>`,
		`<link rel="canonical" href="https://edzet.com/post"/>`,
		`<link rel="alternate" hreflang="dv" href="https://edzet.com/dv"/>`,
		`<link rel="Icon" href="https://edzet.com/icon.png" sizes="32x32"/>`,
	}
	if got != strings.Join(want, "\n") {
		t.Fatalf("SanitizeHeadHTML =\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}

	for _, empty := range []string{"", "  \n", "plain text", "<script>x</script>", strings.Repeat(`<meta name="a" content="b">`, 2000)} {
		if out := SanitizeHeadHTML(empty); out != "" {
			t.Errorf("SanitizeHeadHTML(%.30q) = %q, want nothing", empty, out)
		}
	}
	// A value cannot close the tag or the attribute it sits in.
	escaped := SanitizeHeadHTML(`<meta name="x" content='"><script>alert(1)</script>'>`)
	if strings.Contains(escaped, "<script") || !strings.HasPrefix(escaped, `<meta name="x" content="&#34;&gt;&lt;script&gt;`) {
		t.Fatalf("attribute value was not escaped: %s", escaped)
	}
	many := SanitizeHeadHTML(strings.Repeat(`<meta name="a" content="b">`, 100))
	if count := strings.Count(many, "<meta"); count != maxHeadTags {
		t.Fatalf("kept %d tags, want the cap of %d", count, maxHeadTags)
	}
}

func TestHTMLWithHeadKeepsThePagePolicy(t *testing.T) {
	t.Parallel()
	doc := Document{Title: "Head", Language: "en", Direction: "ltr", Blocks: []Block{{Text: "Body"}}}
	head := `<meta name="description" content="Summary"><link rel="canonical" href="https://edzet.com/a">` +
		`<script>alert(1)</script><meta http-equiv="Content-Security-Policy" content="default-src *"><link rel="stylesheet" href="https://x.example/a.css">`
	out, err := HTMLWithHead(doc, head)
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	headEnd := strings.Index(text, "</head>")
	added := strings.Index(text, `<meta name="description" content="Summary"/>`)
	if added < 0 || added > headEnd || !strings.Contains(text[:headEnd], `<link rel="canonical" href="https://edzet.com/a"/>`) {
		t.Fatalf("safe head tags are missing from the head:\n%s", text)
	}
	if strings.Contains(text, "alert(1)") || strings.Contains(text, "default-src *") || strings.Contains(text, "x.example") {
		t.Fatalf("unsafe head content reached the page:\n%s", text)
	}
	if strings.Count(text, "Content-Security-Policy") != 1 || !strings.Contains(text, `default-src 'none'`) {
		t.Fatalf("the page policy changed:\n%s", text)
	}
	if added < strings.Index(text, "Content-Security-Policy") {
		t.Fatal("plugin head tags must come after the page's own policy")
	}

	plain, err := HTML(doc)
	if err != nil {
		t.Fatal(err)
	}
	withEmpty, err := HTMLWithHead(doc, "<script>only()</script>")
	if err != nil || string(plain) != string(withEmpty) {
		t.Fatalf("a head with nothing safe must leave the page unchanged: %v", err)
	}
	// Markdown has no head: the tags are ignored, never written into the file.
	md, err := RenderWithHead(t.Context(), doc, model.ExportMarkdown, head)
	if err != nil || strings.Contains(string(md), "canonical") {
		t.Fatalf("markdown export carried head tags: %q, %v", md, err)
	}
}
