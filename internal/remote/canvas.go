package remote

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/url"
	"os"
	"path"
	"strings"
	"unicode/utf8"

	"edzet/internal/browser/trail"
	"edzet/internal/canvas"
	"edzet/internal/design"
	"edzet/internal/docmodel"
	"edzet/internal/model"
	"edzet/internal/presentations"
	"edzet/internal/remote/transport"
	"edzet/internal/spreadsheets"
	"edzet/internal/spreadsheets/geomaps"
	"edzet/internal/vault"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	maxCanvasRawBodyBytes   = 8 << 20
	maxCanvasObjects        = 2500
	maxCanvasNoteTextBytes  = 8192
	maxCanvasAddNoteBytes   = 4096
	maxCanvasExcerptRunes   = 320
	maxCanvasStrokePoints   = 128
	maxCanvasTotalStrokePts = 40000
	maxCanvasThumbBytes     = 24 << 10
	maxCanvasThumbTotal     = 160 << 10
	maxCanvasThumbCount     = 8
	maxCanvasThumbSource    = 4 << 20
	maxCanvasThumbPixels    = 16 << 20
	maxCanvasThumbDim       = 320
	maxCanvasChartSVGBytes  = 64 << 10
	maxCanvasChartSVGTotal  = 256 << 10
	maxCanvasChartSVGCount  = 12
	maxCanvasLinkedDocBytes = 4 << 20
)

type remoteCanvasReply struct {
	OK             bool                 `json:"ok"`
	Format         string               `json:"format"`
	DocumentID     string               `json:"documentId"`
	Title          string               `json:"title"`
	Version        int                  `json:"version"`
	UpdatedAt      string               `json:"updatedAt"`
	ReadOnly       bool                 `json:"readOnly"`
	ReadOnlyReason string               `json:"readOnlyReason,omitempty"`
	Corrupt        bool                 `json:"corrupt"`
	Truncated      bool                 `json:"truncated"`
	Meta           remoteCanvasMeta     `json:"meta"`
	Bounds         remoteCanvasBounds   `json:"bounds"`
	Counts         remoteCanvasCounts   `json:"counts"`
	Objects        []remoteCanvasObject `json:"objects"`
}

type remoteCanvasMeta struct {
	Background string  `json:"background"`
	GridSize   float64 `json:"gridSize"`
}

type remoteCanvasBounds struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type remoteCanvasCounts struct {
	Note      int `json:"note"`
	Text      int `json:"text"`
	Card      int `json:"card"`
	Frame     int `json:"frame"`
	Connector int `json:"connector"`
	Shape     int `json:"shape"`
	Stroke    int `json:"stroke"`
}

type remoteCanvasObject struct {
	ID          string                 `json:"id"`
	Type        string                 `json:"type"`
	X           float64                `json:"x"`
	Y           float64                `json:"y"`
	Width       float64                `json:"width"`
	Height      float64                `json:"height"`
	Rotation    float64                `json:"rotation,omitempty"`
	Locked      bool                   `json:"locked,omitempty"`
	FrameID     string                 `json:"frameId,omitempty"`
	Text        string                 `json:"text,omitempty"`
	Dir         string                 `json:"dir,omitempty"`
	Title       string                 `json:"title,omitempty"`
	Description string                 `json:"description,omitempty"`
	Label       string                 `json:"label,omitempty"`
	Shape       string                 `json:"shape,omitempty"`
	CardKind    string                 `json:"cardKind,omitempty"`
	DocID       string                 `json:"docId,omitempty"`
	URL         string                 `json:"url,omitempty"`
	Style       *remoteCanvasStyle     `json:"style,omitempty"`
	Card        *remoteCanvasCard      `json:"card,omitempty"`
	From        *remoteCanvasConnector `json:"from,omitempty"`
	To          *remoteCanvasConnector `json:"to,omitempty"`
	Routing     string                 `json:"routing,omitempty"`
	StartArrow  string                 `json:"startArrow,omitempty"`
	EndArrow    string                 `json:"endArrow,omitempty"`
	Points      [][]float64            `json:"points,omitempty"`
}

type remoteCanvasStyle struct {
	NoteColor    string   `json:"noteColor,omitempty"`
	FillColor    string   `json:"fillColor,omitempty"`
	StrokeColor  string   `json:"strokeColor,omitempty"`
	TextColor    string   `json:"textColor,omitempty"`
	StrokeWidth  *float64 `json:"strokeWidth,omitempty"`
	Opacity      *float64 `json:"opacity,omitempty"`
	FontSize     *float64 `json:"fontSize,omitempty"`
	FontFamily   string   `json:"fontFamily,omitempty"`
	TextAlign    string   `json:"textAlign,omitempty"`
	CornerRadius *float64 `json:"cornerRadius,omitempty"`
	Dash         string   `json:"dash,omitempty"`
}

type remoteCanvasConnector struct {
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	ObjectID string  `json:"objectId,omitempty"`
	Side     string  `json:"side,omitempty"`
}

type remoteCanvasCard struct {
	Status      string `json:"status,omitempty"`
	FileKind    string `json:"fileKind,omitempty"`
	FileTitle   string `json:"fileTitle,omitempty"`
	Excerpt     string `json:"excerpt,omitempty"`
	TargetLabel string `json:"targetLabel,omitempty"`
	SlideCount  int    `json:"slideCount,omitempty"`
	SheetName   string `json:"sheetName,omitempty"`
	RangeRef    string `json:"rangeRef,omitempty"`
	ChartID     string `json:"chartId,omitempty"`
	ChartType   string `json:"chartType,omitempty"`
	ChartTitle  string `json:"chartTitle,omitempty"`
	ChartSVG    string `json:"chartSvg,omitempty"`
	Host        string `json:"host,omitempty"`
	MediaKind   string `json:"mediaKind,omitempty"`
	MIME        string `json:"mime,omitempty"`
	ThumbData   string `json:"thumbData,omitempty"`
}

type canvasThumbBudget struct {
	allowGzip  bool
	count      int
	usedBytes  int
	chartCount int
	chartBytes int
	vaultPath  string
	diskTried  bool
	disk       *vault.Disk
}

func (b *canvasThumbBudget) close() {
	if b.disk != nil {
		_ = b.disk.Close()
		b.disk = nil
	}
}

func (b *canvasThumbBudget) openDisk() *vault.Disk {
	if b.diskTried {
		return b.disk
	}
	b.diskTried = true
	if b.vaultPath == "" {
		return nil
	}
	disk, err := vault.Open(b.vaultPath)
	if err != nil {
		return nil
	}
	b.disk = disk
	return b.disk
}

type linkedDocResult struct {
	doc model.Document
	ok  bool
}

func (s *Session) handleCanvas(ctx context.Context, req command) []byte {
	if req.DocumentID == "" {
		return failure("denied")
	}
	ap, fail := s.requireProject(ctx, req.ProjectID)
	if fail != nil {
		return fail
	}
	d, ok := s.visibleDocument(ctx, ap.project.ID, req.DocumentID)
	if !ok {
		if !s.stillActive(ctx, ap) {
			return s.projectMismatchReply(ctx)
		}
		return failure("denied")
	}
	if d.Kind != model.DocumentCanvas {
		return failure("denied")
	}
	if len(d.Body) > maxCanvasRawBodyBytes {
		return failure("too_large")
	}

	caps := s.capsFor(ctx)
	cache := s.getCache()
	key := canvasCacheKey{
		projectID: ap.project.ID,
		docID:     d.ID,
		version:   int64(d.Version),
		allowGzip: caps.gzip,
	}
	if cached, hit := cache.Get(key); hit {
		if entry, ok := cached.(cachedCanvas); ok {
			if !s.stillActive(ctx, ap) {
				return s.projectMismatchReply(ctx)
			}
			current, visible := s.visibleDocumentVersion(ctx, ap.project.ID, d.ID)
			if !visible || current.Version != d.Version || current.Kind != d.Kind {
				return failure("denied")
			}
			fresh := true
			for linkedID, wantVer := range entry.linkedVersions {
				cur, ok := s.visibleDocumentVersion(ctx, ap.project.ID, linkedID)
				if wantVer < 0 {
					if ok {
						fresh = false
						break
					}
				} else if !ok || cur.Version != wantVer {
					fresh = false
					break
				}
			}
			if fresh {
				return entry.raw
			}
		}
	}

	parsed := canvas.ParseBody(d.Body)
	bounds := canvas.Bounds(parsed.Scene)
	summary := canvas.Summary(parsed.Scene)

	// Pre-count strokes within the projected slice so total stroke points stay
	// bounded without starving later strokes on ink-heavy boards.
	strokeCount := 0
	nativeSeen := 0
	for _, obj := range parsed.Scene.Objects {
		if !isNativeCanvasType(obj.Type) {
			continue
		}
		nativeSeen++
		if nativeSeen > maxCanvasObjects {
			break
		}
		if obj.Type == canvas.TypeStroke {
			strokeCount++
		}
	}
	perStrokeCap := maxCanvasStrokePoints
	if strokeCount > 0 && strokeCount*perStrokeCap > maxCanvasTotalStrokePts {
		perStrokeCap = max(2, maxCanvasTotalStrokePts/strokeCount)
	}
	remainingStrokePts := maxCanvasTotalStrokePts

	thumbs := &canvasThumbBudget{
		allowGzip: caps.gzip,
		vaultPath: ap.path,
	}
	defer thumbs.close()

	linkedCache := make(map[string]linkedDocResult)
	objects := make([]remoteCanvasObject, 0, min(len(parsed.Scene.Objects), maxCanvasObjects))
	truncated := false

	for _, obj := range parsed.Scene.Objects {
		if ctx.Err() != nil {
			return failure("cancelled")
		}
		if !isNativeCanvasType(obj.Type) {
			continue
		}
		if len(objects) >= maxCanvasObjects {
			truncated = true
			break
		}
		proj := remoteCanvasObject{
			ID:       obj.ID,
			Type:     obj.Type,
			X:        safeFloat(obj.X),
			Y:        safeFloat(obj.Y),
			Width:    safeFloat(obj.Width),
			Height:   safeFloat(obj.Height),
			Rotation: safeFloat(obj.Rotation),
			Locked:   obj.Locked,
			FrameID:  obj.FrameID,
			Style:    projectCanvasStyle(obj.Style),
		}
		switch obj.Type {
		case canvas.TypeNote, canvas.TypeText:
			proj.Text = clipBytesUTF8(obj.Text, maxCanvasNoteTextBytes)
			proj.Dir = sanitizeCanvasDir(obj.Dir)
		case canvas.TypeShape:
			proj.Shape = clipBytesUTF8(strings.TrimSpace(obj.Shape), 64)
			proj.Label = clipBytesUTF8(obj.Label, 1024)
			proj.Dir = sanitizeCanvasDir(obj.Dir)
		case canvas.TypeFrame:
			proj.Title = clipBytesUTF8(obj.Title, 512)
			proj.Dir = sanitizeCanvasDir(obj.Dir)
		case canvas.TypeConnector:
			proj.Label = clipBytesUTF8(obj.Label, 1024)
			proj.Routing = sanitizeCanvasRouting(obj.Routing)
			proj.StartArrow = clipBytesUTF8(strings.TrimSpace(obj.StartArrow), 32)
			proj.EndArrow = clipBytesUTF8(strings.TrimSpace(obj.EndArrow), 32)
			if obj.From != nil {
				proj.From = &remoteCanvasConnector{
					X:        safeFloat(obj.From.X),
					Y:        safeFloat(obj.From.Y),
					ObjectID: obj.From.ObjectID,
					Side:     clipBytesUTF8(strings.TrimSpace(obj.From.Side), 32),
				}
			}
			if obj.To != nil {
				proj.To = &remoteCanvasConnector{
					X:        safeFloat(obj.To.X),
					Y:        safeFloat(obj.To.Y),
					ObjectID: obj.To.ObjectID,
					Side:     clipBytesUTF8(strings.TrimSpace(obj.To.Side), 32),
				}
			}
		case canvas.TypeStroke:
			proj.Points = decimateStrokePoints(obj.Points, perStrokeCap, &remainingStrokePts)
		case canvas.TypeCard:
			proj.Title = clipBytesUTF8(obj.Title, 512)
			proj.Description = clipBytesUTF8(obj.Description, 2048)
			proj.Dir = sanitizeCanvasDir(obj.Dir)
			s.projectCanvasCard(ctx, ap, d.ID, obj, &proj, linkedCache, thumbs)
		}
		objects = append(objects, proj)
	}

	reply := remoteCanvasReply{
		OK:             true,
		Format:         "canvas",
		DocumentID:     d.ID,
		Title:          d.Title,
		Version:        d.Version,
		UpdatedAt:      d.UpdatedAt,
		ReadOnly:       parsed.ReadOnly,
		ReadOnlyReason: parsed.ReadOnlyReason,
		Corrupt:        parsed.Corrupt,
		Truncated:      truncated,
		Meta: remoteCanvasMeta{
			Background: clipBytesUTF8(strings.TrimSpace(parsed.Scene.Meta.Background), 32),
			GridSize:   safeFloat(parsed.Scene.Meta.GridSize),
		},
		Bounds: remoteCanvasBounds{
			X:      safeFloat(bounds.X),
			Y:      safeFloat(bounds.Y),
			Width:  safeFloat(bounds.Width),
			Height: safeFloat(bounds.Height),
		},
		Counts: remoteCanvasCounts{
			Note:      summary.Counts[canvas.TypeNote],
			Text:      summary.Counts[canvas.TypeText],
			Card:      summary.Counts[canvas.TypeCard],
			Frame:     summary.Counts[canvas.TypeFrame],
			Connector: summary.Counts[canvas.TypeConnector],
			Shape:     summary.Counts[canvas.TypeShape],
			Stroke:    summary.Counts[canvas.TypeStroke],
		},
		Objects: objects,
	}

	raw, err := json.Marshal(reply)
	if err != nil {
		return failure("too_large")
	}
	if caps.gzip {
		if len(transport.PackJSON(raw, true)) > transport.MaxFramePayload {
			return failure("too_large")
		}
	} else if len(raw) > transport.MaxFramePayload {
		return failure("too_large")
	}

	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
	}
	current, visible := s.visibleDocumentVersion(ctx, ap.project.ID, d.ID)
	if !visible || current.Version != d.Version || current.Kind != d.Kind {
		return failure("denied")
	}
	linkedVersions := make(map[string]int, len(linkedCache))
	for linkedID, res := range linkedCache {
		if res.ok {
			linkedVersions[linkedID] = res.doc.Version
		} else {
			linkedVersions[linkedID] = -1
		}
	}
	cache.Put(key, cachedCanvas{raw: raw, linkedVersions: linkedVersions}, len(raw))
	return raw
}

func (s *Session) projectCanvasCard(
	ctx context.Context,
	ap activeProject,
	boardID string,
	obj canvas.Object,
	proj *remoteCanvasObject,
	linkedCache map[string]linkedDocResult,
	thumbs *canvasThumbBudget,
) {
	kind := strings.ToLower(strings.TrimSpace(obj.CardKind))
	if kind == "" {
		switch {
		case strings.TrimSpace(obj.URL) != "":
			kind = canvas.CardURL
		case strings.TrimSpace(obj.Asset) != "":
			kind = canvas.CardMedia
		default:
			kind = canvas.CardDocument
		}
	}
	proj.CardKind = clipBytesUTF8(kind, 32)
	card := &remoteCanvasCard{}

	switch kind {
	case canvas.CardMedia:
		s.projectMediaCard(ctx, ap, obj, card, thumbs)
	case canvas.CardURL:
		s.projectURLCard(ctx, ap, obj, proj, card, thumbs)
	case canvas.CardBrowser:
		if strings.TrimSpace(obj.DocID) != "" {
			s.projectLinkedDocCard(ctx, ap, boardID, obj, proj, card, linkedCache, thumbs)
		} else {
			s.projectURLCard(ctx, ap, obj, proj, card, thumbs)
		}
	case canvas.CardDesign, canvas.CardDocument, canvas.CardPresentation, canvas.CardSpreadsheet:
		s.projectLinkedDocCard(ctx, ap, boardID, obj, proj, card, linkedCache, thumbs)
	default:
		card.Status = "unavailable"
	}
	proj.Card = card
}

func (s *Session) projectURLCard(
	ctx context.Context,
	ap activeProject,
	obj canvas.Object,
	proj *remoteCanvasObject,
	card *remoteCanvasCard,
	thumbs *canvasThumbBudget,
) {
	rawURL := strings.TrimSpace(obj.URL)
	if rawURL == "" {
		card.Status = "missing_source"
	} else if !canvas.IsSafeCardURL(rawURL) {
		card.Status = "unavailable"
	} else {
		proj.URL = clipBytesUTF8(rawURL, 2048)
		if u, err := url.Parse(rawURL); err == nil {
			card.Host = clipBytesUTF8(u.Host, 256)
		}
		card.Status = "ok"
	}
	if obj.Target != nil {
		if ex := strings.TrimSpace(obj.Target.Excerpt); ex != "" {
			card.Excerpt = clipRunes(catalogText(ex), maxCanvasExcerptRunes)
		}
		if lbl := strings.TrimSpace(obj.Target.ElementLabel); lbl != "" {
			card.TargetLabel = clipRunes(lbl, 120)
		}
		if snap := strings.TrimSpace(obj.Target.SnapshotAsset); snap != "" && thumbs.allowGzip && s.stillActive(ctx, ap) {
			card.ThumbData = thumbs.encodeAssetThumbnail(snap)
		}
	}
}

func (s *Session) projectMediaCard(
	ctx context.Context,
	ap activeProject,
	obj canvas.Object,
	card *remoteCanvasCard,
	thumbs *canvasThumbBudget,
) {
	asset := strings.TrimSpace(obj.Asset)
	if asset == "" {
		card.Status = "missing_source"
		return
	}
	name, err := vault.MediaName(asset)
	if err != nil {
		card.Status = "unavailable"
		return
	}
	mediaType, ok := vault.MediaPath(name)
	if !ok {
		card.Status = "unavailable"
		return
	}
	card.MediaKind = mediaType.Kind
	card.MIME = mediaType.MIME

	if !s.stillActive(ctx, ap) {
		card.Status = "unavailable"
		return
	}
	disk := thumbs.openDisk()
	if disk == nil {
		card.Status = "unavailable"
		return
	}
	f, openedMedia, err := disk.OpenMedia(asset)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			card.Status = "missing_source"
		} else {
			card.Status = "unavailable"
		}
		return
	}
	_ = f.Close()
	card.MediaKind = openedMedia.Kind
	card.MIME = openedMedia.MIME
	card.Status = "ok"

	if thumbs.allowGzip {
		if isCanvasRasterMIME(openedMedia.MIME) {
			card.ThumbData = thumbs.encodeAssetThumbnail(asset)
		} else if obj.Target != nil && strings.TrimSpace(obj.Target.Poster) != "" {
			card.ThumbData = thumbs.encodeAssetThumbnail(strings.TrimSpace(obj.Target.Poster))
		}
	}
}

func (s *Session) projectLinkedDocCard(
	ctx context.Context,
	ap activeProject,
	boardID string,
	obj canvas.Object,
	proj *remoteCanvasObject,
	card *remoteCanvasCard,
	linkedCache map[string]linkedDocResult,
	thumbs *canvasThumbBudget,
) {
	docID := strings.TrimSpace(obj.DocID)
	if docID == "" {
		card.Status = "missing_source"
		return
	}
	proj.DocID = docID
	if docID == boardID {
		card.Status = "unavailable"
		return
	}
	entry, cached := linkedCache[docID]
	if !cached {
		doc, ok := s.visibleDocument(ctx, ap.project.ID, docID)
		entry = linkedDocResult{doc: doc, ok: ok}
		linkedCache[docID] = entry
	}
	if !entry.ok {
		card.Status = "missing_source"
		return
	}
	linked := entry.doc
	card.FileKind = string(linked.Kind)
	card.FileTitle = clipBytesUTF8(linked.Title, 512)

	// Never recursively parse/preview another canvas board.
	if linked.Kind == model.DocumentCanvas {
		card.Status = "unavailable"
		return
	}
	card.Status = "ok"
	if len(linked.Body) > maxCanvasLinkedDocBytes {
		return
	}

	switch linked.Kind {
	case model.DocumentDesign:
		card.Excerpt = clipRunes(catalogText(design.ExtractSearchText(linked.Body)), maxCanvasExcerptRunes)
	case model.DocumentPresentation:
		deck, err := presentations.Parse(linked.Body)
		if err != nil {
			return
		}
		card.SlideCount = len(deck.Slides)
		if len(deck.Slides) == 0 {
			return
		}
		slideIdx := 0
		if obj.Target != nil && obj.Target.Mode == "slide" {
			wantID := strings.TrimSpace(obj.Target.SlideID)
			wantTitle := strings.TrimSpace(obj.Target.SlideTitle)
			for i, sl := range deck.Slides {
				if wantID != "" && sl.ID == wantID {
					slideIdx = i
					break
				}
				if wantID == "" && wantTitle != "" && strings.EqualFold(strings.TrimSpace(presentations.SlideTitle(sl)), wantTitle) {
					slideIdx = i
					break
				}
			}
		}
		slide := deck.Slides[slideIdx]
		slideTitle, slideText := presentations.SlideSummaryText(slide)
		if slideTitle != "" {
			card.TargetLabel = clipRunes(fmt.Sprintf("Slide %d · %s", slideIdx+1, slideTitle), 120)
		} else {
			card.TargetLabel = fmt.Sprintf("Slide %d", slideIdx+1)
		}
		if slideText != "" {
			card.Excerpt = clipRunes(catalogText(slideText), maxCanvasExcerptRunes)
		} else if slideTitle != "" {
			card.Excerpt = clipRunes(catalogText(slideTitle), maxCanvasExcerptRunes)
		}

	case model.DocumentSpreadsheet:
		wb := spreadsheets.FromStored(linked.Body)
		sheetName := ""
		rangeRef := ""
		chartID := ""
		wantChart := false
		if obj.Target != nil {
			sheetName = strings.TrimSpace(obj.Target.SheetName)
			rangeRef = strings.TrimSpace(obj.Target.RangeRef)
			chartID = strings.TrimSpace(obj.Target.ChartID)
			wantChart = obj.Target.Mode == "chart" || chartID != ""
		}
		if len(wb.Sheets) == 0 {
			if wantChart {
				card.Status = "missing_target"
			}
			return
		}
		if wantChart {
			s.projectSpreadsheetChartCard(ctx, ap, wb, sheetName, chartID, card, thumbs)
			return
		}
		sheetIdx, r, err := spreadsheets.ResolveRange(wb, sheetName, rangeRef)
		if err != nil {
			if wb.Sheets[0] != nil {
				card.SheetName = clipBytesUTF8(wb.Sheets[0].Name, 128)
				card.TargetLabel = card.SheetName
			}
			return
		}
		sheet := wb.Sheets[sheetIdx]
		card.SheetName = clipBytesUTF8(sheet.Name, 128)
		card.RangeRef = clipBytesUTF8(r.String(), 64)
		if card.RangeRef != "" {
			card.TargetLabel = clipRunes(card.SheetName+"!"+card.RangeRef, 120)
		} else {
			card.TargetLabel = clipRunes(card.SheetName, 120)
		}
		eval := spreadsheets.NewEvaluator(wb)
		maxRows := min(r.Rows(), 6)
		maxCols := min(r.Cols(), 6)
		var lines []string
		for dr := 0; dr < maxRows; dr++ {
			var vals []string
			for dc := 0; dc < maxCols; dc++ {
				cell := spreadsheets.Cell{Row: r.Start.Row + dr, Col: r.Start.Col + dc}
				v := strings.TrimSpace(spreadsheets.FormatCell(eval, sheetIdx, cell))
				if v != "" {
					vals = append(vals, v)
				}
			}
			if len(vals) > 0 {
				lines = append(lines, strings.Join(vals, " · "))
			}
		}
		if len(lines) > 0 {
			card.Excerpt = clipRunes(catalogText(strings.Join(lines, "\n")), maxCanvasExcerptRunes)
		}

	case model.DocumentBrowser:
		parsedTrail, err := trail.Parse(linked.Body)
		if err != nil {
			return
		}
		var chosen *trail.TrailNode
		if obj.Target != nil && strings.TrimSpace(obj.Target.TrailNodeID) != "" {
			chosen = parsedTrail.FindNode(strings.TrimSpace(obj.Target.TrailNodeID))
		}
		if chosen == nil {
			chosen = parsedTrail.ActiveNode()
		}
		if chosen == nil && len(parsedTrail.Nodes) > 0 {
			chosen = &parsedTrail.Nodes[0]
		}
		rawURL := strings.TrimSpace(obj.URL)
		if chosen != nil && strings.TrimSpace(chosen.URL) != "" {
			rawURL = strings.TrimSpace(chosen.URL)
		}
		if canvas.IsSafeCardURL(rawURL) {
			proj.URL = clipBytesUTF8(rawURL, 2048)
			if u, err := url.Parse(rawURL); err == nil {
				card.Host = clipBytesUTF8(u.Host, 256)
			}
		}
		if chosen != nil && strings.TrimSpace(chosen.Title) != "" {
			card.TargetLabel = clipRunes(catalogText(strings.TrimSpace(chosen.Title)), 120)
		}
		excerpt := ""
		if obj.Target != nil && strings.TrimSpace(obj.Target.AnnotationID) != "" {
			wantAnn := strings.TrimSpace(obj.Target.AnnotationID)
			for _, ann := range parsedTrail.Annotations {
				if ann.ID == wantAnn {
					if ann.Quote != "" {
						excerpt = ann.Quote
					} else {
						excerpt = ann.Body
					}
					break
				}
			}
		}
		if excerpt == "" && obj.Target != nil {
			excerpt = strings.TrimSpace(obj.Target.Excerpt)
		}
		if excerpt != "" {
			card.Excerpt = clipRunes(catalogText(excerpt), maxCanvasExcerptRunes)
		}
		if obj.Target != nil && strings.TrimSpace(obj.Target.SnapshotAsset) != "" && thumbs.allowGzip && s.stillActive(ctx, ap) {
			card.ThumbData = thumbs.encodeAssetThumbnail(strings.TrimSpace(obj.Target.SnapshotAsset))
		}

	default:
		if !markdownKind(linked.Kind) {
			return
		}
		if obj.Target != nil && strings.TrimSpace(obj.Target.HeadingText) != "" {
			card.TargetLabel = clipRunes(strings.TrimSpace(obj.Target.HeadingText), 120)
		}
		sample := clipBytesUTF8(linked.Body, 16<<10)
		layout, _ := docmodel.ParseLayout(linked.Layout)
		parsedDoc := docmodel.Parse(catalogMarkdown(sample), layout, docmodel.Options{Direction: string(linked.Direction)})
		rendered := strings.TrimSpace(catalogText(docmodel.RenderedText(parsedDoc)))
		if rendered != "" {
			card.Excerpt = clipRunes(rendered, maxCanvasExcerptRunes)
		}
	}
}

func (s *Session) projectSpreadsheetChartCard(
	ctx context.Context,
	ap activeProject,
	wb *spreadsheets.Workbook,
	sheetName string,
	chartID string,
	card *remoteCanvasCard,
	thumbs *canvasThumbBudget,
) {
	foundIdx := -1
	var foundChart *spreadsheets.Chart

	// 1. Try matching inside the specified sheet first.
	if sheetName != "" {
		if sh, idx := wb.Sheet(sheetName); sh != nil {
			for i := range sh.Charts {
				if chartID == "" || sh.Charts[i].ID == chartID {
					foundIdx = idx
					foundChart = &sh.Charts[i]
					break
				}
			}
		}
	}
	// 2. Fallback across all sheets (survives sheet renames).
	if foundChart == nil {
		for idx, sh := range wb.Sheets {
			if sh == nil {
				continue
			}
			for i := range sh.Charts {
				if chartID == "" || sh.Charts[i].ID == chartID {
					foundIdx = idx
					foundChart = &sh.Charts[i]
					break
				}
			}
			if foundChart != nil {
				break
			}
		}
	}
	if foundChart == nil {
		card.Status = "missing_target"
		return
	}

	sheet := wb.Sheets[foundIdx]
	chartType := strings.TrimSpace(foundChart.Type)
	card.ChartID = clipBytesUTF8(strings.TrimSpace(foundChart.ID), 128)
	card.ChartType = clipBytesUTF8(chartType, 64)
	card.ChartTitle = clipBytesUTF8(strings.TrimSpace(foundChart.Title), 256)
	card.SheetName = clipBytesUTF8(sheet.Name, 128)
	card.RangeRef = clipBytesUTF8(strings.TrimSpace(foundChart.Range), 64)

	label := spreadsheetChartLabel(chartType)
	if card.SheetName != "" {
		card.TargetLabel = clipRunes(label+" · "+card.SheetName, 120)
	} else {
		card.TargetLabel = clipRunes(label, 120)
	}

	previewCtx := ctx
	if spreadsheets.MapChart(chartType) && ap.path != "" {
		previewCtx = spreadsheets.WithMapAssetLoader(ctx, s.canvasMapAssetLoader(ap))
	}
	preview, err := spreadsheets.PreviewChartContext(previewCtx, wb, sheet, *foundChart)
	if err != nil || preview == nil {
		return
	}
	if summary := strings.TrimSpace(preview.Summary); summary != "" {
		card.Excerpt = clipRunes(catalogText(summary), maxCanvasExcerptRunes)
	}
	svgBytes, err := spreadsheets.ChartSVG(*foundChart, preview)
	if err != nil || len(svgBytes) == 0 {
		return
	}
	if svg := thumbs.takeChartSVG(svgBytes); svg != "" {
		card.ChartSVG = svg
	}
}

func spreadsheetChartLabel(kind string) string {
	k := strings.ToLower(strings.TrimSpace(kind))
	for _, item := range spreadsheets.ChartCapabilities() {
		if item.Value == k {
			return item.Label
		}
	}
	if k != "" {
		return strings.ToUpper(k[:1]) + k[1:]
	}
	return "Chart"
}

func (s *Session) canvasMapAssetLoader(ap activeProject) spreadsheets.MapAssetLoader {
	return func(callCtx context.Context, assetPath string) ([]byte, error) {
		if err := callCtx.Err(); err != nil {
			return nil, err
		}
		if ap.path == "" || !s.stillActive(callCtx, ap) {
			return nil, errors.New("map asset unavailable")
		}
		if err := spreadsheets.ValidateMapAssetPath(assetPath); err != nil {
			return nil, err
		}
		root, err := os.OpenRoot(ap.path)
		if err != nil {
			return nil, errors.New("map asset unavailable")
		}
		defer root.Close()
		cleanPath := path.Clean(assetPath)
		f, err := root.Open(cleanPath)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() > geomaps.MaxBytes {
			return nil, errors.New("map asset invalid")
		}
		data, err := io.ReadAll(io.LimitReader(f, geomaps.MaxBytes+1))
		if err != nil || len(data) > geomaps.MaxBytes {
			return nil, errors.New("map asset invalid")
		}
		return data, nil
	}
}

func (b *canvasThumbBudget) takeChartSVG(svg []byte) string {
	if !b.allowGzip || len(svg) == 0 {
		return ""
	}
	if b.chartCount >= maxCanvasChartSVGCount || len(svg) > maxCanvasChartSVGBytes || b.chartBytes+len(svg) > maxCanvasChartSVGTotal {
		return ""
	}
	b.chartCount++
	b.chartBytes += len(svg)
	return string(svg)
}

func isCanvasRasterMIME(mime string) bool {
	return mime == "image/png" || mime == "image/jpeg" || mime == "image/webp"
}

func (b *canvasThumbBudget) encodeAssetThumbnail(asset string) string {
	if !b.allowGzip || b.count >= maxCanvasThumbCount || b.usedBytes >= maxCanvasThumbTotal {
		return ""
	}
	name, err := vault.MediaName(asset)
	if err != nil {
		return ""
	}
	mediaType, ok := vault.MediaPath(name)
	if !ok || !isCanvasRasterMIME(mediaType.MIME) {
		return ""
	}
	disk := b.openDisk()
	if disk == nil {
		return ""
	}
	f, openedMedia, err := disk.OpenMedia(asset)
	if err != nil {
		return ""
	}
	defer f.Close()
	if openedMedia.MIME != mediaType.MIME {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(f, maxCanvasThumbSource+1))
	if err != nil || len(data) == 0 || len(data) > maxCanvasThumbSource {
		return ""
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || "image/"+format != mediaType.MIME || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxCanvasThumbPixels/cfg.Height {
		return ""
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return ""
	}
	dstW, dstH := cfg.Width, cfg.Height
	if side := max(dstW, dstH); side > maxCanvasThumbDim {
		dstW = max(1, dstW*maxCanvasThumbDim/side)
		dstH = max(1, dstH*maxCanvasThumbDim/side)
	}
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Over, nil)

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 72}); err != nil {
		return ""
	}
	if base64.StdEncoding.EncodedLen(buf.Len()) > maxCanvasThumbBytes {
		buf.Reset()
		if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 48}); err != nil {
			return ""
		}
	}
	b64Len := base64.StdEncoding.EncodedLen(buf.Len())
	if b64Len > maxCanvasThumbBytes || b.usedBytes+b64Len > maxCanvasThumbTotal {
		return ""
	}
	encoded := base64.StdEncoding.EncodeToString(buf.Bytes())
	b.count++
	b.usedBytes += len(encoded)
	return encoded
}

func (s *Session) handleCanvasAction(ctx context.Context, req command) []byte {
	if !s.allowed() {
		return failure("denied")
	}
	if req.Version <= 0 {
		return failure("invalid")
	}
	if req.DocumentID == "" {
		return failure("denied")
	}
	ap, fail := s.requireProject(ctx, req.ProjectID)
	if fail != nil {
		return fail
	}
	d, ok := s.visibleDocument(ctx, ap.project.ID, req.DocumentID)
	if !ok {
		if !s.stillActive(ctx, ap) {
			return s.projectMismatchReply(ctx)
		}
		return failure("denied")
	}
	if d.Kind != model.DocumentCanvas {
		return failure("denied")
	}
	if len(d.Body) > maxCanvasRawBodyBytes {
		return failure("too_large")
	}
	parsed := canvas.ParseBody(d.Body)
	if parsed.ReadOnly || parsed.Corrupt {
		return failure("denied")
	}

	var (
		op    canvas.Op
		objID string
	)
	switch req.Kind {
	case "addNote":
		if len(req.Text) > maxCanvasAddNoteBytes || !utf8.ValidString(req.Text) {
			return failure("invalid")
		}
		text := strings.TrimSpace(req.Text)
		if text == "" {
			return failure("invalid")
		}
		noteColor := strings.ToLower(strings.TrimSpace(req.Color))
		if noteColor == "" {
			noteColor = "yellow"
		} else if !isValidCanvasNoteColor(noteColor) {
			return failure("invalid")
		}
		width := 240.0
		if req.Width < 0 {
			return failure("invalid")
		}
		if req.Width > 0 {
			width = float64(min(max(req.Width, 120), 800))
		}
		height := 160.0
		if req.Height < 0 {
			return failure("invalid")
		}
		if req.Height > 0 {
			height = float64(min(max(req.Height, 80), 600))
		}
		var x, y float64
		if len(parsed.Scene.Objects) == 0 {
			x, y = 40, 40
		} else {
			b := canvas.Bounds(parsed.Scene)
			x = b.X + b.Width + 40
			y = b.Y
		}
		if req.X != nil {
			if math.IsNaN(*req.X) || math.IsInf(*req.X, 0) || math.Abs(*req.X) > canvas.MaxCoord {
				return failure("invalid")
			}
			x = *req.X
		}
		if req.Y != nil {
			if math.IsNaN(*req.Y) || math.IsInf(*req.Y, 0) || math.Abs(*req.Y) > canvas.MaxCoord {
				return failure("invalid")
			}
			y = *req.Y
		}
		if d.Version != req.Version {
			return failure("conflict")
		}
		objID = newRemoteCanvasObjectID(parsed.Scene.Objects)
		obj := canvas.Object{
			ID:     objID,
			Type:   canvas.TypeNote,
			X:      x,
			Y:      y,
			Width:  width,
			Height: height,
			Text:   text,
			Dir:    "auto",
			Style: &canvas.Style{
				NoteColor: noteColor,
			},
		}
		op = canvas.Op{
			Op:     canvas.OpAddObject,
			Object: &obj,
		}

	case "editNote":
		objID = strings.TrimSpace(req.ObjectID)
		if objID == "" {
			return failure("invalid")
		}
		if len(req.Text) > maxCanvasNoteTextBytes || !utf8.ValidString(req.Text) {
			return failure("invalid")
		}
		noteColor := strings.ToLower(strings.TrimSpace(req.Color))
		if noteColor != "" && !isValidCanvasNoteColor(noteColor) {
			return failure("invalid")
		}
		if d.Version != req.Version {
			return failure("conflict")
		}
		var target *canvas.Object
		for i := range parsed.Scene.Objects {
			if parsed.Scene.Objects[i].ID == objID {
				target = &parsed.Scene.Objects[i]
				break
			}
		}
		if target == nil || (target.Type != canvas.TypeNote && target.Type != canvas.TypeText) || target.Locked {
			return failure("denied")
		}
		patch := map[string]any{
			"text": req.Text,
		}
		if noteColor != "" {
			patch["style"] = map[string]any{
				"noteColor": noteColor,
			}
		}
		patchBytes, err := json.Marshal(patch)
		if err != nil {
			return failure("invalid")
		}
		op = canvas.Op{
			Op:    canvas.OpUpdateObject,
			ID:    objID,
			Patch: patchBytes,
		}

	default:
		return failure("invalid")
	}

	if !s.allowed() {
		return failure("denied")
	}
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
	}
	res, err := s.workspace.ApplyCanvasOps(ctx, d.ID, int64(req.Version), "", []canvas.Op{op})
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
	}
	if err != nil {
		if errors.Is(err, model.ErrConflict) {
			return failure("conflict")
		}
		return failure("unavailable")
	}
	// Best-effort navigation so the desktop follows the edited board live.
	_ = s.navigate(ctx, ap.project.ID, d.ID)
	return encode(map[string]any{
		"ok":         true,
		"documentId": d.ID,
		"version":    res.Version,
		"updatedAt":  res.UpdatedAt,
		"objectId":   objID,
	})
}

func newRemoteCanvasObjectID(existing []canvas.Object) string {
	seen := make(map[string]struct{}, len(existing))
	for _, o := range existing {
		seen[o.ID] = struct{}{}
	}
	for {
		id := "m_" + strings.ToLower(rand.Text()[:12])
		if _, dup := seen[id]; !dup {
			return id
		}
	}
}

func isNativeCanvasType(typ string) bool {
	switch typ {
	case canvas.TypeNote, canvas.TypeText, canvas.TypeShape, canvas.TypeFrame, canvas.TypeCard, canvas.TypeConnector, canvas.TypeStroke:
		return true
	default:
		return false
	}
}

func isValidCanvasNoteColor(c string) bool {
	switch c {
	case "yellow", "blue", "green", "pink", "purple", "neutral":
		return true
	default:
		return false
	}
}

func sanitizeCanvasDir(dir string) string {
	switch strings.ToLower(strings.TrimSpace(dir)) {
	case "ltr", "rtl", "auto":
		return strings.ToLower(strings.TrimSpace(dir))
	default:
		return ""
	}
}

func sanitizeCanvasRouting(routing string) string {
	switch strings.ToLower(strings.TrimSpace(routing)) {
	case "curved", "straight", "elbow":
		return strings.ToLower(strings.TrimSpace(routing))
	default:
		return ""
	}
}

func projectCanvasStyle(st *canvas.Style) *remoteCanvasStyle {
	if st == nil {
		return nil
	}
	out := &remoteCanvasStyle{
		NoteColor:    clipBytesUTF8(strings.TrimSpace(st.NoteColor), 64),
		FillColor:    clipBytesUTF8(strings.TrimSpace(st.FillColor), 64),
		StrokeColor:  clipBytesUTF8(strings.TrimSpace(st.StrokeColor), 64),
		TextColor:    clipBytesUTF8(strings.TrimSpace(st.TextColor), 64),
		StrokeWidth:  safeFloatPtr(st.StrokeWidth),
		Opacity:      safeFloatPtr(st.Opacity),
		FontSize:     safeFloatPtr(st.FontSize),
		FontFamily:   clipBytesUTF8(strings.TrimSpace(st.FontFamily), 64),
		TextAlign:    clipBytesUTF8(strings.TrimSpace(st.TextAlign), 32),
		CornerRadius: safeFloatPtr(st.CornerRadius),
		Dash:         clipBytesUTF8(strings.TrimSpace(st.Dash), 32),
	}
	if *out == (remoteCanvasStyle{}) {
		return nil
	}
	return out
}

func decimateStrokePoints(raw [][]float64, perStrokeCap int, remaining *int) [][]float64 {
	if len(raw) == 0 || perStrokeCap <= 0 || *remaining <= 0 {
		return nil
	}
	clean := make([][]float64, 0, len(raw))
	for _, pt := range raw {
		if len(pt) < 2 {
			continue
		}
		if math.IsNaN(pt[0]) || math.IsInf(pt[0], 0) || math.IsNaN(pt[1]) || math.IsInf(pt[1], 0) {
			continue
		}
		p := 0.5
		if len(pt) >= 3 && !math.IsNaN(pt[2]) && !math.IsInf(pt[2], 0) {
			p = min(max(pt[2], 0), 1)
		}
		clean = append(clean, []float64{pt[0], pt[1], p})
	}
	if len(clean) == 0 {
		return nil
	}
	limit := min(perStrokeCap, *remaining)
	if limit <= 0 {
		return nil
	}
	if len(clean) <= limit {
		*remaining -= len(clean)
		return clean
	}
	if limit == 1 {
		*remaining -= 1
		return [][]float64{clean[0]}
	}
	out := make([][]float64, limit)
	n := len(clean)
	for i := 0; i < limit; i++ {
		idx := i * (n - 1) / (limit - 1)
		out[i] = clean[idx]
	}
	*remaining -= limit
	return out
}

func safeFloat(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func safeFloatPtr(p *float64) *float64 {
	if p == nil || math.IsNaN(*p) || math.IsInf(*p, 0) {
		return nil
	}
	v := *p
	return &v
}

func clipBytesUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	limit := maxBytes
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit]
}

func clipRunes(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	if maxRunes == 1 {
		return "…"
	}
	return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
}
