package dhivehi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	_ "modernc.org/sqlite"
)

func TestManagerPacksLookupSearchAndCheck(t *testing.T) {
	ctx := context.Background()
	appData := t.TempDir()

	var events []ProgressEvent
	mgr, err := NewManager(appData, func(ev ProgressEvent) {
		events = append(events, ev)
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	// 1. Import JSON pack.
	jsonPack := `[
		{"word": "ދިވެހި", "pos": "ނަން", "def_dv": "ދިވެހިރާއްޖޭގެ ބަސް", "def_en": "Dhivehi"},
		{"word": "ރަށް", "pos": "ނަން", "def_dv": "ކަނޑުގައި އޮންނަ ބިން", "def_en": "island"},
		{"word": "ޙަޤީޤަތް", "pos": "ނަން", "def_dv": "ތެދު", "def_en": "truth"}
	]`
	st, err := mgr.ImportPack(ctx, "core.json", []byte(jsonPack))
	if err != nil {
		t.Fatalf("ImportPack json: %v", err)
	}
	if st.CustomPackCount != 1 || st.TotalEntries != 3 {
		t.Fatalf("unexpected status after json import: %+v", st)
	}

	// 2. Import CSV pack.
	csvPack := "word,pos,def_dv,def_en\nފޮތް,ނަން,ލިޔެފައިވާ ސަފްޙާތައް,book\nމީހާ,ނަން,އިންސާނާ,person\n"
	st, err = mgr.ImportPack(ctx, "extra.csv", []byte(csvPack))
	if err != nil {
		t.Fatalf("ImportPack csv: %v", err)
	}
	if st.CustomPackCount != 2 || st.TotalEntries != 5 {
		t.Fatalf("unexpected status after csv import: %+v", st)
	}

	// 3. Import Apple Dictionary XML pack.
	xmlPack := `<?xml version="1.0" encoding="UTF-8"?>
<d:dictionary xmlns:d="http://www.apple.com/DTDs/DictionaryService-1.0.rng">
  <d:entry id="1" d:title="މާލެ">
    <d:index d:value="މާލެ"/>
    <h1>މާލެ</h1>
    <p>ދިވެހިރާއްޖޭގެ ވެރިރަށް</p>
  </d:entry>
</d:dictionary>`
	st, err = mgr.ImportPack(ctx, "Radheef.xml", []byte(xmlPack))
	if err != nil {
		t.Fatalf("ImportPack xml: %v", err)
	}
	if st.CustomPackCount != 3 || st.TotalEntries != 6 {
		t.Fatalf("unexpected status after xml import: %+v", st)
	}

	// 4. Lookup exact, inflected lemma, and dotted fallback.
	res, err := mgr.LookupWord(ctx, "ރަށަށް", "")
	if err != nil {
		t.Fatalf("LookupWord inflected: %v", err)
	}
	if !res.Found || res.MatchedLemma != "ރަށް" || len(res.Entries) == 0 {
		t.Fatalf("expected lemma match for ރަށަށް -> ރަށް, got %+v", res)
	}

	dottedRes, err := mgr.LookupWord(ctx, "ހަގީގަތް", "")
	if err != nil {
		t.Fatalf("LookupWord dotted: %v", err)
	}
	if !dottedRes.Found || dottedRes.MatchedLemma != "ޙަޤީޤަތް" {
		t.Fatalf("expected dotted fallback to ޙަޤީޤަތް, got %+v", dottedRes)
	}

	// 5. Unknown word yields suggestions.
	unkRes, err := mgr.LookupWord(ctx, "ދިވެހު", "")
	if err != nil {
		t.Fatalf("LookupWord unknown: %v", err)
	}
	if unkRes.Found || !slices.Contains(unkRes.Suggestions, "ދިވެހި") {
		t.Fatalf("expected suggestion ދިވެހި for ދިވެހު, got %+v", unkRes)
	}

	// 6. Search by English gloss and Thaana prefix.
	hits, ready, err := mgr.Search(ctx, "island", "", 10)
	if err != nil || !ready || len(hits) != 1 || hits[0].Word != "ރަށް" {
		t.Fatalf("Search(\"island\") = %+v, ready=%v, err=%v", hits, ready, err)
	}

	// 7. Personal & Vault custom words + traversal check.
	if _, err := mgr.AddCustomWord(ScopePersonal, "", "އެޑްޒެޓް", "ލިޔާ އެޕް", "brand"); err != nil {
		t.Fatalf("AddCustomWord personal: %v", err)
	}
	if _, err := mgr.AddCustomWord(ScopeVault, "proj-1", "ޚާއްޞަ", "vault term", ""); err != nil {
		t.Fatalf("AddCustomWord vault: %v", err)
	}
	if _, err := mgr.AddCustomWord(ScopeVault, "../escape", "ބަސް", "", ""); err == nil {
		t.Fatal("expected path traversal projectId to fail")
	}
	if list, err := mgr.ListCustomWords(ScopeVault, "proj-1"); err != nil || len(list) != 1 {
		t.Fatalf("ListCustomWords vault = %+v, err=%v", list, err)
	}

	// 8. CheckText: known words + unknown word + orthography error (not double-flagged).
	// "😀 ދިވެހި ދވެހި ފޮތެއް ދިވެހު"
	// - ދިވެހި: known
	// - ދވެހި: missing_fili (error) -> must NOT also be flagged as unknown_word
	// - ފޮތެއް: known via lemma ފޮތް
	// - ދިވެހު: unknown_word (warning) with suggestion ދިވެހި
	checkRes, err := mgr.CheckText(ctx, "😀 ދިވެހި ދވެހި ފޮތެއް ދިވެހު", "proj-1", CheckOptions{
		CheckOrthography:  true,
		CheckUnknownWords: true,
		CheckPunctuation:  true,
	})
	if err != nil {
		t.Fatalf("CheckText: %v", err)
	}
	if !checkRes.DictionaryReady {
		t.Fatal("expected DictionaryReady=true")
	}
	if checkRes.Summary.OrthographyIssues != 1 || checkRes.Summary.UnknownWords != 1 || checkRes.Summary.Total != 2 {
		t.Fatalf("unexpected summary: %+v, issues: %+v", checkRes.Summary, checkRes.Issues)
	}
	if checkRes.Issues[1].Kind != IssueUnknownWord || checkRes.Issues[1].Word != "ދިވެހު" {
		t.Fatalf("unexpected second issue: %+v", checkRes.Issues[1])
	}

	// 9. Remove custom word and delete custom packs.
	if err := mgr.RemoveCustomWord(ScopePersonal, "", "އެޑްޒެޓް"); err != nil {
		t.Fatalf("RemoveCustomWord: %v", err)
	}
	st, err = mgr.DeleteDataset(ctx, "custom")
	if err != nil {
		t.Fatalf("DeleteDataset custom: %v", err)
	}
	if st.CustomPackCount != 0 || st.TotalEntries != 0 {
		t.Fatalf("expected 0 entries after DeleteDataset(custom), got %+v", st)
	}
}

func TestDownloadRadheefAndWiktionary(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()

	// Build a tiny SQLite file matching mismaah/dhivehi_nlp's radheef table.
	srcDBPath := filepath.Join(tmp, "dhivehi_nlp.db")
	srcDB, err := sql.Open("sqlite", srcDBPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.Exec(`CREATE TABLE radheef (word text, definition text, part_of_speech TEXT);
		INSERT INTO radheef VALUES ('ބަސް', '1. ވާހަކަ.', 'ނަން');
		INSERT INTO radheef VALUES ('ރަށް', '1. ކަނޑުގައި އޮންނަ ބިން.', 'ނަން');`); err != nil {
		t.Fatal(err)
	}
	_ = srcDB.Close()

	dbBytes, err := os.ReadFile(srcDBPath)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(dbBytes)
	wantSHA := hex.EncodeToString(sum[:])

	jsonl := `{"word":"ބަސް","pos":"noun","senses":[{"glosses":["language","word"]}],"forms":[{"form":"ބަހެއް"}]}` + "\n"

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/radheef.db":
			_, _ = w.Write(dbBytes)
		case "/wiktionary.jsonl":
			_, _ = w.Write([]byte(jsonl))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	appData := t.TempDir()
	var stages []string
	mgr, err := NewManager(appData, func(ev ProgressEvent) {
		stages = append(stages, ev.PackID+":"+ev.Stage)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	mgr.client = srv.Client()
	mgr.radheefURL = srv.URL + "/radheef.db"
	mgr.radheefSHA256 = wantSHA
	mgr.wiktionaryURL = srv.URL + "/wiktionary.jsonl"

	st, err := mgr.DownloadRadheef(ctx)
	if err != nil {
		t.Fatalf("DownloadRadheef: %v", err)
	}
	if !st.Radheef.Installed || st.Radheef.EntryCount != 2 {
		t.Fatalf("unexpected radheef status: %+v", st.Radheef)
	}

	st, err = mgr.DownloadWiktionary(ctx)
	if err != nil {
		t.Fatalf("DownloadWiktionary: %v", err)
	}
	if !st.Wiktionary.Installed || st.Wiktionary.EntryCount != 2 {
		t.Fatalf("unexpected wiktionary status: %+v", st.Wiktionary)
	}

	res, err := mgr.LookupWord(ctx, "ބަސް", "")
	if err != nil {
		t.Fatalf("LookupWord: %v", err)
	}
	if !res.Found || len(res.Entries) != 2 {
		t.Fatalf("expected entries from both radheef and wiktionary, got %+v", res)
	}
	if !slices.Contains(stages, "radheef:completed") || !slices.Contains(stages, "wiktionary:completed") {
		t.Fatalf("missing completion progress events: %v", stages)
	}
}
