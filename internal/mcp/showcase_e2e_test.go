package mcp

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"io"
	"strings"
	"testing"

	"edzet/internal/app"
	"edzet/internal/model"
)

// A bilingual report built from nothing with MCP tool calls only, as an agent
// would do it: no warnings, and every export holds the content.
func TestShowcaseBilingualReportOverMCP(t *testing.T) {
	t.Parallel()
	loop, _, _, _, _ := hybridLoopback(t)
	s := overHTTP(t, loop.URL, loop.Token)
	args := func(value any) string {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	// Pick installed fonts. A machine without any keeps the preset's fonts.
	fonts := map[string]string{}
	for key, script := range map[string]string{"dhivehi": "thaana", "english": "latin"} {
		if list := dispatched[fontList](t, s, "list_fonts", `{"script":"`+script+`","limit":1}`); len(list.Items) > 0 {
			fonts[key] = list.Items[0].Family
		}
	}

	created := newDoc(t, s, args(map[string]any{"title": "Annual Service Report", "preset": "report",
		"body": "{style=Title}\nAnnual Service Report\n\n# Summary\n\nRequests answered within one day rose to 92%."}))
	if len(created.Warnings) != 0 {
		t.Fatalf("create warnings: %v", created.Warnings)
	}

	patch := map[string]any{
		"styles":  map[string]any{"Metric": map[string]any{"type": "character", "weight": 700, "color": "#0b6e4f"}},
		"footers": map[string]any{"default": map[string]any{"center": "{page} / {pages}", "rule": true}},
	}
	if len(fonts) > 0 {
		patch["defaults"] = map[string]any{"font": fonts}
	}
	laidOut := decode[editResult](t, successful(t, s, "update_document_layout",
		args(map[string]any{"id": created.ID, "version": created.Version, "patch": patch})))
	if len(laidOut.Warnings) != 0 {
		t.Fatalf("layout warnings: %v", laidOut.Warnings)
	}

	blocks := dispatched[app.DocumentBlocks](t, s, "get_document_blocks", `{"id":"`+created.ID+`"}`)
	if len(blocks.Blocks) != 3 || blocks.Version != laidOut.Document.Version {
		t.Fatalf("blocks: %+v", blocks)
	}
	metric, last := blocks.Blocks[2].Ref, blocks.Blocks[2].Ref
	edited := decode[editResult](t, successful(t, s, "edit_document_blocks", args(map[string]any{
		"id": created.ID, "version": blocks.Version,
		"operations": []map[string]any{
			{"op": "format_text", "ref": metric, "match": "92%", "attrs": map[string]any{"style": "Metric"}},
			{"op": "insert_after", "ref": last, "markdown": strings.Join([]string{
				"{dir=rtl}\nމި އަހަރު ޚިދުމަތުގެ ހަލުވިކަން ރަނގަޅުވެފައިވެއެވެ.",
				":::callout{type=info title=\"Key point\"}\nResponse time improved.\n:::",
				"## Figures",
				":::table{widths=\"50%,50%\" repeatHeader=true caption=\"{n}: Requests by quarter\"}\n| Quarter | Requests |\n|---|--:|\n| First | 1,204 |\n| Second | 1,388 |\n:::",
			}, "\n\n")},
		},
	})))
	if len(edited.Warnings) != 0 {
		t.Fatalf("edit warnings: %v", edited.Warnings)
	}

	after := dispatched[app.DocumentBlocks](t, s, "get_document_blocks", `{"id":"`+created.ID+`"}`)
	if after.Version != edited.Document.Version || len(after.Blocks) <= len(blocks.Blocks) || len(after.Warnings) != 0 {
		t.Fatalf("blocks after edit: %+v", after)
	}
	report := dispatched[app.DocumentReport](t, s, "get_document_report", `{"id":"`+created.ID+`"}`)
	// Preset fonts may be absent on the test machine, which the report lists
	// under missingFonts rather than as warnings.
	if len(report.Warnings) != 0 || len(report.Outline) < 2 {
		t.Fatalf("report: %+v", report)
	}

	export := func(format string) []byte {
		t.Helper()
		result := decode[model.ExportResult](t, successful(t, s, "call_tool",
			`{"name":"edzet_export_document","arguments":{"documentId":"`+created.ID+`","format":"`+format+`","destination":""}}`))
		if len(result.Warnings) != 0 || result.Content == "" {
			t.Fatalf("%s export: %d bytes, warnings %v", format, len(result.Content), result.Warnings)
		}
		if result.Encoding != "base64" {
			return []byte(result.Content)
		}
		data, err := base64.StdEncoding.DecodeString(result.Content)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	for _, format := range []string{"html", "markdown"} {
		text := string(export(format))
		for _, want := range []string{"Annual Service Report", "ހަލުވިކަން", "Response time improved.", "1,388"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s lacks %q", format, want)
			}
		}
	}

	data := export("docx")
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	file, err := archive.Open("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	document, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct{ XMLName xml.Name }
	if err := xml.Unmarshal(document, &parsed); err != nil || !strings.Contains(string(document), "ހަލުވިކަން") ||
		!strings.Contains(string(document), "<w:tbl>") {
		t.Fatalf("DOCX content: %v", err)
	}
}
