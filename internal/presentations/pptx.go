package presentations

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"image"
	"image/png"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// MediaReader returns the bytes of a vault media file named by an element's
// src, such as "assets/photo.png". The export skips media it cannot read.
type MediaReader func(src string) ([]byte, error)

// emuPerUnit converts slide units (CSS pixels at 96 dpi) to EMU.
const emuPerUnit = 9525

// maxMedia bounds the media embedded in one PPTX.
const maxMedia = 64 << 20

const (
	nsA   = "http://schemas.openxmlformats.org/drawingml/2006/main"
	nsR   = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	nsP   = "http://schemas.openxmlformats.org/presentationml/2006/main"
	nsRel = "http://schemas.openxmlformats.org/package/2006/relationships"
	relNS = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"
	ctNS  = "application/vnd.openxmlformats-officedocument.presentationml."
)

var imageTypes = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".bmp": "image/bmp"}

// PPTXOptions configures optional PPTX export callbacks.
type PPTXOptions struct {
	RasterizeSVG func(svg []byte, w, h int) ([]byte, error)
}

// PPTX renders a deck as a native PowerPoint file: editable text boxes with
// right-to-left paragraphs for Thaana, shapes, tables, charts drawn from
// shapes, images from the vault and a notes page per slide.
func PPTX(title string, deck Deck, media MediaReader) ([]byte, error) {
	data, _, err := PPTXWithWarnings(title, deck, media, PPTXOptions{})
	return data, err
}

// PPTXWithWarnings renders a deck as PPTX and returns any fidelity warnings.
func PPTXWithWarnings(title string, deck Deck, media MediaReader, opts PPTXOptions) ([]byte, []string, error) {
	deck.Normalize()
	w := &pptxWriter{
		deck:         deck,
		media:        media,
		opts:         opts,
		rt:           ResolveTheme(deck.Settings.Theme),
		files:        map[string][]byte{},
		types:        map[string]string{},
		mediaCache:   map[string]string{},
		contentCache: map[mediaContentKey]string{},
	}
	data, err := w.write(title)
	return data, w.warnings, err
}

// ExportPPTX renders a deck reading media assets from assetsDir.
func ExportPPTX(deck Deck, assetsDir string) ([]byte, error) {
	data, _, err := ExportPPTXWithWarnings(deck, assetsDir, PPTXOptions{})
	return data, err
}

// ExportPPTXWithWarnings renders a deck reading media assets from assetsDir and returns fidelity warnings.
func ExportPPTXWithWarnings(deck Deck, assetsDir string, opts PPTXOptions) ([]byte, []string, error) {
	var reader MediaReader
	if assetsDir != "" {
		reader = func(src string) ([]byte, error) {
			if err := ValidateAssetPath(src); err != nil {
				return nil, err
			}
			relPath := strings.TrimPrefix(path.Clean(src), "assets/")
			return os.ReadFile(filepath.Join(assetsDir, filepath.FromSlash(relPath)))
		}
	}
	title := deck.Settings.Theme.Name
	if len(deck.Slides) > 0 {
		if t := SlideTitle(deck.Slides[0]); t != "" {
			title = t
		}
	}
	return PPTXWithWarnings(title, deck, reader, opts)
}

type mediaContentKey struct {
	hash [sha256.Size]byte
	ext  string
}

type pptxWriter struct {
	deck           Deck
	media          MediaReader
	opts           PPTXOptions
	rt             ResolvedTheme
	files          map[string][]byte
	order          []string
	types          map[string]string // part name -> content type override
	mediaCache     map[string]string // logical asset/svg/icon key -> "imageN.ext"
	contentCache   map[mediaContentKey]string
	svgSourceCache map[string][]byte // svg name -> raw bytes
	images         int
	budget         int
	warnings       []string
}

func (w *pptxWriter) warn(msg string) {
	w.warnings = append(w.warnings, msg)
}

func (w *pptxWriter) add(name, content string) { w.addBytes(name, []byte(content)) }

func (w *pptxWriter) addBytes(name string, data []byte) {
	if _, ok := w.files[name]; !ok {
		w.order = append(w.order, name)
	}
	w.files[name] = data
}

func esc(text string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(stripInvalidXML(text)))
	return b.String()
}

func stripInvalidXML(text string) string {
	return strings.Map(func(r rune) rune {
		if r == 0x9 || r == 0xA || r == 0xD || r >= 0x20 && r <= 0xD7FF || r >= 0xE000 && r <= 0xFFFD || r >= 0x10000 && r <= 0x10FFFF {
			return r
		}
		return -1
	}, text)
}

func emu(units float64) int64 { return int64(math.Round(units * emuPerUnit)) }

// color converts #rgb or #rrggbb to RRGGBB, falling back when invalid.
func color(value, fallback string) string {
	v := strings.TrimPrefix(strings.TrimSpace(value), "#")
	if len(v) == 3 {
		v = string([]byte{v[0], v[0], v[1], v[1], v[2], v[2]})
	}
	if len(v) == 6 {
		if _, err := strconv.ParseUint(v, 16, 32); err == nil {
			return strings.ToUpper(v)
		}
	}
	if fallback == "" {
		return ""
	}
	return color(fallback, "")
}

func rel(id, kind, target string) string {
	return `<Relationship Id="` + id + `" Type="` + relNS + kind + `" Target="` + esc(target) + `"/>`
}

func rels(items ...string) string {
	return xml.Header + `<Relationships xmlns="` + nsRel + `">` + strings.Join(items, "") + `</Relationships>`
}

func (w *pptxWriter) write(title string) ([]byte, error) {
	width, height := Dimensions(w.deck.Settings.Size)
	slides := w.deck.Slides
	w.add("_rels/.rels", rels(
		rel("rId1", "officeDocument", "ppt/presentation.xml"),
		`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/>`,
		rel("rId3", "extended-properties", "docProps/app.xml")))
	now := time.Now().UTC().Format(time.RFC3339)
	w.add("docProps/core.xml", xml.Header+`<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"><dc:title>`+esc(title)+`</dc:title><dc:creator>Edzet</dc:creator><dcterms:created xsi:type="dcterms:W3CDTF">`+now+`</dcterms:created><dcterms:modified xsi:type="dcterms:W3CDTF">`+now+`</dcterms:modified></cp:coreProperties>`)
	w.add("docProps/app.xml", xml.Header+`<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties"><Application>Edzet</Application><Slides>`+strconv.Itoa(len(slides))+`</Slides></Properties>`)

	var ids, presRels strings.Builder
	presRels.WriteString(rel("rId1", "slideMaster", "slideMasters/slideMaster1.xml") + rel("rId2", "theme", "theme/theme1.xml") +
		rel("rId3", "presProps", "presProps.xml") + rel("rId4", "viewProps", "viewProps.xml") +
		rel("rId5", "tableStyles", "tableStyles.xml") + rel("rId6", "notesMaster", "notesMasters/notesMaster1.xml"))
	for i := range slides {
		id := fmt.Sprintf("rId%d", 10+i)
		ids.WriteString(fmt.Sprintf(`<p:sldId id="%d" r:id="%s"/>`, 256+i, id))
		presRels.WriteString(rel(id, "slide", fmt.Sprintf("slides/slide%d.xml", i+1)))
	}
	sldIDs := ""
	if len(slides) > 0 {
		sldIDs = "<p:sldIdLst>" + ids.String() + "</p:sldIdLst>"
	}
	w.add("ppt/presentation.xml", xml.Header+`<p:presentation xmlns:a="`+nsA+`" xmlns:r="`+nsR+`" xmlns:p="`+nsP+`" saveSubsetFonts="1">`+
		`<p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="rId1"/></p:sldMasterIdLst>`+
		`<p:notesMasterIdLst><p:notesMasterId r:id="rId6"/></p:notesMasterIdLst>`+sldIDs+
		fmt.Sprintf(`<p:sldSz cx="%d" cy="%d"/><p:notesSz cx="6858000" cy="9144000"/>`, emu(width), emu(height))+
		`<p:defaultTextStyle><a:defPPr><a:defRPr lang="en-US"/></a:defPPr></p:defaultTextStyle>`+w.sectionsXML()+`</p:presentation>`)
	w.add("ppt/_rels/presentation.xml.rels", rels(presRels.String()))
	w.add("ppt/presProps.xml", xml.Header+`<p:presentationPr xmlns:a="`+nsA+`" xmlns:r="`+nsR+`" xmlns:p="`+nsP+`"/>`)
	w.add("ppt/viewProps.xml", xml.Header+`<p:viewPr xmlns:a="`+nsA+`" xmlns:r="`+nsR+`" xmlns:p="`+nsP+`"><p:normalViewPr><p:restoredLeft sz="15620"/><p:restoredTop sz="94660"/></p:normalViewPr><p:gridSpacing cx="76200" cy="76200"/></p:viewPr>`)
	w.add("ppt/tableStyles.xml", xml.Header+`<a:tblStyleLst xmlns:a="`+nsA+`" def="{5C22544A-7EE6-4342-B048-85BDC9FD1C3A}"/>`)
	w.add("ppt/theme/theme1.xml", w.theme("Edzet"))
	w.add("ppt/theme/theme2.xml", w.theme("Edzet Notes"))

	emptyTree := `<p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>`
	clrMap := `<p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"/>`
	w.add("ppt/slideMasters/slideMaster1.xml", xml.Header+`<p:sldMaster xmlns:a="`+nsA+`" xmlns:r="`+nsR+`" xmlns:p="`+nsP+`"><p:cSld>`+
		w.background(w.deck.Settings.Theme.Background)+emptyTree+`</p:spTree></p:cSld>`+clrMap+
		`<p:sldLayoutIdLst><p:sldLayoutId id="2147483649" r:id="rId1"/></p:sldLayoutIdLst></p:sldMaster>`)
	w.add("ppt/slideMasters/_rels/slideMaster1.xml.rels", rels(rel("rId1", "slideLayout", "../slideLayouts/slideLayout1.xml"), rel("rId2", "theme", "../theme/theme1.xml")))
	w.add("ppt/slideLayouts/slideLayout1.xml", xml.Header+`<p:sldLayout xmlns:a="`+nsA+`" xmlns:r="`+nsR+`" xmlns:p="`+nsP+`" type="blank" preserve="1"><p:cSld name="Blank">`+emptyTree+`</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sldLayout>`)
	w.add("ppt/slideLayouts/_rels/slideLayout1.xml.rels", rels(rel("rId1", "slideMaster", "../slideMasters/slideMaster1.xml")))
	w.add("ppt/notesMasters/notesMaster1.xml", xml.Header+`<p:notesMaster xmlns:a="`+nsA+`" xmlns:r="`+nsR+`" xmlns:p="`+nsP+`"><p:cSld>`+emptyTree+
		notesPlaceholders("")+`</p:spTree></p:cSld>`+clrMap+`</p:notesMaster>`)
	w.add("ppt/notesMasters/_rels/notesMaster1.xml.rels", rels(rel("rId1", "theme", "../theme/theme2.xml")))

	for i, slide := range slides {
		n := i + 1
		slideRels := []string{rel("rId1", "slideLayout", "../slideLayouts/slideLayout1.xml"), rel("rId2", "notesSlide", fmt.Sprintf("../notesSlides/notesSlide%d.xml", n))}
		body := w.slide(slide, &slideRels)
		w.add(fmt.Sprintf("ppt/slides/slide%d.xml", n), body)
		w.add(fmt.Sprintf("ppt/slides/_rels/slide%d.xml.rels", n), rels(slideRels...))
		w.types[fmt.Sprintf("/ppt/slides/slide%d.xml", n)] = ctNS + "slide+xml"
		w.add(fmt.Sprintf("ppt/notesSlides/notesSlide%d.xml", n), xml.Header+`<p:notes xmlns:a="`+nsA+`" xmlns:r="`+nsR+`" xmlns:p="`+nsP+`"><p:cSld>`+emptyTree+
			notesPlaceholders(slide.Notes)+`</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:notes>`)
		w.add(fmt.Sprintf("ppt/notesSlides/_rels/notesSlide%d.xml.rels", n), rels(rel("rId1", "notesMaster", "../notesMasters/notesMaster1.xml"), rel("rId2", "slide", fmt.Sprintf("../slides/slide%d.xml", n))))
		w.types[fmt.Sprintf("/ppt/notesSlides/notesSlide%d.xml", n)] = ctNS + "notesSlide+xml"
	}

	var ct strings.Builder
	ct.WriteString(xml.Header + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>`)
	for _, ext := range []string{"png", "jpeg", "jpg", "gif", "bmp"} {
		ct.WriteString(`<Default Extension="` + ext + `" ContentType="` + imageTypes["."+ext] + `"/>`)
	}
	overrides := map[string]string{
		"/ppt/presentation.xml":              ctNS + "presentation.main+xml",
		"/ppt/slideMasters/slideMaster1.xml": ctNS + "slideMaster+xml",
		"/ppt/slideLayouts/slideLayout1.xml": ctNS + "slideLayout+xml",
		"/ppt/notesMasters/notesMaster1.xml": ctNS + "notesMaster+xml",
		"/ppt/theme/theme1.xml":              "application/vnd.openxmlformats-officedocument.theme+xml",
		"/ppt/theme/theme2.xml":              "application/vnd.openxmlformats-officedocument.theme+xml",
		"/ppt/presProps.xml":                 ctNS + "presProps+xml",
		"/ppt/viewProps.xml":                 ctNS + "viewProps+xml",
		"/ppt/tableStyles.xml":               ctNS + "tableStyles+xml",
		"/docProps/core.xml":                 "application/vnd.openxmlformats-package.core-properties+xml",
		"/docProps/app.xml":                  "application/vnd.openxmlformats-officedocument.extended-properties+xml",
	}
	for name, kind := range w.types {
		overrides[name] = kind
	}
	for _, name := range append([]string{"/" + "[Content_Types].xml"}, w.order...) {
		key := name
		if !strings.HasPrefix(key, "/") {
			key = "/" + key
		}
		if kind, ok := overrides[key]; ok {
			ct.WriteString(`<Override PartName="` + key + `" ContentType="` + kind + `"/>`)
		}
	}
	ct.WriteString(`</Types>`)

	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	write := func(name string, data []byte) error {
		method := zip.Deflate
		switch strings.ToLower(path.Ext(name)) {
		case ".png", ".jpg", ".jpeg", ".gif":
			method = zip.Store
		}
		f, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		return err
	}
	if err := write("[Content_Types].xml", []byte(ct.String())); err != nil {
		return nil, err
	}
	for _, name := range w.order {
		if err := write(name, w.files[name]); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func notesPlaceholders(notes string) string {
	var paragraphs strings.Builder
	for _, line := range strings.Split(strings.Trim(notes, "\n"), "\n") {
		paragraphs.WriteString(textParagraph(Paragraph{Runs: []Run{{Text: line}}}, "start", 12, "", false, ""))
	}
	return `<p:sp><p:nvSpPr><p:cNvPr id="2" name="Slide Image"/><p:cNvSpPr><a:spLocks noGrp="1" noRot="1" noChangeAspect="1"/></p:cNvSpPr><p:nvPr><p:ph type="sldImg"/></p:nvPr></p:nvSpPr>` +
		`<p:spPr><a:xfrm><a:off x="381000" y="685800"/><a:ext cx="6096000" cy="3429000"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr></p:sp>` +
		`<p:sp><p:nvSpPr><p:cNvPr id="3" name="Notes"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr><p:ph type="body" idx="1"/></p:nvPr></p:nvSpPr>` +
		`<p:spPr><a:xfrm><a:off x="685800" y="4343400"/><a:ext cx="5486400" cy="4114800"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr>` +
		`<p:txBody><a:bodyPr/><a:lstStyle/>` + paragraphs.String() + `</p:txBody></p:sp>`
}

func (w *pptxWriter) sectionsXML() string {
	if len(w.deck.Settings.Sections) == 0 || len(w.deck.Slides) == 0 {
		return ""
	}
	bySection := map[string][]int{}
	for i, s := range w.deck.Slides {
		bySection[s.Section] = append(bySection[s.Section], 256+i)
	}
	var b strings.Builder
	b.WriteString(`<p:extLst><p:ext uri="{521415D9-36F7-43E2-AB2F-B90AF26B5E84}"><p14:sectionLst xmlns:p14="http://schemas.microsoft.com/office/powerpoint/2010/main">`)
	for i, sec := range w.deck.Settings.Sections {
		secID := fmt.Sprintf("{%08X-0000-4000-8000-%012X}", i+1, i+1)
		b.WriteString(`<p14:section name="` + esc(sec.Title) + `" id="` + secID + `"><p14:sldIdLst>`)
		for _, sldID := range bySection[sec.ID] {
			fmt.Fprintf(&b, `<p14:sldId id="%d"/>`, sldID)
		}
		b.WriteString(`</p14:sldIdLst></p14:section>`)
	}
	b.WriteString(`</p14:sectionLst></p:ext></p:extLst>`)
	return b.String()
}

func (w *pptxWriter) theme(name string) string {
	t := w.deck.Settings.Theme
	rt := w.rt
	roles := rt.Roles
	font := func(value, fallback string) string {
		if strings.TrimSpace(value) != "" {
			return esc(value)
		}
		return fallback
	}
	headLatin := font(firstNonEmpty(rt.Type.Heading.Latin, t.HeadingFont), "Calibri")
	headThaana := font(firstNonEmpty(rt.Type.Heading.Thaana, t.HeadingFont), "Faruma")
	bodyLatin := font(firstNonEmpty(rt.Type.Body.Latin, t.BodyFont), "Calibri")
	bodyThaana := font(firstNonEmpty(rt.Type.Body.Thaana, t.BodyFont), "Faruma")

	major := `<a:latin typeface="` + headLatin + `"/><a:ea typeface=""/><a:cs typeface="` + headThaana + `"/><a:font script="Thaa" typeface="` + headThaana + `"/>`
	minor := `<a:latin typeface="` + bodyLatin + `"/><a:ea typeface=""/><a:cs typeface="` + bodyThaana + `"/><a:font script="Thaa" typeface="` + bodyThaana + `"/>`
	c := func(slot, value, fallback string) string {
		return `<a:` + slot + `><a:srgbClr val="` + color(value, fallback) + `"/></a:` + slot + `>`
	}
	chartAt := func(idx int, fallback string) string {
		if idx < len(roles.Chart) && roles.Chart[idx] != "" {
			return roles.Chart[idx]
		}
		return fallback
	}
	solid := `<a:solidFill><a:schemeClr val="phClr"/></a:solidFill>`
	return xml.Header + `<a:theme xmlns:a="` + nsA + `" name="` + esc(name) + `"><a:themeElements><a:clrScheme name="Edzet">` +
		c("dk1", roles.OnSurface, "#1f2328") + c("lt1", roles.Surface, "#ffffff") + c("dk2", roles.Muted, "#475569") + c("lt2", roles.SurfaceAlt, "#eef1f4") +
		c("accent1", roles.Primary, "#0f766e") + c("accent2", roles.Secondary, "#b45309") +
		c("accent3", chartAt(2, "#2563eb"), "#2563eb") + c("accent4", chartAt(3, "#7c3aed"), "#7c3aed") +
		c("accent5", chartAt(4, "#059669"), "#059669") + c("accent6", chartAt(5, "#dc2626"), "#dc2626") +
		c("hlink", roles.Primary, "#0f766e") + c("folHlink", roles.Muted, "#6b7280") +
		`</a:clrScheme><a:fontScheme name="Edzet"><a:majorFont>` + major + `</a:majorFont><a:minorFont>` + minor + `</a:minorFont></a:fontScheme>` +
		`<a:fmtScheme name="Edzet"><a:fillStyleLst>` + solid + solid + solid + `</a:fillStyleLst>` +
		`<a:lnStyleLst><a:ln w="6350">` + solid + `</a:ln><a:ln w="12700">` + solid + `</a:ln><a:ln w="19050">` + solid + `</a:ln></a:lnStyleLst>` +
		`<a:effectStyleLst><a:effectStyle><a:effectLst/></a:effectStyle><a:effectStyle><a:effectLst/></a:effectStyle><a:effectStyle><a:effectLst/></a:effectStyle></a:effectStyleLst>` +
		`<a:bgFillStyleLst>` + solid + solid + solid + `</a:bgFillStyleLst></a:fmtScheme></a:themeElements><a:objectDefaults/><a:extraClrSchemeLst/></a:theme>`
}

func (w *pptxWriter) background(value string) string {
	return `<p:bg><p:bgPr><a:solidFill><a:srgbClr val="` + color(value, "#ffffff") + `"/></a:solidFill><a:effectLst/></p:bgPr></p:bg>`
}

func (w *pptxWriter) slideBackground(slide Slide, roles ResolvedRoles, slideRels *[]string) (string, string) {
	t := w.deck.Settings.Theme
	bg := slide.EffectiveBackground()
	if bg == nil {
		if m, ok := w.deck.Settings.Masters[slide.Layout]; ok {
			bg = m.EffectiveBackground()
		}
	}
	if bg == nil {
		return w.background(roles.Surface), ""
	}
	switch bg.Type {
	case "gradient":
		if len(bg.Stops) >= 2 {
			var gs strings.Builder
			for i, stop := range bg.Stops {
				pos := int(math.Round(float64(i) * 100000.0 / float64(len(bg.Stops)-1)))
				hex := color(ResolveColor(t, roles, stop, roles.Surface), "#ffffff")
				fmt.Fprintf(&gs, `<a:gs pos="%d"><a:srgbClr val="%s"/></a:gs>`, pos, hex)
			}
			ang := int(math.Round(math.Mod(bg.Angle, 360) * 60000))
			if ang < 0 {
				ang += 21600000
			}
			return fmt.Sprintf(`<p:bg><p:bgPr><a:gradFill><a:gsLst>%s</a:gsLst><a:lin ang="%d" scaled="1"/></a:gradFill><a:effectLst/></p:bgPr></p:bg>`, gs.String(), ang), ""
		}
	case "image":
		if relID := w.embedImageAsset(bg.Src, slideRels, 1280, 720); relID != "" {
			bgXML := `<p:bg><p:bgPr><a:blipFill><a:blip r:embed="` + relID + `"/><a:stretch><a:fillRect/></a:stretch></a:blipFill><a:effectLst/></p:bgPr></p:bg>`
			scrimXML := ""
			if bg.Scrim != nil && bg.Scrim.Opacity > 0 {
				width, height := Dimensions(w.deck.Settings.Size)
				scrimHex := color(ResolveColor(t, roles, bg.Scrim.Color, "#000000"), "#000000")
				alpha := int(math.Round(bg.Scrim.Opacity * 100000))
				scrimXML = fmt.Sprintf(`<p:sp><p:nvSpPr><p:cNvPr id="2" name="Scrim"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:solidFill><a:srgbClr val="%s"><a:alpha val="%d"/></a:srgbClr></a:solidFill><a:ln><a:noFill/></a:ln></p:spPr></p:sp>`,
					emu(width), emu(height), scrimHex, alpha)
			}
			return bgXML, scrimXML
		}
	}
	col := ResolveColor(t, roles, bg.Color, roles.Surface)
	return w.background(col), ""
}

func (w *pptxWriter) slide(slide Slide, slideRels *[]string) string {
	settings := w.deck.Settings
	roles := resolveSlideVariantWith(w.deck, slide, w.rt)
	bgXML, scrimXML := w.slideBackground(slide, roles, slideRels)
	var shapes strings.Builder
	if scrimXML != "" {
		shapes.WriteString(scrimXML)
	}
	id := 2
	next := func() int { id++; return id }
	for _, el := range w.deck.resolvedWith(slide, w.rt, roles) {
		shapes.WriteString(w.element(el, next, slideRels))
	}
	show := ""
	if slide.Hidden {
		show = ` show="0"`
	}
	return xml.Header + `<p:sld xmlns:a="` + nsA + `" xmlns:r="` + nsR + `" xmlns:p="` + nsP + `"` + show + `><p:cSld>` + bgXML +
		`<p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>` +
		shapes.String() + `</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr>` + transitionXML(settings.Transition, slide.Transition) + `</p:sld>`
}

func transitionXML(base Transition, own *Transition) string {
	t := base
	if own != nil {
		t = *own
	}
	effect := ""
	switch t.Type {
	case "fade":
		effect = `<p:fade/>`
	case "slide":
		effect = `<p:push dir="l"/>`
	}
	attrs := ""
	if t.Advance == "delay" && t.DelaySeconds > 0 {
		attrs = fmt.Sprintf(` advTm="%d"`, int(t.DelaySeconds*1000))
	}
	if effect == "" && attrs == "" {
		return ""
	}
	return `<p:transition spd="med"` + attrs + `>` + effect + `</p:transition>`
}

func xfrm(el Element) string {
	return fmt.Sprintf(`<a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm>`, emu(el.X), emu(el.Y), emu(max(el.W, 1)), emu(max(el.H, 1)))
}

func styleOf(el Element) Style {
	if el.Style != nil {
		return *el.Style
	}
	return Style{}
}

func (w *pptxWriter) element(el Element, next func() int, slideRels *[]string) string {
	st := styleOf(el)
	theme := w.deck.Settings.Theme
	switch el.Type {
	case ElementImage:
		if xmlPic := w.picture(el, next, slideRels); xmlPic != "" {
			return xmlPic
		}
		el.Text = "[" + firstNonEmpty(el.Alt, path.Base(el.Src), "Image") + "]"
		return w.textBox(el, next(), "rect", "", "", "ctr")
	case ElementAudio, ElementVideo:
		label := "Audio"
		if el.Type == ElementVideo {
			label = "Video"
		}
		el.Text = label + ": " + firstNonEmpty(el.Alt, mediaName(el.Src), "media")
		return w.textBox(el, next(), "rect", color(theme.Background, "#ffffff"), color(theme.Accent, "#0f766e"), "ctr")
	case ElementIcon:
		return w.iconPicture(el, next, slideRels)
	case ElementShape:
		shape := map[string]string{"roundRect": "roundRect", "ellipse": "ellipse"}[el.Shape]
		if shape == "" {
			if el.Radius > 0 {
				shape = "roundRect"
			} else {
				shape = "rect"
			}
		}
		return w.textBox(el, next(), shape, color(st.Fill, theme.Accent), color(st.Stroke, ""), "ctr")
	case ElementLine:
		width := max(st.StrokeWidth, 2)
		n := next()
		return fmt.Sprintf(`<p:cxnSp><p:nvCxnSpPr><p:cNvPr id="%d" name="Line %d"/><p:cNvCxnSpPr/><p:nvPr/></p:nvCxnSpPr><p:spPr>%s<a:prstGeom prst="line"><a:avLst/></a:prstGeom><a:ln w="%d"><a:solidFill><a:srgbClr val="%s"/></a:solidFill></a:ln></p:spPr></p:cxnSp>`,
			n, n, xfrm(el), emu(width), color(firstNonEmpty(st.Stroke, theme.Text), "#1f2328"))
	case ElementTable:
		return w.table(el, next())
	case ElementChart:
		return w.chart(el, next)
	default:
		return w.textBox(el, next(), "rect", color(st.Fill, ""), color(st.Stroke, ""), "t")
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func mediaName(src string) string {
	if name, err := url.PathUnescape(path.Base(src)); err == nil {
		return name
	}
	return path.Base(src)
}

// textBox writes an editable shape with text. fill and stroke are RRGGBB or "".
func (w *pptxWriter) textBox(el Element, shapeID int, geometry, fill, stroke, anchor string) string {
	st := styleOf(el)
	theme := w.deck.Settings.Theme
	var b strings.Builder
	txBox := ""
	if geometry == "rect" && fill == "" && stroke == "" {
		txBox = ` txBox="1"`
	}
	geomXML := `<a:prstGeom prst="` + geometry + `"><a:avLst/></a:prstGeom>`
	if geometry == "roundRect" && el.Radius > 0 && el.W > 0 && el.H > 0 {
		minDim := math.Min(el.W, el.H)
		adj := int(math.Round(math.Min(0.5, el.Radius/minDim) * 100000))
		geomXML = fmt.Sprintf(`<a:prstGeom prst="roundRect"><a:avLst><a:gd name="adj" fmla="val %d"/></a:avLst></a:prstGeom>`, adj)
	}
	fmt.Fprintf(&b, `<p:sp><p:nvSpPr><p:cNvPr id="%d" name="%s"/><p:cNvSpPr%s/><p:nvPr/></p:nvSpPr><p:spPr>%s%s`,
		shapeID, esc(firstNonEmpty(el.Placeholder, el.Type)+" "+strconv.Itoa(shapeID)), txBox, xfrm(el), geomXML)
	if fill != "" {
		b.WriteString(`<a:solidFill><a:srgbClr val="` + fill + `"/></a:solidFill>`)
	} else {
		b.WriteString(`<a:noFill/>`)
	}
	if stroke != "" {
		fmt.Fprintf(&b, `<a:ln w="%d"><a:solidFill><a:srgbClr val="%s"/></a:solidFill></a:ln>`, emu(max(st.StrokeWidth, 1)), stroke)
	} else {
		b.WriteString(`<a:ln><a:noFill/></a:ln>`)
	}
	if sh := shadowXML(el.Shadow); sh != "" {
		b.WriteString(sh)
	}
	b.WriteString(`</p:spPr><p:txBody><a:bodyPr wrap="square" lIns="91440" tIns="45720" rIns="91440" bIns="45720" anchor="` + anchor + `"><a:normAutofit/></a:bodyPr><a:lstStyle/>`)
	size := st.FontSize
	if size == 0 {
		size = 24
	}
	textColor := color(st.Color, "")
	if textColor == "" {
		if fill != "" && el.Type == ElementShape {
			textColor = "FFFFFF"
		} else {
			textColor = color(theme.Text, "#1f2328")
		}
	}
	heading := el.Placeholder == "title"
	paragraphs := Paragraphs(el.Text)
	if len(paragraphs) == 0 {
		b.WriteString(`<a:p><a:endParaRPr lang="en-US" dirty="0"/></a:p>`)
	}
	for _, p := range paragraphs {
		if st.Bold {
			for i := range p.Runs {
				p.Runs[i].Bold = true
			}
		}
		if st.Italic {
			for i := range p.Runs {
				p.Runs[i].Italic = true
			}
		}
		pSize := size
		if p.Heading > 0 && !heading {
			pSize = size * [7]float64{1, 1.6, 1.4, 1.25, 1.1, 1, 1}[p.Heading]
			for i := range p.Runs {
				p.Runs[i].Bold = true
			}
		}
		b.WriteString(textParagraph(p, st.Align, pSize*0.75, textColor, heading || p.Heading > 0, st.FontFamily))
	}
	b.WriteString(`</p:txBody></p:sp>`)
	return b.String()
}

// textParagraph writes one a:p. Thaana and other right-to-left paragraphs
// get rtl="1" with start alignment on the right, and Thaana runs lang="dv-MV".
func textParagraph(p Paragraph, align string, points float64, textColor string, heading bool, family string) string {
	rtl := p.RTL()
	algn := "l"
	switch align {
	case "center":
		algn = "ctr"
	case "end":
		algn = "r"
		if rtl {
			algn = "l"
		}
	case "justify":
		algn = "just"
	default:
		if rtl {
			algn = "r"
		}
	}
	var b strings.Builder
	b.WriteString(`<a:p><a:pPr algn="` + algn + `"`)
	if rtl {
		b.WriteString(` rtl="1"`)
	}
	switch p.List {
	case "bullet":
		fmt.Fprintf(&b, ` marL="%d" lvl="%d" indent="-285750"><a:buFont typeface="Arial"/><a:buChar char="•"/></a:pPr>`, 342900+p.Level*457200, p.Level)
	case "number":
		fmt.Fprintf(&b, ` marL="%d" lvl="%d" indent="-342900"><a:buFont typeface="+mj-lt"/><a:buAutoNum type="arabicPeriod"/></a:pPr>`, 342900+p.Level*457200, p.Level)
	default:
		if p.Level > 0 {
			fmt.Fprintf(&b, ` marL="%d"`, p.Level*457200)
		}
		b.WriteString(`><a:buNone/></a:pPr>`)
	}
	size := int(math.Round(points * 100))
	size = min(max(size, 100), 400000)
	paragraphThaana := HasThaana(p.Plain())
	for _, run := range p.Runs {
		lang := "en-US"
		if HasThaana(run.Text) || paragraphThaana && !hasLatin(run.Text) {
			lang = "dv-MV"
		}
		fmt.Fprintf(&b, `<a:r><a:rPr lang="%s" sz="%d"`, lang, size)
		if run.Bold {
			b.WriteString(` b="1"`)
		}
		if run.Italic {
			b.WriteString(` i="1"`)
		}
		b.WriteString(` dirty="0">`)
		if textColor != "" {
			b.WriteString(`<a:solidFill><a:srgbClr val="` + textColor + `"/></a:solidFill>`)
		}
		switch {
		case strings.TrimSpace(family) != "":
			b.WriteString(`<a:latin typeface="` + esc(family) + `"/><a:cs typeface="` + esc(family) + `"/>`)
		case heading:
			b.WriteString(`<a:latin typeface="+mj-lt"/><a:cs typeface="+mj-cs"/>`)
		default:
			b.WriteString(`<a:latin typeface="+mn-lt"/><a:cs typeface="+mn-cs"/>`)
		}
		b.WriteString(`</a:rPr><a:t>` + esc(run.Text) + `</a:t></a:r>`)
	}
	if len(p.Runs) == 0 {
		b.WriteString(`<a:endParaRPr lang="en-US" dirty="0"/>`)
	}
	b.WriteString(`</a:p>`)
	return b.String()
}

func hasLatin(text string) bool {
	return strings.IndexFunc(text, func(r rune) bool { return r < 0x0250 && (r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= 0xC0) }) >= 0
}

func shadowXML(shadow string) string {
	switch shadow {
	case "soft":
		return `<a:effectLst><a:outerShdw blurRad="152400" dist="38100" dir="5400000" algn="ctr"><a:srgbClr val="000000"><a:alpha val="18000"/></a:srgbClr></a:outerShdw></a:effectLst>`
	case "lifted":
		return `<a:effectLst><a:outerShdw blurRad="304800" dist="76200" dir="5400000" algn="ctr"><a:srgbClr val="000000"><a:alpha val="28000"/></a:srgbClr></a:outerShdw></a:effectLst>`
	default:
		return ""
	}
}

func (w *pptxWriter) linkMedia(target string, slideRels *[]string) string {
	relID := fmt.Sprintf("rId%d", len(*slideRels)+1)
	*slideRels = append(*slideRels, rel(relID, "image", "../media/"+target))
	return relID
}

func (w *pptxWriter) embedImageAsset(src string, slideRels *[]string, targetW, targetH int) string {
	if w.media == nil || src == "" {
		return ""
	}
	name := src
	if unescaped, err := url.PathUnescape(name); err == nil {
		name = unescaped
	}
	ext := strings.ToLower(path.Ext(name))
	if ext == ".svg" {
		rw, rh := max(targetW, 64), max(targetH, 64)
		svgKey := fmt.Sprintf("svg:%s:%dx%d", name, rw, rh)
		if target, ok := w.mediaCache[svgKey]; ok {
			return w.linkMedia(target, slideRels)
		}
		var data []byte
		if w.svgSourceCache != nil {
			data = w.svgSourceCache[name]
		}
		if len(data) == 0 {
			var err error
			data, err = w.media(name)
			if err != nil || len(data) == 0 {
				return ""
			}
			if w.svgSourceCache == nil {
				w.svgSourceCache = map[string][]byte{}
			}
			w.svgSourceCache[name] = data
		}
		if w.opts.RasterizeSVG == nil {
			w.warn(fmt.Sprintf("SVG image %q could not be rasterized (no RasterizeSVG callback); rendered fallback box", src))
			return ""
		}
		pngBytes, err := w.opts.RasterizeSVG(data, rw, rh)
		if err != nil || len(pngBytes) == 0 {
			w.warn(fmt.Sprintf("SVG image %q rasterization failed: %v", src, err))
			return ""
		}
		return w.embedImageBytesCached(pngBytes, ".png", svgKey, slideRels)
	}
	if _, ok := imageTypes[ext]; !ok {
		return ""
	}
	imgKey := "img:" + name
	if target, ok := w.mediaCache[imgKey]; ok {
		return w.linkMedia(target, slideRels)
	}
	data, err := w.media(name)
	if err != nil || len(data) == 0 {
		return ""
	}
	return w.embedImageBytesCached(data, ext, imgKey, slideRels)
}

func (w *pptxWriter) embedImageBytesCached(data []byte, ext, cacheKey string, slideRels *[]string) string {
	if len(data) == 0 {
		return ""
	}
	ck := mediaContentKey{hash: sha256.Sum256(data), ext: ext}
	if target, ok := w.contentCache[ck]; ok {
		if cacheKey != "" {
			w.mediaCache[cacheKey] = target
		}
		return w.linkMedia(target, slideRels)
	}
	if w.budget+len(data) > maxMedia {
		return ""
	}
	w.budget += len(data)
	w.images++
	target := fmt.Sprintf("image%d%s", w.images, ext)
	w.addBytes("ppt/media/"+target, data)
	w.contentCache[ck] = target
	if cacheKey != "" {
		w.mediaCache[cacheKey] = target
	}
	return w.linkMedia(target, slideRels)
}

func (w *pptxWriter) embedImageBytes(data []byte, ext string, slideRels *[]string) string {
	return w.embedImageBytesCached(data, ext, "", slideRels)
}

func (w *pptxWriter) picture(el Element, next func() int, slideRels *[]string) string {
	relID := w.embedImageAsset(el.Src, slideRels, int(math.Round(el.W)), int(math.Round(el.H)))
	if relID == "" {
		return ""
	}
	shapeID := next()
	prst := "rect"
	if el.Frame == "circle" {
		prst = "ellipse"
	} else if el.Frame == "rounded" || el.Radius > 0 {
		prst = "roundRect"
	}
	return fmt.Sprintf(`<p:pic><p:nvPicPr><p:cNvPr id="%d" name="Picture %d" descr="%s"/><p:cNvPicPr><a:picLocks noChangeAspect="1"/></p:cNvPicPr><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></p:blipFill><p:spPr>%s<a:prstGeom prst="%s"><a:avLst/></a:prstGeom>%s</p:spPr></p:pic>`,
		shapeID, shapeID, esc(el.Alt), relID, xfrm(el), prst, shadowXML(el.Shadow))
}

func (w *pptxWriter) iconPicture(el Element, next func() int, slideRels *[]string) string {
	st := styleOf(el)
	hexCol := firstNonEmpty(st.Color, w.deck.Settings.Theme.Accent, "#0f766e")
	isStar := strings.Contains(el.Icon, "star") || strings.Contains(el.Icon, "sparkle")
	r, g, b, ok := parseRGB(hexCol)
	if !ok {
		r, g, b = 15, 118, 110
	}
	iconKey := fmt.Sprintf("icon:%t:%02x%02x%02x:96", isStar, r, g, b)
	var relID string
	if target, found := w.mediaCache[iconKey]; found {
		relID = w.linkMedia(target, slideRels)
	} else {
		pngBytes := rasterizeIconPNG(el.Icon, hexCol, 96)
		relID = w.embedImageBytesCached(pngBytes, ".png", iconKey, slideRels)
	}
	if relID == "" {
		return ""
	}
	shapeID := next()
	return fmt.Sprintf(`<p:pic><p:nvPicPr><p:cNvPr id="%d" name="Icon %s"/><p:cNvPicPr><a:picLocks noChangeAspect="1"/></p:cNvPicPr><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></p:blipFill><p:spPr>%s<a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr></p:pic>`,
		shapeID, esc(el.Icon), relID, xfrm(el))
}

type iconCacheKey struct {
	star    bool
	r, g, b uint8
	size    int
}

var iconPNGCache sync.Map // iconCacheKey -> []byte

// rasterizeIconPNG draws a crisp pure-Go PNG glyph for an icon element so
// PPTX exports never break offline.
func rasterizeIconPNG(name, hexCol string, size int) []byte {
	if size < 24 {
		size = 64
	}
	r, g, b, ok := parseRGB(hexCol)
	if !ok {
		r, g, b = 15, 118, 110
	}
	isStar := strings.Contains(name, "star") || strings.Contains(name, "sparkle")
	key := iconCacheKey{star: isStar, r: r, g: g, b: b, size: size}
	if cached, found := iconPNGCache.Load(key); found {
		return cached.([]byte)
	}

	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	pix := img.Pix
	stride := img.Stride
	cx, cy := float64(size)/2, float64(size)/2
	rad := float64(size) * 0.42
	thick := math.Max(3, float64(size)*0.08)
	rMin := rad - thick/2
	rMax := rad + thick/2
	rMinSq := rMin * rMin
	rMaxSq := rMax * rMax
	inner := float64(size) * 0.16
	innerSq := inner * inner
	starBound := inner * 1.4

	// Single-pass ring + centered inner dot/diamond using squared distance.
	for y := 0; y < size; y++ {
		dy := float64(y) - cy
		absDy := math.Abs(dy)
		dySq := dy * dy
		rowOff := y * stride
		for x := 0; x < size; x++ {
			dx := float64(x) - cx
			distSq := dx*dx + dySq
			paint := distSq >= rMinSq && distSq <= rMaxSq
			if !paint {
				if isStar {
					paint = math.Abs(dx)+absDy <= starBound
				} else {
					paint = distSq <= innerSq
				}
			}
			if paint {
				off := rowOff + x*4
				pix[off] = r
				pix[off+1] = g
				pix[off+2] = b
				pix[off+3] = 255
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	out := buf.Bytes()
	iconPNGCache.Store(key, out)
	return out
}

func (w *pptxWriter) table(el Element, shapeID int) string {
	rows := el.Table
	columns := 0
	for _, row := range rows {
		columns = max(columns, len(row))
	}
	if columns == 0 {
		return ""
	}
	st := styleOf(el)
	theme := w.deck.Settings.Theme
	size := st.FontSize
	if size == 0 {
		size = 18
	}
	colWidth := emu(el.W) / int64(columns)
	rowHeight := emu(el.H) / int64(len(rows))
	var b strings.Builder
	fmt.Fprintf(&b, `<p:graphicFrame><p:nvGraphicFramePr><p:cNvPr id="%d" name="Table %d"/><p:cNvGraphicFramePr><a:graphicFrameLocks noGrp="1"/></p:cNvGraphicFramePr><p:nvPr/></p:nvGraphicFramePr>`, shapeID, shapeID)
	fmt.Fprintf(&b, `<p:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></p:xfrm><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/table"><a:tbl><a:tblPr firstRow="1" bandRow="1"/><a:tblGrid>`,
		emu(el.X), emu(el.Y), colWidth*int64(columns), rowHeight*int64(len(rows)))
	for range columns {
		fmt.Fprintf(&b, `<a:gridCol w="%d"/>`, colWidth)
	}
	b.WriteString(`</a:tblGrid>`)
	border := color(firstNonEmpty(st.Stroke, theme.Text), "#1f2328")
	line := func(tag string) string {
		return `<a:` + tag + ` w="9525"><a:solidFill><a:srgbClr val="` + border + `"/></a:solidFill></a:` + tag + `>`
	}
	for r, row := range rows {
		fmt.Fprintf(&b, `<a:tr h="%d">`, rowHeight)
		for c := range columns {
			value := ""
			if c < len(row) {
				value = row[c]
			}
			textColor := color(firstNonEmpty(st.Color, theme.Text), "#1f2328")
			fill := ""
			if r == 0 {
				textColor, fill = "FFFFFF", color(theme.Accent, "#0f766e")
			}
			b.WriteString(`<a:tc><a:txBody><a:bodyPr/><a:lstStyle/>`)
			paragraphs := Paragraphs(value)
			if len(paragraphs) == 0 {
				b.WriteString(`<a:p><a:endParaRPr lang="en-US" dirty="0"/></a:p>`)
			}
			for _, p := range paragraphs {
				if r == 0 {
					for i := range p.Runs {
						p.Runs[i].Bold = true
					}
				}
				b.WriteString(textParagraph(p, st.Align, size*0.75, textColor, false, st.FontFamily))
			}
			b.WriteString(`</a:txBody><a:tcPr>` + line("lnL") + line("lnR") + line("lnT") + line("lnB"))
			if fill != "" {
				b.WriteString(`<a:solidFill><a:srgbClr val="` + fill + `"/></a:solidFill>`)
			}
			b.WriteString(`</a:tcPr></a:tc>`)
		}
		b.WriteString(`</a:tr>`)
	}
	b.WriteString(`</a:tbl></a:graphicData></a:graphic></p:graphicFrame>`)
	return b.String()
}

// chart draws bar and line charts from native shapes so they stay editable,
// and pie charts as a table of their values.
func (w *pptxWriter) chart(el Element, next func() int) string {
	chart := el.Chart
	if chart == nil || len(chart.Labels) == 0 || len(chart.Series) == 0 {
		return ""
	}
	theme := w.deck.Settings.Theme
	palette := []string{color(theme.Accent, "#0f766e"), color(theme.Accent2, "#b45309"), "2563EB", "7C3AED", "DB2777", "65A30D"}
	var b strings.Builder
	top := el.Y
	if chart.Title != "" {
		b.WriteString(w.textBox(Element{Type: ElementText, X: el.X, Y: el.Y, W: el.W, H: 40, Text: chart.Title, Style: &Style{FontSize: 20, Bold: true, Align: "center"}}, next(), "rect", "", "", "t"))
		top += 44
	}
	if chart.Type == "pie" {
		rows := [][]string{{"", chart.Series[0].Name}}
		for i, label := range chart.Labels {
			value := 0.0
			if i < len(chart.Series[0].Values) {
				value = chart.Series[0].Values[i]
			}
			rows = append(rows, []string{label, strconv.FormatFloat(value, 'f', -1, 64)})
		}
		b.WriteString(w.table(Element{X: el.X, Y: top, W: el.W, H: el.Y + el.H - top, Table: rows}, next()))
		return b.String()
	}
	maxValue := 0.0
	for _, s := range chart.Series {
		for _, v := range s.Values {
			maxValue = max(maxValue, v)
		}
	}
	if maxValue <= 0 {
		maxValue = 1
	}
	labelHeight := 32.0
	plotHeight := el.Y + el.H - top - labelHeight
	if plotHeight <= 0 {
		return b.String()
	}
	group := el.W / float64(len(chart.Labels))
	for i, label := range chart.Labels {
		b.WriteString(w.textBox(Element{Type: ElementText, X: el.X + group*float64(i), Y: top + plotHeight, W: group, H: labelHeight, Text: label, Style: &Style{FontSize: 14, Align: "center"}}, next(), "rect", "", "", "t"))
	}
	for s, series := range chart.Series {
		fill := palette[s%len(palette)]
		if chart.Type == "line" {
			for i := 1; i < len(series.Values) && i < len(chart.Labels); i++ {
				x1, x2 := el.X+group*(float64(i)-0.5), el.X+group*(float64(i)+0.5)
				y1 := top + plotHeight*(1-series.Values[i-1]/maxValue)
				y2 := top + plotHeight*(1-series.Values[i]/maxValue)
				flip := ""
				if y2 < y1 {
					flip = ` flipV="1"`
					y1, y2 = y2, y1
				}
				fmt.Fprintf(&b, `<p:cxnSp><p:nvCxnSpPr><p:cNvPr id="%d" name="Chart line"/><p:cNvCxnSpPr/><p:nvPr/></p:nvCxnSpPr><p:spPr><a:xfrm%s><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="line"><a:avLst/></a:prstGeom><a:ln w="28575"><a:solidFill><a:srgbClr val="%s"/></a:solidFill></a:ln></p:spPr></p:cxnSp>`,
					next(), flip, emu(x1), emu(y1), emu(x2-x1), max(emu(y2-y1), 1), fill)
			}
			continue
		}
		barWidth := group * 0.8 / float64(len(chart.Series))
		for i, v := range series.Values {
			if i >= len(chart.Labels) || v <= 0 {
				continue
			}
			h := plotHeight * v / maxValue
			bar := Element{Type: ElementShape, X: el.X + group*float64(i) + group*0.1 + barWidth*float64(s), Y: top + plotHeight - h, W: barWidth, H: h}
			b.WriteString(w.textBox(bar, next(), "rect", fill, "", "ctr"))
		}
	}
	return b.String()
}
