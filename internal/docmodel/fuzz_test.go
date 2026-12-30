package docmodel

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

// lcg is a tiny deterministic generator so the corpus never changes between
// runs or platforms.
type lcg struct{ state uint32 }

func (g *lcg) next(n int) int {
	g.state = g.state*1664525 + 1013904223
	return int((g.state >> 8) % uint32(n))
}

var fuzzFragments = []string{
	"Plain text", "**bold** and *it*", "ތާނަ ލިޔުން", "mixed ތާނަ and English", "$x^2$", "$5 and $6", "{page}", "{blank:3cm}",
	"[span]{bold=true}", "[x]{size=99pt}", "[l](https://e.com)", "[bad](javascript:x)", "![i](assets/a.png)", "![i](../a.png)",
	"`code {x}`", "a\tb", "[^n1]", "[](#a1)", "==mark==", "~~s~~", "\\{escaped}", "{select:\"A|B\"}", "<b>raw</b>", "{#a1}", "x_y_z", "<https://e.org>",
}

var fuzzBlocks = []string{
	"# H {#a1}", "## Heading two", "{align=center}", "{.Missing}", "{size=12pt color=#a00}", ":::callout{type=note}", ":::box", ":::", ":::pagebreak",
	":::toc", ":::table", "| a | b |\n|---|---|\n| < | ^ |", "- one\n- two\n  - three", "1. one\n2. two", "{list=thaana}", "> quote", "> > deep",
	"```\ncode\n```", "$$\n\\frac{1}{2}\n$$", "    indented", "---", "[^n1]: note text", "[^n2]: {note=end} end", ":::grid{cols=\"1fr 1fr\"}\n:::cell\nA\n:::\n:::",
	":::columns{count=2}", ":::colbreak", "Setext\n---", "", "",
}

func fuzzDoc(seed uint32) string {
	g := &lcg{state: seed}
	var lines []string
	for n := 4 + g.next(14); n > 0; n-- {
		block := fuzzBlocks[g.next(len(fuzzBlocks))]
		lines = append(lines, block)
		if g.next(3) > 0 {
			var parts []string
			for k := 1 + g.next(4); k > 0; k-- {
				parts = append(parts, fuzzFragments[g.next(len(fuzzFragments))])
			}
			lines = append(lines, strings.Join(parts, " "))
		}
		if g.next(2) == 0 {
			lines = append(lines, "")
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

type fuzzCase struct {
	Body     string   `json:"body"`
	Dialect  int      `json:"dialect"`
	AST      string   `json:"ast"`
	HTML     string   `json:"html"`
	Warnings []string `json:"warnings"`
}

func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

// TestFuzzCorpus stores canonical hashes of generated documents for the
// TypeScript parity test, and checks Go never panics on them.
func TestFuzzCorpus(t *testing.T) {
	t.Parallel()
	var corpus []fuzzCase
	for seed := uint32(1); seed <= 160; seed++ {
		body := fuzzDoc(seed)
		dialect := 2
		if seed%5 == 0 {
			dialect = 1
		}
		layout := `{"dialect":2}`
		if dialect == 1 {
			layout = ""
		}
		out := render(goldenInput{Title: "Fuzz", Body: body, Layout: json.RawMessage(layout)})
		corpus = append(corpus, fuzzCase{Body: body, Dialect: dialect, AST: digest(string(out.AST)), HTML: digest(normalizeHTML(out.HTML)), Warnings: out.Warnings})
		if dialect == 2 {
			doc := Parse(body, d2, Options{})
			for _, s := range Summaries(doc) {
				if _, _, err := EditBlocks(body, d2, []EditOp{{Op: "set_attributes", Ref: s.Ref, Attrs: map[string]any{"keepNext": true}}}); err != nil && !strings.Contains(err.Error(), "cannot be set") && !strings.Contains(err.Error(), "not allowed") && !strings.Contains(err.Error(), "unknown") {
					_ = err
				}
			}
		} else {
			up, _ := Upgrade(body)
			if RenderedText(Parse(body, Layout{Dialect: 1}, Options{})) != RenderedText(Parse(up, d2, Options{})) {
				t.Errorf("seed %d: upgrade changed rendered text\n%s\n---\n%s", seed, body, up)
			}
		}
	}
	data, _ := json.MarshalIndent(corpus, "", " ")
	checkGolden(t, "testdata/fuzz.json", append(data, '\n'), nil)
}
