package export

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"flag"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"edzet/internal/docmodel"
	"edzet/internal/model"
)

var updateGolden = flag.Bool("update", false, "rewrite export golden files")

func richFixtures(t *testing.T) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join("..", "docmodel", "testdata", "*.input.json"))
	if err != nil || len(matches) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	var names []string
	for _, m := range matches {
		names = append(names, strings.TrimSuffix(filepath.Base(m), ".input.json"))
	}
	return names
}

func TestRichMarkdownGolden(t *testing.T) {
	t.Parallel()
	for _, name := range richFixtures(t) {
		t.Run(name, func(t *testing.T) {
			d := fixtureDocument(t, name)
			d.Dialect = 2
			got, _, err := RenderWithWarnings(context.Background(), d, model.ExportMarkdown, "")
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join("testdata", name+".plain.md")
			if *updateGolden {
				_ = os.MkdirAll("testdata", 0o755)
				if err := os.WriteFile(path, got, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("missing golden (run with -update): %v", err)
			}
			// Git may check the golden out with CRLF on Windows.
			if string(got) != strings.ReplaceAll(string(want), "\r\n", "\n") {
				t.Fatalf("markdown drifted from %s:\n%s", path, got)
			}
			if strings.Contains(string(got), "{.") || strings.Contains(string(got), "\n::: ") {
				t.Fatalf("attribute syntax leaked into plain markdown:\n%s", got)
			}
		})
	}
}

func TestClassicMarkdownUnchanged(t *testing.T) {
	t.Parallel()
	d := Document{Title: "T", Blocks: []Block{{Text: "Hello {.lead}"}}, Dialect: 1}
	got, _, err := RenderWithWarnings(context.Background(), d, model.ExportMarkdown, "")
	if err != nil || string(got) != string(Markdown(d)) {
		t.Fatalf("dialect 1 markdown changed: %q %v", got, err)
	}
}

func TestRichHTMLFlow(t *testing.T) {
	t.Parallel()
	for _, name := range richFixtures(t) {
		t.Run(name, func(t *testing.T) {
			d := fixtureDocument(t, name)
			if !d.Rich() {
				d.Dialect = 2
			}
			css := ".ez-p { color: #123456; }"
			d.HTMLCSS = &css
			out, _, err := RenderWithWarnings(context.Background(), d, model.ExportHTML, "")
			if err != nil {
				t.Fatal(err)
			}
			s := string(out)
			for _, want := range []string{"@layer ez-base, ez-layout;", "@layer ez-layout {", "@page { size: ", "@page ez-a5-landscape", `class="ez-doc"`, "#123456",
				`default-src 'none'; img-src data:; style-src 'unsafe-inline'; base-uri 'none'`} {
				if !strings.Contains(s, want) {
					t.Errorf("missing %q", want)
				}
			}
			if strings.Contains(s, "<script") || strings.Contains(s, "script-src") || strings.Contains(s, `id="ez-pages"`) {
				t.Errorf("flow HTML must not carry a script or page template")
			}
			// the design CSS comes after both layers, unlayered, so it wins
			if strings.Index(s, "#123456") < strings.Index(s, "@layer ez-layout {") {
				t.Errorf("design CSS precedes the layout layer")
			}
		})
	}
}

func TestRichHTMLWithoutDesignHasNoDesignCSS(t *testing.T) {
	t.Parallel()
	d := fixtureDocument(t, "report")
	d.Dialect = 2
	out, _, err := RenderWithWarnings(context.Background(), d, model.ExportHTML, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "print-color-adjust: exact; -webkit-print-color-adjust") {
		t.Fatal("design block rendered without html_css")
	}
}

func TestClassicHTMLUnchanged(t *testing.T) {
	t.Parallel()
	d := Document{Title: "Classic", Language: "en", Direction: "ltr", Blocks: []Block{{Text: "Plain **text**."}}, Dialect: 1}
	via, _, err := RenderWithWarnings(context.Background(), d, model.ExportHTML, "")
	if err != nil {
		t.Fatal(err)
	}
	direct, _ := HTML(d)
	if string(via) != string(direct) || strings.Contains(string(via), "ez-layout") {
		t.Fatal("classic dialect-1 HTML must keep the classic template")
	}
}

var configAttr = regexp.MustCompile(`<template id="ez-pages" data-config="([^"]*)"`)

func TestRichPagedHTML(t *testing.T) {
	t.Parallel()
	d := fixtureDocument(t, "report")
	d.Dialect = 2
	d.Layout = map[string]any{
		"page":      map[string]any{"size": "A5", "orientation": "landscape", "columns": map[string]any{"count": 2, "gap": "12pt"}},
		"headers":   map[string]any{"default": map[string]any{"center": "{title}", "rule": true}, "first": "none"},
		"footers":   map[string]any{"default": map[string]any{"end": "{page} / {pages}"}, "even": map[string]any{"start": "{page}"}},
		"watermark": map[string]any{"text": "DRAFT", "opacity": 0.2},
		"numbering": map[string]any{"pages": map[string]any{"start": 3, "format": "lower-roman"}},
	}
	for _, mode := range []htmlMode{modePagedInjected, modePagedScript} {
		out, _, err := richHTML(d, "", mode)
		if err != nil {
			t.Fatal(err)
		}
		s := string(out)
		m := configAttr.FindStringSubmatch(s)
		if m == nil {
			t.Fatalf("no page template:\n%s", s[:min(len(s), 2000)])
		}
		var cfg map[string]any
		if err := json.Unmarshal([]byte(html.UnescapeString(m[1])), &cfg); err != nil {
			t.Fatal(err)
		}
		if cfg["differentFirst"] != true || cfg["evenOdd"] != true || cfg["pageFormat"] != "lower-roman" || cfg["pageStart"] != float64(3) || cfg["columns"] != float64(2) {
			t.Errorf("config = %v", cfg)
		}
		if w, h := cfg["width"].(string), cfg["height"].(string); w <= h && len(w) <= len(h) {
			t.Errorf("landscape A5 expected, got %s x %s", w, h)
		}
		if wm, _ := cfg["watermark"].(map[string]any); wm["text"] != "DRAFT" {
			t.Errorf("watermark = %v", cfg["watermark"])
		}
		for _, want := range []string{`data-ez-band="header:default"`, `data-ez-band="header:first" data-ez-none="true"`, `data-ez-band="footer:even"`, `data-ez-field="page"`, "margin: 0; }"} {
			if !strings.Contains(s, want) {
				t.Errorf("mode %d missing %q", mode, want)
			}
		}
		body := s[strings.Index(s, "</template>"):]
		if strings.Contains(body, `class="ez-header"`) {
			t.Error("paged body must not render the flow header")
		}
		script := strings.Contains(s, "<script>")
		if (mode == modePagedScript) != script {
			t.Errorf("mode %d script = %v", mode, script)
		}
		if mode == modePagedScript {
			sum := sha256.Sum256([]byte(docmodel.PaginateJS()))
			hash := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
			if !strings.Contains(html.UnescapeString(s), "script-src "+hash) || !strings.Contains(s, "<script>"+docmodel.PaginateJS()+"</script>") || !strings.Contains(s, `data-auto="true"`) {
				t.Error("inlined paginator must match its CSP hash")
			}
		} else if strings.Contains(s, "script-src") || strings.Contains(s, `data-auto`) {
			t.Error("WebKit mode injects the paginator; the page must allow no script")
		}
	}
}

func TestRichHTMLUsesSanitizedWebviewRendering(t *testing.T) {
	t.Parallel()
	d := fixtureDocument(t, "report")
	d.Dialect = 2
	d.RenderedHTML = `<div class="ez-doc" dir="rtl"><p class="ez-p" style="color:#112233;background:url(x)">From plugin</p><script>alert(1)</script></div>`
	out, _, err := richHTML(d, "", modeFlow)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, "From plugin") || !strings.Contains(s, "color:#112233") || strings.Contains(s, "alert(1)") || strings.Contains(s, "url(x)") {
		t.Fatalf("rendered body not used or not sanitized:\n%s", s[strings.Index(s, "<body>"):])
	}
}

func TestStripPageRules(t *testing.T) {
	t.Parallel()
	got, found := stripPageRules("p{color:red}\n@page { margin: 0; @top-center { content: \"}\" } }\n/* @page { */\nh1{color:blue}\n@PAGE wide { size: A3 }")
	if !found || strings.Contains(strings.ToLower(got), "@page") || !strings.Contains(got, "p{color:red}") || !strings.Contains(got, "h1{color:blue}") || strings.Contains(got, "content") {
		t.Fatalf("stripped = %q (found %v)", got, found)
	}
	css := "p{color:red}"
	if got, found := stripPageRules(css); found || got != css {
		t.Fatalf("untouched CSS changed: %q", got)
	}
	design := "@page { size: A3; } p { color: red; }"
	out, warnings, err := richHTML(Document{Title: "T", Source: "Hello", Dialect: 2, HTMLCSS: &design}, "", modeFlow)
	if err != nil || strings.Contains(string(out), "size: A3; }") || !strings.Contains(strings.Join(WarningStrings(warnings), "\n"), "design_page_ignored") {
		t.Fatalf("err=%v warnings=%v", err, warnings)
	}
}

func TestProfileExportFonts(t *testing.T) {
	t.Parallel()
	d := Document{Dialect: 2, Source: "# ސުރުޚީ\n\nދިވެހި English", ExplicitDirection: "rtl"}
	for _, mode := range []htmlMode{modeFlow, modePagedInjected, modePagedScript} {
		html, _, err := richHTML(d, "", mode)
		if err != nil {
			t.Fatal(err)
		}
		for _, term := range []string{"font-src data:", "data:font/ttf;base64,", "data:font/otf;base64,", "data:font/woff2;base64,", `font-family:"Source Serif 4", "MV Waheed"`, `font-family:"Source Serif 4", "Faruma"`} {
			if !strings.Contains(string(html), term) {
				t.Errorf("mode %d missing %s", mode, term)
			}
		}
	}
	data, err := DOCX(d)
	if err != nil {
		t.Fatal(err)
	}
	pkg := unpackDOCX(t, data)
	requireAll(t, "profile styles", pkg["word/styles.xml"], `w:cs="MV Waheed"`, `w:cs="Faruma"`, `w:ascii="Source Serif 4"`)
}
