package recorder

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

const (
	metaFileName        = "meta.json"
	markersFileName     = "markers.jsonl"
	cutsFileName        = "cuts.json"
	rawMovFileName      = "raw.mov"
	framesIdxFileName   = "frames.idx"
	staticSpansFileName = "static_spans.json"
)

var validTakeIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{4,64}$`)

var windowsReservedNames = map[string]struct{}{
	"CON": {}, "PRN": {}, "AUX": {}, "NUL": {},
	"COM1": {}, "COM2": {}, "COM3": {}, "COM4": {}, "COM5": {},
	"COM6": {}, "COM7": {}, "COM8": {}, "COM9": {},
	"LPT1": {}, "LPT2": {}, "LPT3": {}, "LPT4": {}, "LPT5": {},
	"LPT6": {}, "LPT7": {}, "LPT8": {}, "LPT9": {},
}

// ValidateTakeID checks that takeID is a safe single-segment directory name.
func ValidateTakeID(takeID string) error {
	if !validTakeIDPattern.MatchString(takeID) {
		return fmt.Errorf("invalid take id %q", takeID)
	}
	if _, reserved := windowsReservedNames[strings.ToUpper(takeID)]; reserved {
		return fmt.Errorf("invalid take id %q: reserved name", takeID)
	}
	return nil
}

// Store manages confined take storage under <appData>/plugins-data/recorder/takes/.
type Store struct {
	takesDir  string
	markersMu sync.Mutex
}

// NewStore creates a Store rooted at <appDataDir>/plugins-data/recorder/takes.
func NewStore(appDataDir string) *Store {
	return &Store{
		takesDir: filepath.Join(appDataDir, "plugins-data", "recorder", "takes"),
	}
}

// TakesDir returns the absolute path to the takes root directory.
func (s *Store) TakesDir() string {
	return s.takesDir
}

// ExportsDir returns the absolute path to the confined recorder exports directory.
func (s *Store) ExportsDir() string {
	return filepath.Join(filepath.Dir(s.takesDir), "exports")
}

func (s *Store) openTakesRoot(create bool) (*os.Root, error) {
	if create {
		if err := os.MkdirAll(s.takesDir, 0o700); err != nil {
			return nil, fmt.Errorf("create takes dir: %w", err)
		}
	}
	root, err := os.OpenRoot(s.takesDir)
	if err != nil {
		return nil, err
	}
	return root, nil
}

func (s *Store) openTakeRoot(takeID string) (*os.Root, error) {
	if err := ValidateTakeID(takeID); err != nil {
		return nil, err
	}
	takesRoot, err := s.openTakesRoot(false)
	if err != nil {
		return nil, err
	}
	defer takesRoot.Close()
	return takesRoot.OpenRoot(takeID)
}

// TakeDir returns the absolute path for a validated takeID.
func (s *Store) TakeDir(takeID string) (string, error) {
	if err := ValidateTakeID(takeID); err != nil {
		return "", err
	}
	return filepath.Join(s.takesDir, takeID), nil
}

// RawMovPath returns the absolute path to raw.mov for a validated takeID.
func (s *Store) RawMovPath(takeID string) (string, error) {
	dir, err := s.TakeDir(takeID)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, rawMovFileName), nil
}

// FramesIdxPath returns the absolute path to frames.idx for a validated takeID.
func (s *Store) FramesIdxPath(takeID string) (string, error) {
	dir, err := s.TakeDir(takeID)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, framesIdxFileName), nil
}

// OpenRawMov opens raw.mov through os.OpenRoot for confined read-only access.
func (s *Store) OpenRawMov(takeID string) (*os.File, error) {
	root, err := s.openTakeRoot(takeID)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.Open(rawMovFileName)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, os.ErrNotExist
	}
	return f, nil
}

// CreateTake creates the take directory and writes initial meta.json and cuts.json.
func (s *Store) CreateTake(takeID string, meta TakeMeta) (string, error) {
	if err := ValidateTakeID(takeID); err != nil {
		return "", err
	}
	takesRoot, err := s.openTakesRoot(true)
	if err != nil {
		return "", err
	}
	defer takesRoot.Close()

	if err := takesRoot.Mkdir(takeID, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", fmt.Errorf("create take dir: %w", err)
	}
	meta.TakeID = takeID
	if meta.SchemaVersion == 0 {
		meta.SchemaVersion = SchemaVersion
	}
	if err := s.SaveMeta(meta); err != nil {
		return "", err
	}
	cuts := DefaultCutsSpec(takeID, meta.DurationMediaMs)
	if err := s.SaveCuts(cuts); err != nil {
		return "", err
	}
	return filepath.Join(s.takesDir, takeID), nil
}

// SaveMeta atomically writes meta.json inside the take directory.
func (s *Store) SaveMeta(meta TakeMeta) error {
	if err := ValidateTakeID(meta.TakeID); err != nil {
		return err
	}
	if meta.SchemaVersion == 0 {
		meta.SchemaVersion = SchemaVersion
	}
	return s.writeJSONAtomic(meta.TakeID, metaFileName, meta)
}

// LoadMeta reads meta.json from the take directory.
func (s *Store) LoadMeta(takeID string) (TakeMeta, error) {
	root, err := s.openTakeRoot(takeID)
	if err != nil {
		return TakeMeta{}, err
	}
	defer root.Close()
	data, err := root.ReadFile(metaFileName)
	if err != nil {
		return TakeMeta{}, err
	}
	var meta TakeMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return TakeMeta{}, fmt.Errorf("parse %s: %w", metaFileName, err)
	}
	return meta, nil
}

// AppendMarkers appends markers as compact NDJSON lines to markers.jsonl.
func (s *Store) AppendMarkers(takeID string, markers []Marker) error {
	if len(markers) == 0 {
		return nil
	}
	s.markersMu.Lock()
	defer s.markersMu.Unlock()

	root, err := s.openTakeRoot(takeID)
	if err != nil {
		return err
	}
	defer root.Close()

	f, err := root.OpenFile(markersFileName, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()

	w := bufio.NewWriter(f)
	for _, m := range markers {
		line, err := json.Marshal(m)
		if err != nil {
			return err
		}
		if _, err := w.Write(line); err != nil {
			return err
		}
		if err := w.WriteByte('\n'); err != nil {
			return err
		}
	}
	return w.Flush()
}

// LoadMarkers reads all markers from markers.jsonl. A missing file returns an empty slice.
func (s *Store) LoadMarkers(takeID string) ([]Marker, error) {
	s.markersMu.Lock()
	defer s.markersMu.Unlock()

	root, err := s.openTakeRoot(takeID)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	f, err := root.Open(markersFileName)
	if errors.Is(err, os.ErrNotExist) {
		return []Marker{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	markers := []Marker{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var m Marker
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			continue
		}
		markers = append(markers, m)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return markers, nil
}

// SaveCuts atomically writes cuts.json inside the take directory.
func (s *Store) SaveCuts(cuts CutsSpec) error {
	if err := ValidateTakeID(cuts.TakeID); err != nil {
		return err
	}
	if cuts.SchemaVersion == 0 {
		cuts.SchemaVersion = SchemaVersion
	}
	return s.writeJSONAtomic(cuts.TakeID, cutsFileName, cuts)
}

// LoadCuts reads cuts.json from the take directory. If missing, returns DefaultCutsSpec.
func (s *Store) LoadCuts(takeID string) (CutsSpec, error) {
	root, err := s.openTakeRoot(takeID)
	if err != nil {
		return CutsSpec{}, err
	}
	defer root.Close()

	data, err := root.ReadFile(cutsFileName)
	if errors.Is(err, os.ErrNotExist) {
		meta, metaErr := s.LoadMeta(takeID)
		dur := int64(0)
		if metaErr == nil {
			dur = meta.DurationMediaMs
		}
		return DefaultCutsSpec(takeID, dur), nil
	}
	if err != nil {
		return CutsSpec{}, err
	}
	var cuts CutsSpec
	if err := json.Unmarshal(data, &cuts); err != nil {
		return CutsSpec{}, fmt.Errorf("parse %s: %w", cutsFileName, err)
	}
	return cuts, nil
}

// ListTakes returns summaries of all valid takes sorted newest-first by CreatedAt.
func (s *Store) ListTakes() ([]TakeSummary, error) {
	entries, err := os.ReadDir(s.takesDir)
	if errors.Is(err, os.ErrNotExist) {
		return []TakeSummary{}, nil
	}
	if err != nil {
		return nil, err
	}
	summaries := make([]TakeSummary, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		id := entry.Name()
		if ValidateTakeID(id) != nil {
			continue
		}
		meta, err := s.LoadMeta(id)
		if err != nil {
			continue
		}
		summaries = append(summaries, meta.Summary())
	}
	sort.Slice(summaries, func(i, j int) bool {
		if summaries[i].CreatedAt != summaries[j].CreatedAt {
			return summaries[i].CreatedAt > summaries[j].CreatedAt
		}
		return summaries[i].TakeID > summaries[j].TakeID
	})
	return summaries, nil
}

// DeleteTake removes a take directory safely via os.OpenRoot.
func (s *Store) DeleteTake(takeID string) error {
	if err := ValidateTakeID(takeID); err != nil {
		return err
	}
	takesRoot, err := s.openTakesRoot(false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer takesRoot.Close()
	return takesRoot.RemoveAll(takeID)
}

// LoadStaticSpansCache reads static_spans.json from the take directory if present.
func (s *Store) LoadStaticSpansCache(takeID string) ([]byte, error) {
	root, err := s.openTakeRoot(takeID)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.ReadFile(staticSpansFileName)
}

// SaveStaticSpansCache atomically writes static_spans.json inside the take directory.
func (s *Store) SaveStaticSpansCache(takeID string, value any) error {
	if err := ValidateTakeID(takeID); err != nil {
		return err
	}
	return s.writeJSONAtomic(takeID, staticSpansFileName, value)
}

func (s *Store) writeJSONAtomic(takeID, filename string, value any) error {
	root, err := s.openTakeRoot(takeID)
	if err != nil {
		return err
	}
	defer root.Close()

	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return fmt.Errorf("generate temp filename: %w", err)
	}
	tmpName := "." + filename + "." + hex.EncodeToString(rnd[:]) + ".tmp"
	f, err := root.OpenFile(tmpName, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		_ = root.Remove(tmpName)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		_ = root.Remove(tmpName)
		return err
	}
	if err := f.Close(); err != nil {
		_ = root.Remove(tmpName)
		return err
	}
	return root.Rename(tmpName, filename)
}
