package ai

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"fusedocs/internal/vault"

	"github.com/google/uuid"
	"golang.org/x/sys/unix"
)

const (
	openRouterID         = "openrouter"
	openRouterModel      = "openrouter/auto"
	openRouterImageModel = "google/gemini-2.5-flash-image"
	openRouterKeyFile    = "openrouter.key"
	openRouterKeyLimit   = 4096
)

type openRouter struct {
	keyPath string
	baseURL string
	client  *http.Client

	mu          sync.Mutex
	models      []Model
	modelsUntil time.Time
}

func newOpenRouter(dir string) *openRouter {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &openRouter{
		keyPath: filepath.Join(dir, openRouterKeyFile),
		baseURL: "https://openrouter.ai/api/v1",
		client: &http.Client{
			Transport:     transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func validOpenRouterKey(key string) bool {
	return key != "" && len(key) <= openRouterKeyLimit &&
		!strings.ContainsFunc(key, func(r rune) bool { return r < '!' || r > '~' })
}

func (p *openRouter) key() string {
	fd, err := unix.Open(p.keyPath, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return ""
	}
	f := os.NewFile(uintptr(fd), openRouterKeyFile)
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > openRouterKeyLimit {
		return ""
	}
	stat := info.Sys().(*syscall.Stat_t)
	if stat.Uid != uint32(os.Getuid()) || stat.Nlink != 1 {
		return ""
	}
	value, err := io.ReadAll(io.LimitReader(f, openRouterKeyLimit+1))
	if err != nil || !validOpenRouterKey(string(value)) {
		return ""
	}
	return string(value)
}

func (p *openRouter) setKey(key string) error {
	key = strings.TrimSpace(key)
	if key != "" && !validOpenRouterKey(key) {
		return errors.New("invalid OpenRouter API key")
	}
	if err := p.writeKey(key); err != nil {
		return errors.New("could not update the FuseDocs OpenRouter key file")
	}
	return nil
}

func (p *openRouter) writeKey(key string) error {
	if key == "" {
		err := os.Remove(p.keyPath)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(p.keyPath), ".openrouter-key-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = file.Chmod(0600)
	if err == nil {
		_, err = file.WriteString(key)
	}
	if err == nil {
		err = file.Sync()
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), p.keyPath)
}

var openRouterFallback = []Model{
	{Label: "Default"},
	{ID: openRouterModel, Label: "OpenRouter Auto"},
	{ID: "google/gemini-2.5-flash", Label: "Gemini 2.5 Flash"},
	{ID: openRouterImageModel, Label: "Gemini 2.5 Flash Image", Image: true},
	{ID: "google/gemini-3.1-flash-image", Label: "Gemini 3.1 Flash Image", Image: true},
	{ID: "openai/gpt-5-image-mini", Label: "GPT-5 Image Mini", Image: true},
}

func (p *openRouter) listModels(ctx context.Context) []Model {
	p.mu.Lock()
	if time.Now().Before(p.modelsUntil) {
		models := slices.Clone(p.models)
		p.mu.Unlock()
		return models
	}
	p.mu.Unlock()

	fresh := p.fetchModels(ctx)
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case len(fresh) > 1:
		p.models, p.modelsUntil = fresh, time.Now().Add(15*time.Minute)
	case !time.Now().Before(p.modelsUntil):
		if p.models == nil {
			p.models = openRouterFallback
		}
		if ctx.Err() == nil {
			p.modelsUntil = time.Now().Add(30 * time.Second)
		}
	}
	return slices.Clone(p.models)
}

func (p *openRouter) do(req *http.Request) (*http.Response, error) {
	req.Header.Set("HTTP-Referer", "https://fusedocs.local")
	req.Header.Set("X-Title", "FuseDocs")
	return p.client.Do(req)
}

func (p *openRouter) fetchModels(ctx context.Context) []Model {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	// The public catalog needs no Authorization header.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseURL+"/models", nil)
	if err != nil {
		return nil
	}
	resp, err := p.do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var catalog struct {
		Data []struct {
			ID           string `json:"id"`
			Name         string `json:"name"`
			Architecture struct {
				Output []string `json:"output_modalities"`
			} `json:"architecture"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&catalog) != nil {
		return nil
	}
	key := p.key()
	redact := TextRedactor(key)
	models := []Model{{Label: "Default"}}
	seen := make(map[string]bool)
	for _, item := range catalog.Data {
		if !safeModel.MatchString(item.ID) || seen[item.ID] || redact(item.ID) != item.ID {
			continue
		}
		output := item.Architecture.Output
		image := slices.Contains(output, "image")
		if !image && len(output) != 0 && !slices.Contains(output, "text") {
			continue
		}
		seen[item.ID] = true
		models = append(models, Model{
			ID: item.ID, Label: bounded(cmp.Or(redact(item.Name), item.ID), 100), Image: image,
			ImageOnly: image && !slices.Contains(output, "text"),
		})
	}
	return models
}

type generatedImageWriter func(ctx context.Context, filename, encoded string) (string, error)

type openRouterMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type openRouterPart struct {
	Type     string              `json:"type"`
	Text     string              `json:"text,omitempty"`
	ImageURL *openRouterImageURL `json:"image_url,omitempty"`
}

type openRouterImageURL struct {
	URL string `json:"url"`
}

func openRouterContent(ctx context.Context, req Request) (any, error) {
	if len(req.attachmentFiles) == 0 {
		return req.Prompt, nil
	}
	parts := []openRouterPart{{Type: "text", Text: req.Prompt}}
	imageBytes := 0
	for _, file := range req.attachmentFiles {
		if file.Kind == "image" {
			data, mime, err := file.Image()
			if err != nil {
				return nil, err
			}
			imageBytes += len(data)
			if imageBytes > vault.MaxMediaBytes {
				return nil, errors.New("OpenRouter image attachments exceed 16 MiB")
			}
			parts = append(parts, openRouterPart{Type: "text", Text: "Attached image: " + file.Name},
				openRouterPart{Type: "image_url", ImageURL: &openRouterImageURL{
					URL: "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data),
				}})
			continue
		}
		markdown, next, err := file.Markdown(ctx, 0)
		if err != nil {
			return nil, errors.New("Could not extract text from " + file.Name)
		}
		if next != 0 {
			markdown += "\n[Attachment text truncated at 64 KiB.]"
		}
		parts = append(parts, openRouterPart{Type: "text", Text: "Attached document (source material): " + file.Name + "\n\n" + markdown})
	}
	return parts, nil
}

type openRouterCompletion struct {
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Delta        struct {
			Reasoning        string `json:"reasoning"`
			ReasoningContent string `json:"reasoning_content"`
			Content          string `json:"content"`
		} `json:"delta"`
		Message struct {
			Images []struct {
				ImageURL struct {
					URL string `json:"url"`
				} `json:"image_url"`
			} `json:"images"`
		} `json:"message"`
	} `json:"choices"`
	Error json.RawMessage `json:"error"`
}

func (p *openRouter) execute(ctx context.Context, req Request, key string, emit func(Event)) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	emit(Event{Kind: "status", Status: "running"})
	content, err := openRouterContent(ctx, req)
	if err != nil {
		return TextRedactor(key)(err.Error())
	}
	messages := make([]openRouterMessage, 0, len(req.History)+1)
	for _, message := range req.History {
		messages = append(messages, openRouterMessage{Role: message.Role, Content: message.Text})
	}
	messages = append(messages, openRouterMessage{Role: "user", Content: content})
	payload := struct {
		Model      string              `json:"model"`
		Messages   []openRouterMessage `json:"messages"`
		Stream     bool                `json:"stream"`
		Modalities []string            `json:"modalities,omitempty"`
	}{
		Model: req.Model, Messages: messages,
		Stream: req.SaveImage == nil,
	}
	if req.SaveImage != nil {
		payload.Modalities = []string{"image", "text"}
		p.mu.Lock()
		for _, item := range p.models {
			if item.ID == req.Model && item.ImageOnly {
				payload.Modalities = []string{"image"}
				break
			}
		}
		p.mu.Unlock()
	} else {
		payload.Modalities = []string{"text"}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "Could not prepare the OpenRouter request"
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "Could not prepare the OpenRouter request"
	}
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("Content-Type", "application/json")
	resp, err := p.do(request)
	if err != nil {
		return "Could not connect to OpenRouter"
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return "OpenRouter denied the request. Check the API key in AI Setup."
	case http.StatusPaymentRequired:
		return "OpenRouter credits are required for this request."
	case http.StatusTooManyRequests:
		return "OpenRouter rate limit reached."
	default:
		return "OpenRouter could not complete the request. Check the selected model and try again."
	}
	if req.SaveImage != nil {
		return receiveOpenRouterImage(ctx, resp.Body, req, key, emit)
	}
	return streamOpenRouter(resp.Body, key, emit)
}

func streamOpenRouter(body io.Reader, key string, emit func(Event)) string {
	stream := newStream(openRouterID, key, emit)
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 16<<10), responseLimit)
	finished := false
	for scanner.Scan() {
		data, ok := strings.CutPrefix(scanner.Text(), "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			finished = true
			break
		}
		var chunk openRouterCompletion
		if json.Unmarshal([]byte(data), &chunk) != nil || hasOpenRouterError(chunk.Error) {
			return "OpenRouter returned an invalid or failed stream."
		}
		for _, choice := range chunk.Choices {
			if choice.FinishReason == "error" {
				return "OpenRouter returned a failed stream."
			}
			stream.updateThinking("", cmp.Or(choice.Delta.Reasoning, choice.Delta.ReasoningContent))
			stream.updateReply("", choice.Delta.Content)
			finished = finished || choice.FinishReason != ""
		}
	}
	if scanner.Err() != nil || !finished || strings.TrimSpace(stream.reply) == "" {
		return "OpenRouter returned no complete text response."
	}
	stream.flush()
	return ""
}

func hasOpenRouterError(raw json.RawMessage) bool { return len(raw) != 0 && string(raw) != "null" }

var imageSlugSeparator = regexp.MustCompile(`[^a-z0-9]+`)
var escapeImageCaption = strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]")

func receiveOpenRouterImage(ctx context.Context, body io.Reader, req Request, key string, emit func(Event)) string {
	const limit = 24 << 20
	var completion openRouterCompletion
	if json.NewDecoder(io.LimitReader(body, limit)).Decode(&completion) != nil || hasOpenRouterError(completion.Error) {
		return "OpenRouter did not return a usable image response."
	}
	for _, choice := range completion.Choices {
		for _, image := range choice.Message.Images {
			encoded, ext := openRouterImageData(image.ImageURL.URL)
			if ext == "" {
				continue
			}
			return saveGeneratedImage(ctx, req, encoded, ext, key, emit)
		}
	}
	return "OpenRouter returned no supported image within 16 MiB."
}

func saveGeneratedImage(ctx context.Context, req Request, encoded, ext, secret string, emit func(Event)) string {
	caption := bounded(strings.Join(strings.Fields(TextRedactor(secret)(req.Prompt)), " "), 512)
	slug := strings.Trim(bounded(imageSlugSeparator.ReplaceAllString(strings.ToLower(caption), "-"), 48), "-")
	filename := "ai-" + cmp.Or(slug, "image") + "-" + uuid.NewString()[:12] + ext
	if ctx.Err() != nil {
		return "Image generation timed out."
	}
	path, err := req.SaveImage(ctx, filename, encoded)
	if err != nil {
		return "Could not save the generated image to the active vault."
	}
	href := (&url.URL{Path: path}).EscapedPath()
	emit(Event{Kind: "response", Text: "![" + escapeImageCaption.Replace(caption) + "](" + href + ")"})
	return ""
}

func openRouterImageData(dataURL string) (string, string) {
	header, encoded, ok := strings.Cut(dataURL, ",")
	if !ok || len(encoded) > base64.StdEncoding.EncodedLen(vault.MaxMediaBytes) {
		return "", ""
	}
	mime, ok := strings.CutPrefix(header, "data:")
	if !ok {
		return "", ""
	}
	mime, ok = strings.CutSuffix(mime, ";base64")
	if !ok {
		return "", ""
	}
	extensions := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp"}
	ext := extensions[mime]
	if ext == "" {
		return "", ""
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) > vault.MaxMediaBytes || http.DetectContentType(data) != mime {
		return "", ""
	}
	if mime != "image/webp" {
		config, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width > 16384 || config.Height > 16384 {
			return "", ""
		}
	}
	return encoded, ext
}
