package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"strconv"
	"strings"

	"edzet/internal/app"
	"edzet/internal/design"
	"edzet/internal/model"
	"edzet/internal/vault"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

type mediaInspection struct {
	Path        string  `json:"path"`
	MIMEType    string  `json:"mimeType"`
	Bytes       int64   `json:"bytes"`
	Width       int     `json:"width,omitempty"`
	Height      int     `json:"height,omitempty"`
	AspectRatio float64 `json:"aspectRatio,omitempty"`
	Summary     string  `json:"summary,omitempty"`
}

func imageResult(summary any, data []byte, mime string) *sdk.CallToolResult {
	text, _ := json.Marshal(summary)
	result := &sdk.CallToolResult{StructuredContent: summary}
	if len(data) > 0 {
		result.Content = append(result.Content, &sdk.ImageContent{Data: data, MIMEType: mime})
	}
	result.Content = append(result.Content, &sdk.TextContent{Text: string(text)})
	return result
}

func mediaInvalid(msg string) error { return &model.Error{Code: model.ErrValidation, Message: msg} }

func inspectMedia(ctx context.Context, w *app.Workspace, project, path string) (*sdk.CallToolResult, mediaInspection, error) {
	var out mediaInspection
	if _, err := vault.MediaName(path); err != nil {
		return nil, out, mediaInvalid("Choose a file directly under assets/")
	}
	folder, err := w.SidebarFolder(ctx, project)
	if err != nil {
		return nil, out, err
	}
	disk, err := vault.Open(folder.Path)
	if err != nil {
		return nil, out, err
	}
	defer disk.Close()
	f, info, media, err := disk.OpenMediaWithInfo(path)
	if err != nil {
		return nil, out, mediaInvalid("Cannot open the vault asset")
	}
	defer f.Close()
	out = mediaInspection{Path: path, MIMEType: media.MIME, Bytes: info.Size()}
	if media.Kind != "image" {
		return imageResult(out, nil, ""), out, nil
	}
	if out.Bytes > 64<<20 {
		return nil, out, mediaInvalid("Image exceeds 64 MiB")
	}
	data, err := io.ReadAll(io.LimitReader(f, 64<<20+1))
	if err != nil || len(data) > 64<<20 {
		return nil, out, mediaInvalid("Cannot read the vault image")
	}
	if media.MIME == "image/svg+xml" {
		width, height, ok := svgSize(data)
		if !ok {
			return nil, out, mediaInvalid("Invalid SVG image")
		}
		out.Width, out.Height = width, height
		if width > 0 && height > 0 {
			out.AspectRatio = float64(width) / float64(height)
		} else {
			width, height = 800, 600
		}
		width, height = thumbnailSize(width, height)
		scene := design.NewScene("custom", float64(width), float64(height))
		scene.Layers = []design.Layer{{ID: "preview", Kind: "image", Src: path, Visible: true, Opacity: 1, Width: float64(width), Height: float64(height), Fit: "contain", FocalX: .5, FocalY: .5}}
		png, err := w.PreviewDesign(ctx, app.DesignDocument{ProjectID: project, Scene: scene}, false)
		if err != nil {
			out.Summary = "SVG vector image. Raster preview unavailable."
		}
		return imageResult(out, png, "image/png"), out, nil
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 48000000/cfg.Height || "image/"+format != media.MIME {
		return nil, out, mediaInvalid("Invalid image, mismatched extension or more than 48 megapixels")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, out, mediaInvalid("Invalid raster image")
	}
	out.Width, out.Height = cfg.Width, cfg.Height
	out.AspectRatio = float64(cfg.Width) / float64(cfg.Height)
	mime := media.MIME
	// Provider image messages accept PNG and JPEG. Use the first frame for GIF.
	if len(data) > 2<<20 || max(cfg.Width, cfg.Height) > 1280 || format != "jpeg" && format != "png" {
		width, height := thumbnailSize(cfg.Width, cfg.Height)
		thumb := image.NewRGBA(image.Rect(0, 0, width, height))
		draw.Draw(thumb, thumb.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
		draw.ApproxBiLinear.Scale(thumb, thumb.Bounds(), src, src.Bounds(), draw.Over, nil)
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, thumb, &jpeg.Options{Quality: 85}); err != nil {
			return nil, out, err
		}
		data, mime = buf.Bytes(), "image/jpeg"
	}
	return imageResult(out, data, mime), out, nil
}

func thumbnailSize(w, h int) (int, int) {
	s := min(1., 1280/float64(max(w, h)))
	return max(1, int(math.Round(s*float64(w)))), max(1, int(math.Round(s*float64(h))))
}

// Only inspect the root dimensions. Never copy SVG text, links or markup into
// the agent response. The renderer decodes the file in an image context.
func svgSize(data []byte) (int, int, bool) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	for {
		token, err := decoder.Token()
		if err != nil {
			return 0, 0, false
		}
		el, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		if el.Name.Local != "svg" {
			return 0, 0, false
		}
		dimension := func(s string) int {
			n, err := strconv.ParseFloat(strings.TrimSuffix(s, "px"), 64)
			if err != nil || !(n > 0 && n <= 1e7) {
				return 0
			}
			return max(1, int(math.Round(n)))
		}
		var w, h, vw, vh int
		for _, attr := range el.Attr {
			switch attr.Name.Local {
			case "width":
				w = dimension(attr.Value)
			case "height":
				h = dimension(attr.Value)
			case "viewBox":
				fields := strings.Fields(strings.ReplaceAll(attr.Value, ",", " "))
				if len(fields) == 4 {
					vw, vh = dimension(fields[2]), dimension(fields[3])
				}
			}
		}
		if w == 0 || h == 0 {
			return vw, vh, true
		}
		return w, h, true
	}
}
