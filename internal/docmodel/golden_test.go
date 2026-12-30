package docmodel

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

var update = flag.Bool("update", false, "rewrite golden files in testdata")

// goldenInput is what both Go and TypeScript golden tests feed the model.
type goldenInput struct {
	Title     string          `json:"title"`
	Direction string          `json:"direction,omitempty"`
	Layout    json.RawMessage `json:"layout,omitempty"`
	Body      string          `json:"body"`
}

func splitCase(t *testing.T, data []byte) goldenInput {
	t.Helper()
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		t.Fatal("fixture has no frontmatter")
	}
	end := strings.Index(text[4:], "\n---\n")
	if end < 0 {
		t.Fatal("fixture frontmatter is not closed")
	}
	var front map[string]any
	if err := yaml.Unmarshal([]byte(text[4:4+end]), &front); err != nil {
		t.Fatal(err)
	}
	in := goldenInput{Body: strings.TrimPrefix(text[4+end+5:], "\n")}
	in.Title, _ = front["title"].(string)
	in.Direction, _ = front["direction"].(string)
	if raw, ok := front[LayoutKey]; ok {
		data, err := marshalJSON(NormalizeValue(raw))
		if err != nil {
			t.Fatal(err)
		}
		in.Layout = bytes.TrimSpace(data)
	}
	return in
}

// GoldenOutput holds the parity outputs of one input.
type goldenOutput struct {
	AST      []byte
	HTML     string
	Warnings []string
}

func render(in goldenInput) goldenOutput {
	layout, lw := ParseLayoutJSON(in.Layout)
	doc := Parse(in.Body, layout, Options{Direction: in.Direction})
	res := Resolve(doc, ResolveBase{})
	html, hw := HTML(res, HTMLOptions{Title: in.Title, Date: "2026-01-15"})
	ast, err := CanonicalJSON(map[string]any{"dialect": doc.Dialect, "direction": doc.Direction, "blocks": doc.Blocks,
		"footnotes": doc.Footnotes, "anchors": doc.Anchors})
	if err != nil {
		panic(err)
	}
	var codes []string
	for _, group := range [][]Warning{lw, doc.Warnings, res.Warnings, hw} {
		for _, w := range group {
			codes = append(codes, w.Code)
		}
	}
	sort.Strings(codes)
	if codes == nil {
		codes = []string{}
	}
	return goldenOutput{AST: ast, HTML: CSS(res) + "\n" + html + "\n", Warnings: codes}
}

var spaceRun = regexp.MustCompile(`[ \t\n\r\f]+`)

func normalizeHTML(s string) string {
	s = spaceRun.ReplaceAllString(s, " ")
	s = strings.ReplaceAll(s, "> <", "><")
	return strings.TrimSpace(s)
}

func checkGolden(t *testing.T, path string, got []byte, normalize func(string) string) {
	t.Helper()
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/docmodel -update)", err)
	}
	// Git may check the golden out with CRLF on Windows.
	a, b := strings.ReplaceAll(string(want), "\r\n", "\n"), string(got)
	if normalize != nil {
		a, b = normalize(a), normalize(b)
	}
	if a != b {
		t.Errorf("%s differs from golden output:\n%s", path, firstDiff(a, b))
	}
}

func firstDiff(a, b string) string {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	from := max(0, i-120)
	return "want: …" + a[from:min(len(a), i+120)] + "\n got: …" + b[from:min(len(b), i+120)]
}

func goldenCases(t *testing.T) []string {
	files, err := filepath.Glob("testdata/*.edzet")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".edzet")
		if strings.HasSuffix(name, ".upgraded") {
			continue
		}
		names = append(names, name)
	}
	return names
}

func TestGolden(t *testing.T) {
	t.Parallel()
	for _, name := range goldenCases(t) {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("testdata/" + name + ".edzet")
			if err != nil {
				t.Fatal(err)
			}
			in := splitCase(t, data)
			inJSON, _ := marshalJSON(in)
			checkGolden(t, "testdata/"+name+".input.json", inJSON, nil)
			out := render(in)
			checkGolden(t, "testdata/"+name+".ast.json", out.AST, nil)
			checkGolden(t, "testdata/"+name+".html", []byte(out.HTML), normalizeHTML)
			warnings, _ := json.MarshalIndent(out.Warnings, "", "  ")
			checkGolden(t, "testdata/"+name+".warnings.json", append(warnings, '\n'), nil)
			if Dialect(in.Layout) != 2 {
				upgraded, _ := Upgrade(in.Body)
				checkGolden(t, "testdata/"+name+".upgraded.edzet", []byte(upgraded), nil)
				before := RenderedText(Parse(in.Body, Layout{Dialect: 1}, Options{}))
				after := RenderedText(Parse(upgraded, Layout{Dialect: 2}, Options{}))
				if before != after {
					t.Errorf("upgrade changed rendered text:\nbefore: %q\n after: %q", before, after)
				}
			}
		})
	}
}

func TestExampleReportsHaveNoWarnings(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"report", "letter-dv"} {
		data, _ := os.ReadFile("testdata/" + name + ".edzet")
		out := render(splitCase(t, data))
		if len(out.Warnings) != 0 {
			t.Errorf("%s: unexpected warnings %v", name, out.Warnings)
		}
	}
}

func TestSecurityFixture(t *testing.T) {
	t.Parallel()
	data, _ := os.ReadFile("testdata/security.edzet")
	out := render(splitCase(t, data))
	html := out.HTML
	for _, bad := range []string{"<script", "<img src=x", "javascript:", "data:text", "../secret", "/etc/passwd", "https://example.com/x.png", "body{", "onclick", "red;x"} {
		if strings.Contains(html, bad) {
			t.Errorf("rendered HTML contains %q", bad)
		}
	}
	for _, code := range []string{WarnUnsafeLink, WarnUnsafeImage, WarnStyleCycle, WarnUnknownStyle, WarnTooManyAttributes, WarnDepthLimit,
		WarnUnknownContainer, WarnStrayClose, WarnOrphanAttributes, WarnDuplicateID, WarnUnclosedContainer, WarnMissingAnchor, WarnBadValue, WarnUnknownAttribute} {
		found := false
		for _, w := range out.Warnings {
			if w == code {
				found = true
			}
		}
		if !found {
			t.Errorf("security fixture has no %s warning (got %v)", code, out.Warnings)
		}
	}
}
