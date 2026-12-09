package benchmark

import "context"

// PromptRequest is one turn for one model.
type PromptRequest struct {
	Harness, Model, Effort string
	System, Prompt         string
	// ImageName and ImageBase64 attach an image to the turn, for OCR.
	ImageName, ImageBase64 string
	// Dir is the empty folder a CLI runs in.
	Dir string
}

// PromptResponse is the model's reply.
type PromptResponse struct{ Text string }

// PromptExecutor reaches the AI providers.
type PromptExecutor interface {
	RunPrompt(ctx context.Context, req PromptRequest) (PromptResponse, error)
	ListHarnesses() []HarnessInfo
	ListModels(ctx context.Context, harness string) []ModelInfo
}
