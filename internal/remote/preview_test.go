package remote

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"edzet/internal/model"
	"edzet/internal/presentations"
	"edzet/internal/spreadsheets"
)

func readPreview(t *testing.T, kind model.DocumentKind, body string) savedPreview {
	t.Helper()
	data := preview(t.Context(), model.Document{Kind: kind, Body: body, Layout: map[string]any{"dialect": 2}})
	var reply savedPreview
	if json.Unmarshal(data, &reply) != nil || !reply.OK || bytes.Contains(data, []byte("private")) || bytes.Contains(data, []byte("=SUM")) {
		t.Fatal("preview failed or included non-display content")
	}
	return reply
}

func TestRichPreview(t *testing.T) {
	t.Parallel()
	p := readPreview(t, model.DocumentNote, "# Heading\n\nA **bold** [label](https://private.example)\n\n- Item\n- Next\n\n> A quote\n\n| A | B |\n|---|---|\n| 1 | 2 |")
	if p.Format != "document" || len(p.Blocks) != 6 || p.Blocks[0].Kind != "heading" || !p.Blocks[1].Runs[1].Bold || p.Blocks[2].Runs[0].Text != "•  " || p.Blocks[4].Kind != "quote" || p.Blocks[5].Rows[1][1].Text != "2" {
		t.Fatal("expected rendered headings, styles, list, quote and table")
	}
	p = readPreview(t, model.DocumentNote, strings.Repeat("hello\n\n", 104))
	if !p.Truncated || len(p.Blocks) != 100 {
		t.Fatal("expected bounded document")
	}
}

func TestSlidePreview(t *testing.T) {
	t.Parallel()
	deck, err := presentations.Parse("# Reef monitoring\n\nSurvey at dawn\n\n---\n\n# Findings\n\n- Three nests\n- Clear water")
	if err != nil {
		t.Fatal(err)
	}
	deck.Slides[0].Notes = "private"
	deck.Slides[0].Elements = append(deck.Slides[0].Elements, presentations.Element{Type: "image", Src: "assets/private.png", Alt: "Map"})
	p := readPreview(t, model.DocumentPresentation, presentations.Serialize(deck))
	if p.Format != "slides" || len(p.Slides) != 2 || p.Slides[0].Elements[0]["text"] != "Reef monitoring" || p.Slides[0].Elements[0]["w"].(float64) <= 0 || p.Slides[0].Elements[2]["text"] != "Map" {
		t.Fatal("expected two resolved slides with media label")
	}
}

func TestSheetPreview(t *testing.T) {
	t.Parallel()
	wb := spreadsheets.NewWorkbook("Travel", false)
	wb.Sheets[0].Cells = map[string]string{"A1": "Expense", "B1": "Amount", "A2": "Ferry", "B2": "120", "A3": "Lunch", "B3": "80", "A4": "Total", "B4": "=SUM(B2:B3)", "XFD1000000": "private"}
	wb.Sheets[0].Styles = map[string]spreadsheets.Style{"A4": {Bold: true}}
	body, err := spreadsheets.Stored(wb)
	if err != nil {
		t.Fatal(err)
	}
	p := readPreview(t, model.DocumentSpreadsheet, body)
	s := p.Sheets[0]
	if p.Format != "sheets" || !p.Truncated || s.Name != "Travel" || len(s.Rows) != 24 || len(s.Rows[0]) != 8 || !s.Rows[3][0].Bold || s.Rows[3][1].Text != "200" {
		t.Fatal("expected styled and evaluated workbook cells in a bounded grid")
	}
}
