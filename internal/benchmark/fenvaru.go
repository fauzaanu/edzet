package benchmark

// FENVARU (https://github.com/muhammedjailam/fenvaru) by Mohamed Jailam is a
// Dhivehi benchmark. Its repository has no licence file, so Edzet ships none
// of its data: the writer's copy is downloaded from upstream on request.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	fenvaruBaseURL     = "https://raw.githubusercontent.com/muhammedjailam/fenvaru/main/datasets/"
	fenvaruSourceURL   = "https://github.com/muhammedjailam/fenvaru"
	fenvaruAttribution = "FENVARU by Mohamed Jailam (datasets & 4-task methodology; scoring ported to Go in Edzet — MT uses chrF++, NER adds non-O entity F1, QA uses multiset token F1 with FENVARU Thaana normalization)."
	maxDatasetBytes    = 8 << 20
	manifestName       = "manifest.json"
)

var fenvaruFiles = []struct {
	task TaskKind
	name string
}{
	{TaskMT, "translation_dataset.json"},
	{TaskClassification, "text_classification_dataset.json"},
	{TaskNER, "ner_dataset.json"},
	{TaskQA, "qa_dataset.json"},
}

type fenvaruManifest struct {
	FetchedAt string            `json:"fetchedAt"`
	SHA256    map[string]string `json:"sha256"`
}

type fenvaruRow struct {
	ID            any        `json:"id"`
	English       string     `json:"english"`
	Dhivehi       string     `json:"dhivehi"`
	Text          string     `json:"text"`
	Label         string     `json:"label"`
	Sentence      string     `json:"sentence"`
	LabeledTokens []NERToken `json:"labeled_tokens"`
	Context       string     `json:"context"`
	Question      string     `json:"question"`
	AnswerText    string     `json:"answer_text"`
}

func shorten(text string, limit int) string {
	text = strings.Join(strings.FieldsFunc(text, unicode.IsSpace), " ")
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit]) + "…"
}

// parseFenvaru validates one dataset file and turns its rows into items.
func parseFenvaru(task TaskKind, data []byte) ([]Item, error) {
	var rows []fenvaruRow
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, errors.New("not a JSON array of items")
	}
	if len(rows) == 0 {
		return nil, errors.New("no items")
	}
	filled := func(values ...string) bool {
		for _, value := range values {
			if strings.TrimSpace(value) == "" {
				return false
			}
		}
		return true
	}
	items := make([]Item, 0, len(rows))
	seen := map[string]bool{}
	for i, row := range rows {
		id := fmt.Sprint(row.ID)
		if row.ID == nil || id == "" {
			id = fmt.Sprintf("row%04d", i)
		}
		item := Item{ID: string(task) + "-" + id, Task: task, Source: "fenvaru"}
		var ok bool
		switch task {
		case TaskMT:
			ok = filled(row.English, row.Dhivehi)
			item.Input, item.Reference = row.English, row.Dhivehi
			item.Title = shorten(row.English, 60)
		case TaskClassification:
			ok = filled(row.Text, row.Label)
			item.Input, item.Label = row.Text, strings.ToLower(strings.TrimSpace(row.Label))
			item.Title = shorten(row.Text, 60)
		case TaskNER:
			ok = filled(row.Sentence) && len(row.LabeledTokens) > 0
			item.Input, item.Tokens = row.Sentence, row.LabeledTokens
			item.Title = shorten(row.Sentence, 60)
		case TaskQA:
			ok = filled(row.Context, row.Question, row.AnswerText)
			item.Context, item.Question, item.Reference = row.Context, row.Question, row.AnswerText
			item.Title = shorten(row.Question, 60)
		}
		if !ok {
			return nil, fmt.Errorf("item %d is missing required fields", i+1)
		}
		if seen[item.ID] {
			item.ID = fmt.Sprintf("%s-%d", item.ID, i)
		}
		seen[item.ID] = true
		items = append(items, item)
	}
	return items, nil
}

// fenvaru downloads and reads the cached dataset.
type fenvaru struct {
	store   storage
	baseURL string
	client  *http.Client
}

func newFenvaru(store storage) *fenvaru {
	return &fenvaru{store: store, baseURL: fenvaruBaseURL, client: &http.Client{
		Timeout: time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" || len(via) > 5 {
				return errors.New("unsafe redirect")
			}
			return nil
		},
	}}
}

func (f *fenvaru) fetch(ctx context.Context, name string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.baseURL+name, nil)
	if err != nil {
		return nil, err
	}
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, errors.New("check the network connection")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("server answered %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDatasetBytes+1))
	if err != nil {
		return nil, errors.New("the download was interrupted")
	}
	if len(data) > maxDatasetBytes {
		return nil, errors.New("file is too large")
	}
	return data, nil
}

func checksum(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// download fetches all files and validates every one before saving any. The
// manifest is written last, so a partial save never counts as downloaded.
func (f *fenvaru) download(ctx context.Context) error {
	files := map[string][]byte{}
	manifest := fenvaruManifest{SHA256: map[string]string{}}
	for _, file := range fenvaruFiles {
		data, err := f.fetch(ctx, file.name)
		if err == nil {
			_, err = parseFenvaru(file.task, data)
		}
		if err != nil {
			return unavailable("FENVARU download failed for " + file.name + ": " + err.Error())
		}
		files[file.name] = data
		manifest.SHA256[file.name] = checksum(data)
	}
	for name, data := range files {
		if err := f.store.write(path.Join(fenvaruDir, name), data); err != nil {
			return err
		}
	}
	manifest.FetchedAt = time.Now().UTC().Format(time.RFC3339)
	data, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	return f.store.write(path.Join(fenvaruDir, manifestName), data)
}

// load reads the cached dataset, verifying checksums. It returns
// fs.ErrNotExist when nothing is downloaded.
func (f *fenvaru) load() (map[TaskKind][]Item, fenvaruManifest, error) {
	var manifest fenvaruManifest
	data, err := f.store.read(path.Join(fenvaruDir, manifestName), 1<<20)
	if err != nil {
		return nil, manifest, err
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, manifest, errors.New("the cached FENVARU manifest is damaged; download it again")
	}
	items := map[TaskKind][]Item{}
	for _, file := range fenvaruFiles {
		data, err := f.store.read(path.Join(fenvaruDir, file.name), maxDatasetBytes)
		if err != nil || checksum(data) != manifest.SHA256[file.name] {
			return nil, manifest, errors.New("the cached " + file.name + " is missing or changed; download FENVARU again")
		}
		if items[file.task], err = parseFenvaru(file.task, data); err != nil {
			return nil, manifest, errors.New("the cached " + file.name + " is invalid; download FENVARU again")
		}
	}
	return items, manifest, nil
}

func (f *fenvaru) status() DatasetStatus {
	status := DatasetStatus{
		DatasetDir:  filepath.Join(f.store.dir, filepath.FromSlash(fenvaruDir)),
		TaskCounts:  map[string]int{},
		Attribution: fenvaruAttribution,
		SourceURL:   fenvaruSourceURL,
	}
	items, manifest, err := f.load()
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			status.Error = err.Error()
		}
		return status
	}
	status.Downloaded, status.FetchedAt = true, manifest.FetchedAt
	for task, list := range items {
		status.TaskCounts[string(task)] = len(list)
		status.TotalItems += len(list)
	}
	return status
}
