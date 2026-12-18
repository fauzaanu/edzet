package export

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"

	"edzet/internal/docmodel"

	"golang.org/x/image/webp"
)

type docxMediaFile struct {
	name        string // media/imageN.ext
	ext         string
	contentType string
	data        []byte
	width       int // pixels
	height      int
}

// docxMediaShared caches decoded/converted image bytes and dimensions across
// records in a mail-merge DOCX ZIP batch so shared logos are read and
// converted once instead of N times.
type docxMediaShared struct {
	mu      sync.RWMutex
	entries map[string]docxMediaFile
}

func newDocxMediaShared() *docxMediaShared {
	return &docxMediaShared{entries: make(map[string]docxMediaFile)}
}

// docxMedia embeds vault images into word/media, each file once, within
// the 64 MiB budget.
type docxMedia struct {
	d         Document
	files     []*docxMediaFile
	byName    map[string]*docxMediaFile
	failed    map[string]bool
	remaining int
	shared    *docxMediaShared
}

func newDocxMedia(d Document) *docxMedia {
	return &docxMedia{d: d, byName: map[string]*docxMediaFile{}, failed: map[string]bool{}, remaining: maxDOCXMedia}
}

func newDocxMediaWithShared(d Document, shared *docxMediaShared) *docxMedia {
	m := newDocxMedia(d)
	m.shared = shared
	return m
}

// load reads a vault image. SVG, video, audio and animated WebP are not
// embedded; WebP is converted to PNG, which Word reads everywhere.
func (m *docxMedia) load(src string) (*docxMediaFile, string) {
	if f, ok := m.byName[src]; ok {
		return f, ""
	}
	if m.failed[src] {
		return nil, ""
	}
	fail := func(reason string) (*docxMediaFile, string) {
		m.failed[src] = true
		return nil, reason
	}
	if m.shared != nil {
		m.shared.mu.RLock()
		cached, ok := m.shared.entries[src]
		m.shared.mu.RUnlock()
		if ok {
			if len(cached.data) > m.remaining {
				return fail(path.Base(src) + " exceeds the 64 MiB image budget of a DOCX export")
			}
			m.remaining -= len(cached.data)
			f := &docxMediaFile{
				name:        "media/image" + strconv.Itoa(len(m.files)+1) + "." + cached.ext,
				ext:         cached.ext,
				contentType: cached.contentType,
				data:        cached.data,
				width:       cached.width,
				height:      cached.height,
			}
			m.files = append(m.files, f)
			m.byName[src] = f
			return f, ""
		}
	}
	if !docmodel.SafeImagePath(unescapePath(src)) {
		return fail(path.Base(src) + " is not a vault path")
	}
	if m.d.Media == nil {
		return fail("no vault is open, so " + path.Base(src) + " could not be embedded")
	}
	name := strings.TrimPrefix(unescapePath(src), "./")
	file, media, err := m.d.Media.OpenMedia(name)
	if err != nil {
		return fail(path.Base(src) + " was not found in the vault")
	}
	defer file.Close()
	if media.Kind != "image" || media.MIME == "image/svg+xml" {
		return fail(path.Base(src) + " is not a PNG, JPEG, GIF or WebP image")
	}
	var data []byte
	if info, statErr := file.Stat(); statErr == nil && info.Size() >= 0 {
		if info.Size() > int64(m.remaining) {
			return fail(path.Base(src) + " exceeds the 64 MiB image budget of a DOCX export")
		}
		buf := bytes.NewBuffer(make([]byte, 0, info.Size()))
		if _, err := io.Copy(buf, io.LimitReader(file, int64(m.remaining)+1)); err != nil || buf.Len() > m.remaining {
			return fail(path.Base(src) + " exceeds the 64 MiB image budget of a DOCX export")
		}
		data = buf.Bytes()
	} else {
		data, err = io.ReadAll(io.LimitReader(file, int64(m.remaining)+1))
		if err != nil || len(data) > m.remaining {
			return fail(path.Base(src) + " exceeds the 64 MiB image budget of a DOCX export")
		}
	}
	detected := http.DetectContentType(data)
	f := &docxMediaFile{}
	var width, height int
	switch detected {
	case "image/png":
		f.ext, f.contentType = "png", "image/png"
	case "image/jpeg":
		f.ext, f.contentType = "jpeg", "image/jpeg"
	case "image/gif":
		f.ext, f.contentType = "gif", "image/gif"
	case "image/webp":
		if bytes.Contains(data[:min(len(data), 64)], []byte("ANIM")) || bytes.Contains(data, []byte("ANMF")) {
			return fail(path.Base(src) + " is an animated WebP, which Word cannot show")
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			return fail(path.Base(src) + " could not be decoded")
		}
		if int64(cfg.Width)*int64(cfg.Height) > 64_000_000 {
			return fail(path.Base(src) + " exceeds the maximum image pixel dimensions")
		}
		img, err := webp.Decode(bytes.NewReader(data))
		if err != nil {
			return fail(path.Base(src) + " could not be decoded")
		}
		bounds := img.Bounds()
		width, height = bounds.Dx(), bounds.Dy()
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return fail(path.Base(src) + " could not be converted to PNG")
		}
		data = buf.Bytes()
		if len(data) > m.remaining {
			return fail(path.Base(src) + " exceeds the 64 MiB image budget of a DOCX export")
		}
		f.ext, f.contentType = "png", "image/png"
	default:
		return fail(path.Base(src) + " is not a PNG, JPEG, GIF or WebP image")
	}
	if width <= 0 || height <= 0 {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			return fail(path.Base(src) + " could not be decoded")
		}
		width, height = cfg.Width, cfg.Height
	}
	m.remaining -= len(data)
	f.data, f.width, f.height = data, width, height
	f.name = "media/image" + strconv.Itoa(len(m.files)+1) + "." + f.ext
	m.files = append(m.files, f)
	m.byName[src] = f
	if m.shared != nil {
		m.shared.mu.Lock()
		m.shared.entries[src] = docxMediaFile{
			ext:         f.ext,
			contentType: f.contentType,
			data:        f.data,
			width:       f.width,
			height:      f.height,
		}
		m.shared.mu.Unlock()
	}
	return f, ""
}

const emuPerTwip = 635

// drawing returns a w:drawing for an image: inline, anchored with square
// wrap (wrap=start|end) or anchored behind the text (mode "behind", for
// watermarks). The size comes from the width or height attribute, else
// the intrinsic size at 96 dpi, clamped to the text width, keeping the
// aspect ratio.
func (w *docxWriter) drawing(src, alt string, attrs docmodel.Props, textWidth int, mode string) (string, bool) {
	f, reason := w.media.load(src)
	if f == nil {
		if reason != "" {
			w.warn(docmodel.WarnMissingMedia, reason)
		}
		return "", false
	}
	rid := w.cur.add("image", f.name, false)
	widthTw := f.width * 15 // 96 dpi: 1 px = 15 twips
	heightTw := f.height * 15
	if v, ok := twipsOf(attrs["width"], textWidth, 240); ok && v > 0 {
		heightTw = heightTw * v / max(widthTw, 1)
		widthTw = v
	} else if v, ok := twipsOf(attrs["height"], textWidth, 240); ok && v > 0 {
		widthTw = widthTw * v / max(heightTw, 1)
		heightTw = v
	}
	if widthTw > textWidth && textWidth > 0 {
		heightTw = heightTw * textWidth / widthTw
		widthTw = textWidth
	}
	cx, cy := int64(widthTw)*emuPerTwip, int64(max(heightTw, 1))*emuPerTwip
	w.docPr++
	id := w.docPr
	name := xs(path.Base(src))
	graphic := fmt.Sprintf(`<wp:docPr id="%d" name="Picture %d" descr="%s"/>`+
		`<wp:cNvGraphicFramePr><a:graphicFrameLocks noChangeAspect="1"/></wp:cNvGraphicFramePr>`+
		`<a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic>`+
		`<pic:nvPicPr><pic:cNvPr id="%d" name="%s"/><pic:cNvPicPr/></pic:nvPicPr>`+
		`<pic:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill>`+
		`<pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr>`+
		`</pic:pic></a:graphicData></a:graphic>`, id, id, xs(alt), id, name, rid, cx, cy)
	extent := fmt.Sprintf(`<wp:extent cx="%d" cy="%d"/><wp:effectExtent l="0" t="0" r="0" b="0"/>`, cx, cy)
	switch mode {
	case "", "inline":
		return `<w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0">` + extent + graphic + `</wp:inline></w:drawing>`, true
	case "behind":
		return `<w:drawing><wp:anchor distT="0" distB="0" distL="0" distR="0" simplePos="0" relativeHeight="1" behindDoc="1" locked="0" layoutInCell="1" allowOverlap="1">` +
			`<wp:simplePos x="0" y="0"/><wp:positionH relativeFrom="margin"><wp:align>center</wp:align></wp:positionH>` +
			`<wp:positionV relativeFrom="margin"><wp:align>center</wp:align></wp:positionV>` + extent + `<wp:wrapNone/>` + graphic + `</wp:anchor></w:drawing>`, true
	default: // "left" or "right": square wrap
		return `<w:drawing><wp:anchor distT="0" distB="0" distL="114300" distR="114300" simplePos="0" relativeHeight="2" behindDoc="0" locked="0" layoutInCell="1" allowOverlap="1">` +
			`<wp:simplePos x="0" y="0"/><wp:positionH relativeFrom="column"><wp:align>` + mode + `</wp:align></wp:positionH>` +
			`<wp:positionV relativeFrom="paragraph"><wp:posOffset>0</wp:posOffset></wp:positionV>` + extent +
			`<wp:wrapSquare wrapText="bothSides"/>` + graphic + `</wp:anchor></w:drawing>`, true
	}
}

func (w *docxWriter) imageBlock(b *docmodel.Block, ctx blockCtx) {
	img := b.Image
	if img == nil {
		return
	}
	p := w.res.Block(b)
	direct := diffProps(p, w.baseProps(""))
	rtl := b.Dir == "rtl"
	mode := ""
	switch wrap, _ := p["wrap"].(string); wrap {
	case "start":
		mode = map[bool]string{false: "left", true: "right"}[rtl]
	case "end":
		mode = map[bool]string{false: "right", true: "left"}[rtl]
	case "left", "right":
		mode = wrap
	}
	marks := w.takeMarks(b)
	var captionMarks []string
	if len(img.Caption) > 0 {
		// The caption holds the bookmark, so a REF field reads "Figure 1: ...".
		captionMarks, marks = marks, nil
	}
	drawing, ok := "", false
	if docmodel.SafeImagePath(img.Src) {
		drawing, ok = w.drawing(img.Src, img.Alt, p, ctx.width, mode)
	} else {
		w.warn(docmodel.WarnUnsafeImage, "image source "+img.Src+" is not a vault path")
	}
	e := newElems(pPrOrder)
	if len(img.Caption) > 0 {
		e.set("w:keepNext", `<w:keepNext/>`)
	}
	if rtl {
		e.set("w:bidi", `<w:bidi/>`)
	}
	var spacing []string
	if v, ok := twips(direct["spaceBefore"]); ok {
		spacing = append(spacing, fmt.Sprintf(`w:before="%d"`, v))
	}
	if v, ok := twips(direct["spaceAfter"]); ok {
		spacing = append(spacing, fmt.Sprintf(`w:after="%d"`, v))
	}
	if len(spacing) > 0 {
		e.set("w:spacing", `<w:spacing `+strings.Join(spacing, " ")+`/>`)
	}
	if align, ok := p["align"].(string); ok {
		if jc := wordJC(align, rtl); jc != "" {
			e.set("w:jc", `<w:jc w:val="`+jc+`"/>`)
		}
	}
	w.out.WriteString(`<w:p>` + e.wrap("w:pPr", false))
	ids := w.openMarks(marks)
	if ok {
		w.out.WriteString(`<w:r>` + drawing + `</w:r>`)
	} else {
		c := inlineCtx{b: b, base: w.baseProps(""), rtl: rtl}
		w.textRuns("["+w.imageText(img.Src, img.Alt)+"]", docmodel.Props{}, c.base, c)
	}
	w.closeMarks(ids)
	w.out.WriteString(`</w:p>`)
	if len(img.Caption) > 0 {
		w.caption("figure", b.Number, img.Caption, b, ctx, captionMarks)
	}
}

// imageText is the text written in place of an image Word cannot show: its
// caption and file name, or only the alt text for a path outside the vault.
func (w *docxWriter) imageText(src, alt string) string {
	if !docmodel.SafeImagePath(src) || !docmodel.SafeImagePath(unescapePath(src)) {
		if alt == "" {
			return "image"
		}
		return alt
	}
	return mediaCaption(src, alt)
}

// unescapePath decodes percent escapes in a Markdown image path, so
// "my%20photo.png" names the file and "%2e%2e/x.png" is seen as traversal.
func unescapePath(src string) string {
	if decoded, err := url.PathUnescape(src); err == nil {
		return decoded
	}
	return src
}
