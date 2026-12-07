package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"edzet/internal/vault"
)

// Edzet saves each image Codex's native tool generates into the vault and
// steers the turn with the asset path, so the model can place it.

const (
	codexImageHint = "Images: you can use your built-in image generation tool. Edzet saves every image into the vault and then " +
		"sends you its assets/ path. Link it with exactly that path instead of copying the file yourself."
	codexImageTool = "image_generation"
)

type codexImages struct {
	ctx   context.Context
	write generatedImageWriter
	// pending holds the Markdown of saved images by the ID of the turn/steer
	// request that has not yet been accepted.
	pending map[string]string
}

type codexImageItem struct {
	ID            string `json:"id"`
	Result        string `json:"result"`
	RevisedPrompt string `json:"revisedPrompt"`
	Failure       *struct {
		Type string `json:"type"`
	} `json:"failure"`
}

func (c *codexServer) imageActivity(id, status string, details map[string]string) {
	event := Event{Kind: "mcp", CallID: "image-" + bounded(id, 128), ToolName: codexImageTool, Status: status}
	if len(details) > 0 {
		data, _ := json.Marshal(details)
		event.Arguments = c.stream.redact(string(data))
	}
	c.stream.emit(event)
}

func (c *codexServer) imageStarted(id string) {
	c.stream.commentary()
	c.imageActivity(id, "Running", nil)
}

// imageCompleted saves one generated image and tells the model where it is.
func (c *codexServer) imageCompleted(params json.RawMessage) {
	var event struct {
		Item codexImageItem `json:"item"`
	}
	if json.Unmarshal(params, &event) != nil {
		return
	}
	item := event.Item
	path, markdown, problem := c.saveImage(item)
	note := "Edzet saved the generated image to the vault as " + path + ". Markdown to place it: " + markdown
	if problem != "" {
		c.imageActivity(item.ID, "Failed", map[string]string{"error": problem})
		note = "Edzet did not save that image: " + problem + " Do not link it; tell the user."
	} else {
		c.imageActivity(item.ID, "Done", map[string]string{"path": path})
	}
	c.sequence++
	id := strconv.Itoa(c.sequence)
	raw, err := json.Marshal(map[string]any{"threadId": c.thread, "expectedTurnId": c.turn,
		"input": []map[string]string{{"type": "text", "text": note}}})
	if markdown != "" {
		c.images.pending[id] = markdown
	}
	if err == nil {
		// The reply is matched in acknowledge; a lost one only repeats the
		// image in the chat reply.
		_ = c.send(codexMessage{ID: json.RawMessage(id), Method: "turn/steer", Params: raw})
	}
}

func (c *codexServer) saveImage(item codexImageItem) (string, string, string) {
	if item.Failure != nil {
		if item.Failure.Type == "usageLimitExceeded" {
			return "", "", "the Codex image generation limit is reached."
		}
		return "", "", "Codex reported that generation failed."
	}
	if item.Result == "" || len(item.Result) > base64.StdEncoding.EncodedLen(vault.MaxMediaBytes) {
		return "", "", "Codex returned no image within 16 MiB."
	}
	data, err := base64.StdEncoding.DecodeString(item.Result)
	if err != nil {
		return "", "", "Codex returned invalid image data."
	}
	encoded, ext := openRouterImageData("data:" + http.DetectContentType(data) + ";base64," + item.Result)
	if encoded == "" {
		return "", "", "Codex returned an unsupported image."
	}
	path, markdown, err := storeImage(c.images.ctx, c.images.write, c.stream.redact(item.RevisedPrompt), encoded, ext)
	if err != nil {
		return "", "", "it could not be saved to the active vault."
	}
	return path, markdown, ""
}

func (c *codexServer) acknowledge(message codexMessage) {
	if c.images != nil && message.Error == nil {
		delete(c.images.pending, string(message.ID))
	}
}

// keepImages adds to the reply every saved image the model never learned of,
// so the user can still place it.
func (c *codexServer) keepImages() {
	if c.images == nil || len(c.images.pending) == 0 {
		return
	}
	var missed []string
	for id := 1; id <= c.sequence; id++ {
		if markdown, ok := c.images.pending[strconv.Itoa(id)]; ok {
			missed = append(missed, markdown)
		}
	}
	c.stream.updateReply(strings.TrimSpace(c.stream.reply+"\n\n"+strings.Join(missed, "\n\n")), "")
}
