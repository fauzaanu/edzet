package benchmark

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// fakeDatasets is synthetic data in FENVARU's shapes.
func fakeDatasets() map[string][]byte {
	files := map[string][]map[string]any{}
	for i := range 20 {
		id := fmt.Sprintf("%02d", i)
		files["translation_dataset.json"] = append(files["translation_dataset.json"],
			map[string]any{"id": id, "english": "sentence " + id, "dhivehi": "ޖުމްލަ " + id})
		files["text_classification_dataset.json"] = append(files["text_classification_dataset.json"],
			map[string]any{"id": id, "text": "ލިޔުން " + id, "label": classLabels[i%7]})
		files["ner_dataset.json"] = append(files["ner_dataset.json"],
			map[string]any{"id": id, "sentence": "މާލެ", "labeled_tokens": []NERToken{{"މާލެ", "S-LOC"}}})
		files["qa_dataset.json"] = append(files["qa_dataset.json"],
			map[string]any{"id": id, "context": "މާލެ", "question": "ކޮބާ", "answer_text": "މާލެ", "answer_start": 0})
	}
	out := map[string][]byte{}
	for name, rows := range files {
		out[name], _ = json.Marshal(rows)
	}
	return out
}

func datasetServer(t *testing.T, files map[string][]byte) *httptest.Server {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := files[filepath.Base(r.URL.Path)]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(server.Close)
	return server
}

func testFenvaru(t *testing.T, files map[string][]byte) *fenvaru {
	server := datasetServer(t, files)
	f := newFenvaru(storage{dir: joinBenchmarks(t.TempDir())})
	f.baseURL, f.client = server.URL+"/", server.Client()
	return f
}

func TestFenvaruDownloadAndCache(t *testing.T) {
	f := testFenvaru(t, fakeDatasets())
	if status := f.status(); status.Downloaded || status.Error != "" || status.Attribution == "" {
		t.Fatalf("before: %+v", status)
	}
	if err := f.download(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.baseURL = "http://127.0.0.1:1/" // offline from here
	status := f.status()
	if !status.Downloaded || status.TotalItems != 80 || status.TaskCounts["ner"] != 20 || status.FetchedAt == "" {
		t.Fatalf("after: %+v", status)
	}
	if err := f.download(context.Background()); err == nil {
		t.Fatal("offline download succeeded")
	}
	if !f.status().Downloaded {
		t.Fatal("a failed download lost the cache")
	}
	if err := os.WriteFile(filepath.Join(status.DatasetDir, "qa_dataset.json"), []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	if status := f.status(); status.Downloaded || status.Error == "" {
		t.Fatalf("tampered: %+v", status)
	}
}

func TestFenvaruRejectsBadData(t *testing.T) {
	for name, content := range map[string]string{
		"not json": "<html>", "empty": "[]", "missing fields": `[{"id":"1","context":"x"}]`,
	} {
		files := fakeDatasets()
		files["qa_dataset.json"] = []byte(content)
		f := testFenvaru(t, files)
		if err := f.download(context.Background()); err == nil {
			t.Errorf("%s accepted", name)
		}
		if f.status().Downloaded {
			t.Errorf("%s: partial download counted", name)
		}
	}
	files := fakeDatasets()
	delete(files, "ner_dataset.json")
	if err := testFenvaru(t, files).download(context.Background()); err == nil {
		t.Error("404 accepted")
	}
}
