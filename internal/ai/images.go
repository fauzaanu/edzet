package ai

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"edzet/internal/vault"

	"github.com/google/uuid"
)

// generatedImageWriter saves one generated image into the vault and returns
// its asset path.
type generatedImageWriter func(ctx context.Context, filename, encoded string) (string, error)

var imageSlugSeparator = regexp.MustCompile(`[^a-z0-9]+`)
var escapeImageCaption = strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]")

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

// imageDataURL checks a base64 data URL of a PNG, JPEG or WebP image and
// returns its payload and file extension, or two empty strings.
func imageDataURL(dataURL string) (string, string) {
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

// ImageOptions are optional for existing inline and provider requests.
// A nil seed leaves sampling to the model. A zero seed is explicit.
type ImageOptions struct {
	AspectRatio string `json:"aspectRatio,omitempty"`
	ImageSize   string `json:"imageSize,omitempty"`
	Quality     string `json:"quality,omitempty"`
	Background  string `json:"background,omitempty"`
	Count       int    `json:"count,omitempty"`
	Seed        *int64 `json:"seed,omitempty"`
	EditMode    string `json:"editMode,omitempty"`
}

func (o ImageOptions) Valid() bool {
	return slices.Contains([]string{"", "1:1", "4:5", "3:4", "2:3", "16:9", "9:16", "4:3", "3:2", "21:9", "5:4"}, o.AspectRatio) &&
		slices.Contains([]string{"", "1K", "2K", "4K", "8K"}, o.ImageSize) &&
		slices.Contains([]string{"", "low", "medium", "high", "auto"}, o.Quality) &&
		slices.Contains([]string{"", "transparent", "opaque", "auto"}, o.Background) &&
		slices.Contains([]string{"", "edit", "inpaint", "relight", "remove_bg", "extract_layer", "style_transfer", "upscale", "decompose"}, o.EditMode) &&
		o.Count >= 0 && o.Count <= 4 && (o.Seed == nil || *o.Seed >= 0 && *o.Seed <= 1<<32-1)
}

type GeneratedImage struct {
	MIME string `json:"mime"`
	Data string `json:"data"`
}

func (i GeneratedImage) Extension() string {
	_, ext := imageDataURL("data:" + i.MIME + ";base64," + i.Data)
	return ext
}
