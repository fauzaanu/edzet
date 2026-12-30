package skills

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"edzet/internal/docmodel"
	"edzet/internal/plugins"

	"gopkg.in/yaml.v3"
)

var fenceLine = regexp.MustCompile("^(`{3,})(\\w*)\\s*$")

// fencedExamples returns the markdown and yaml fences of a skill file. A fence
// closes on a line with at least as many backticks as opened it.
func fencedExamples(text string) (out []struct{ lang, body string }) {
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		open := fenceLine.FindStringSubmatch(strings.TrimLeft(lines[i], " "))
		if open == nil {
			continue
		}
		var body []string
		for i++; i < len(lines); i++ {
			if end := strings.TrimSpace(lines[i]); strings.HasPrefix(end, open[1]) && strings.Trim(end, "`") == "" {
				break
			}
			body = append(body, lines[i])
		}
		if open[2] == "markdown" || open[2] == "yaml" {
			out = append(out, struct{ lang, body string }{open[2], strings.Join(body, "\n")})
		}
	}
	return out
}

// Every rich document example a bundled skill teaches must parse cleanly.
func TestBundledSkillExamplesParseWithoutWarnings(t *testing.T) {
	t.Parallel()
	counts := map[string]int{}
	documents := 0
	for _, source := range plugins.BundledSkills() {
		switch source.Name {
		case "writing-assistant", "dhivehi-thaana", "document-designer":
		default:
			continue
		}
		err := fs.WalkDir(source.Root, ".", func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".md") {
				return err
			}
			data, err := fs.ReadFile(source.Root, path)
			if err != nil {
				return err
			}
			// A CRLF checkout embeds CRLF skill files.
			text := strings.ReplaceAll(string(data), "\r\n", "\n")
			for n, example := range fencedExamples(text) {
				counts[source.Name]++
				name := source.Name + "/" + path
				front, body := "", example.body
				if example.lang == "yaml" {
					front, body = example.body, ""
				} else if rest, ok := strings.CutPrefix(body, "---\n"); ok {
					// A thematic break may also start a snippet; frontmatter
					// examples declare edzet.
					if head, tail, ok := strings.Cut(rest, "\n---\n"); ok && strings.Contains(head, "edzet") {
						front, body = head, tail
						documents++
					}
				}
				var meta struct {
					Direction string `yaml:"direction"`
					Layout    any    `yaml:"edzet_layout"`
				}
				if err := yaml.Unmarshal([]byte(front), &meta); err != nil {
					t.Errorf("%s example %d: %v", name, n+1, err)
					continue
				}
				layout := docmodel.DefaultLayout()
				if meta.Layout != nil {
					var warnings []docmodel.Warning
					layout, warnings = docmodel.ParseLayout(docmodel.NormalizeValue(meta.Layout))
					if len(warnings) > 0 {
						t.Errorf("%s example %d layout: %v", name, n+1, warnings)
					}
				}
				layout.Dialect = 2
				parsed := docmodel.Parse(body, layout, docmodel.Options{Direction: meta.Direction})
				resolved := docmodel.Resolve(parsed, docmodel.ResolveBase{})
				_, rendered := docmodel.HTML(resolved, docmodel.HTMLOptions{})
				for _, warnings := range [][]docmodel.Warning{parsed.Warnings, resolved.Warnings, rendered} {
					if len(warnings) > 0 {
						t.Errorf("%s example %d: %v", name, n+1, warnings)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if counts["writing-assistant"] < 5 || counts["dhivehi-thaana"] < 1 || documents != 2 {
		t.Fatalf("examples found: %v, whole documents: %d", counts, documents)
	}
}
