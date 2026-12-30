package dhivehi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

const (
	ScopePersonal = "personal"
	ScopeVault    = "vault"

	defaultMaxIssues   = 500
	defaultSearchLimit = 25
	maxSearchLimit     = 100
	maxSuggestions     = 5
)

type lexEntry struct {
	word string
	off  uint32
	n    uint16
}

type fileStamp struct {
	exists  bool
	modTime int64
	size    int64
}

func statFile(path string) (fileStamp, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return fileStamp{exists: false}, nil
	}
	if err != nil {
		return fileStamp{}, err
	}
	return fileStamp{
		exists:  true,
		modTime: info.ModTime().UnixNano(),
		size:    info.Size(),
	}, nil
}

// Manager owns the offline Radheef/Wiktionary SQLite index, custom personal and
// vault glossaries, and Thaana orthography/spell-check operations.
type Manager struct {
	dir           string
	dbPath        string
	manifestPath  string
	personalPath  string
	vaultsDir     string
	progress      func(ProgressEvent)
	client        *http.Client
	radheefURL    string
	radheefSHA256 string
	wiktionaryURL string

	dbMu sync.Mutex
	db   *sql.DB

	lexReady chan struct{}

	mu             sync.RWMutex
	wordSet        map[string]struct{}
	normMap        map[string][]string
	byLen          map[int][]lexEntry
	skelMap        map[string][]lexEntry
	runeSlab       []rune
	manifest       packManifest
	personalLoaded bool
	personalStamp  fileStamp
	personal       map[string]CustomWord
	vaults         map[string]map[string]CustomWord
	vaultStamps    map[string]fileStamp

	aiMu        sync.Mutex
	completer   TextCompleter
	aiRuns      map[string]aiRunEntry
	aiCachePath string
	aiCache     []aiCacheEntry
}

// NewManager opens (or creates) <appData>/dhivehi/edzet_radheef.db and starts
// background loading of the in-memory lexicon so desktop startup is not blocked.
func NewManager(appDataDir string, progress func(ProgressEvent)) (*Manager, error) {
	dir := filepath.Join(appDataDir, "dhivehi")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	vaultsDir := filepath.Join(dir, "vaults")
	if err := os.MkdirAll(vaultsDir, 0o700); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(dir, "edzet_radheef.db")
	absDBPath, err := filepath.Abs(dbPath)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Add("_pragma", "busy_timeout(5000)")
	query.Add("_pragma", "journal_mode(WAL)")
	query.Add("_pragma", "synchronous(NORMAL)")
	db, err := sql.Open("sqlite", sqliteFileURI(absDBPath, query))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := initSchema(db); err != nil {
		_ = db.Close()
		return nil, err
	}

	m := &Manager{
		dir:           dir,
		dbPath:        dbPath,
		manifestPath:  filepath.Join(dir, "manifest.json"),
		personalPath:  filepath.Join(dir, "personal.json"),
		vaultsDir:     vaultsDir,
		progress:      progress,
		client:        newHTTPClient(),
		radheefURL:    radheefURL,
		radheefSHA256: radheefSHA256,
		wiktionaryURL: wiktionaryURL,
		db:            db,
		lexReady:      make(chan struct{}),
		wordSet:       map[string]struct{}{},
		normMap:       map[string][]string{},
		byLen:         map[int][]lexEntry{},
		skelMap:       map[string][]lexEntry{},
		manifest:      packManifest{Packs: map[string]packRecord{}},
		personal:      map[string]CustomWord{},
		vaults:        map[string]map[string]CustomWord{},
		vaultStamps:   map[string]fileStamp{},
		aiRuns:        map[string]aiRunEntry{},
		aiCachePath:   filepath.Join(dir, "ai-cache.json"),
	}
	m.manifest = m.loadManifestFromDisk()
	m.loadAICache()
	if err := m.loadPersonal(); err != nil {
		_ = db.Close()
		return nil, err
	}
	go func() {
		defer close(m.lexReady)
		if err := m.reloadLexicon(); err != nil {
			slog.Warn("dhivehi: failed to load offline lexicon on startup", "error", err)
		}
	}()
	return m, nil
}

// sqliteFileURI builds a SQLite URI DSN per https://www.sqlite.org/uri.html so
// paths containing ?, #, %, or spaces are properly percent-encoded.
func sqliteFileURI(path string, query url.Values) string {
	rawQuery := query.Encode()
	if path == ":memory:" {
		return (&url.URL{Scheme: "file", Opaque: ":memory:", RawQuery: rawQuery}).String()
	}
	slashed := filepath.ToSlash(path)
	if hasWindowsDrivePrefix(slashed) || strings.HasPrefix(slashed, `\\`) {
		slashed = strings.ReplaceAll(slashed, `\`, "/")
	}
	u := url.URL{Scheme: "file", RawQuery: rawQuery}
	switch {
	case strings.HasPrefix(slashed, "//"):
		u.Path = slashed
	case strings.HasPrefix(slashed, "/"):
		u.Path = slashed
	case hasWindowsDrivePrefix(slashed):
		u.Path = "/" + slashed
	default:
		u.OmitHost = true
		u.Path = slashed
	}
	return u.String()
}

func hasWindowsDrivePrefix(path string) bool {
	if len(path) < 2 {
		return false
	}
	drive := path[0]
	isAlpha := (drive >= 'A' && drive <= 'Z') || (drive >= 'a' && drive <= 'z')
	if !isAlpha || path[1] != ':' {
		return false
	}
	return len(path) == 2 || path[2] == '/' || path[2] == '\\'
}

func (m *Manager) waitLexiconReady() {
	if m.lexReady != nil {
		<-m.lexReady
	}
}

// Close cancels any active AI runs and closes the underlying SQLite database.
func (m *Manager) Close() error {
	m.CancelAIRun("")
	m.waitLexiconReady()
	m.dbMu.Lock()
	defer m.dbMu.Unlock()
	if m.db != nil {
		err := m.db.Close()
		m.db = nil
		return err
	}
	return nil
}

func initSchema(db *sql.DB) error {
	const ddl = `
CREATE TABLE IF NOT EXISTS entries (
	id INTEGER PRIMARY KEY,
	word TEXT NOT NULL,
	norm_word TEXT NOT NULL,
	pos TEXT NOT NULL DEFAULT '',
	def_dv TEXT NOT NULL DEFAULT '',
	def_en TEXT NOT NULL DEFAULT '',
	register TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_entries_word ON entries(word);
CREATE INDEX IF NOT EXISTS idx_entries_norm_word ON entries(norm_word);
CREATE INDEX IF NOT EXISTS idx_entries_word_norm ON entries(word, norm_word);
CREATE INDEX IF NOT EXISTS idx_entries_source ON entries(source);
`
	_, err := db.Exec(ddl)
	return err
}

func (m *Manager) replaceSourceEntries(ctx context.Context, source string, entries []Entry) error {
	m.waitLexiconReady()
	m.dbMu.Lock()
	defer m.dbMu.Unlock()

	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM entries WHERE source = ?`, source); err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO entries(word, norm_word, pos, def_dv, def_en, register, source) VALUES (?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, e := range entries {
		norm := e.NormWord
		if norm == "" {
			norm = NormalizeDotted(e.Word)
		}
		if _, err := stmt.ExecContext(ctx, e.Word, norm, e.POS, e.DefDV, e.DefEN, e.Register, source); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (m *Manager) reloadLexicon() error {
	m.dbMu.Lock()
	if m.db == nil {
		m.dbMu.Unlock()
		return nil
	}
	rows, err := m.db.Query(`SELECT word, norm_word FROM entries`)
	if err != nil {
		m.dbMu.Unlock()
		return err
	}
	wordSet := make(map[string]struct{}, 32000)
	normMap := make(map[string][]string, 32000)
	byLen := make(map[int][]lexEntry, 32)
	skelMap := make(map[string][]lexEntry, 16000)
	runeSlab := make([]rune, 0, 262144)
	for rows.Next() {
		var w, nw string
		if err := rows.Scan(&w, &nw); err != nil {
			rows.Close()
			m.dbMu.Unlock()
			return err
		}
		if w == "" {
			continue
		}
		if _, exists := wordSet[w]; !exists {
			wordSet[w] = struct{}{}
			off := uint32(len(runeSlab))
			for _, r := range w {
				runeSlab = append(runeSlab, r)
			}
			rl := len(runeSlab) - int(off)
			entry := lexEntry{word: w, off: off, n: uint16(rl)}
			byLen[rl] = append(byLen[rl], entry)
			if skel := consonantSkeleton(w); skel != "" {
				skelMap[skel] = append(skelMap[skel], entry)
			}
			if nw != "" {
				normMap[nw] = append(normMap[nw], w)
			}
		}
	}
	err = rows.Err()
	rows.Close()
	m.dbMu.Unlock()
	if err != nil {
		return err
	}

	m.mu.Lock()
	m.wordSet = wordSet
	m.normMap = normMap
	m.byLen = byLen
	m.skelMap = skelMap
	m.runeSlab = runeSlab
	m.mu.Unlock()
	return nil
}

func (m *Manager) loadManifestFromDisk() packManifest {
	manifest := packManifest{Packs: map[string]packRecord{}}
	data, err := os.ReadFile(m.manifestPath)
	if err != nil {
		return manifest
	}
	if err := json.Unmarshal(data, &manifest); err != nil || manifest.Packs == nil {
		return packManifest{Packs: map[string]packRecord{}}
	}
	return manifest
}

func (m *Manager) saveManifestLocked(manifest packManifest) error {
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	if err := writeAtomic(m.manifestPath, data, 0o600); err != nil {
		return err
	}
	m.manifest = manifest
	return nil
}

func (m *Manager) recordPack(rec packRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := packManifest{
		Packs: make(map[string]packRecord, len(m.manifest.Packs)+1),
	}
	for k, v := range m.manifest.Packs {
		next.Packs[k] = v
	}
	next.Packs[rec.ID] = rec
	return m.saveManifestLocked(next)
}

// Status returns the installation state of all dictionary packs and custom word counts.
func (m *Manager) Status(projectID string) Status {
	m.waitLexiconReady()
	_ = m.refreshPersonal()
	m.mu.RLock()
	packs := make(map[string]packRecord, len(m.manifest.Packs))
	for k, v := range m.manifest.Packs {
		packs[k] = v
	}
	totalEntries := len(m.wordSet)
	personalCount := len(m.personal)
	m.mu.RUnlock()

	vaultWords, _ := m.getVaultWords(projectID)

	rad := DatasetInfo{
		ID:          PackRadheef,
		Name:        "Dhivehi Radheef (mismaah/dhivehi_nlp)",
		Attribution: radheefAttribution,
		SourceURL:   radheefSourceURL,
		License:     "MIT",
		SizeHint:    "~14.6 MB",
	}
	if rec, ok := packs[PackRadheef]; ok && rec.EntryCount > 0 {
		rad.Installed = true
		rad.EntryCount = rec.EntryCount
		rad.FetchedAt = rec.FetchedAt
	}

	wiki := DatasetInfo{
		ID:          PackWiktionary,
		Name:        "Dhivehi Wiktionary (Kaikki.org)",
		Attribution: wiktionaryAttribution,
		SourceURL:   wiktionarySourceURL,
		License:     "CC-BY-SA",
		SizeHint:    "~3.4 MB",
	}
	if rec, ok := packs[PackWiktionary]; ok && rec.EntryCount > 0 {
		wiki.Installed = true
		wiki.EntryCount = rec.EntryCount
		wiki.FetchedAt = rec.FetchedAt
	}

	customCount := 0
	for k, rec := range packs {
		if strings.HasPrefix(k, "custom:") && rec.EntryCount > 0 {
			customCount++
		}
	}

	return Status{
		Radheef:           rad,
		Wiktionary:        wiki,
		CustomPackCount:   customCount,
		TotalEntries:      totalEntries,
		PersonalWordCount: personalCount,
		VaultWordCount:    len(vaultWords),
	}
}

func validateProjectID(projectID string) (string, error) {
	id := strings.TrimSpace(projectID)
	if id == "" {
		return "", errors.New("projectId is required for vault glossary")
	}
	if strings.Contains(id, "..") || strings.ContainsAny(id, `/\`) {
		return "", errors.New("invalid projectId")
	}
	for _, r := range id {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.') {
			return "", errors.New("invalid projectId")
		}
	}
	return id, nil
}

func (m *Manager) loadPersonal() error {
	stamp, err := statFile(m.personalPath)
	if err != nil {
		return err
	}
	loaded := map[string]CustomWord{}
	if stamp.exists {
		data, err := os.ReadFile(m.personalPath)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return err
			}
			stamp = fileStamp{exists: false}
		} else {
			var list []CustomWord
			if err := json.Unmarshal(data, &list); err != nil {
				return err
			}
			for _, cw := range list {
				if cw.Word != "" {
					loaded[cw.Word] = cw
				}
			}
		}
	}
	m.mu.Lock()
	m.personal = loaded
	m.personalStamp = stamp
	m.personalLoaded = true
	m.mu.Unlock()
	return nil
}

func (m *Manager) refreshPersonal() error {
	stamp, err := statFile(m.personalPath)
	if err != nil {
		return err
	}
	m.mu.RLock()
	unchanged := m.personalLoaded && m.personalStamp == stamp
	m.mu.RUnlock()
	if unchanged {
		return nil
	}
	return m.loadPersonal()
}

func (m *Manager) getVaultWords(projectID string) (map[string]CustomWord, error) {
	if strings.TrimSpace(projectID) == "" {
		return nil, nil
	}
	safeID, err := validateProjectID(projectID)
	if err != nil {
		return nil, err
	}

	path := filepath.Join(m.vaultsDir, safeID+".json")
	stamp, err := statFile(path)
	if err != nil {
		return nil, err
	}

	m.mu.RLock()
	cached, ok := m.vaults[safeID]
	sameStamp := ok && m.vaultStamps[safeID] == stamp
	m.mu.RUnlock()
	if sameStamp {
		return cached, nil
	}

	loaded := map[string]CustomWord{}
	if stamp.exists {
		if data, err := os.ReadFile(path); err == nil {
			var list []CustomWord
			if jerr := json.Unmarshal(data, &list); jerr == nil {
				for _, cw := range list {
					if cw.Word != "" {
						loaded[cw.Word] = cw
					}
				}
			} else if ok {
				return cached, nil
			}
		} else if errors.Is(err, os.ErrNotExist) {
			stamp = fileStamp{exists: false}
		} else {
			return nil, err
		}
	}

	m.mu.Lock()
	m.vaults[safeID] = loaded
	m.vaultStamps[safeID] = stamp
	m.mu.Unlock()
	return loaded, nil
}

func saveCustomWordMap(path string, words map[string]CustomWord) error {
	list := make([]CustomWord, 0, len(words))
	for _, cw := range words {
		list = append(list, cw)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].Word < list[j].Word
	})
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, data, 0o600)
}

// ListCustomWords lists custom words in "personal" or "vault" scope.
func (m *Manager) ListCustomWords(scope, projectID string) ([]CustomWord, error) {
	var src map[string]CustomWord
	switch scope {
	case ScopePersonal, "":
		_ = m.refreshPersonal()
		m.mu.RLock()
		src = make(map[string]CustomWord, len(m.personal))
		for k, v := range m.personal {
			src[k] = v
		}
		m.mu.RUnlock()
	case ScopeVault:
		vw, err := m.getVaultWords(projectID)
		if err != nil {
			return nil, err
		}
		m.mu.RLock()
		src = make(map[string]CustomWord, len(vw))
		for k, v := range vw {
			src[k] = v
		}
		m.mu.RUnlock()
	default:
		return nil, fmt.Errorf("unknown dictionary scope %q", scope)
	}
	out := make([]CustomWord, 0, len(src))
	for _, cw := range src {
		out = append(out, cw)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Word < out[j].Word
	})
	return out, nil
}

// AddCustomWord adds or updates a word in the personal dictionary or vault glossary.
func (m *Manager) AddCustomWord(scope, projectID, word, definition, note string) (CustomWord, error) {
	word = CleanWord(word)
	if word == "" {
		return CustomWord{}, errors.New("word is required")
	}
	cw := CustomWord{
		Word:       word,
		Definition: strings.TrimSpace(definition),
		Note:       strings.TrimSpace(note),
		AddedAt:    time.Now().UTC().Format(time.RFC3339),
	}
	switch scope {
	case ScopePersonal, "":
		_ = m.refreshPersonal()
		m.mu.Lock()
		m.personal[word] = cw
		err := saveCustomWordMap(m.personalPath, m.personal)
		if err == nil {
			if stamp, serr := statFile(m.personalPath); serr == nil {
				m.personalStamp = stamp
				m.personalLoaded = true
			}
		}
		m.mu.Unlock()
		return cw, err
	case ScopeVault:
		safeID, err := validateProjectID(projectID)
		if err != nil {
			return CustomWord{}, err
		}
		if _, err := m.getVaultWords(safeID); err != nil {
			return CustomWord{}, err
		}
		path := filepath.Join(m.vaultsDir, safeID+".json")
		m.mu.Lock()
		if m.vaults[safeID] == nil {
			m.vaults[safeID] = map[string]CustomWord{}
		}
		m.vaults[safeID][word] = cw
		err = saveCustomWordMap(path, m.vaults[safeID])
		if err == nil {
			if stamp, serr := statFile(path); serr == nil {
				m.vaultStamps[safeID] = stamp
			}
		}
		m.mu.Unlock()
		return cw, err
	default:
		return CustomWord{}, fmt.Errorf("unknown dictionary scope %q", scope)
	}
}

// RemoveCustomWord removes a word from the personal dictionary or vault glossary.
func (m *Manager) RemoveCustomWord(scope, projectID, word string) error {
	word = CleanWord(word)
	if word == "" {
		return errors.New("word is required")
	}
	switch scope {
	case ScopePersonal, "":
		_ = m.refreshPersonal()
		m.mu.Lock()
		delete(m.personal, word)
		err := saveCustomWordMap(m.personalPath, m.personal)
		if err == nil {
			if stamp, serr := statFile(m.personalPath); serr == nil {
				m.personalStamp = stamp
				m.personalLoaded = true
			}
		}
		m.mu.Unlock()
		return err
	case ScopeVault:
		safeID, err := validateProjectID(projectID)
		if err != nil {
			return err
		}
		if _, err := m.getVaultWords(safeID); err != nil {
			return err
		}
		path := filepath.Join(m.vaultsDir, safeID+".json")
		m.mu.Lock()
		if m.vaults[safeID] != nil {
			delete(m.vaults[safeID], word)
			err = saveCustomWordMap(path, m.vaults[safeID])
			if err == nil {
				if stamp, serr := statFile(path); serr == nil {
					m.vaultStamps[safeID] = stamp
				}
			}
		}
		m.mu.Unlock()
		return err
	default:
		return fmt.Errorf("unknown dictionary scope %q", scope)
	}
}

func (m *Manager) queryEntriesByWord(ctx context.Context, word string) ([]Entry, error) {
	m.dbMu.Lock()
	defer m.dbMu.Unlock()
	rows, err := m.db.QueryContext(ctx,
		`SELECT word, norm_word, pos, def_dv, def_en, register, source FROM entries WHERE word = ?`, word)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanEntries(rows)
}

func (m *Manager) queryEntriesByNorm(ctx context.Context, norm string) ([]Entry, error) {
	m.dbMu.Lock()
	defer m.dbMu.Unlock()
	rows, err := m.db.QueryContext(ctx,
		`SELECT word, norm_word, pos, def_dv, def_en, register, source FROM entries WHERE norm_word = ? LIMIT 20`, norm)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanEntries(rows)
}

func scanEntries(rows *sql.Rows) ([]Entry, error) {
	var out []Entry
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.Word, &e.NormWord, &e.POS, &e.DefDV, &e.DefEN, &e.Register, &e.Source); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// LookupWord looks up a Dhivehi word (trying exact form, CandidateLemmas, and
// dotted-letter normalization) across vault glossary, personal dict, and SQLite.
func (m *Manager) LookupWord(ctx context.Context, word, projectID string) (LookupResult, error) {
	m.waitLexiconReady()
	cleaned := CleanWord(word)
	res := LookupResult{
		Word:        cleaned,
		Entries:     []Entry{},
		Issues:      []Issue{},
		Suggestions: []string{},
	}

	if cleaned == "" {
		m.mu.RLock()
		res.DictionaryReady = len(m.wordSet) > 0
		m.mu.RUnlock()
		return res, nil
	}

	if issues := ScanOrthography(cleaned, false); len(issues) > 0 {
		res.Issues = issues
	}

	_ = m.refreshPersonal()
	vaultWords, _ := m.getVaultWords(projectID)
	lemmas := CandidateLemmas(cleaned)

	// Check custom dictionaries and pre-filter SQLite candidates against
	// in-memory wordSet/normMap in a single RLock (0 SQLite queries on misses).
	var exactTarget string
	var normTarget string
	m.mu.RLock()
	dictReady := len(m.wordSet) > 0
	for _, cand := range lemmas {
		if cw, ok := vaultWords[cand]; ok {
			res.InVaultGlossary = true
			res.Found = true
			if res.MatchedLemma == "" {
				res.MatchedLemma = cand
			}
			res.Entries = append(res.Entries, Entry{
				Word:     cw.Word,
				NormWord: NormalizeDotted(cw.Word),
				DefDV:    cw.Definition,
				Source:   ScopeVault,
			})
		}
		if cw, ok := m.personal[cand]; ok {
			res.InPersonalDict = true
			res.Found = true
			if res.MatchedLemma == "" {
				res.MatchedLemma = cand
			}
			res.Entries = append(res.Entries, Entry{
				Word:     cw.Word,
				NormWord: NormalizeDotted(cw.Word),
				DefDV:    cw.Definition,
				Source:   ScopePersonal,
			})
		}
		if dictReady && exactTarget == "" {
			if _, ok := m.wordSet[cand]; ok {
				exactTarget = cand
			}
		}
	}
	if dictReady && exactTarget == "" && !res.Found {
		for _, cand := range lemmas {
			norm := NormalizeDotted(cand)
			if len(m.normMap[norm]) > 0 {
				normTarget = norm
				break
			}
		}
	}
	m.mu.RUnlock()
	res.DictionaryReady = dictReady

	if exactTarget != "" {
		entries, err := m.queryEntriesByWord(ctx, exactTarget)
		if err != nil {
			return res, err
		}
		if len(entries) > 0 {
			res.Found = true
			if res.MatchedLemma == "" {
				res.MatchedLemma = exactTarget
			}
			res.Entries = append(res.Entries, entries...)
		}
	} else if normTarget != "" {
		entries, err := m.queryEntriesByNorm(ctx, normTarget)
		if err != nil {
			return res, err
		}
		if len(entries) > 0 {
			res.Found = true
			res.MatchedLemma = entries[0].Word
			res.Entries = append(res.Entries, entries...)
		}
	}

	if !res.Found && dictReady {
		res.Suggestions = m.suggestWords(cleaned, maxSuggestions)
	}
	return res, nil
}

func prefixUpperBound(prefix string) (string, bool) {
	b := []byte(prefix)
	for i := len(b) - 1; i >= 0; i-- {
		if b[i] < 0xff {
			b[i]++
			return string(b[:i+1]), true
		}
	}
	return "", false
}

func hasASCIIAlpha(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') {
			return true
		}
	}
	return false
}

// Search searches vault glossary, personal dictionary, and edzet_radheef.db
// across word, norm_word, def_dv, and def_en.
func (m *Manager) Search(ctx context.Context, query, projectID string, limit int) ([]Entry, bool, error) {
	m.waitLexiconReady()
	q := strings.TrimSpace(query)
	if limit <= 0 {
		limit = defaultSearchLimit
	}
	if limit > maxSearchLimit {
		limit = maxSearchLimit
	}

	m.mu.RLock()
	dictReady := len(m.wordSet) > 0
	m.mu.RUnlock()

	if q == "" {
		return []Entry{}, dictReady, nil
	}

	var results []Entry
	seen := map[string]struct{}{}
	addUnique := func(e Entry) {
		key := e.Word + "|" + e.Source + "|" + e.DefDV + "|" + e.DefEN
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		results = append(results, e)
	}

	qLower := strings.ToLower(q)
	_ = m.refreshPersonal()
	vaultWords, _ := m.getVaultWords(projectID)

	m.mu.RLock()
	for _, cw := range vaultWords {
		if strings.Contains(cw.Word, q) || strings.Contains(strings.ToLower(cw.Definition), qLower) {
			addUnique(Entry{
				Word:     cw.Word,
				NormWord: NormalizeDotted(cw.Word),
				DefDV:    cw.Definition,
				Source:   ScopeVault,
			})
		}
	}
	for _, cw := range m.personal {
		if strings.Contains(cw.Word, q) || strings.Contains(strings.ToLower(cw.Definition), qLower) {
			addUnique(Entry{
				Word:     cw.Word,
				NormWord: NormalizeDotted(cw.Word),
				DefDV:    cw.Definition,
				Source:   ScopePersonal,
			})
		}
	}
	m.mu.RUnlock()

	if len(results) >= limit {
		return results[:limit], dictReady, nil
	}

	if dictReady {
		normQ := NormalizeDotted(q)
		useIndexRange := !hasASCIIAlpha(q) && !strings.ContainsAny(q, "%_")
		upper, hasUpper := prefixUpperBound(q)
		normUpper, hasNormUpper := prefixUpperBound(normQ)

		queryTier := func(sqlQuery string, args ...any) error {
			m.dbMu.Lock()
			rows, err := m.db.QueryContext(ctx, sqlQuery, args...)
			if err != nil {
				m.dbMu.Unlock()
				return err
			}
			dbEntries, scanErr := scanEntries(rows)
			rows.Close()
			m.dbMu.Unlock()
			if scanErr != nil {
				return scanErr
			}
			for _, e := range dbEntries {
				addUnique(e)
				if len(results) >= limit {
					break
				}
			}
			return nil
		}

		if useIndexRange && hasUpper && hasNormUpper {
			// Tier 0: exact word match (index lookup).
			if err := queryTier(
				`SELECT word, norm_word, pos, def_dv, def_en, register, source FROM entries WHERE word = ? LIMIT ?`,
				q, limit-len(results),
			); err != nil {
				return nil, dictReady, err
			}
			// Tier 1: word prefix match (index range scan on idx_entries_word).
			if len(results) < limit {
				if err := queryTier(
					`SELECT word, norm_word, pos, def_dv, def_en, register, source FROM entries WHERE word > ? AND word < ? GROUP BY word ORDER BY LENGTH(word) ASC LIMIT ?`,
					q, upper, (limit-len(results))+len(seen),
				); err != nil {
					return nil, dictReady, err
				}
			}
			// Tier 2: norm_word prefix match (index range scan on idx_entries_norm_word).
			if len(results) < limit {
				if err := queryTier(
					`SELECT word, norm_word, pos, def_dv, def_en, register, source FROM entries WHERE norm_word >= ? AND norm_word < ? GROUP BY word ORDER BY LENGTH(word) ASC LIMIT ?`,
					normQ, normUpper, (limit-len(results))+len(seen),
				); err != nil {
					return nil, dictReady, err
				}
			}
			// Tier 3: definition substring fallback only when prefix tiers did not fill limit.
			if len(results) < limit {
				contains := "%" + q + "%"
				if err := queryTier(
					`SELECT word, norm_word, pos, def_dv, def_en, register, source FROM entries WHERE def_dv LIKE ? OR def_en LIKE ? ORDER BY LENGTH(word) ASC LIMIT ?`,
					contains, contains, (limit-len(results))+len(seen),
				); err != nil {
					return nil, dictReady, err
				}
			}
		} else {
			prefix := q + "%"
			normPrefix := normQ + "%"
			contains := "%" + q + "%"
			rem := limit - len(results)
			if err := queryTier(`
				SELECT word, norm_word, pos, def_dv, def_en, register, source
				FROM entries
				WHERE word LIKE ? OR norm_word LIKE ? OR def_dv LIKE ? OR def_en LIKE ?
				ORDER BY
					CASE
						WHEN word = ? THEN 0
						WHEN word LIKE ? THEN 1
						WHEN norm_word LIKE ? THEN 2
						ELSE 3
					END,
					LENGTH(word) ASC
				LIMIT ?`,
				prefix, normPrefix, contains, contains, q, prefix, normPrefix, rem,
			); err != nil {
				return nil, dictReady, err
			}
		}
	}

	if len(results) > limit {
		results = results[:limit]
	}
	if results == nil {
		results = []Entry{}
	}
	return results, dictReady, nil
}

// CheckText runs Thaana orthography linting and optional dictionary-backed
// unknown-word spell checking on Markdown text, returning UTF-16 anchored issues.
func (m *Manager) CheckText(ctx context.Context, text, projectID string, opts CheckOptions) (CheckResult, error) {
	m.waitLexiconReady()
	maxIssues := opts.MaxIssues
	if maxIssues <= 0 {
		maxIssues = defaultMaxIssues
	}

	m.mu.RLock()
	dictReady := len(m.wordSet) > 0
	m.mu.RUnlock()

	res := CheckResult{
		Issues:          []Issue{},
		DictionaryReady: dictReady,
	}

	tokens := tokenizeWithSkips(text)
	words := extractThaanaWords(text, tokens)
	res.Summary.ThaanaWords = len(words)

	var orthoIssues []Issue
	if opts.CheckOrthography {
		orthoIssues = scanTokens(text, tokens, opts.CheckPunctuation)
	}

	for _, iss := range orthoIssues {
		if len(res.Issues) >= maxIssues {
			break
		}
		res.Issues = append(res.Issues, iss)
		res.Summary.OrthographyIssues++
		switch iss.Severity {
		case SeverityError:
			res.Summary.Errors++
		case SeverityWarning:
			res.Summary.Warnings++
		case SeverityInfo:
			res.Summary.Info++
		}
	}

	if opts.CheckUnknownWords && dictReady && len(res.Issues) < maxIssues {
		_ = m.refreshPersonal()
		vaultWords, _ := m.getVaultWords(projectID)
		knownCache := make(map[string]bool, min(len(words), 256))
		fixCache := make(map[string][]Fix, 32)
		errIdx := 0

		m.mu.RLock()
		for _, w := range words {
			if len(res.Issues) >= maxIssues {
				break
			}
			// Two-pointer overlap check against sorted orthoIssues: O(W + I).
			for errIdx < len(orthoIssues) && (orthoIssues[errIdx].Severity != SeverityError || orthoIssues[errIdx].End <= w.utf16Start) {
				errIdx++
			}
			if overlapsErrorFrom(w.utf16Start, w.utf16End, orthoIssues, errIdx) {
				continue
			}
			known, ok := knownCache[w.text]
			if !ok {
				known = m.isKnownWordLocked(w.text, vaultWords)
				knownCache[w.text] = known
			}
			if known {
				continue
			}
			fixes, hasCached := fixCache[w.text]
			if !hasCached {
				suggestions := m.suggestWordsLocked(w.text, maxSuggestions)
				if len(suggestions) > 0 {
					fixes = make([]Fix, len(suggestions))
					for i, s := range suggestions {
						fixes[i] = Fix{Label: s, Text: s}
					}
				}
				fixCache[w.text] = fixes
			}
			res.Issues = append(res.Issues, Issue{
				Kind:     IssueUnknownWord,
				Severity: SeverityWarning,
				Start:    w.utf16Start,
				End:      w.utf16End,
				Word:     w.text,
				Message:  fmt.Sprintf("Unknown Dhivehi word %q", w.text),
				Fixes:    fixes,
			})
			res.Summary.UnknownWords++
			res.Summary.Warnings++
		}
		m.mu.RUnlock()
	}

	res.Summary.Total = len(res.Issues)
	return res, nil
}

func overlapsErrorFrom(start, end int, issues []Issue, from int) bool {
	for i := from; i < len(issues); i++ {
		iss := issues[i]
		if iss.Start >= end {
			break
		}
		if iss.Severity != SeverityError {
			continue
		}
		if iss.Start < end && start < iss.End {
			return true
		}
	}
	return false
}

func (m *Manager) isKnownWord(word string, vaultWords map[string]CustomWord) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.isKnownWordLocked(word, vaultWords)
}

func (m *Manager) isKnownWordLocked(word string, vaultWords map[string]CustomWord) bool {
	// Fast path: check exact word in maps BEFORE running CandidateLemmas BFS.
	if _, ok := vaultWords[word]; ok {
		return true
	}
	if _, ok := m.personal[word]; ok {
		return true
	}
	if _, ok := m.wordSet[word]; ok {
		return true
	}
	if matches := m.normMap[NormalizeDotted(word)]; len(matches) > 0 {
		return true
	}

	lemmas := CandidateLemmas(word)
	for i := 1; i < len(lemmas); i++ {
		cand := lemmas[i]
		if _, ok := vaultWords[cand]; ok {
			return true
		}
		if _, ok := m.personal[cand]; ok {
			return true
		}
		if _, ok := m.wordSet[cand]; ok {
			return true
		}
		if matches := m.normMap[NormalizeDotted(cand)]; len(matches) > 0 {
			return true
		}
	}
	return false
}

func consonantSkeleton(s string) string {
	var b strings.Builder
	b.Grow(len(s) / 2)
	for _, r := range s {
		if IsThaanaConsonant(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (m *Manager) suggestWords(word string, limit int) []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.suggestWordsLocked(word, limit)
}

func (m *Manager) suggestWordsLocked(word string, limit int) []string {
	if limit <= 0 || len(m.wordSet) == 0 {
		return nil
	}

	seen := map[string]struct{}{word: {}}
	out := make([]string, 0, limit)
	add := func(cand string) bool {
		if _, ok := seen[cand]; ok {
			return false
		}
		seen[cand] = struct{}{}
		out = append(out, cand)
		return len(out) >= limit
	}

	// 1. Dotted-letter normalization matches.
	if normMatches := m.normMap[NormalizeDotted(word)]; len(normMatches) > 0 {
		for _, cand := range normMatches {
			if add(cand) {
				return out
			}
		}
	}

	wordRunes := []rune(word)
	wLen := len(wordRunes)
	wSkel := consonantSkeleton(word)

	// 2. O(1) consonant-skeleton lookup for fili/sukun distance-1 matches.
	if skelEntries := m.skelMap[wSkel]; len(skelEntries) > 0 {
		var filiMatches []string
		for _, e := range skelEntries {
			if _, ok := seen[e.word]; ok {
				continue
			}
			candRunes := m.runeSlab[e.off : e.off+uint32(e.n)]
			if runeLevenshteinBounded(wordRunes, candRunes, 1) == 1 {
				filiMatches = append(filiMatches, e.word)
			}
		}
		if len(filiMatches) > 1 {
			sort.Strings(filiMatches)
		}
		for _, w := range filiMatches {
			if add(w) {
				return out
			}
		}
	}

	// 3. General rune Levenshtein <= 2 within length +/- 2 using zero-alloc slab + banded DP.
	type scored struct {
		word string
		cost int
	}
	var editMatches []scored

	const maxScanned = 12000
	scanned := 0
	for l := max(1, wLen-2); l <= wLen+2; l++ {
		bucket := m.byLen[l]
		for _, e := range bucket {
			scanned++
			if scanned > maxScanned {
				break
			}
			if _, ok := seen[e.word]; ok {
				continue
			}
			candRunes := m.runeSlab[e.off : e.off+uint32(e.n)]
			dist := runeLevenshteinBounded(wordRunes, candRunes, 2)
			if dist > 2 {
				continue
			}
			editMatches = append(editMatches, scored{word: e.word, cost: dist})
		}
		if scanned > maxScanned {
			break
		}
	}

	sort.Slice(editMatches, func(i, j int) bool {
		if editMatches[i].cost != editMatches[j].cost {
			return editMatches[i].cost < editMatches[j].cost
		}
		return editMatches[i].word < editMatches[j].word
	})
	for _, s := range editMatches {
		if add(s.word) {
			return out
		}
	}
	return out
}

// runeLevenshteinBounded computes Levenshtein distance between a and b using
// Ukkonen's diagonal band of width 2*maxDist+1 and stack-allocated scratch
// buffers (zero heap allocations for words up to 63 runes).
func runeLevenshteinBounded(a, b []rune, maxDist int) int {
	la, lb := len(a), len(b)
	if la-lb > maxDist || lb-la > maxDist {
		return maxDist + 1
	}
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	inf := maxDist + 1
	var stackPrev, stackCurr [64]int
	var prev, curr []int
	if lb < len(stackPrev) {
		prev = stackPrev[:lb+1]
		curr = stackCurr[:lb+1]
	} else {
		prev = make([]int, lb+1)
		curr = make([]int, lb+1)
	}
	initHi := min(lb, maxDist)
	for j := 0; j <= initHi; j++ {
		prev[j] = j
	}
	if initHi+1 <= lb {
		prev[initHi+1] = inf
	}
	for i := 1; i <= la; i++ {
		lo := max(1, i-maxDist)
		hi := min(lb, i+maxDist)
		if lo == 1 {
			curr[0] = i
		} else {
			curr[lo-1] = inf
		}
		rowMin := inf
		ai := a[i-1]
		for j := lo; j <= hi; j++ {
			cost := 1
			if ai == b[j-1] {
				cost = 0
			}
			v := prev[j] + 1
			if c := curr[j-1] + 1; c < v {
				v = c
			}
			if d := prev[j-1] + cost; d < v {
				v = d
			}
			curr[j] = v
			if v < rowMin {
				rowMin = v
			}
		}
		if hi+1 <= lb {
			curr[hi+1] = inf
		}
		if rowMin > maxDist {
			return inf
		}
		prev, curr = curr, prev
	}
	if prev[lb] > maxDist {
		return inf
	}
	return prev[lb]
}

const aiCacheMaxEntries = 500

type aiCacheEntry struct {
	Key       string            `json:"key"`
	Word      string            `json:"word"`
	Sentence  string            `json:"sentence"`
	Model     string            `json:"model"`
	Result    ExplainWordResult `json:"result"`
	UpdatedAt string            `json:"updatedAt"`
}

func normalizeSentenceKey(sentence string) string {
	fields := strings.Fields(strings.TrimSpace(sentence))
	return strings.Join(fields, " ")
}

func makeAICacheKey(word, sentence, model string) string {
	return CleanWord(word) + "\x00" + normalizeSentenceKey(sentence) + "\x00" + strings.TrimSpace(model)
}

func (m *Manager) loadAICache() {
	if m.aiCachePath == "" {
		return
	}
	data, err := os.ReadFile(m.aiCachePath)
	if err != nil {
		return
	}
	var entries []aiCacheEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return
	}
	if len(entries) > aiCacheMaxEntries {
		entries = entries[len(entries)-aiCacheMaxEntries:]
	}
	m.aiMu.Lock()
	m.aiCache = entries
	m.aiMu.Unlock()
}

func (m *Manager) saveAICacheLocked() {
	if m.aiCachePath == "" {
		return
	}
	data, err := json.MarshalIndent(m.aiCache, "", "  ")
	if err != nil {
		return
	}
	_ = writeAtomic(m.aiCachePath, data, 0o600)
}

func cloneExplainResult(res ExplainWordResult, cached bool) *ExplainWordResult {
	cp := res
	cp.Cached = cached
	if len(res.Alternatives) > 0 {
		cp.Alternatives = append([]PhraseAlternative(nil), res.Alternatives...)
	} else {
		cp.Alternatives = []PhraseAlternative{}
	}
	return &cp
}

// GetCachedWordAI returns a previously cached AI explanation for (word, sentence, model)
// without ever invoking an AI provider.
func (m *Manager) GetCachedWordAI(word, sentence, model string) *ExplainWordResult {
	cleaned := CleanWord(word)
	if cleaned == "" {
		return nil
	}
	normSent := normalizeSentenceKey(sentence)
	normModel := strings.TrimSpace(model)
	exactKey := cleaned + "\x00" + normSent + "\x00" + normModel

	m.aiMu.Lock()
	defer m.aiMu.Unlock()

	for i := len(m.aiCache) - 1; i >= 0; i-- {
		if m.aiCache[i].Key == exactKey {
			entry := m.aiCache[i]
			// Promote to most-recently-used position.
			m.aiCache = append(m.aiCache[:i], m.aiCache[i+1:]...)
			m.aiCache = append(m.aiCache, entry)
			return cloneExplainResult(entry.Result, true)
		}
	}
	// If caller did not specify a model, fall back to the most recent cached
	// explanation for the same (word, normalizedSentence).
	if normModel == "" {
		for i := len(m.aiCache) - 1; i >= 0; i-- {
			if m.aiCache[i].Word == cleaned && m.aiCache[i].Sentence == normSent {
				entry := m.aiCache[i]
				m.aiCache = append(m.aiCache[:i], m.aiCache[i+1:]...)
				m.aiCache = append(m.aiCache, entry)
				return cloneExplainResult(entry.Result, true)
			}
		}
	}
	return nil
}

func (m *Manager) putCachedWordAI(word, sentence, model string, res ExplainWordResult) {
	cleaned := CleanWord(word)
	if cleaned == "" {
		return
	}
	normSent := normalizeSentenceKey(sentence)
	normModel := strings.TrimSpace(model)
	key := cleaned + "\x00" + normSent + "\x00" + normModel

	stored := *cloneExplainResult(res, false)
	entry := aiCacheEntry{
		Key:       key,
		Word:      cleaned,
		Sentence:  normSent,
		Model:     normModel,
		Result:    stored,
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}

	m.aiMu.Lock()
	defer m.aiMu.Unlock()

	for i := range m.aiCache {
		if m.aiCache[i].Key == key {
			m.aiCache = append(m.aiCache[:i], m.aiCache[i+1:]...)
			break
		}
	}
	m.aiCache = append(m.aiCache, entry)
	if len(m.aiCache) > aiCacheMaxEntries {
		m.aiCache = m.aiCache[len(m.aiCache)-aiCacheMaxEntries:]
	}
	m.saveAICacheLocked()
}

// lookupGroundingContext formats top local Radheef/Wiktionary/glossary entries
// for word so AI prompts remain grounded in authoritative local definitions.
func (m *Manager) lookupGroundingContext(ctx context.Context, word, projectID string) string {
	lookup, err := m.LookupWord(ctx, word, projectID)
	if err != nil {
		return ""
	}
	var b strings.Builder
	if lookup.Found && len(lookup.Entries) > 0 {
		b.WriteString("Local dictionary reference (Radheef/glossary):\n")
		if lookup.MatchedLemma != "" && lookup.MatchedLemma != lookup.Word {
			fmt.Fprintf(&b, "- Matched lemma: %s\n", lookup.MatchedLemma)
		}
		limit := min(len(lookup.Entries), 3)
		for i := 0; i < limit; i++ {
			e := lookup.Entries[i]
			fmt.Fprintf(&b, "- [%s] %s", e.Source, e.Word)
			if e.POS != "" {
				fmt.Fprintf(&b, " (%s)", e.POS)
			}
			if e.Register != "" {
				fmt.Fprintf(&b, " [%s]", e.Register)
			}
			if e.DefDV != "" {
				fmt.Fprintf(&b, " — DV: %s", truncateRunes(e.DefDV, 240))
			}
			if e.DefEN != "" {
				fmt.Fprintf(&b, " — EN: %s", truncateRunes(e.DefEN, 200))
			}
			b.WriteByte('\n')
		}
	} else if lookup.DictionaryReady {
		b.WriteString("Local dictionary reference: not found in installed Radheef/glossary.\n")
	}
	if len(lookup.Issues) > 0 {
		b.WriteString("Local Thaana orthography check flagged: ")
		for i, iss := range lookup.Issues {
			if i > 0 {
				b.WriteString("; ")
			}
			b.WriteString(iss.Message)
		}
		b.WriteByte('\n')
	}
	return strings.TrimSpace(b.String())
}

func truncateRunes(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	r := []rune(s)
	return string(r[:maxRunes]) + "…"
}
