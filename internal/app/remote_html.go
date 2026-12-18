package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/url"
	"strings"
	"time"

	"edzet/internal/docmodel"
	"edzet/internal/model"
	"edzet/internal/vault"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"golang.org/x/net/html"
)

// RenderRemoteHTML renders the authorized saved body in flow mode. Only the
// built-in stylesheet is trusted. Design CSS and plugin output stay on desktop.
func (w *Workspace) RenderRemoteHTML(ctx context.Context, path string, d model.Document) (string, error) {
	return w.RenderRemoteHTMLWithBudget(ctx, path, d, 1<<20, 512<<10)
}

// RenderRemoteHTMLWithBudget renders flow-mode HTML with configurable pre-wire
// output and image byte budgets (e.g. larger when the peer supports gzip).
func (w *Workspace) RenderRemoteHTMLWithBudget(ctx context.Context, path string, d model.Document, maxMarkup, maxImages int) (string, error) {
	w.vaultMu.Lock()
	if w.opened != path || w.activeProject != d.ProjectID {
		w.vaultMu.Unlock()
		return "", &model.Error{Code: model.ErrUnavailable, Message: "Project changed"}
	}
	disk, err := w.openMediaVault()
	w.vaultMu.Unlock()
	if err != nil {
		return "", err
	}
	defer disk.Close()
	layout, _ := docmodel.ParseLayout(d.Layout)
	doc := docmodel.Parse(d.Body, layout, docmodel.Options{Direction: string(d.Direction)})
	fragment, _ := docmodel.HTML(docmodel.Resolve(doc, docmodel.ResolveBase{}), docmodel.HTMLOptions{Title: d.Title, Date: time.Now().Format("2006-01-02"), NoMath: true})
	return remoteHTMLBudget(ctx, disk, fragment, maxMarkup, maxImages)
}

const readerHead = `<!doctype html><html><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'">
<meta name="viewport" content="width=device-width, initial-scale=1">
<style>`
const readerBody = `
body{margin:0;padding:20px;background:white}
.ez-doc{font:17px/1.65 sans-serif;overflow-wrap:anywhere;max-width:44rem;margin:auto}
.ez-doc figure{margin-inline:0}
.ez-doc pre{overflow-wrap:anywhere}
.ez-doc .ez-image-missing{font-style:italic;color:#666}
</style></head><body dir="auto">`

// Rebuild from display elements only. In particular never forward URLs,
// comments, style attributes, field metadata, or document-supplied data URIs.
func remoteHTML(ctx context.Context, disk *vault.Disk, fragment string) (string, error) {
	return remoteHTMLBudget(ctx, disk, fragment, 1<<20, 512<<10)
}

func remoteHTMLBudget(ctx context.Context, disk *vault.Disk, fragment string, maxMarkup, maxImages int) (string, error) {
	var out strings.Builder
	out.WriteString(readerHead + docmodel.DocumentCSS() + readerBody)
	assets := readerAssets{disk: disk, remaining: maxImages, attempts: 24, pixels: 24 << 20}
	z := html.NewTokenizer(strings.NewReader(fragment))
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if out.Len() > maxMarkup {
			return "", nil // Empty markup signals that the response cannot fit the wire limit.
		}
		switch z.Next() {
		case html.ErrorToken:
			if z.Err() != io.EOF {
				return "", z.Err()
			}
			out.WriteString("</body></html>")
			return out.String(), nil
		case html.TextToken:
			out.WriteString(html.EscapeString(string(z.Text())))
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			t := z.Token()
			switch t.Data {
			case "div", "span", "p", "h1", "h2", "h3", "h4", "h5", "h6",
				"br", "hr", "blockquote", "pre", "code", "em", "strong", "s", "mark", "sup", "sub", "ul", "ol", "li",
				"section", "aside", "nav", "figure", "figcaption",
				"table", "caption", "thead", "tbody", "tfoot", "tr", "td", "th":
				attrs := t.Attr[:0]
				for _, a := range t.Attr {
					switch a.Key {
					case "dir", "class", "colspan", "rowspan":
						attrs = append(attrs, a)
					}
				}
				t.Attr = attrs
				out.WriteString(t.String())
			case "img":
				var src, alt string
				for _, a := range t.Attr {
					switch a.Key {
					case "src":
						src = a.Val
					case "alt":
						alt = a.Val
					}
				}
				if uri := assets.image(src); uri != "" {
					out.WriteString(`<img class="ez-img" src="` + uri + `" alt="` + html.EscapeString(alt) + `">`)
				} else {
					if alt == "" {
						alt = "Image unavailable"
					}
					out.WriteString(`<span class="ez-image-missing">` + html.EscapeString(alt) + `</span>`)
				}
			}
		}
	}
}

type readerAssets struct {
	disk                        *vault.Disk
	remaining, attempts, pixels int
}

// Decode a bounded raster and encode just its pixels, discarding metadata,
// trailing bytes and animation. Charge every occurrence against the wire cap.
func (r *readerAssets) image(src string) string {
	name, err := url.PathUnescape(strings.TrimPrefix(src, "./"))
	if err != nil || r.remaining <= 0 || r.attempts <= 0 {
		return ""
	}
	if _, err = vault.MediaName(name); err != nil {
		return ""
	}
	r.attempts--
	f, media, err := r.disk.OpenMedia(name)
	if err != nil {
		return ""
	}
	defer f.Close()
	if media.Kind != "image" || media.MIME == "image/svg+xml" {
		return ""
	}
	const limit = 4 << 20
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return ""
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || "image/"+format != media.MIME || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > r.pixels/cfg.Height {
		return ""
	}
	r.pixels -= cfg.Width * cfg.Height
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return ""
	}
	if side := max(cfg.Width, cfg.Height); side > 1024 {
		thumb := image.NewRGBA(image.Rect(0, 0, max(1, cfg.Width*1024/side), max(1, cfg.Height*1024/side)))
		draw.ApproxBiLinear.Scale(thumb, thumb.Bounds(), img, img.Bounds(), draw.Src, nil)
		img = thumb
	}
	var buf bytes.Buffer
	mime := "image/png"
	if format == "jpeg" {
		mime = "image/jpeg"
		err = jpeg.Encode(&buf, img, nil)
	} else {
		err = png.Encode(&buf, img)
	}
	if err != nil || base64.StdEncoding.EncodedLen(buf.Len()) > r.remaining {
		return ""
	}
	encoded := base64.StdEncoding.EncodeToString(buf.Bytes())
	r.remaining -= len(encoded)
	return "data:" + mime + ";base64," + encoded
}
