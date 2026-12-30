package mcp

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	"edzet/internal/app"
	"edzet/internal/model"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func decode[T any](t *testing.T, data []byte) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

// dispatch runs a searchable tool through edzet_call_tool.
func dispatch(t *testing.T, s *sdk.ClientSession, name, args string) *sdk.CallToolResult {
	t.Helper()
	return call(t, s, "call_tool", `{"name":"edzet_`+name+`","arguments":`+args+`}`)
}

func dispatched[T any](t *testing.T, s *sdk.ClientSession, name, args string) T {
	t.Helper()
	return decode[T](t, successful(t, s, "call_tool", `{"name":"edzet_`+name+`","arguments":`+args+`}`))
}

func wantError(t *testing.T, result *sdk.CallToolResult, code model.ErrorCode) string {
	t.Helper()
	text := errorText(t, result)
	if !strings.Contains(text, `"`+string(code)+`"`) {
		t.Fatalf("error = %s, want code %s", text, code)
	}
	return text
}

func versioned(id string, version int) string {
	return `"id":"` + id + `","version":` + strconv.Itoa(version)
}

func newDoc(t *testing.T, s *sdk.ClientSession, args string) documentWithWarnings {
	t.Helper()
	return decode[documentWithWarnings](t, successful(t, s, "create_document", args))
}

func getDoc(t *testing.T, s *sdk.ClientSession, id string) model.Document {
	t.Helper()
	return decode[model.Document](t, successful(t, s, "get_document", `{"id":"`+id+`"}`))
}

func TestDocumentToolsCarryLayoutAndWarnings(t *testing.T) {
	t.Parallel()
	loop, _, _, _, _ := hybridLoopback(t)
	s := overHTTP(t, loop.URL, loop.Token)

	doc := newDoc(t, s, `{"title":"Letter","preset":"letter-dv","layout":{"page":{"size":"A5"}},"body":"Hello"}`)
	page, _ := doc.Layout["page"].(map[string]any)
	if doc.Direction != "rtl" || page["size"] != "A5" || page["margins"] == nil || len(doc.Warnings) != 0 {
		t.Fatalf("create = %+v", doc)
	}
	if got := getDoc(t, s, doc.ID); got.Layout["page"] == nil || got.Body != "Hello" {
		t.Fatalf("get = %+v", got)
	}
	for _, preset := range []string{"report", "letter", "memo", "form"} {
		if made := newDoc(t, s, `{"title":"`+preset+`","preset":"`+preset+`"}`); len(made.Warnings) != 0 || made.Layout == nil {
			t.Fatalf("preset %s = %+v", preset, made)
		}
	}
	wantError(t, call(t, s, "create_document", `{"title":"x","preset":"poster"}`), model.ErrValidation)
	wantError(t, call(t, s, "create_document", `{"title":"x","layout":{"page":{"size":"Huge"}}}`), model.ErrValidation)
	if warned := newDoc(t, s, `{"title":"Warned","body":":::nosuch\ntext\n:::"}`); len(warned.Warnings) == 0 {
		t.Fatal("create returned no warnings")
	}

	// An omitted body is kept, and warnings come back.
	updated := decode[documentWithWarnings](t, successful(t, s, "update_document", `{`+versioned(doc.ID, doc.Version)+`,"title":"Renamed"}`))
	if updated.Body != "Hello" || updated.Title != "Renamed" || updated.Layout["page"] == nil {
		t.Fatalf("update = %+v", updated)
	}
	warned := decode[documentWithWarnings](t, successful(t, s, "update_document", `{`+versioned(doc.ID, updated.Version)+`,"body":":::nosuch\ntext\n:::"}`))
	if len(warned.Warnings) == 0 {
		t.Fatal("update returned no warnings")
	}
	wantError(t, call(t, s, "update_document", `{`+versioned(doc.ID, doc.Version)+`,"body":"stale"}`), model.ErrConflict)
	wantError(t, call(t, s, "update_document", `{`+versioned(doc.ID, warned.Version)+`}`), model.ErrValidation)
}

func TestUpdateDocumentLayoutTool(t *testing.T) {
	t.Parallel()
	loop, _, _, _, _ := hybridLoopback(t)
	s := overHTTP(t, loop.URL, loop.Token)
	doc := newDoc(t, s, `{"title":"Page","body":"Body text"}`)

	result := decode[editResult](t, successful(t, s, "update_document_layout",
		`{`+versioned(doc.ID, doc.Version)+`,"patch":{"page":{"size":"A5"},"styles":{"Lead":{"size":"13pt"}}}}`))
	if result.Document.ID != doc.ID || result.Document.Version <= doc.Version || len(result.Warnings) != 0 {
		t.Fatalf("layout = %+v", result)
	}
	got := getDoc(t, s, doc.ID)
	if got.Layout["styles"] == nil || got.Body != "Body text" {
		t.Fatalf("document = %+v", got)
	}
	wantError(t, call(t, s, "update_document_layout", `{`+versioned(doc.ID, doc.Version)+`,"patch":{"page":{"size":"A4"}}}`), model.ErrConflict)
	wantError(t, call(t, s, "update_document_layout", `{`+versioned(doc.ID, got.Version)+`,"patch":{"page":{"size":"Huge"}}}`), model.ErrValidation)
	deck := decode[model.Document](t, successful(t, s, "create_document", `{"title":"Deck","kind":"presentation"}`))
	wantError(t, call(t, s, "update_document_layout", `{`+versioned(deck.ID, deck.Version)+`,"patch":{"page":{"size":"A4"}}}`), model.ErrValidation)
}

func TestBlockTools(t *testing.T) {
	t.Parallel()
	loop, _, _, _, _ := hybridLoopback(t)
	s := overHTTP(t, loop.URL, loop.Token)
	doc := newDoc(t, s, `{"title":"Blocks","body":"# Title\n\nGrowth was 92% this year.\n\nRemove me."}`)

	blocks := dispatched[app.DocumentBlocks](t, s, "get_document_blocks", `{"id":"`+doc.ID+`"}`)
	if blocks.Total != 3 || blocks.Version != doc.Version {
		t.Fatalf("blocks = %+v", blocks)
	}
	if paged := dispatched[app.DocumentBlocks](t, s, "get_document_blocks", `{"id":"`+doc.ID+`","from":1,"limit":1}`); len(paged.Blocks) != 1 || paged.Blocks[0].Ref != blocks.Blocks[1].Ref {
		t.Fatalf("paged = %+v", paged)
	}
	wantError(t, dispatch(t, s, "get_document_blocks", `{"id":"`+doc.ID+`","from":-1}`), model.ErrValidation)

	para, last := blocks.Blocks[1].Ref, blocks.Blocks[2].Ref
	ops := `[{"op":"set_attributes","ref":"` + para + `","attrs":{"align":"justify"}},` +
		`{"op":"format_text","ref":"` + para + `","match":"92%","attrs":{"bold":true}},` +
		`{"op":"delete","ref":"` + last + `"}]`
	result := decode[editResult](t, successful(t, s, "edit_document_blocks", `{`+versioned(doc.ID, doc.Version)+`,"operations":`+ops+`}`))
	got := getDoc(t, s, doc.ID)
	if result.Document.Version != got.Version || !strings.Contains(got.Body, "{align=justify}") ||
		!strings.Contains(got.Body, "[92%]{bold=true}") || strings.Contains(got.Body, "Remove me") {
		t.Fatalf("edit = %+v, body %q", result, got.Body)
	}
	wantError(t, call(t, s, "edit_document_blocks", `{`+versioned(doc.ID, doc.Version)+`,"operations":`+ops+`}`), model.ErrConflict)
	// A bad operation rejects the whole request.
	wantError(t, call(t, s, "edit_document_blocks", `{`+versioned(doc.ID, got.Version)+`,"operations":[{"op":"delete","ref":"b99:00000000"}]}`), model.ErrValidation)
	wantError(t, call(t, s, "edit_document_blocks", `{`+versioned(doc.ID, got.Version)+`,"operations":[]}`), model.ErrValidation)
	many := strings.Repeat(`{"op":"delete","ref":"b1:00000000"},`, 65)
	wantError(t, call(t, s, "edit_document_blocks", `{`+versioned(doc.ID, got.Version)+`,"operations":[`+strings.TrimSuffix(many, ",")+`]}`), model.ErrValidation)
	if after := getDoc(t, s, doc.ID); after.Version != got.Version {
		t.Fatal("a rejected edit changed the document")
	}

	report := dispatched[app.DocumentReport](t, s, "get_document_report", `{"id":"`+doc.ID+`"}`)
	if report.DocumentID != doc.ID || len(report.Outline) != 1 {
		t.Fatalf("report = %+v", report)
	}
	wantError(t, dispatch(t, s, "get_document_report", `{"id":"missing"}`), model.ErrNotFound)
}

func TestSyntaxAndFontTools(t *testing.T) {
	t.Parallel()
	loop, _, _, _, _ := hybridLoopback(t)
	s := overHTTP(t, loop.URL, loop.Token)
	all := dispatched[syntaxResult](t, s, "get_document_syntax", `{}`)
	page := dispatched[syntaxResult](t, s, "get_document_syntax", `{"topic":"page"}`)
	if len(all.Topics) != 6 || !strings.Contains(page.Syntax, "margins") || len(page.Syntax) >= len(all.Syntax) {
		t.Fatalf("syntax = %+v", page)
	}
	wantError(t, dispatch(t, s, "get_document_syntax", `{"topic":"poetry"}`), model.ErrValidation)

	listed := dispatched[fontList](t, s, "list_fonts", `{"script":"latin","limit":2}`)
	if len(listed.Items) > 2 || listed.Total < len(listed.Items) {
		t.Fatalf("fonts = %+v", listed)
	}
	wantError(t, dispatch(t, s, "list_fonts", `{"script":"greek"}`), model.ErrValidation)
	wantError(t, dispatch(t, s, "list_fonts", `{"limit":501}`), model.ErrValidation)

	installed := []model.SystemFont{{Family: "Faruma", Thaana: true}, {Family: "Georgia", Latin: true}, {Family: "MV Faseyha", Thaana: true, Latin: true}}
	for _, c := range []struct {
		script, query string
		want          []string
	}{
		{"thaana", "", []string{"Faruma", "MV Faseyha"}},
		{"latin", "", []string{"Georgia", "MV Faseyha"}},
		{"all", "FA", []string{"Faruma", "MV Faseyha"}},
		{"", "geo", []string{"Georgia"}},
	} {
		got, err := filterFonts(installed, c.script, c.query, 0)
		var names []string
		for _, font := range got.Items {
			names = append(names, font.Family)
		}
		if err != nil || !slices.Equal(names, c.want) || got.Total != len(c.want) {
			t.Fatalf("filter %q %q = %v, %v", c.script, c.query, names, err)
		}
	}
}

func TestLayoutToolGrants(t *testing.T) {
	t.Parallel()
	loop, w, _, _, _ := hybridLoopback(t)
	doc := newDoc(t, overHTTP(t, loop.URL, loop.Token), `{"title":"Grant","body":"Text"}`)
	access, revoke := loop.Grant(t.Context(), true, nil, nil)
	defer revoke()
	s := overHTTP(t, access.URL, access.Token)
	full := catalog(t, overHTTP(t, access.URL+"?mode=full", access.Token))
	searchable := found(t, s, `{"category":"documents"}`)
	for _, name := range []string{"get_document_blocks", "get_document_report", "get_document_syntax", "list_fonts"} {
		if full["edzet_"+name] == "" || !slices.Contains(searchable, "edzet_"+name) {
			t.Fatalf("read-only grant lacks %s", name)
		}
		args := `{"id":"` + doc.ID + `"}`
		if name == "get_document_syntax" || name == "list_fonts" {
			args = `{}`
		}
		dispatched[map[string]any](t, s, name, args)
	}
	for name, args := range map[string]string{
		"update_document_layout": `{` + versioned(doc.ID, doc.Version) + `,"patch":{"page":{"size":"A5"}}}`,
		"edit_document_blocks":   `{` + versioned(doc.ID, doc.Version) + `,"operations":[{"op":"delete","ref":"b1:00000000"}]}`,
		"batch":                  `{"commands":[{"operation":"update_document_layout","layoutPatch":{` + versioned(doc.ID, doc.Version) + `,"patch":{}}}]}`,
	} {
		if full["edzet_"+name] != "" || slices.Contains(searchable, "edzet_"+name) {
			t.Fatalf("read-only grant lists %s", name)
		}
		if text := errorText(t, dispatch(t, s, name, args)); !strings.Contains(text, "read-only") {
			t.Fatalf("%s: %s", name, text)
		}
		direct, err := s.CallTool(t.Context(), &sdk.CallToolParams{Name: "edzet_" + name, Arguments: json.RawMessage(args)})
		if err == nil && !direct.IsError {
			t.Fatalf("read-only grant ran %s directly", name)
		}
	}
	if after, err := w.GetDocument(t.Context(), doc.ID); err != nil || after.Version != doc.Version {
		t.Fatalf("read-only grant changed the document: %+v, %v", after, err)
	}
}

func TestBatchUpdatesDocumentLayout(t *testing.T) {
	t.Parallel()
	loop, w, _, _, _ := hybridLoopback(t)
	s := overHTTP(t, loop.URL, loop.Token)
	one := newDoc(t, s, `{"title":"One","body":"First"}`)
	two := newDoc(t, s, `{"title":"Two","body":"Second"}`)
	// An older document is upgraded, with a snapshot first.
	old := decode[documentWithWarnings](t, successful(t, s, "create_document", `{"title":"Old","body":"intro\n\n    code","layout":{"dialect":1}}`))
	command := func(id string, version int, patch string) string {
		return `{"operation":"update_document_layout","layoutPatch":{` + versioned(id, version) + `,"patch":` + patch + `}}`
	}
	batch := func(commands ...string) *sdk.CallToolResult {
		return dispatch(t, s, "batch", `{"commands":[`+strings.Join(commands, ",")+`]}`)
	}
	a5 := `{"page":{"size":"A5"}}`
	if result := batch(command(old.ID, old.Version, a5), command(one.ID, one.Version, a5)); result.IsError {
		t.Fatal(errorText(t, result))
	}
	upgraded := getDoc(t, s, old.ID)
	if upgraded.Layout["dialect"] != float64(2) || upgraded.Layout["page"] == nil || !strings.Contains(upgraded.Body, "```") {
		t.Fatalf("upgrade = %+v", upgraded)
	}
	if revisions, err := w.ListRevisions(t.Context(), old.ID); err != nil || len(revisions) == 0 {
		t.Fatalf("no snapshot before upgrade: %v", err)
	}
	first := getDoc(t, s, one.ID)
	if first.Layout["page"] == nil || first.Body != "First" {
		t.Fatalf("batch layout = %+v", first)
	}

	// One failure rolls everything back and names the caller's command.
	for _, c := range []struct {
		second string
		code   model.ErrorCode
	}{
		{command(one.ID, one.Version, a5), model.ErrConflict},
		{command(two.ID, two.Version, `{"page":{"size":"Huge"}}`), model.ErrValidation},
		{`{"operation":"update_document_layout"}`, model.ErrValidation},
		{`{"operation":"update_document","version":1,"layoutPatch":{` + versioned(two.ID, 1) + `,"patch":{}}}`, model.ErrValidation},
	} {
		text := wantError(t, batch(command(first.ID, first.Version, `{"page":{"size":"A4"}}`), c.second), c.code)
		if !strings.Contains(text, "command 1") {
			t.Fatalf("error does not name the command: %s", text)
		}
		if after := getDoc(t, s, one.ID); after.Version != first.Version {
			t.Fatal("failed batch changed a document")
		}
	}
	// A failure after a layout command that added a snapshot keeps indexes.
	older := decode[documentWithWarnings](t, successful(t, s, "create_document", `{"title":"Older","body":"x","layout":{"dialect":1}}`))
	text := wantError(t, batch(command(older.ID, older.Version, a5), `{"operation":"delete_document","target":{"id":"`+two.ID+`","version":99}}`), model.ErrConflict)
	if !strings.Contains(text, "command 1:") {
		t.Fatalf("index not remapped: %s", text)
	}
}

func TestDocumentStyleProfileTools(t *testing.T) {
	t.Parallel()
	loop, _, _, _, _ := hybridLoopback(t)
	s := overHTTP(t, loop.URL, loop.Token)
	doc := newDoc(t, s, `{"title":"Profile","body":"# ފޮތް","direction":"rtl"}`)
	blocks := dispatched[app.DocumentBlocks](t, s, "get_document_blocks", `{"id":"`+doc.ID+`"}`)
	if blocks.Profile != "dhivehi" || blocks.Layout["profile"] != nil {
		t.Fatalf("automatic profile: %+v", blocks)
	}
	profile := `{"id":"custom","name":"Custom","defaults":{"size":"14pt"},"styles":{"Lead":{"italic":true}}}`
	successful(t, s, "update_document_layout", `{`+versioned(doc.ID, doc.Version)+`,"patch":{"profile":`+profile+`}}`)
	got := getDoc(t, s, doc.ID)
	if got.Layout["profile"].(map[string]any)["id"] != "custom" || got.Body != doc.Body {
		t.Fatalf("profile did not persist: %+v", got)
	}
	wantError(t, call(t, s, "update_document_layout", `{`+versioned(doc.ID, got.Version)+`,"patch":{"profile":"unknown"}}`), model.ErrValidation)
}
