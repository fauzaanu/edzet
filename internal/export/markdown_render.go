package export

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	markhtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// manuscriptMarkdown is the one Markdown engine. Its parser is stateless and
// shared by every export.
var manuscriptMarkdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(parser.WithInlineParsers(util.Prioritized(highlightParser{}, 500))),
	goldmark.WithRendererOptions(markhtml.WithHardWraps(),
		renderer.WithNodeRenderers(util.Prioritized(safeMarkdownHTML{}, 100))),
)

// newManuscriptRenderer builds only a renderer that embeds vault media for
// one export, with the same node renderers and options as manuscriptMarkdown.
// It leaves out the parser, which an export shares.
func newManuscriptRenderer(media *embeddedMedia) renderer.Renderer {
	return renderer.NewRenderer(
		renderer.WithNodeRenderers(
			util.Prioritized(markhtml.NewRenderer(), 1000),
			util.Prioritized(extension.NewTableHTMLRenderer(), 500),
			util.Prioritized(extension.NewStrikethroughHTMLRenderer(), 500),
			util.Prioritized(extension.NewTaskCheckBoxHTMLRenderer(), 500),
			util.Prioritized(safeMarkdownHTML{media: media}, 100)),
		markhtml.WithHardWraps())
}

func parseMarkdown(source []byte) ast.Node {
	return manuscriptMarkdown.Parser().Parse(text.NewReader(source))
}

func markdownHTML(render renderer.Renderer, body string) (template.HTML, error) {
	source := []byte(body)
	var out bytes.Buffer
	err := render.Render(&out, source, parseMarkdown(source))
	// Goldmark escapes text and the overrides below emit only escaped data and fixed tags.
	return template.HTML(out.String()), err
}

func safeLink(destination []byte, resolveReferences bool) string {
	url := string(util.URLEscape(destination, resolveReferences))
	lower := strings.ToLower(url)
	if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "mailto:") {
		return url
	}
	return ""
}

func autolinkURL(link *ast.AutoLink, source []byte) string {
	url := link.URL(source)
	if link.AutoLinkType == ast.AutoLinkEmail && !bytes.HasPrefix(bytes.ToLower(url), []byte("mailto:")) {
		url = append([]byte("mailto:"), url...)
	}
	return safeLink(url, false)
}

type safeMarkdownHTML struct{ media *embeddedMedia }

func (r safeMarkdownHTML) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindLink, renderMarkdownLink)
	reg.Register(ast.KindAutoLink, renderMarkdownAutoLink)
	reg.Register(ast.KindImage, r.renderMarkdownImage)
	reg.Register(ast.KindRawHTML, renderLiteralHTML)
	reg.Register(ast.KindHTMLBlock, renderLiteralHTML)
	reg.Register(ast.KindCodeBlock, renderMarkdownCode)
	reg.Register(ast.KindFencedCodeBlock, renderMarkdownCode)
	reg.Register(kindHighlight, renderMarkdownHighlight)
}

func renderMarkdownHighlight(w util.BufWriter, _ []byte, _ ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		w.WriteString("<mark>")
	} else {
		w.WriteString("</mark>")
	}
	return ast.WalkContinue, nil
}

func renderMarkdownLink(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	link := node.(*ast.Link)
	if url := safeLink(link.Destination, true); url != "" {
		if entering {
			fmt.Fprintf(w, `<a href="%s" target="_blank" rel="noopener noreferrer">`, util.EscapeHTML([]byte(url)))
		} else {
			w.WriteString("</a>")
		}
	}
	return ast.WalkContinue, nil
}

func renderMarkdownAutoLink(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		link := node.(*ast.AutoLink)
		label := util.EscapeHTML(link.Label(source))
		if url := autolinkURL(link, source); url != "" {
			fmt.Fprintf(w, `<a href="%s" target="_blank" rel="noopener noreferrer">%s</a>`, util.EscapeHTML([]byte(url)), label)
		} else {
			w.Write(label)
		}
	}
	return ast.WalkContinue, nil
}

func (r safeMarkdownHTML) renderMarkdownImage(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		label := node.Text(source)
		if r.media != nil {
			name, media := markdownMedia(node.(*ast.Image).Destination)
			if name != "" {
				if data := r.media.image(name, media); data != "" {
					fmt.Fprintf(w, `<img class="vault-image" src="%s" alt="%s">`, data, util.EscapeHTML(label))
				} else {
					fmt.Fprintf(w, `<span class="media-caption" dir="auto">%s</span>`, util.EscapeHTML([]byte(mediaCaption(name, string(label)))))
				}
				return ast.WalkSkipChildren, nil
			}
		}
		markhtml.NewWriter().Write(w, label)
		return ast.WalkSkipChildren, nil
	}
	return ast.WalkContinue, nil
}

func renderLiteralHTML(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		if node.Kind() == ast.KindHTMLBlock {
			w.WriteString(`<p class="literal-html">`)
		}
		w.Write(util.EscapeHTML(node.Text(source)))
		if node.Kind() == ast.KindHTMLBlock {
			w.WriteString("</p>\n")
		}
	}
	return ast.WalkContinue, nil
}

func renderMarkdownCode(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		w.WriteString(`<pre dir="ltr"><code>`)
		w.Write(util.EscapeHTML(node.Lines().Value(source)))
		w.WriteString("</code></pre>\n")
	}
	return ast.WalkContinue, nil
}
