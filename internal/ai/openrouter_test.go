package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"edzet/internal/store"
	"edzet/internal/vault"
)

const openRouterTestKey = "sk-or-v1-edzet-test-only"

func TestOpenRouterKey(t *testing.T) {
	dir := t.TempDir()
	runner := NewRunner(dir, nil, nil, nil)
	defer runner.Close()
	available := func() bool {
		list := runner.ListHarnesses()
		for _, harness := range list {
			if harness.ID == openRouterID {
				return harness.Available
			}
		}
		t.Fatal("OpenRouter harness missing")
		return false
	}
	if runner.HasOpenRouterKey() || available() {
		t.Fatal("fresh app data reported a key")
	}
	if _, err := runner.Start(Request{Harness: openRouterID}); err == nil {
		t.Fatal("allowed an unauthenticated OpenRouter run")
	}
	if err := runner.SetOpenRouterKey(" " + openRouterTestKey + "\n"); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(dir, "openrouter.key")
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if (runtime.GOOS != "windows" && info.Mode().Perm() != 0600) || !runner.HasOpenRouterKey() || !available() {
		t.Fatal("saved key missing or not owner-only")
	}
	if data, err := os.ReadFile(keyPath); err != nil || string(data) != openRouterTestKey {
		t.Fatal("saved key did not match")
	}
	if err := runner.SetOpenRouterKey(openRouterTestKey + "\r\nextra"); err == nil || strings.Contains(err.Error(), openRouterTestKey) {
		t.Fatal("unsafe key validation result")
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(keyPath, 0644); err != nil {
			t.Fatal(err)
		}
		if runner.HasOpenRouterKey() {
			t.Fatal("accepted an insecure key file")
		}
	}
	if err := runner.SetOpenRouterKey(""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(keyPath); !os.IsNotExist(err) || runner.HasOpenRouterKey() || available() {
		t.Fatal("key was not cleared")
	}
	target := filepath.Join(t.TempDir(), "test-key")
	if err := os.WriteFile(target, []byte(openRouterTestKey), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, keyPath); err != nil {
		t.Fatal(err)
	}
	if runner.HasOpenRouterKey() {
		t.Fatal("followed a key symlink")
	}
}

func TestOpenRouterCatalog(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		if req.Method != http.MethodGet || req.Header.Get("Authorization") != "" {
			t.Error("unexpected catalog request")
		}
		switch req.URL.Path {
		case "/models":
			fmt.Fprint(w, `{"data":[
			{"id":"test/text","name":"Test Text","supported_parameters":["reasoning","tools"],"architecture":{"output_modalities":["text"]}},
			{"id":"test/picture","name":"Test Picture","architecture":{"output_modalities":["image","text"]}},
			{"id":"test/text","name":"Duplicate"},
			{"id":"test/audio","architecture":{"output_modalities":["audio"]}},
			{"id":"bad name","name":"Invalid"}
		]}`)
		case "/images/models":
			// The Images API catalog repeats chat models and adds image-only ones.
			fmt.Fprint(w, `{"data":[
			{"id":"test/picture","name":"Images copy","architecture":{"output_modalities":["image"]}},
			{"id":"test/flux","name":"Test Flux","architecture":{"output_modalities":["image"]}}
		]}`)
		default:
			t.Error("unexpected catalog path")
		}
	}))
	defer server.Close()
	provider := newOpenRouter(t.TempDir())
	provider.baseURL = server.URL
	want := []Model{{Label: "Default"}, {ID: "test/text", Label: "Test Text", Efforts: openRouterEfforts}, {ID: "test/picture", Label: "Test Picture", Image: true},
		{ID: "test/flux", Label: "Test Flux", Image: true, ImageOnly: true, imagesAPI: true}}
	models := provider.listModels(t.Context())
	if !reflect.DeepEqual(models, want) {
		t.Fatalf("catalog = %+v", models)
	}
	models[0].Label = "changed"
	server.Close()
	if cached := provider.listModels(t.Context()); !reflect.DeepEqual(cached, want) || requests.Load() != 2 {
		t.Fatalf("cached catalog = %+v, request count = %d", cached, requests.Load())
	}
	offline := newOpenRouter(t.TempDir())
	offline.baseURL = server.URL
	if fallback := offline.listModels(t.Context()); !reflect.DeepEqual(fallback, openRouterFallback) {
		t.Fatalf("offline catalog = %+v", fallback)
	}
}

func TestOpenRouterTextAndUsage(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	firstResponse := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Model     string
			Stream    bool
			Messages  []openRouterMessage
			Reasoning struct{ Effort string }
		}
		if json.NewDecoder(req.Body).Decode(&body) != nil || !body.Stream || len(body.Messages) != 1 || body.Reasoning.Effort != "xhigh" ||
			body.Model != openRouterModel || body.Messages[0].Content != "Write a sentence." ||
			req.Method != http.MethodPost || req.URL.Path != "/chat/completions" ||
			req.Header.Get("HTTP-Referer") != "https://edzet.com" || req.Header.Get("X-Title") != "Edzet" ||
			req.Header.Get("Authorization") != "Bearer "+openRouterTestKey {
			t.Error("unexpected streaming request")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, ": OPENROUTER PROCESSING\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning\":\"Plan \"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"the reply\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ދިވެހި \"}}]}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-firstResponse:
		case <-req.Context().Done():
			return
		case <-time.After(time.Second):
			t.Error("text delta was not published while the stream was open")
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"sk-or-v1-\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"edzet-test-only!\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()

	var publishedMu sync.Mutex
	var published []Event
	runner := NewRunner(dir, nil, func(event Event) {
		publishedMu.Lock()
		published = append(published, event)
		publishedMu.Unlock()
		if event.Kind == "response" && event.Text == "ދިވެހި " {
			select {
			case firstResponse <- struct{}{}:
			default:
			}
		}
	}, db)
	defer runner.Close()
	runner.openRouter.baseURL = server.URL
	if err := runner.SetOpenRouterKey(openRouterTestKey); err != nil {
		t.Fatal(err)
	}
	id, err := runner.Start(Request{Harness: openRouterID, Prompt: "Write a sentence.", Effort: "max"})
	if err != nil {
		t.Fatal(err)
	}
	run := finishedOpenRouterRun(t, runner, id)
	if run.Status != "done" || run.Text != "ދިވެހި [redacted]!" {
		t.Fatalf("unexpected OpenRouter result: status %s", run.Status)
	}
	var thinking, responses []string
	publishedMu.Lock()
	defer publishedMu.Unlock()
	for _, event := range published {
		if strings.Contains(event.Text, openRouterTestKey) || strings.Contains(event.Text, "sk-or-v1-") {
			t.Fatal("credential leaked into a streamed event")
		}
		switch event.Kind {
		case "thinking":
			thinking = append(thinking, event.Text)
		case "response":
			responses = append(responses, event.Text)
		}
	}
	if !slices.Equal(thinking, []string{"Plan ", "Plan the reply"}) ||
		len(responses) < 2 || responses[0] != "ދިވެހި " || responses[len(responses)-1] != run.Text {
		t.Fatal("missing reasoning or response updates")
	}
	// The snapshot keeps only the latest text of each streak.
	var kinds []string
	for _, event := range run.Events {
		kinds = append(kinds, event.Kind)
	}
	if !slices.Equal(kinds, []string{"status", "thinking", "response", "status"}) {
		t.Fatalf("snapshot events = %v", kinds)
	}
	usage, err := db.AIUsage(t.Context(), time.Now().Add(time.Second))
	if err != nil || len(usage) != 1 || usage[0].Harness != openRouterID || usage[0].WeeklyRuns != 1 {
		t.Fatalf("unexpected usage: %+v, %v", usage, err)
	}
}

func TestOpenRouterProviderErrorsAndCancellation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"HttpError", http.StatusUnauthorized, openRouterTestKey},
		{"StreamError", http.StatusOK, `data: {"error":{"message":"` + openRouterTestKey + `"}}` + "\n\n"},
		{"Cancelled", http.StatusOK, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			received := make(chan struct{})
			disconnected := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.WriteHeader(tc.status)
				if tc.body != "" {
					fmt.Fprint(w, tc.body)
					return
				}
				w.(http.Flusher).Flush()
				close(received)
				<-req.Context().Done()
				close(disconnected)
			}))
			defer server.Close()
			runner := NewRunner(t.TempDir(), nil, nil, nil)
			defer runner.Close()
			runner.openRouter.baseURL = server.URL
			if err := runner.SetOpenRouterKey(openRouterTestKey); err != nil {
				t.Fatal(err)
			}
			id, err := runner.Start(Request{Harness: openRouterID, Model: "test/text", Prompt: "Hello."})
			if err != nil {
				t.Fatal(err)
			}
			want := "failed"
			if tc.body == "" {
				select {
				case <-received:
				case <-time.After(time.Second):
					t.Fatal("provider did not receive the request")
				}
				if err := runner.Cancel(id); err != nil {
					t.Fatal(err)
				}
				want = "cancelled"
			}
			run := finishedOpenRouterRun(t, runner, id)
			if run.Status != want {
				t.Fatalf("status = %s, want %s", run.Status, want)
			}
			for _, event := range run.Events {
				if strings.Contains(event.Text, openRouterTestKey) {
					t.Fatal("provider error leaked the key")
				}
			}
			if want == "cancelled" {
				select {
				case <-disconnected:
				case <-time.After(time.Second):
					t.Fatal("cancellation did not close the provider request")
				}
			}
		})
	}
}

func TestOpenRouterImagine(t *testing.T) {
	var pngBytes bytes.Buffer
	if err := png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 2, 1))); err != nil {
		t.Fatal(err)
	}
	encoded := base64.StdEncoding.EncodeToString(pngBytes.Bytes())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.Method + " " + req.URL.Path {
		case "GET /models":
			fmt.Fprint(w, `{"data":[{"id":"google/gemini-2.5-flash-image","architecture":{"output_modalities":["image","text"]}}]}`)
			return
		case "GET /images/models":
			fmt.Fprint(w, `{"data":[{"id":"test/flux","name":"Flux","architecture":{"output_modalities":["image"]}}]}`)
			return
		case "POST /images":
			var images struct {
				Model, Prompt, Format string
				N                     int
			}
			var raw map[string]any
			data, _ := io.ReadAll(req.Body)
			if json.Unmarshal(data, &raw) != nil || raw["response_format"] != "b64_json" || json.Unmarshal(data, &images) != nil ||
				images.Model != "test/flux" || images.Prompt != "A [blue] lagoon" || images.N != 1 ||
				req.Header.Get("Authorization") != "Bearer "+openRouterTestKey {
				t.Error("unexpected Images API request")
			}
			fmt.Fprintf(w, `{"data":[{"b64_json":%q,"media_type":"image/png"}]}`, encoded)
			return
		}
		var body struct {
			Model      string
			Stream     bool
			Modalities []string
			Messages   []openRouterMessage
		}
		if json.NewDecoder(req.Body).Decode(&body) != nil || body.Stream || body.Model != openRouterImageModel ||
			!slices.Equal(body.Modalities, []string{"image", "text"}) || len(body.Messages) != 1 ||
			body.Messages[0].Content != "A [blue] lagoon" || req.URL.Path != "/chat/completions" ||
			req.Header.Get("Authorization") != "Bearer "+openRouterTestKey {
			t.Error("unexpected image generation request")
		}
		fmt.Fprintf(w, `{"choices":[{"message":{"images":[{"image_url":{"url":"data:image/png;base64,%s"}}]}}]}`, encoded)
	}))
	defer server.Close()

	disk, err := vault.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer disk.Close()
	runner := NewRunner(t.TempDir(), nil, nil, nil)
	defer runner.Close()
	runner.openRouter.baseURL = server.URL
	if err := runner.SetOpenRouterKey(openRouterTestKey); err != nil {
		t.Fatal(err)
	}
	id, err := runner.Start(Request{Harness: openRouterID, Prompt: "A [blue] lagoon",
		SaveImage: func(_ context.Context, filename, encoded string) (string, error) {
			return disk.ImportMediaBytes(filename, encoded)
		}})
	if err != nil {
		t.Fatal(err)
	}
	run := finishedOpenRouterRun(t, runner, id)
	asset := regexp.MustCompile(`^!\[A \\\[blue\\\] lagoon\]\((assets/ai-a-blue-lagoon-[a-f0-9]{8}-[a-f0-9]{3}\.png)\)$`).FindStringSubmatch(run.Text)
	if run.Status != "done" || len(asset) != 2 {
		t.Fatalf("unexpected image result: %s %q", run.Status, run.Text)
	}
	file, media, err := disk.OpenMedia(asset[1])
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	result, err := png.Decode(file)
	if err != nil || result.Bounds() != image.Rect(0, 0, 2, 1) || media.Kind != "image" {
		t.Fatal("vault asset did not decode to the generated PNG")
	}
	// An image-only model from /images/models goes through POST /images.
	id, err = runner.Start(Request{Harness: openRouterID, Model: "test/flux", Prompt: "A [blue] lagoon",
		SaveImage: func(_ context.Context, filename, encoded string) (string, error) {
			return disk.ImportMediaBytes(filename, encoded)
		}})
	if err != nil {
		t.Fatal(err)
	}
	if run := finishedOpenRouterRun(t, runner, id); run.Status != "done" || !strings.HasPrefix(run.Text, "![A \\[blue\\] lagoon](assets/") {
		t.Fatalf("Images API result: %s %q", run.Status, run.Text)
	}
	for _, invalid := range []string{
		"https://example.invalid/image.png",
		"data:image/svg+xml;base64," + encoded,
		"data:image/jpeg;base64," + encoded,
		"data:image/png;base64,%",
		"data:image/png;base64," + strings.Repeat("A", base64.StdEncoding.EncodedLen(vault.MaxMediaBytes)+1),
	} {
		if _, ext := openRouterImageData(invalid); ext != "" {
			t.Fatal("accepted unsupported image data")
		}
	}
}

func finishedOpenRouterRun(t *testing.T, runner *Runner, id string) Run {
	t.Helper()
	runner.mu.Lock()
	done := runner.runs[id].done
	runner.mu.Unlock()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("OpenRouter run did not finish")
	}
	run, err := runner.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return run
}
