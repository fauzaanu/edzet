package remote

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"edzet/internal/model"
	"edzet/internal/remote/transport"
	"edzet/internal/remote/transport/transporttest"
	"edzet/internal/spreadsheets"
)

func TestWorkbookPreview(t *testing.T) {
	t.Parallel()
	wb := spreadsheets.NewWorkbook("Costs", false)
	wb.Sheets[0].Cells["A1"] = "120"
	for i := 1; i <= 5; i++ {
		wb.Sheets = append(wb.Sheets, spreadsheets.NewSheet("Sheet"+strconv.Itoa(i), true))
	}
	wb.Active = 5
	s := wb.Sheets[5]
	s.Cells = map[string]string{"A1": strings.Repeat("ހ", 300), "Z99": "=Costs!A1+80", "XFD1048576": "End"}
	s.Rows = map[string]int{"99": 64, "private": 1}
	s.Cols = map[string]int{"Z": 160, "private": 1}
	s.Styles = map[string]spreadsheets.Style{"B2": {Fill: "#EEEEEE"}, "Z99": {Italic: true, Underline: true, Format: "currency", Currency: "USD", Border: &spreadsheets.Border{Bottom: "medium"}}}
	s.Conditional = []spreadsheets.Conditional{{Range: "Z99", Op: "gt", Value: "150", Style: spreadsheets.Style{Bold: true, Color: "#AABBCC"}}}
	s.Validation = []spreadsheets.Validation{{Range: "Z99", Type: "list", Values: []string{"private"}}}
	body, err := spreadsheets.Stored(wb)
	if err != nil {
		t.Fatal(err)
	}
	doc := model.Document{Body: body}
	doc.Version = 42
	raw := workbookPreview(t.Context(), doc)
	for _, secret := range []string{"private", "Costs!", "150"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatal("non-display data")
		}
	}
	var p struct {
		OK              bool
		Format          string
		Active, Version int
		Sheets          []workbookSheet
		Styles          []workbookStyle
	}
	if err := json.Unmarshal(raw, &p); err != nil || !p.OK || p.Format != "sheets" || p.Active != 5 || p.Version != 42 || len(p.Sheets) != 6 {
		t.Fatalf("unexpected workbook: %s", raw)
	}
	out := p.Sheets[5]
	if !out.RTL || out.Widths[25] != 160 || out.Heights[98] != 64 || len(out.Cells) != 4 || out.Cells[0][2] != s.Cells["A1"] || out.Cells[2][2] != "$200.00" || out.Cells[3][2] != "End" {
		t.Fatalf("unexpected cells: %+v", out)
	}
	style := p.Styles[int(out.Cells[2][3].(float64))]
	if !style.Bold || !style.Italic || !style.Underline || style.Color != "#AABBCC" || style.Border != "0020" {
		t.Fatalf("unexpected style: %+v", style)
	}
}

func TestWorkbookPreviewLimits(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !bytes.Equal(workbookPreview(ctx, model.Document{}), failure("cancelled")) {
		t.Fatal("expected cancellation")
	}
	var body strings.Builder
	body.WriteString("## Data\n")
	for i := 1; i <= 70; i++ {
		body.WriteString("A" + strconv.Itoa(i) + "\t" + strings.Repeat("<", 20000) + "\n")
	}
	if !bytes.Equal(workbookPreview(t.Context(), model.Document{Body: body.String()}), failure("too_large")) {
		t.Fatal("escaped output must fit the workbook budget")
	}
}

func TestEncryptedWorkbookTransfer(t *testing.T) {
	t.Parallel()
	w := workspace(t)
	f := openFolder(t, w)
	project := f.Workspace.ID
	book := spreadsheets.NewWorkbook("Data", true)
	for i := 1; i <= 40; i++ {
		book.Sheets[0].Cells["A"+strconv.Itoa(i)] = strings.Repeat("ހ", 15000)
	}
	body, err := spreadsheets.Stored(book)
	if err != nil {
		t.Fatal(err)
	}
	d := create(t, w, project, model.DocumentSpreadsheet, body)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	s, err := NewSession(w, func(context.Context, string, string) error { t.Error("unexpected navigation"); return nil })
	if err != nil {
		t.Fatal(err)
	}
	expected := workbookPreview(ctx, d)
	if len(expected) <= 1<<20 {
		t.Fatal("expected a multi-frame workbook")
	}
	relay := httptest.NewServer(transport.Relay())
	defer relay.Close()
	url := "ws" + strings.TrimPrefix(relay.URL, "http")
	var key [32]byte
	rand.Read(key[:])
	done := make(chan error, 1)
	go func() { done <- transport.Run(ctx, url, key, s.Handle) }()
	defer func() { cancel(); <-done }()
	phone, err := transporttest.Dial(ctx, url, key)
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	call := func(q command) []byte {
		t.Helper()
		reply, err := phone.Request(ctx, encode(q))
		if err != nil || len(reply) > 1<<20 {
			t.Fatalf("frame: %v, %d bytes", err, len(reply))
		}
		return reply
	}
	start := command{request: request{"workbook", project, d.ID}}
	next := command{request: request{"chunk", project, d.ID}, Version: d.Version, Offset: pageChunk}
	var got []byte
	for len(got) < len(expected) {
		q := start
		if len(got) > 0 {
			q = next
			q.Offset = len(got)
		}
		var frame struct {
			OK                            bool
			Format, ProjectID, DocumentID string
			Offset, Size, Version         int
			Data                          []byte
		}
		if json.Unmarshal(call(q), &frame) != nil || !frame.OK || frame.Format != "workbook" ||
			frame.ProjectID != project || frame.DocumentID != d.ID || frame.Version != d.Version ||
			frame.Size != len(expected) || frame.Offset != len(got) || len(frame.Data) != min(pageChunk, len(expected)-len(got)) {
			t.Fatalf("bad workbook frame at %d", len(got))
		}
		got = append(got, frame.Data...)
	}
	if !bytes.Equal(got, expected) || !bytes.Equal(call(next), failure("denied")) {
		t.Fatal("corrupt or replayable workbook")
	}
	restart := func() {
		if !bytes.Contains(call(start), []byte(`"format":"workbook"`)) {
			t.Fatal("missing first chunk")
		}
		if !bytes.Equal(s.Handle(t.Context(), encode(next)), failure("denied")) {
			t.Fatal("other peer read workbook")
		}
	}
	restart()
	bad := next
	bad.Offset++
	if !bytes.Equal(call(bad), failure("denied")) || !bytes.Equal(call(next), failure("denied")) {
		t.Fatal("accepted out-of-order continuation")
	}
	restart()
	d.Body = "## Revised\nA1\t1\n"
	updated, err := w.UpdateDocument(ctx, d, d.Version)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(call(next), failure("denied")) {
		t.Fatal("continued stale workbook")
	}
	if !bytes.Equal(call(start), workbookPreview(ctx, updated)) {
		t.Fatal("small response changed")
	}
}
