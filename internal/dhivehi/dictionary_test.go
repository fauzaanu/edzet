package dhivehi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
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

	// Build a tiny JSONL payload matching alee-ibrahim/dhivehi-rules lexicon/radheef.jsonl.
	radheefJSONL := strings.Join([]string{
		`{"id":1,"headword":"ބަސް","wordclass":"ނ","senses":["ވާހަކަ.","ބަހުރުވަ."]}`,
		`{"id":2,"headword":"ރަށް","wordclass":"ނ","senses":["ކަނޑުގައި އޮންނަ ބިން."]}`,
		`{"id":3,"headword":"ލިޔުން","wordclass":"މ","senses":["އަކުރު ޖެހުން.",""]}`,
		`{"id":4,"headword":"ބޮޑު","wordclass":"ނއ","senses":["ކުޑަ ނޫން."]}`,
		`{"id":5,"headword":"އެހެން","wordclass":"ނއނ","senses":["އިތުރު."]}`,
	}, "\n") + "\n"
	radheefBytes := []byte(radheefJSONL)
	sum := sha256.Sum256(radheefBytes)
	wantSHA := hex.EncodeToString(sum[:])

	wikiJSONL := `{"word":"ބަސް","pos":"noun","senses":[{"glosses":["language","word"]}],"forms":[{"form":"ބަހެއް"}]}` + "\n"

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/radheef.jsonl":
			_, _ = w.Write(radheefBytes)
		case "/wiktionary.jsonl":
			_, _ = w.Write([]byte(wikiJSONL))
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
	mgr.radheefURL = srv.URL + "/radheef.jsonl"
	mgr.wiktionaryURL = srv.URL + "/wiktionary.jsonl"

	// Verify SHA-256 mismatch is rejected before committing.
	mgr.radheefSHA256 = "0000000000000000000000000000000000000000000000000000000000000000"
	if _, err := mgr.DownloadRadheef(ctx); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("expected checksum mismatch error, got %v", err)
	}
	if st := mgr.Status(""); st.Radheef.Installed || st.TotalEntries != 0 {
		t.Fatalf("expected no entries committed on checksum mismatch, got %+v", st)
	}

	// Now set expected SHA-256 and download.
	mgr.radheefSHA256 = wantSHA
	st, err := mgr.DownloadRadheef(ctx)
	if err != nil {
		t.Fatalf("DownloadRadheef: %v", err)
	}
	if !st.Radheef.Installed || st.Radheef.EntryCount != 5 {
		t.Fatalf("unexpected radheef status: %+v", st.Radheef)
	}

	// Verify multi-sense joining and POS mapping.
	basRes, err := mgr.LookupWord(ctx, "ބަސް", "")
	if err != nil || !basRes.Found || len(basRes.Entries) != 1 {
		t.Fatalf("LookupWord(ބަސް) = %+v, err=%v", basRes, err)
	}
	if basRes.Entries[0].POS != "ނަން" {
		t.Fatalf("expected POS ނަން for code ނ, got %q", basRes.Entries[0].POS)
	}
	if basRes.Entries[0].DefDV != "1. ވާހަކަ. 2. ބަހުރުވަ." {
		t.Fatalf("unexpected multi-sense DefDV: %q", basRes.Entries[0].DefDV)
	}

	// Single sense (with trailing empty sense filtered out) + masdar POS mapping.
	liyunRes, err := mgr.LookupWord(ctx, "ލިޔުން", "")
	if err != nil || !liyunRes.Found || len(liyunRes.Entries) != 1 {
		t.Fatalf("LookupWord(ލިޔުން) = %+v, err=%v", liyunRes, err)
	}
	if liyunRes.Entries[0].POS != "މަޞްދަރު" || liyunRes.Entries[0].DefDV != "އަކުރު ޖެހުން." {
		t.Fatalf("unexpected ލިޔުން entry: %+v", liyunRes.Entries[0])
	}

	// Adjective POS mapping.
	boduRes, err := mgr.LookupWord(ctx, "ބޮޑު", "")
	if err != nil || !boduRes.Found || boduRes.Entries[0].POS != "ނަން އިތުރު" {
		t.Fatalf("expected POS ނަން އިތުރު for code ނއ, got %+v, err=%v", boduRes, err)
	}

	// Unknown wordclass code falls back cleanly to raw code.
	ehenRes, err := mgr.LookupWord(ctx, "އެހެން", "")
	if err != nil || !ehenRes.Found || ehenRes.Entries[0].POS != "ނއނ" {
		t.Fatalf("expected raw fallback POS ނއނ, got %+v, err=%v", ehenRes, err)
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

	// Verify ImportPack also supports .jsonl files cleanly.
	customJSONL := `{"id":99,"headword":"މަސް","wordclass":"ނ","senses":["ކަނޑުގައި އުޅޭ ދިރޭއެއްޗެއް."]}` + "\n"
	st, err = mgr.ImportPack(ctx, "radheef.jsonl", []byte(customJSONL))
	if err != nil {
		t.Fatalf("ImportPack jsonl: %v", err)
	}
	if st.CustomPackCount != 1 {
		t.Fatalf("expected 1 custom pack after jsonl import, got %+v", st)
	}
	masRes, err := mgr.LookupWord(ctx, "މަސް", "")
	if err != nil || !masRes.Found || masRes.Entries[0].POS != "ނަން" {
		t.Fatalf("LookupWord(މަސް) = %+v, err=%v", masRes, err)
	}
}

func TestCustomWordsReloadOnExternalDiskChange(t *testing.T) {
	ctx := context.Background()
	appData := t.TempDir()
	mgr, err := NewManager(appData, nil)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	// Seed caches by querying before external edits.
	if list, err := mgr.ListCustomWords(ScopePersonal, ""); err != nil || len(list) != 0 {
		t.Fatalf("initial personal list = %+v, err=%v", list, err)
	}
	if list, err := mgr.ListCustomWords(ScopeVault, "proj-sync"); err != nil || len(list) != 0 {
		t.Fatalf("initial vault list = %+v, err=%v", list, err)
	}

	// Simulate an external process writing personal.json and vaults/proj-sync.json.
	personalJSON := `[{"word":"އެޑްޒެޓް","definition":"ލިޔާ އެޕް","note":"sync"}]`
	if err := os.WriteFile(mgr.personalPath, []byte(personalJSON), 0o600); err != nil {
		t.Fatalf("write personal.json: %v", err)
	}
	vaultPath := filepath.Join(mgr.vaultsDir, "proj-sync.json")
	vaultJSON := `[{"word":"ޚާއްޞަ","definition":"vault sync","note":""}]`
	if err := os.WriteFile(vaultPath, []byte(vaultJSON), 0o600); err != nil {
		t.Fatalf("write vault json: %v", err)
	}

	pRes, err := mgr.LookupWord(ctx, "އެޑްޒެޓް", "proj-sync")
	if err != nil || !pRes.Found || !pRes.InPersonalDict {
		t.Fatalf("expected personal word reloaded from disk, got %+v, err=%v", pRes, err)
	}
	vRes, err := mgr.LookupWord(ctx, "ޚާއްޞަ", "proj-sync")
	if err != nil || !vRes.Found || !vRes.InVaultGlossary {
		t.Fatalf("expected vault word reloaded from disk, got %+v, err=%v", vRes, err)
	}
	st := mgr.Status("proj-sync")
	if st.PersonalWordCount != 1 || st.VaultWordCount != 1 {
		t.Fatalf("expected status counts 1/1 after reload, got %+v", st)
	}

	// External deletion should also invalidate caches cleanly.
	if err := os.Remove(mgr.personalPath); err != nil {
		t.Fatalf("remove personal.json: %v", err)
	}
	if err := os.Remove(vaultPath); err != nil {
		t.Fatalf("remove vault json: %v", err)
	}
	if list, err := mgr.ListCustomWords(ScopePersonal, ""); err != nil || len(list) != 0 {
		t.Fatalf("expected empty personal list after removal, got %+v, err=%v", list, err)
	}
	if list, err := mgr.ListCustomWords(ScopeVault, "proj-sync"); err != nil || len(list) != 0 {
		t.Fatalf("expected empty vault list after removal, got %+v, err=%v", list, err)
	}
}

func TestNewManagerSpecialPathCharactersAndMaxOpenConns(t *testing.T) {
	ctx := context.Background()
	dirName := "my app #1?q=100% space"
	if runtime.GOOS == "windows" {
		// '?' is invalid in Windows filenames; keep '#', '&', '%', and spaces
		// to exercise SQLite file: URI escaping cross-platform.
		dirName = "my app #1&q=100% space"
	}
	specialDir := filepath.Join(t.TempDir(), dirName)
	mgr, err := NewManager(specialDir, nil)
	if err != nil {
		t.Fatalf("NewManager with special path chars: %v", err)
	}
	defer mgr.Close()

	wantDB := filepath.Join(specialDir, "dhivehi", "edzet_radheef.db")
	if _, err := os.Stat(wantDB); err != nil {
		t.Fatalf("expected SQLite file at %q: %v", wantDB, err)
	}

	if got := mgr.db.Stats().MaxOpenConnections; got != 1 {
		t.Fatalf("MaxOpenConnections = %d, want 1", got)
	}

	var journalMode string
	if err := mgr.db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
		t.Fatalf("PRAGMA journal_mode: %v", err)
	}
	if strings.ToLower(journalMode) != "wal" {
		t.Fatalf("journal_mode = %q, want wal", journalMode)
	}

	jsonPack := `[{"word": "ދިވެހި", "pos": "ނަން", "def_dv": "ދިވެހިރާއްޖޭގެ ބަސް", "def_en": "Dhivehi"}]`
	st, err := mgr.ImportPack(ctx, "special.json", []byte(jsonPack))
	if err != nil || st.TotalEntries != 1 {
		t.Fatalf("ImportPack in special path: status=%+v err=%v", st, err)
	}
	res, err := mgr.LookupWord(ctx, "ދިވެހި", "")
	if err != nil || !res.Found {
		t.Fatalf("LookupWord in special path: res=%+v err=%v", res, err)
	}
}
