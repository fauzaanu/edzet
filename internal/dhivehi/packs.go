package dhivehi

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	_ "modernc.org/sqlite"
)

const (
	PackRadheef    = "radheef"
	PackWiktionary = "wiktionary"

	radheefURL         = "https://raw.githubusercontent.com/mismaah/dhivehi_nlp/main/dhivehi_nlp/data/dhivehi_nlp.db"
	radheefSHA256      = "f51be4b2735e93e3b6e3b7eba43ae12ac167ed6ff73d54a3f5135cbe134b8a46"
	radheefSourceURL   = "https://github.com/mismaah/dhivehi_nlp"
	radheefAttribution = "Dhivehi Radheef dataset from mismaah/dhivehi_nlp (MIT License)."

	wiktionaryURL         = "https://kaikki.org/dictionary/Dhivehi/kaikki.org-dictionary-Dhivehi.jsonl"
	wiktionarySourceURL   = "https://kaikki.org/dictionary/Dhivehi/"
	wiktionaryAttribution = "Dhivehi Wiktionary extract from Kaikki.org (CC-BY-SA)."

	maxRadheefBytes    = 32 << 20
	maxWiktionaryBytes = 16 << 20
	maxCustomPackBytes = 32 << 20
)

type packRecord struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	FetchedAt   string `json:"fetchedAt"`
	SHA256      string `json:"sha256,omitempty"`
	EntryCount  int    `json:"entryCount"`
	Attribution string `json:"attribution,omitempty"`
	SourceURL   string `json:"sourceUrl,omitempty"`
	License     string `json:"license,omitempty"`
}

type packManifest struct {
	Packs map[string]packRecord `json:"packs"`
}

func newHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 2 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" || len(via) > 5 {
				return errors.New("unsafe redirect")
			}
			return nil
		},
	}
}

func writeAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func (m *Manager) emitProgress(ev ProgressEvent) {
	if m.progress != nil {
		m.progress(ev)
	}
}

func (m *Manager) downloadToTemp(ctx context.Context, packID, rawURL string, maxBytes int64) (string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", "", err
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return "", "", errors.New("check the network connection")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("server answered %d", resp.StatusCode)
	}

	tmp, err := os.CreateTemp(m.dir, ".download-*")
	if err != nil {
		return "", "", err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	total := resp.ContentLength
	hasher := sha256.New()
	reader := io.LimitReader(resp.Body, maxBytes+1)
	buf := make([]byte, 32*1024)
	var downloaded int64
	lastEmit := time.Now()

	for {
		n, readErr := reader.Read(buf)
		if n > 0 {
			downloaded += int64(n)
			if downloaded > maxBytes {
				_ = tmp.Close()
				return "", "", errors.New("downloaded file exceeds maximum allowed size")
			}
			if _, werr := tmp.Write(buf[:n]); werr != nil {
				_ = tmp.Close()
				return "", "", werr
			}
			_, _ = hasher.Write(buf[:n])
			if time.Since(lastEmit) >= 200*time.Millisecond {
				pct := 0
				if total > 0 {
					pct = int((downloaded * 100) / total)
					if pct > 99 {
						pct = 99
					}
				}
				m.emitProgress(ProgressEvent{
					PackID:          packID,
					Stage:           "downloading",
					DownloadedBytes: downloaded,
					TotalBytes:      total,
					Percent:         pct,
				})
				lastEmit = time.Now()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = tmp.Close()
			return "", "", errors.New("the download was interrupted")
		}
	}
	if err := tmp.Close(); err != nil {
		return "", "", err
	}
	cleanup = false
	return tmpPath, hex.EncodeToString(hasher.Sum(nil)), nil
}

// DownloadRadheef downloads and imports the MIT-licensed mismaah/dhivehi_nlp
// Radheef SQLite database after verifying its SHA-256 checksum.
func (m *Manager) DownloadRadheef(ctx context.Context) (Status, error) {
	m.emitProgress(ProgressEvent{PackID: PackRadheef, Stage: "started"})

	tmpPath, sum, err := m.downloadToTemp(ctx, PackRadheef, m.radheefURL, maxRadheefBytes)
	if err != nil {
		m.emitProgress(ProgressEvent{PackID: PackRadheef, Stage: "failed", Error: err.Error()})
		return Status{}, err
	}
	defer os.Remove(tmpPath)

	if m.radheefSHA256 != "" && !strings.EqualFold(sum, m.radheefSHA256) {
		err := fmt.Errorf("radheef checksum mismatch: got %s, want %s", sum, m.radheefSHA256)
		m.emitProgress(ProgressEvent{PackID: PackRadheef, Stage: "failed", Error: err.Error()})
		return Status{}, err
	}

	m.emitProgress(ProgressEvent{PackID: PackRadheef, Stage: "importing", Percent: 95})

	srcDB, err := sql.Open("sqlite", tmpPath+"?mode=ro")
	if err != nil {
		m.emitProgress(ProgressEvent{PackID: PackRadheef, Stage: "failed", Error: err.Error()})
		return Status{}, err
	}
	defer srcDB.Close()

	rows, err := srcDB.QueryContext(ctx, `SELECT word, COALESCE(definition, ''), COALESCE(part_of_speech, '') FROM radheef`)
	if err != nil {
		m.emitProgress(ProgressEvent{PackID: PackRadheef, Stage: "failed", Error: err.Error()})
		return Status{}, err
	}
	defer rows.Close()

	var entries []Entry
	for rows.Next() {
		var w, def, pos string
		if err := rows.Scan(&w, &def, &pos); err != nil {
			m.emitProgress(ProgressEvent{PackID: PackRadheef, Stage: "failed", Error: err.Error()})
			return Status{}, err
		}
		w = strings.TrimSpace(w)
		if w == "" {
			continue
		}
		entries = append(entries, Entry{
			Word:     w,
			NormWord: NormalizeDotted(w),
			POS:      strings.TrimSpace(pos),
			DefDV:    strings.TrimSpace(def),
			Source:   PackRadheef,
		})
	}
	if err := rows.Err(); err != nil {
		m.emitProgress(ProgressEvent{PackID: PackRadheef, Stage: "failed", Error: err.Error()})
		return Status{}, err
	}
	if len(entries) == 0 {
		err := errors.New("radheef database contained no entries")
		m.emitProgress(ProgressEvent{PackID: PackRadheef, Stage: "failed", Error: err.Error()})
		return Status{}, err
	}

	if err := m.replaceSourceEntries(ctx, PackRadheef, entries); err != nil {
		m.emitProgress(ProgressEvent{PackID: PackRadheef, Stage: "failed", Error: err.Error()})
		return Status{}, err
	}

	if err := m.recordPack(packRecord{
		ID:          PackRadheef,
		Name:        "Dhivehi Radheef (mismaah/dhivehi_nlp)",
		FetchedAt:   time.Now().UTC().Format(time.RFC3339),
		SHA256:      sum,
		EntryCount:  len(entries),
		Attribution: radheefAttribution,
		SourceURL:   radheefSourceURL,
		License:     "MIT",
	}); err != nil {
		m.emitProgress(ProgressEvent{PackID: PackRadheef, Stage: "failed", Error: err.Error()})
		return Status{}, err
	}

	if err := m.reloadLexicon(); err != nil {
		m.emitProgress(ProgressEvent{PackID: PackRadheef, Stage: "failed", Error: err.Error()})
		return Status{}, err
	}

	m.emitProgress(ProgressEvent{
		PackID:     PackRadheef,
		Stage:      "completed",
		Percent:    100,
		EntryCount: len(entries),
	})
	return m.Status(""), nil
}

type kaikkiRow struct {
	Word   string `json:"word"`
	POS    string `json:"pos"`
	Senses []struct {
		Glosses []string `json:"glosses"`
	} `json:"senses"`
	Forms []struct {
		Form string `json:"form"`
	} `json:"forms"`
}

// DownloadWiktionary downloads and imports CC-BY-SA Dhivehi Wiktionary entries
// from Kaikki.org.
func (m *Manager) DownloadWiktionary(ctx context.Context) (Status, error) {
	m.emitProgress(ProgressEvent{PackID: PackWiktionary, Stage: "started"})

	tmpPath, sum, err := m.downloadToTemp(ctx, PackWiktionary, m.wiktionaryURL, maxWiktionaryBytes)
	if err != nil {
		m.emitProgress(ProgressEvent{PackID: PackWiktionary, Stage: "failed", Error: err.Error()})
		return Status{}, err
	}
	defer os.Remove(tmpPath)

	m.emitProgress(ProgressEvent{PackID: PackWiktionary, Stage: "importing", Percent: 95})

	f, err := os.Open(tmpPath)
	if err != nil {
		m.emitProgress(ProgressEvent{PackID: PackWiktionary, Stage: "failed", Error: err.Error()})
		return Status{}, err
	}
	defer f.Close()

	entries, err := parseKaikkiJSONL(f)
	if err != nil {
		m.emitProgress(ProgressEvent{PackID: PackWiktionary, Stage: "failed", Error: err.Error()})
		return Status{}, err
	}

	if err := m.replaceSourceEntries(ctx, PackWiktionary, entries); err != nil {
		m.emitProgress(ProgressEvent{PackID: PackWiktionary, Stage: "failed", Error: err.Error()})
		return Status{}, err
	}

	if err := m.recordPack(packRecord{
		ID:          PackWiktionary,
		Name:        "Dhivehi Wiktionary (Kaikki.org)",
		FetchedAt:   time.Now().UTC().Format(time.RFC3339),
		SHA256:      sum,
		EntryCount:  len(entries),
		Attribution: wiktionaryAttribution,
		SourceURL:   wiktionarySourceURL,
		License:     "CC-BY-SA",
	}); err != nil {
		m.emitProgress(ProgressEvent{PackID: PackWiktionary, Stage: "failed", Error: err.Error()})
		return Status{}, err
	}

	if err := m.reloadLexicon(); err != nil {
		m.emitProgress(ProgressEvent{PackID: PackWiktionary, Stage: "failed", Error: err.Error()})
		return Status{}, err
	}

	m.emitProgress(ProgressEvent{
		PackID:     PackWiktionary,
		Stage:      "completed",
		Percent:    100,
		EntryCount: len(entries),
	})
	return m.Status(""), nil
}

func parseKaikkiJSONL(r io.Reader) ([]Entry, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	var entries []Entry
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var row kaikkiRow
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return nil, fmt.Errorf("invalid Wiktionary JSONL: %w", err)
		}
		w := strings.TrimSpace(row.Word)
		if w == "" {
			continue
		}
		var glosses []string
		for _, s := range row.Senses {
			for _, g := range s.Glosses {
				g = strings.TrimSpace(g)
				if g != "" {
					glosses = append(glosses, g)
				}
			}
		}
		defEN := strings.Join(glosses, "; ")
		entries = append(entries, Entry{
			Word:     w,
			NormWord: NormalizeDotted(w),
			POS:      strings.TrimSpace(row.POS),
			DefEN:    defEN,
			Source:   PackWiktionary,
		})
		for _, form := range row.Forms {
			fw := strings.TrimSpace(form.Form)
			if fw != "" && fw != w && ContainsThaana(fw) {
				entries = append(entries, Entry{
					Word:     fw,
					NormWord: NormalizeDotted(fw),
					POS:      strings.TrimSpace(row.POS),
					DefEN:    "form of " + w,
					Source:   PackWiktionary,
				})
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, errors.New("Wiktionary dataset contained no entries")
	}
	return entries, nil
}

func sanitizePackName(filename string) string {
	base := filepath.Base(filename)
	ext := filepath.Ext(base)
	name := strings.TrimSuffix(base, ext)
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if unicode.IsSpace(r) {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-_")
	if out == "" {
		out = "pack"
	}
	return out
}

// ImportPack imports a user-provided .json, .csv, or Apple Dictionary .xml
// pack into edzet_radheef.db under source = "custom:<name>".
func (m *Manager) ImportPack(ctx context.Context, filename string, data []byte) (Status, error) {
	if len(data) == 0 {
		return Status{}, errors.New("pack file is empty")
	}
	if len(data) > maxCustomPackBytes {
		return Status{}, errors.New("pack file exceeds 32 MiB limit")
	}
	packName := sanitizePackName(filename)
	sourceID := "custom:" + packName
	ext := strings.ToLower(filepath.Ext(filename))

	var entries []Entry
	var err error
	switch ext {
	case ".json":
		entries, err = parseCustomJSON(data, sourceID)
	case ".csv":
		entries, err = parseCustomCSV(data, sourceID)
	case ".xml":
		entries, err = parseCustomAppleXML(data, sourceID)
	default:
		return Status{}, fmt.Errorf("unsupported pack format %q (expected .json, .csv, or .xml)", ext)
	}
	if err != nil {
		return Status{}, err
	}
	if len(entries) == 0 {
		return Status{}, errors.New("no dictionary entries found in pack")
	}

	if err := m.replaceSourceEntries(ctx, sourceID, entries); err != nil {
		return Status{}, err
	}

	sum := sha256.Sum256(data)
	if err := m.recordPack(packRecord{
		ID:         sourceID,
		Name:       filepath.Base(filename),
		FetchedAt:  time.Now().UTC().Format(time.RFC3339),
		SHA256:     hex.EncodeToString(sum[:]),
		EntryCount: len(entries),
		License:    "User-imported",
	}); err != nil {
		return Status{}, err
	}

	if err := m.reloadLexicon(); err != nil {
		return Status{}, err
	}
	return m.Status(""), nil
}

type customJSONRow struct {
	Word       string `json:"word"`
	Definition string `json:"definition"`
	DefDV      string `json:"def_dv"`
	DefEN      string `json:"def_en"`
	English    string `json:"english"`
	POS        string `json:"pos"`
	PartSpeech string `json:"part_of_speech"`
	Register   string `json:"register"`
}

func parseCustomJSON(data []byte, sourceID string) ([]Entry, error) {
	var rows []customJSONRow
	if err := json.Unmarshal(data, &rows); err != nil {
		var wrapper struct {
			Entries []customJSONRow `json:"entries"`
		}
		if werr := json.Unmarshal(data, &wrapper); werr != nil || len(wrapper.Entries) == 0 {
			return nil, fmt.Errorf("invalid JSON pack: %w", err)
		}
		rows = wrapper.Entries
	}
	entries := make([]Entry, 0, len(rows))
	for _, r := range rows {
		w := strings.TrimSpace(r.Word)
		if w == "" {
			continue
		}
		dv := strings.TrimSpace(r.DefDV)
		if dv == "" {
			dv = strings.TrimSpace(r.Definition)
		}
		en := strings.TrimSpace(r.DefEN)
		if en == "" {
			en = strings.TrimSpace(r.English)
		}
		pos := strings.TrimSpace(r.POS)
		if pos == "" {
			pos = strings.TrimSpace(r.PartSpeech)
		}
		entries = append(entries, Entry{
			Word:     w,
			NormWord: NormalizeDotted(w),
			POS:      pos,
			DefDV:    dv,
			DefEN:    en,
			Register: strings.TrimSpace(r.Register),
			Source:   sourceID,
		})
	}
	return entries, nil
}

func parseCustomCSV(data []byte, sourceID string) ([]Entry, error) {
	reader := csv.NewReader(bytes.NewReader(data))
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("invalid CSV pack: %w", err)
	}
	if len(records) < 2 {
		return nil, errors.New("CSV pack must contain a header row and at least one entry")
	}
	colIdx := map[string]int{}
	for i, h := range records[0] {
		key := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))
		colIdx[key] = i
	}
	wordCol, ok := colIdx["word"]
	if !ok {
		return nil, errors.New("CSV pack header must include a 'word' column")
	}
	getCol := func(row []string, names ...string) string {
		for _, n := range names {
			if idx, exists := colIdx[n]; exists && idx < len(row) {
				if v := strings.TrimSpace(row[idx]); v != "" {
					return v
				}
			}
		}
		return ""
	}
	var entries []Entry
	for _, row := range records[1:] {
		if wordCol >= len(row) {
			continue
		}
		w := strings.TrimSpace(row[wordCol])
		if w == "" {
			continue
		}
		entries = append(entries, Entry{
			Word:     w,
			NormWord: NormalizeDotted(w),
			POS:      getCol(row, "pos", "part_of_speech"),
			DefDV:    getCol(row, "def_dv", "definition"),
			DefEN:    getCol(row, "def_en", "english"),
			Register: getCol(row, "register"),
			Source:   sourceID,
		})
	}
	return entries, nil
}

func parseCustomAppleXML(data []byte, sourceID string) ([]Entry, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var entries []Entry
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("invalid XML pack: %w", err)
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Local != "entry" {
			continue
		}
		var title string
		for _, attr := range start.Attr {
			if attr.Name.Local == "title" {
				title = strings.TrimSpace(attr.Value)
				break
			}
		}
		var indexVal string
		var textBuf strings.Builder
		depth := 1
		for depth > 0 {
			inner, err := dec.Token()
			if err != nil {
				return nil, fmt.Errorf("invalid XML entry: %w", err)
			}
			switch v := inner.(type) {
			case xml.StartElement:
				depth++
				if v.Name.Local == "index" && indexVal == "" {
					for _, attr := range v.Attr {
						if attr.Name.Local == "value" {
							indexVal = strings.TrimSpace(attr.Value)
							break
						}
					}
				}
			case xml.EndElement:
				depth--
			case xml.CharData:
				s := strings.TrimSpace(string(v))
				if s != "" {
					if textBuf.Len() > 0 {
						textBuf.WriteByte(' ')
					}
					textBuf.WriteString(s)
				}
			}
		}
		w := title
		if w == "" {
			w = indexVal
		}
		if w == "" {
			continue
		}
		def := strings.TrimSpace(textBuf.String())
		if strings.HasPrefix(def, w) {
			def = strings.TrimSpace(strings.TrimPrefix(def, w))
		}
		entries = append(entries, Entry{
			Word:     w,
			NormWord: NormalizeDotted(w),
			DefDV:    def,
			Source:   sourceID,
		})
	}
	return entries, nil
}

// DeleteDataset removes all entries for a dataset ("radheef", "wiktionary",
// "custom:<name>", or "custom" for all custom packs) and updates manifest.json.
func (m *Manager) DeleteDataset(ctx context.Context, id string) (Status, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Status{}, errors.New("dataset id is required")
	}

	m.dbMu.Lock()
	if id == "custom" {
		_, err := m.db.ExecContext(ctx, `DELETE FROM entries WHERE source LIKE 'custom:%'`)
		if err != nil {
			m.dbMu.Unlock()
			return Status{}, err
		}
	} else {
		_, err := m.db.ExecContext(ctx, `DELETE FROM entries WHERE source = ?`, id)
		if err != nil {
			m.dbMu.Unlock()
			return Status{}, err
		}
	}
	_, _ = m.db.ExecContext(ctx, `VACUUM`)
	m.dbMu.Unlock()

	m.mu.Lock()
	manifest := m.loadManifestLocked()
	if id == "custom" {
		for k := range manifest.Packs {
			if strings.HasPrefix(k, "custom:") {
				delete(manifest.Packs, k)
			}
		}
	} else {
		delete(manifest.Packs, id)
	}
	_ = m.saveManifestLocked(manifest)
	m.mu.Unlock()

	if err := m.reloadLexicon(); err != nil {
		return Status{}, err
	}
	return m.Status(""), nil
}
