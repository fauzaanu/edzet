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
	"strconv"
	"strings"
	"sync"
	"time"

	"edzet/internal/vault"

	"github.com/google/uuid"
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
	// noTools holds the catalog models whose supported_parameters lack
	// "tools".
	noTools map[string]bool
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
	f, err := openNoFollow(p.keyPath)
	if err != nil {
		return ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !privateOwnedFile(info) || info.Size() > openRouterKeyLimit {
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
		return errors.New("could not update the Edzet OpenRouter key file")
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

// openRouterFallback lists models from OpenRouter's live catalog, shown when
// the catalog cannot be fetched.
var openRouterFallback = []Model{
	{Label: "Default"},
	{ID: openRouterModel, Label: "OpenRouter Auto"},
	{ID: "google/gemini-3.8-flash", Label: "Gemini 3.8 Flash"},
	{ID: "anthropic/claude-sonnet-5.5", Label: "Claude Sonnet 5.5"},
	{ID: openRouterImageModel, Label: "Gemini 2.5 Flash Image", Image: true},
	{ID: "google/gemini-3.1-flash-image", Label: "Gemini 3.1 Flash Image", Image: true},
	{ID: "openai/gpt-5-image", Label: "GPT-5 Image", Image: true},
}

func (p *openRouter) listModels(ctx context.Context) []Model {
	p.mu.Lock()
	if time.Now().Before(p.modelsUntil) {
		models := slices.Clone(p.models)
		p.mu.Unlock()
		return models
	}
	p.mu.Unlock()

	fresh, noTools := p.fetchModels(ctx)
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case len(fresh) > 1:
		p.models, p.noTools, p.modelsUntil = fresh, noTools, time.Now().Add(15*time.Minute)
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
	req.Header.Set("HTTP-Referer", "https://edzet.com")
	req.Header.Set("X-Title", "Edzet")
	return p.client.Do(req)
}

type openRouterCatalog struct {
	Data []struct {
		ID           string   `json:"id"`
		Name         string   `json:"name"`
		Parameters   []string `json:"supported_parameters"`
		Architecture struct {
			Output []string `json:"output_modalities"`
		} `json:"architecture"`
	} `json:"data"`
}

func (p *openRouter) fetchCatalog(ctx context.Context, path string) (openRouterCatalog, bool) {
	var catalog openRouterCatalog
	// The public catalogs need no Authorization header.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseURL+path, nil)
	if err != nil {
		return catalog, false
	}
	resp, err := p.do(req)
	if err != nil {
		return catalog, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return catalog, false
	}
	return catalog, json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&catalog) == nil
}

func (p *openRouter) fetchModels(ctx context.Context) ([]Model, map[string]bool) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	catalog, ok := p.fetchCatalog(ctx, "/models")
	if !ok {
		return nil, nil
	}
	noTools := make(map[string]bool)
	// Models served only by the Images API are missing from /models and
	// must be called through POST /images.
	images, _ := p.fetchCatalog(ctx, "/images/models")
	key := p.key()
	redact := TextRedactor(key)
	models := []Model{{Label: "Default"}}
	seen := make(map[string]bool)
	add := func(id, name string, output []string, imagesAPI, reasoning bool) {
		if !safeModel.MatchString(id) || seen[id] || redact(id) != id {
			return
		}
		image := slices.Contains(output, "image")
		if !image && len(output) != 0 && !slices.Contains(output, "text") {
			return
		}
		seen[id] = true
		models = append(models, Model{
			ID: id, Label: bounded(cmp.Or(redact(name), id), 100), Image: image,
			ImageOnly: image && !slices.Contains(output, "text"), imagesAPI: imagesAPI,
		})
		if reasoning {
			models[len(models)-1].Efforts = openRouterEfforts
		}
	}
	for _, item := range catalog.Data {
		add(item.ID, item.Name, item.Architecture.Output, false, slices.Contains(item.Parameters, "reasoning"))
		if !slices.Contains(item.Parameters, "tools") && safeModel.MatchString(item.ID) {
			noTools[item.ID] = true
		}
	}
	for _, item := range images.Data {
		if slices.Contains(item.Architecture.Output, "image") {
			add(item.ID, item.Name, item.Architecture.Output, true, false)
		}
	}
	return models, noTools
}

// openRouterReasoningDetail is one streamed reasoning_details entry. raw is
// kept to send it back with the assistant's tool calls.
type openRouterReasoningDetail struct {
	Type    string `json:"type"`
	Text    string `json:"text"`
	Summary string `json:"summary"`
	raw     json.RawMessage
}

func (d *openRouterReasoningDetail) UnmarshalJSON(data []byte) error {
	type plain openRouterReasoningDetail
	var value plain
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*d = openRouterReasoningDetail(value)
	d.raw = append(json.RawMessage(nil), data...)
	return nil
}

// openRouterEfforts are the reasoning.effort values OpenRouter normalizes
// across providers for models that take the reasoning parameter.
var openRouterEfforts = []string{"minimal", "low", "medium", "high", "xhigh"}

type generatedImageWriter func(ctx context.Context, filename, encoded string) (string, error)

type openRouterMessage struct {
	Role             string               `json:"role"`
	Content          any                  `json:"content"`
	ToolCalls        []openRouterToolCall `json:"tool_calls,omitempty"`
	ToolCallID       string               `json:"tool_call_id,omitempty"`
	ReasoningDetails []map[string]any     `json:"reasoning_details,omitempty"`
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
		FinishReason string          `json:"finish_reason"`
		Error        json.RawMessage `json:"error"`
		Delta        struct {
			Reasoning        string                      `json:"reasoning"`
			ReasoningContent string                      `json:"reasoning_content"`
			ReasoningDetails []openRouterReasoningDetail `json:"reasoning_details"`
			Content          string                      `json:"content"`
			Refusal          string                      `json:"refusal"`
			ToolCalls        []openRouterToolDelta       `json:"tool_calls"`
		} `json:"delta"`
		Message struct {
			Refusal string `json:"refusal"`
			Images  []struct {
				ImageURL struct {
					URL string `json:"url"`
				} `json:"image_url"`
			} `json:"images"`
		} `json:"message"`
	} `json:"choices"`
	Error json.RawMessage `json:"error"`
}

// openRouterError explains an OpenRouter error object in its own bounded,
// redacted words.
func openRouterError(prefix string, raw json.RawMessage, key string) string {
	message := bounded(strings.Join(strings.Fields(TextRedactor(key)(jsonText(raw))), " "), providerErrorLimit)
	if message == "" {
		return prefix
	}
	return strings.TrimSuffix(prefix, ".") + ": " + message
}

// openRouterStatus maps a failed HTTP response to a clear failure, with the
// error message from its body. 401 is a bad key; 403 is a moderation,
// guardrail or permission block.
func openRouterStatus(resp *http.Response, key string, tools bool) string {
	var body struct {
		Error json.RawMessage `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body)
	failure := "OpenRouter could not complete the request. Check the selected model and try again."
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		failure = "OpenRouter rejected the API key. Check it in AI Setup."
	case http.StatusPaymentRequired:
		failure = "OpenRouter credits are required for this request."
	case http.StatusForbidden:
		failure = "OpenRouter blocked this request."
	case http.StatusRequestTimeout:
		failure = "OpenRouter timed out."
	case http.StatusTooManyRequests:
		failure = "OpenRouter rate limit reached."
	case http.StatusBadGateway, http.StatusServiceUnavailable:
		failure = "The selected OpenRouter model is unavailable right now."
	}
	if tools && openRouterToolRejection(resp.StatusCode, jsonText(body.Error)) {
		failure = errOpenRouterNoTools
	}
	return openRouterError(failure, body.Error, key)
}

// execute has no overall deadline. The run's idle watchdog stops a request
// that goes quiet, and OpenRouter's keep-alive comments reset it. With an
// Edzet MCP grant, the run is a tool-calling loop over Edzet's run-scoped
// loopback MCP server in tool search mode.
func (p *openRouter) execute(ctx context.Context, req Request, key string, access Access, emit func(Event)) string {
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
	payload := openRouterPayload{
		Model: req.Model, Messages: messages,
		Stream: req.SaveImage == nil,
	}
	if req.Effort != "" && req.SaveImage == nil {
		effort := req.Effort
		if effort == "max" {
			effort = "xhigh"
		}
		payload.Reasoning = &openRouterReasoning{Effort: effort}
	}
	if req.SaveImage != nil {
		payload.Modalities = []string{"image", "text"}
		// Load the catalog if no model list was requested yet.
		for _, item := range p.listModels(ctx) {
			if item.ID != req.Model {
				continue
			}
			if item.imagesAPI {
				return p.generateImage(ctx, req, key, emit)
			}
			if item.ImageOnly {
				payload.Modalities = []string{"image"}
			}
			break
		}
		resp, failure := p.post(ctx, payload, key, false)
		if failure != "" {
			return failure
		}
		defer resp.Body.Close()
		return receiveOpenRouterImage(ctx, resp.Body, req, key, emit)
	}
	payload.Modalities = []string{"text"}
	redact := TextRedactor(key, access.Token)
	var tools *edzetTools
	if access.URL != "" {
		if p.lacksTools(ctx, req.Model) {
			if !req.ReadOnly {
				return errOpenRouterNoTools
			}
			// Inline actions carry their source text, so they can run
			// without Edzet's tools.
		} else {
			tools, err = connectEdzetTools(ctx, access)
			if err != nil {
				if ctx.Err() != nil {
					return ""
				}
				return "OpenRouter: " + err.Error()
			}
			defer tools.close()
			payload.Tools = openRouterCatalogTools(tools.tools)
		}
	}
	stream := newStream(openRouterID, key, emit)
	stream.redact = redact
	for round := 0; round < openRouterMaxRounds; round++ {
		resp, failure := p.post(ctx, payload, key, len(payload.Tools) != 0)
		if failure != "" {
			return failure
		}
		turn := streamOpenRouter(resp.Body, stream, req.alive)
		resp.Body.Close()
		if turn.failure != "" {
			return turn.failure
		}
		if len(turn.calls) == 0 {
			return finishOpenRouter(stream, turn, key)
		}
		if tools == nil {
			return "OpenRouter: the model asked for a tool, but Edzet's tools are not available for this run."
		}
		// Text before a tool call is narration, never the reply.
		narration := stream.reply
		stream.commentary()
		payload.Messages = append(payload.Messages, openRouterMessage{Role: "assistant", Content: narration,
			ToolCalls: turn.calls, ReasoningDetails: turn.reasoning})
		for _, call := range turn.calls {
			if ctx.Err() != nil {
				return ""
			}
			_, result := tools.call(ctx, call.Function.Name, call.Function.Arguments, redact, emit)
			req.alive()
			payload.Messages = append(payload.Messages, openRouterMessage{Role: "tool", Content: result, ToolCallID: call.ID})
		}
		if ctx.Err() != nil {
			return ""
		}
	}
	return "OpenRouter: the model reached Edzet's limit of " + strconv.Itoa(openRouterMaxRounds) + " tool rounds, so the reply is incomplete."
}

type openRouterPayload struct {
	Model      string               `json:"model"`
	Messages   []openRouterMessage  `json:"messages"`
	Stream     bool                 `json:"stream"`
	Modalities []string             `json:"modalities,omitempty"`
	Reasoning  *openRouterReasoning `json:"reasoning,omitempty"`
	Tools      []openRouterTool     `json:"tools,omitempty"`
}

// post sends one chat completion request and returns its successful
// response, or a bounded, redacted failure.
func (p *openRouter) post(ctx context.Context, payload openRouterPayload, key string, tools bool) (*http.Response, string) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, "Could not prepare the OpenRouter request"
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, "Could not prepare the OpenRouter request"
	}
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("Content-Type", "application/json")
	resp, err := p.do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, "OpenRouter request was stopped."
		}
		return nil, "Could not connect to OpenRouter"
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		return nil, openRouterStatus(resp, key, tools)
	}
	return resp, ""
}

// lacksTools reports whether OpenRouter's catalog says the model takes no
// tools. Unknown models and the Auto router are tried with tools, and a
// rejection is explained when the request fails.
func (p *openRouter) lacksTools(ctx context.Context, model string) bool {
	if model == openRouterModel {
		return false
	}
	p.listModels(ctx)
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.noTools[model]
}

type openRouterTurn struct {
	failure   string
	stop      string
	refusal   string
	calls     []openRouterToolCall
	reasoning []map[string]any
}

func finishOpenRouter(stream *stream, turn openRouterTurn, key string) string {
	if turn.refusal != "" && strings.TrimSpace(stream.reply) == "" {
		return openRouterError("The model declined this request.", json.RawMessage(strconv.Quote(turn.refusal)), key)
	}
	switch turn.stop {
	case "content_filter":
		return "OpenRouter's provider stopped the reply with its content filter."
	case "length":
		return "The model reached its output limit, so the reply is incomplete."
	}
	if strings.TrimSpace(stream.reply) == "" {
		return "OpenRouter returned no complete text response."
	}
	stream.flush()
	return ""
}

// streamOpenRouter reads one streamed completion into the run's stream and
// returns its tool calls, if any.
func streamOpenRouter(body io.Reader, stream *stream, alive func()) openRouterTurn {
	var turn openRouterTurn
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 16<<10), responseLimit)
	finished := false
	var refusal strings.Builder
	var calls toolCallBuffer
	var reasoningDetails reasoningBuffer
	for scanner.Scan() {
		if alive != nil {
			// Includes the ": OPENROUTER PROCESSING" keep-alive comments.
			alive()
		}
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
		if json.Unmarshal([]byte(data), &chunk) != nil {
			turn.failure = "OpenRouter returned an invalid stream."
			return turn
		}
		if hasOpenRouterError(chunk.Error) {
			turn.failure = openRouterError("OpenRouter stopped with an error.", chunk.Error, stream.token)
			return turn
		}
		for _, choice := range chunk.Choices {
			if hasOpenRouterError(choice.Error) || choice.FinishReason == "error" {
				turn.failure = openRouterError("OpenRouter stopped with an error.", choice.Error, stream.token)
				return turn
			}
			reasoning := cmp.Or(choice.Delta.Reasoning, choice.Delta.ReasoningContent)
			var raw []json.RawMessage
			fromDetails := reasoning == ""
			for _, detail := range choice.Delta.ReasoningDetails {
				raw = append(raw, detail.raw)
				if !fromDetails {
					continue
				}
				switch detail.Type {
				case "reasoning.text":
					reasoning += detail.Text
				case "reasoning.summary":
					reasoning += detail.Summary
				}
			}
			reasoningDetails.add(raw)
			stream.updateThinking("", reasoning)
			stream.updateReply("", choice.Delta.Content)
			for _, delta := range choice.Delta.ToolCalls {
				if !calls.add(delta) {
					turn.failure = "OpenRouter: the model's tool call exceeded 4 MiB."
					return turn
				}
			}
			refusal.WriteString(cmp.Or(choice.Delta.Refusal, choice.Message.Refusal))
			if choice.FinishReason != "" {
				finished, turn.stop = true, choice.FinishReason
			}
		}
	}
	turn.refusal = refusal.String()
	if turn.refusal == "" && turn.stop != "content_filter" && turn.stop != "length" && (scanner.Err() != nil || !finished) {
		turn.failure = "OpenRouter returned no complete text response."
		return turn
	}
	turn.reasoning = reasoningDetails.details
	if turn.stop != "length" && turn.stop != "content_filter" {
		turn.calls = calls.result()
	}
	return turn
}

// generateImage calls the Images API, which models served only there require.
func (p *openRouter) generateImage(ctx context.Context, req Request, key string, emit func(Event)) string {
	type reference struct {
		Type     string             `json:"type"`
		ImageURL openRouterImageURL `json:"image_url"`
	}
	payload := struct {
		Model      string      `json:"model"`
		Prompt     string      `json:"prompt"`
		N          int         `json:"n"`
		Format     string      `json:"response_format"`
		References []reference `json:"input_references,omitempty"`
	}{Model: req.Model, Prompt: req.Prompt, N: 1, Format: "b64_json"}
	total := 0
	for _, file := range req.attachmentFiles {
		if file.Kind != "image" {
			continue
		}
		data, mime, err := file.Image()
		if err != nil {
			return "Could not read the attached image " + file.Name
		}
		if total += len(data); total > vault.MaxMediaBytes {
			return "OpenRouter image attachments exceed 16 MiB"
		}
		payload.References = append(payload.References, reference{Type: "image_url",
			ImageURL: openRouterImageURL{URL: "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)}})
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "Could not prepare the OpenRouter request"
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/images", bytes.NewReader(body))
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
	if resp.StatusCode != http.StatusOK {
		return openRouterStatus(resp, key, false)
	}
	var result struct {
		Data []struct {
			B64JSON   string `json:"b64_json"`
			MediaType string `json:"media_type"`
		} `json:"data"`
		Error json.RawMessage `json:"error"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 24<<20)).Decode(&result) != nil {
		return "OpenRouter did not return a usable image response."
	}
	if hasOpenRouterError(result.Error) {
		return openRouterError("OpenRouter could not generate the image.", result.Error, key)
	}
	for _, image := range result.Data {
		encoded, ext := openRouterImageData("data:" + image.MediaType + ";base64," + image.B64JSON)
		if ext != "" {
			return saveGeneratedImage(ctx, req, encoded, ext, key, emit)
		}
	}
	return "OpenRouter returned no supported image within 16 MiB."
}

func hasOpenRouterError(raw json.RawMessage) bool { return len(raw) != 0 && string(raw) != "null" }

var imageSlugSeparator = regexp.MustCompile(`[^a-z0-9]+`)
var escapeImageCaption = strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]")

func receiveOpenRouterImage(ctx context.Context, body io.Reader, req Request, key string, emit func(Event)) string {
	const limit = 24 << 20
	var completion openRouterCompletion
	if json.NewDecoder(io.LimitReader(body, limit)).Decode(&completion) != nil {
		return "OpenRouter did not return a usable image response."
	}
	if hasOpenRouterError(completion.Error) {
		return openRouterError("OpenRouter could not generate the image.", completion.Error, key)
	}
	for _, choice := range completion.Choices {
		if hasOpenRouterError(choice.Error) {
			return openRouterError("OpenRouter could not generate the image.", choice.Error, key)
		}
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
	if ctx.Err() != nil {
		return "Image generation timed out."
	}
	_, markdown, err := storeImage(ctx, req.SaveImage, TextRedactor(secret)(req.Prompt), encoded, ext)
	if err != nil {
		return "Could not save the generated image to the active vault."
	}
	emit(Event{Kind: "response", Text: markdown})
	return ""
}

// storeImage writes a generated image to the vault and returns its asset path
// and the Markdown that embeds it.
func storeImage(ctx context.Context, write generatedImageWriter, description, encoded, ext string) (string, string, error) {
	caption := bounded(strings.Join(strings.Fields(description), " "), 512)
	slug := strings.Trim(bounded(imageSlugSeparator.ReplaceAllString(strings.ToLower(caption), "-"), 48), "-")
	filename := "ai-" + cmp.Or(slug, "image") + "-" + uuid.NewString()[:12] + ext
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	path, err := write(ctx, filename, encoded)
	if err != nil {
		return "", "", err
	}
	href := (&url.URL{Path: path}).EscapedPath()
	return path, "![" + escapeImageCaption.Replace(caption) + "](" + href + ")", nil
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

type openRouterReasoning struct {
	Effort string `json:"effort"`
}
