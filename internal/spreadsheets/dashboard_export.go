package spreadsheets

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"math"
	"regexp"
	"slices"
	"strings"

	xnethtml "golang.org/x/net/html"
)

const maxStoryExportBytes = 8 << 20

// ExportDataAudit documents exactly which fields and rows were included in a
// static export and confirms hidden/unselected columns, scripts, and remote
// URLs were stripped.
type ExportDataAudit struct {
	IncludedFields  []string `json:"includedFields"`
	StrippedFields  []string `json:"strippedFields"`
	IncludedRows    int      `json:"includedRows"`
	StrippedRows    int      `json:"strippedRows"`
	HiddenColsClean bool     `json:"hiddenColsClean"`
	ZeroScripts     bool     `json:"zeroScripts"`
	ZeroRemoteURLs  bool     `json:"zeroRemoteUrls"`
	ReducedMotion   bool     `json:"reducedMotion"`
	Notes           []string `json:"notes,omitempty"`
}

// StoryStepExport is one deterministic static frame in a story export.
type StoryStepExport struct {
	Index        int            `json:"index"`
	StepID       string         `json:"stepId"`
	Title        string         `json:"title,omitempty"`
	Caption      string         `json:"caption,omitempty"`
	AltText      string         `json:"altText,omitempty"`
	HighlightIDs []string       `json:"highlightIds,omitempty"`
	Camera       *MapCameraStep `json:"camera,omitempty"`
	SVG          string         `json:"svg"`
}

// StoryExportBundle holds the offline static SVG sequence, self-contained HTML
// bundle, per-step frames, and the explicit DataAudit report.
type StoryExportBundle struct {
	StoryID   string            `json:"storyId"`
	Title     string            `json:"title,omitempty"`
	Steps     []StoryStepExport `json:"steps"`
	SVG       string            `json:"svg"`
	HTML      string            `json:"html"`
	DataAudit ExportDataAudit   `json:"dataAudit"`
}

var (
	unsafeStyleCSS = regexp.MustCompile(`(?i)url\s*\(|@import\b|expression\s*\(|javascript\s*:|vbscript\s*:`)
)

var safeStoryExportTags = map[string]bool{
	// HTML container/text tags emitted by renderStoryStaticHTML.
	"html": true, "head": true, "meta": true, "title": true, "style": true,
	"body": true, "main": true, "header": true, "h1": true, "h2": true,
	"p": true, "bdi": true, "section": true, "figure": true, "figcaption": true,
	"table": true, "thead": true, "tbody": true, "tr": true, "th": true, "td": true,
	"footer": true, "strong": true,
	// Static SVG tags emitted by renderStoryStepSVG / composeStorySequenceSVG.
	"svg": true, "desc": true, "rect": true, "text": true, "g": true,
	"path": true, "circle": true, "line": true, "polygon": true, "tspan": true,
	"defs": true, "clippath": true, "marker": true,
}

func isHiddenColumn(sheet *Sheet, colIdx int) bool {
	if sheet == nil || len(sheet.Cols) == 0 {
		return false
	}
	width, ok := sheet.Cols[ColumnName(colIdx)]
	return ok && width <= 0
}

// RenderStorySequence produces a deterministic, offline, script-free static SVG
// sequence and static HTML bundle for story, stripping unselected and hidden
// columns and recording an explicit DataAudit report.
func RenderStorySequence(ctx context.Context, wb *Workbook, sheet *Sheet, story StorySpec) (*StoryExportBundle, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	evalRes, err := EvaluateStory(ctx, wb, sheet, story)
	if err != nil {
		return nil, err
	}

	includedSet := map[string]bool{}
	strippedSet := map[string]bool{}
	totalIncludedRows := 0
	totalStrippedRows := 0
	allReduced := true

	dashByID := make(map[string]DashboardSpec, len(sheet.Dashboards))
	for _, d := range sheet.Dashboards {
		dashByID[d.ID] = d
	}
	chartByID := make(map[string]Chart, len(sheet.Charts))
	for _, c := range sheet.Charts {
		chartByID[c.ID] = c
	}

	// Determine all columns present on the sheet so unselected/hidden columns are audited.
	_, usedCols := sheet.Bounds()
	eval := NewEvaluator(wb)
	_, ownerIdx := wb.Sheet(sheet.Name)

	auditKey := func(s *Sheet, col int) string {
		name := ColumnName(col)
		if s == nil || s == sheet {
			return name
		}
		return s.Name + "!" + name
	}

	seenSheets := map[*Sheet]bool{sheet: true}
	recordSheetColumns := func(s *Sheet, r Range, selectedCols map[int]bool) {
		if s == nil {
			s = sheet
		}
		seenSheets[s] = true
		for col := r.Start.Col; col <= r.End.Col; col++ {
			key := auditKey(s, col)
			if isHiddenColumn(s, col) || !selectedCols[col] {
				strippedSet[key] = true
			} else {
				includedSet[key] = true
			}
		}
		_, sUsedCols := s.Bounds()
		for col := 0; col < sUsedCols; col++ {
			if isHiddenColumn(s, col) {
				strippedSet[auditKey(s, col)] = true
			}
		}
	}

	stepExports := make([]StoryStepExport, 0, len(evalRes.Steps))
	stepHeights := make([]int, 0, len(evalRes.Steps))
	const frameWidth = 840
	hiddenColsClean := true
	var auditNotes []string
	auditNotes = append(auditNotes, "Self-contained offline static export; unselected and hidden columns stripped.")

	for i := range evalRes.Steps {
		stepEv := &evalRes.Steps[i]
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		stepSpec := story.Steps[i]
		if !stepSpec.ReducedMotion {
			allReduced = false
		}

		// Audit columns and strip/redact any hidden columns from all panel kinds before rendering.
		if stepEv.Dashboard != nil {
			dash := dashByID[stepSpec.DashboardID]
			panelByID := make(map[string]DashboardPanel, len(dash.Panels))
			for _, p := range dash.Panels {
				panelByID[p.ID] = p
			}
			for pi := range stepEv.Dashboard.Panels {
				pr := &stepEv.Dashboard.Panels[pi]
				pSpec := panelByID[pr.PanelID]
				totalIncludedRows += pr.MatchedRows
				totalStrippedRows += pr.FilteredOutRows

				switch pr.Kind {
				case "table":
					srcSheet, _, _ := resolvePanelSourceSheet(wb, sheet, ownerIdx, pSpec.SourceSheet)
					if srcSheet == nil {
						srcSheet = sheet
					}
					r, err := ParseRange(pSpec.Range)
					selectedCols := map[int]bool{}
					if pr.Table != nil {
						keptCols := make([]TableColumn, 0, len(pr.Table.Columns))
						keptIdx := make([]int, 0, len(pr.Table.Columns))
						for ci, col := range pr.Table.Columns {
							colNum := ColumnIndex(col.Key)
							if isHiddenColumn(srcSheet, colNum) {
								strippedSet[auditKey(srcSheet, colNum)] = true
								continue
							}
							selectedCols[colNum] = true
							keptCols = append(keptCols, col)
							keptIdx = append(keptIdx, ci)
						}
						if len(keptCols) != len(pr.Table.Columns) {
							pr.Table.Columns = keptCols
							for ri := range pr.Table.Rows {
								oldCells := pr.Table.Rows[ri].Cells
								newCells := make([]TableCell, len(keptIdx))
								for ni, oi := range keptIdx {
									if oi < len(oldCells) {
										newCells[ni] = oldCells[oi]
									}
								}
								pr.Table.Rows[ri].Cells = newCells
							}
						}
					}
					if err == nil {
						recordSheetColumns(srcSheet, r, selectedCols)
					}
				case "scorecard", "gauge":
					srcSheet, srcIdx, _ := resolvePanelSourceSheet(wb, sheet, ownerIdx, pSpec.SourceSheet)
					if srcSheet == nil {
						srcSheet, srcIdx = sheet, ownerIdx
					}
					if r, err := ParseRange(pSpec.Range); err == nil {
						_, hasHeader := detectTableHeader(eval, srcSheet, srcIdx, r, pSpec.Headers)
						selectedCols := map[int]bool{}
						referencesHidden := false
						if ci, ok := resolveFieldColumn(eval, srcSheet, srcIdx, r, hasHeader, pSpec.ValueField); ok {
							if isHiddenColumn(srcSheet, ci) {
								referencesHidden = true
								strippedSet[auditKey(srcSheet, ci)] = true
							} else {
								selectedCols[ci] = true
							}
						}
						if pSpec.BaselineField != "" {
							if ci, ok := resolveFieldColumn(eval, srcSheet, srcIdx, r, hasHeader, pSpec.BaselineField); ok {
								if isHiddenColumn(srcSheet, ci) {
									referencesHidden = true
									strippedSet[auditKey(srcSheet, ci)] = true
								} else {
									selectedCols[ci] = true
								}
							}
						}
						if referencesHidden {
							pr.Scorecard = nil
							pr.Gauge = nil
							pr.Warnings = append(pr.Warnings, "Panel redacted from static export because it references a hidden column.")
							selectedCols = map[int]bool{}
						}
						recordSheetColumns(srcSheet, r, selectedCols)
					}
				case "chart":
					if ch, ok := chartByID[pSpec.ChartID]; ok {
						if r, cols, _, err := ch.chartLayout(); err == nil {
							srcSheet, _, _ := resolvePanelSourceSheet(wb, sheet, ownerIdx, ch.SourceSheet)
							if srcSheet == nil {
								srcSheet = sheet
							}
							selectedCols := map[int]bool{}
							referencesHidden := false
							for _, c := range cols {
								if isHiddenColumn(srcSheet, c) {
									referencesHidden = true
									strippedSet[auditKey(srcSheet, c)] = true
								} else {
									selectedCols[c] = true
								}
							}
							if referencesHidden {
								pr.Chart = nil
								pr.Warnings = append(pr.Warnings, "Chart panel redacted from static export because it references a hidden column.")
								selectedCols = map[int]bool{}
							}
							recordSheetColumns(srcSheet, r, selectedCols)
						}
					}
				case "analysis":
					if pr.Analysis != nil {
						for _, a := range sheet.Analyses {
							if a.ID == pr.Analysis.AnalysisID {
								if _, r, fields, err := validateAnalysis(a); err == nil {
									selectedCols := map[int]bool{}
									referencesHidden := false
									for _, f := range fields {
										if isHiddenColumn(sheet, f) {
											referencesHidden = true
											strippedSet[auditKey(sheet, f)] = true
										} else {
											selectedCols[f] = true
										}
									}
									if referencesHidden {
										pr.Analysis = nil
										pr.Warnings = append(pr.Warnings, "Analysis panel redacted from static export because it references a hidden column.")
										selectedCols = map[int]bool{}
									}
									recordSheetColumns(sheet, r, selectedCols)
								}
								break
							}
						}
					}
				}
			}
		}

		for _, cid := range stepSpec.TargetChartIDs {
			if ch, ok := chartByID[cid]; ok {
				if r, cols, _, err := ch.chartLayout(); err == nil {
					srcSheet, _, _ := resolvePanelSourceSheet(wb, sheet, ownerIdx, ch.SourceSheet)
					if srcSheet == nil {
						srcSheet = sheet
					}
					selectedCols := map[int]bool{}
					referencesHidden := false
					for _, c := range cols {
						if isHiddenColumn(srcSheet, c) {
							referencesHidden = true
							strippedSet[auditKey(srcSheet, c)] = true
						} else {
							selectedCols[c] = true
						}
					}
					if referencesHidden && stepEv.Charts != nil {
						if cp, exists := stepEv.Charts[cid]; exists {
							cp.Summary = "Redacted from static export: references hidden column."
							stepEv.Charts[cid] = cp
						}
						selectedCols = map[int]bool{}
					}
					recordSheetColumns(srcSheet, r, selectedCols)
				}
			}
		}

		frameSVG, frameHeight := renderStoryStepSVG(*stepEv, frameWidth)
		stepHeights = append(stepHeights, frameHeight)
		stepExports = append(stepExports, StoryStepExport{
			Index:        stepEv.Index,
			StepID:       stepEv.StepID,
			Title:        stepEv.Title,
			Caption:      stepEv.Caption,
			AltText:      stepEv.AltText,
			HighlightIDs: slices.Clone(stepEv.HighlightIDs),
			Camera:       stepEv.Camera,
			SVG:          frameSVG,
		})
	}

	// Ensure any column in the owner sheet that was never explicitly included is marked stripped.
	for col := 0; col < usedCols; col++ {
		key := auditKey(sheet, col)
		if !includedSet[key] {
			strippedSet[key] = true
		}
	}
	// Never list a hidden column from any referenced sheet as included.
	for s := range seenSheets {
		_, sUsedCols := s.Bounds()
		for col := 0; col < sUsedCols; col++ {
			if isHiddenColumn(s, col) {
				key := auditKey(s, col)
				if includedSet[key] {
					hiddenColsClean = false
				}
				delete(includedSet, key)
				strippedSet[key] = true
			}
		}
		for colName, width := range s.Cols {
			if width <= 0 {
				col := ColumnIndex(colName)
				key := auditKey(s, col)
				if includedSet[key] {
					hiddenColsClean = false
				}
				delete(includedSet, key)
				strippedSet[key] = true
			}
		}
	}

	includedFields := make([]string, 0, len(includedSet))
	for k := range includedSet {
		includedFields = append(includedFields, k)
	}
	slices.Sort(includedFields)

	strippedFields := make([]string, 0, len(strippedSet))
	for k := range strippedSet {
		if !includedSet[k] {
			strippedFields = append(strippedFields, k)
		}
	}
	slices.Sort(strippedFields)

	audit := ExportDataAudit{
		IncludedFields:  includedFields,
		StrippedFields:  strippedFields,
		IncludedRows:    totalIncludedRows,
		StrippedRows:    totalStrippedRows,
		HiddenColsClean: hiddenColsClean,
		ZeroScripts:     true,
		ZeroRemoteURLs:  true,
		ReducedMotion:   allReduced,
		Notes:           auditNotes,
	}

	combinedSVG := composeStorySequenceSVG(story, stepExports, stepHeights, frameWidth)
	staticHTML := renderStoryStaticHTML(story, evalRes, stepExports, audit)

	if len(combinedSVG) > maxStoryExportBytes || len(staticHTML) > maxStoryExportBytes {
		return nil, fmt.Errorf("story export exceeds %d MiB safety limit", maxStoryExportBytes>>20)
	}
	if err := verifySafeStaticSVG(combinedSVG); err != nil {
		return nil, fmt.Errorf("story SVG failed safety verification: %w", err)
	}
	if err := verifySafeStaticExport(staticHTML); err != nil {
		return nil, fmt.Errorf("story HTML failed safety verification: %w", err)
	}

	return &StoryExportBundle{
		StoryID:   story.ID,
		Title:     story.Title,
		Steps:     stepExports,
		SVG:       combinedSVG,
		HTML:      staticHTML,
		DataAudit: audit,
	}, nil
}

func verifySafeStaticAttr(name, val string) error {
	nameLower := strings.ToLower(strings.TrimSpace(name))
	valTrim := strings.TrimSpace(val)
	valLower := strings.ToLower(valTrim)
	if nameLower == "xmlns" {
		if valTrim == "http://www.w3.org/2000/svg" {
			return nil
		}
		return fmt.Errorf("detected prohibited xmlns value %q", valTrim)
	}
	if strings.HasPrefix(nameLower, "on") {
		return fmt.Errorf("detected prohibited event handler attribute %q", nameLower)
	}
	if nameLower == "style" {
		if unsafeStyleCSS.MatchString(valTrim) {
			return fmt.Errorf("detected prohibited inline style resource")
		}
		return nil
	}
	switch nameLower {
	case "href", "src", "xlink:href", "action", "formaction", "data", "poster", "background":
		return fmt.Errorf("detected prohibited link or media attribute %q", nameLower)
	}
	if strings.Contains(valLower, "javascript:") || strings.Contains(valLower, "vbscript:") ||
		strings.Contains(valLower, "file:") || strings.Contains(valLower, "ftp:") ||
		strings.Contains(valLower, "http://") || strings.Contains(valLower, "https://") {
		return fmt.Errorf("detected prohibited URL scheme in attribute %q", nameLower)
	}
	if strings.Contains(valLower, "url(") {
		return fmt.Errorf("detected prohibited url() reference in attribute %q", nameLower)
	}
	return nil
}

func verifySafeStaticSVG(markup string) error {
	dec := xml.NewDecoder(strings.NewReader(markup))
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("invalid SVG XML: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			tag := strings.ToLower(t.Name.Local)
			if !safeStoryExportTags[tag] || tag == "style" {
				return fmt.Errorf("detected prohibited SVG tag %q", t.Name.Local)
			}
			for _, attr := range t.Attr {
				if attr.Name.Space != "" && attr.Name.Space != "xmlns" {
					return fmt.Errorf("detected prohibited namespaced attribute %q", attr.Name.Local)
				}
				if err := verifySafeStaticAttr(attr.Name.Local, attr.Value); err != nil {
					return err
				}
			}
		case xml.ProcInst, xml.Directive:
			return fmt.Errorf("detected prohibited XML processing instruction or directive")
		}
	}
	return nil
}

func verifySafeStaticExport(markup string) error {
	z := xnethtml.NewTokenizer(strings.NewReader(markup))
	inStyle := false
	for {
		tt := z.Next()
		switch tt {
		case xnethtml.ErrorToken:
			if z.Err() == io.EOF {
				return nil
			}
			return fmt.Errorf("invalid HTML markup: %w", z.Err())
		case xnethtml.StartTagToken, xnethtml.SelfClosingTagToken:
			nameBytes, hasAttr := z.TagName()
			tag := strings.ToLower(string(nameBytes))
			if !safeStoryExportTags[tag] {
				return fmt.Errorf("detected prohibited tag %q", tag)
			}
			if tag == "style" && tt == xnethtml.StartTagToken {
				inStyle = true
			}
			for hasAttr {
				keyBytes, valBytes, more := z.TagAttr()
				hasAttr = more
				if err := verifySafeStaticAttr(string(keyBytes), string(valBytes)); err != nil {
					return err
				}
			}
		case xnethtml.EndTagToken:
			nameBytes, _ := z.TagName()
			if strings.EqualFold(string(nameBytes), "style") {
				inStyle = false
			}
		case xnethtml.TextToken:
			if inStyle && unsafeStyleCSS.Match(z.Text()) {
				return fmt.Errorf("detected prohibited stylesheet resource")
			}
		}
	}
}

func renderStoryStepSVG(step StoryStepEvaluation, width int) (string, int) {
	var b bytes.Buffer
	title := step.Title
	if strings.TrimSpace(title) == "" {
		title = fmt.Sprintf("Step %d", step.Index+1)
	}
	alt := step.AltText
	if strings.TrimSpace(alt) == "" {
		alt = step.Caption
	}
	if strings.TrimSpace(alt) == "" {
		alt = title
	}

	// Estimate height cleanly based on panels & charts.
	y := 86
	var body bytes.Buffer

	if step.Caption != "" {
		fmt.Fprintf(&body, `<text x="24" y="%d" font-size="13" fill="#4b5563" unicode-bidi="plaintext">%s</text>`+"\n", y, svgText(truncateRunes(step.Caption, 120)))
		y += 24
	}
	if step.Camera != nil {
		camText := fmt.Sprintf("Camera · lon %.4f · lat %.4f · zoom %.2f", step.Camera.CenterLon, step.Camera.CenterLat, step.Camera.Zoom)
		if step.Camera.Projection != "" {
			camText += " · " + step.Camera.Projection
		}
		fmt.Fprintf(&body, `<text x="24" y="%d" font-size="11" fill="#374151">%s</text>`+"\n", y, svgText(camText))
		y += 20
	}
	if len(step.HighlightIDs) > 0 {
		fmt.Fprintf(&body, `<text x="24" y="%d" font-size="11" fill="#1d4ed8">Highlights: %s</text>`+"\n", y, svgText(strings.Join(step.HighlightIDs, ", ")))
		y += 20
	}

	if step.Dashboard != nil {
		for _, p := range step.Dashboard.Panels {
			panelH := 78
			if p.Table != nil {
				panelH = 48 + min(5, len(p.Table.Rows))*20
			}
			fmt.Fprintf(&body, `<rect x="24" y="%d" width="%d" height="%d" rx="8" fill="#f9fafb" stroke="#d1d5db"/>`+"\n", y, width-48, panelH)
			pTitle := p.Title
			if strings.TrimSpace(pTitle) == "" {
				pTitle = p.PanelID
			}
			fmt.Fprintf(&body, `<text x="38" y="%d" font-size="13" font-weight="600" fill="#111827" unicode-bidi="plaintext">%s</text>`+"\n", y+22, svgText(truncateRunes(pTitle, 80)))
			detail := panelSVGDetailLine(p)
			fmt.Fprintf(&body, `<text x="38" y="%d" font-size="12" fill="#374151" unicode-bidi="plaintext">%s</text>`+"\n", y+44, svgText(truncateRunes(detail, 110)))

			if p.Gauge != nil {
				barX, barY, barW := 38, y+54, width-76
				fmt.Fprintf(&body, `<rect x="%d" y="%d" width="%d" height="10" rx="5" fill="#e5e7eb"/>`+"\n", barX, barY, barW)
				if p.Gauge.ClampedRatio != nil {
					fillW := int(math.Round(float64(barW) * (*p.Gauge.ClampedRatio)))
					fillHex := "#2f6fb0"
					if p.Gauge.Status == "over_limit" {
						fillHex = "#b5475c"
					} else if p.Gauge.Status == "under_limit" {
						fillHex = "#d07a2c"
					}
					fmt.Fprintf(&body, `<rect x="%d" y="%d" width="%d" height="10" rx="5" fill="%s"/>`+"\n", barX, barY, fillW, fillHex)
				}
			} else if p.Table != nil && len(p.Table.Rows) > 0 {
				rowY := y + 60
				for ri, tr := range p.Table.Rows {
					if ri >= 4 {
						break
					}
					parts := make([]string, len(tr.Cells))
					for ci, cell := range tr.Cells {
						parts[ci] = cell.Display
					}
					fmt.Fprintf(&body, `<text x="38" y="%d" font-size="11" fill="#4b5563" unicode-bidi="plaintext">%s</text>`+"\n", rowY, svgText(truncateRunes(strings.Join(parts, " | "), 110)))
					rowY += 18
				}
			} else if len(p.Warnings) > 0 {
				fmt.Fprintf(&body, `<text x="38" y="%d" font-size="11" fill="#92400e" unicode-bidi="plaintext">%s</text>`+"\n", y+64, svgText(truncateRunes(p.Warnings[0], 110)))
			}
			y += panelH + 12
		}
	}

	if len(step.Charts) > 0 {
		chartKeys := make([]string, 0, len(step.Charts))
		for k := range step.Charts {
			chartKeys = append(chartKeys, k)
		}
		slices.Sort(chartKeys)
		for _, cid := range chartKeys {
			cp := step.Charts[cid]
			fmt.Fprintf(&body, `<rect x="24" y="%d" width="%d" height="58" rx="8" fill="#f3f4f6" stroke="#d1d5db"/>`+"\n", y, width-48)
			fmt.Fprintf(&body, `<text x="38" y="%d" font-size="13" font-weight="600" fill="#111827">Chart: %s</text>`+"\n", y+22, svgText(cid))
			fmt.Fprintf(&body, `<text x="38" y="%d" font-size="11" fill="#4b5563">%s</text>`+"\n", y+42, svgText(truncateRunes(cp.Summary, 110)))
			y += 70
		}
	}

	height := max(150, y+20)
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" role="img" aria-label="%s">`+"\n", width, height, width, height, svgText(alt))
	fmt.Fprintf(&b, `<title>%s</title>`+"\n", svgText(title))
	fmt.Fprintf(&b, `<desc>%s</desc>`+"\n", svgText(alt))
	fmt.Fprintf(&b, `<rect x="0" y="0" width="%d" height="%d" rx="12" fill="#ffffff" stroke="#e5e7eb"/>`+"\n", width, height)
	fmt.Fprintf(&b, `<text x="24" y="34" font-size="11" font-weight="600" fill="#6b7280">STEP %d</text>`+"\n", step.Index+1)
	fmt.Fprintf(&b, `<text x="24" y="58" font-size="18" font-weight="700" fill="#111827" unicode-bidi="plaintext">%s</text>`+"\n", svgText(truncateRunes(title, 90)))
	b.Write(body.Bytes())
	b.WriteString("</svg>")
	return b.String(), height
}

func panelSVGDetailLine(p DashboardPanelResult) string {
	switch p.Kind {
	case "scorecard":
		if p.Scorecard == nil || p.Scorecard.Value == nil {
			return "Scorecard · missing"
		}
		line := fmt.Sprintf("Scorecard (%s) · %s", p.Scorecard.Aggregate, NumberText(*p.Scorecard.Value))
		if p.Scorecard.Delta != nil {
			line += fmt.Sprintf(" · delta %s", NumberText(*p.Scorecard.Delta))
		}
		if p.Scorecard.ZeroBaseline {
			line += " · baseline zero (% n/a)"
		} else if p.Scorecard.PercentDelta != nil {
			line += fmt.Sprintf(" (%s%%)", NumberText(*p.Scorecard.PercentDelta))
		}
		return line
	case "gauge":
		if p.Gauge == nil {
			return "Gauge · missing"
		}
		if p.Gauge.Value == nil {
			return fmt.Sprintf("Gauge · status: %s (range %s..%s)", p.Gauge.Status, NumberText(p.Gauge.Min), NumberText(p.Gauge.Max))
		}
		line := fmt.Sprintf("Gauge · %s / [%s..%s] · status: %s", NumberText(*p.Gauge.Value), NumberText(p.Gauge.Min), NumberText(p.Gauge.Max), p.Gauge.Status)
		if p.Gauge.ThresholdBand != "" {
			line += " · band: " + p.Gauge.ThresholdBand
		}
		return line
	case "chart":
		if p.Chart != nil {
			return p.Chart.Summary
		}
		return "Chart panel"
	case "analysis":
		if p.Analysis != nil {
			return fmt.Sprintf("Analysis (%s) · %d results · refitApplied=%t", p.Analysis.Method, p.Analysis.Total, p.RefitApplied)
		}
		return "Analysis panel"
	case "table":
		if p.Table != nil {
			return fmt.Sprintf("Table · %d rows · page %d/%d", p.Table.TotalRows, p.Table.Page+1, max(1, p.Table.TotalPages))
		}
		return "Table panel"
	default:
		return p.Kind
	}
}

func composeStorySequenceSVG(story StorySpec, steps []StoryStepExport, heights []int, width int) string {
	totalH := 64
	for _, h := range heights {
		totalH += h + 16
	}
	title := story.Title
	if strings.TrimSpace(title) == "" {
		title = story.ID
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" role="img" aria-label="%s">`+"\n", width+32, totalH, width+32, totalH, svgText(title))
	fmt.Fprintf(&b, `<title>%s</title>`+"\n", svgText(title))
	fmt.Fprintf(&b, `<rect x="0" y="0" width="%d" height="%d" fill="#f3f4f6"/>`+"\n", width+32, totalH)
	fmt.Fprintf(&b, `<text x="16" y="38" font-size="20" font-weight="700" fill="#111827" unicode-bidi="plaintext">%s</text>`+"\n", svgText(truncateRunes(title, 90)))
	y := 56
	for i, st := range steps {
		fmt.Fprintf(&b, `<g transform="translate(16,%d)">%s</g>`+"\n", y, stripOuterSVGTag(st.SVG))
		y += heights[i] + 16
	}
	b.WriteString("</svg>")
	return b.String()
}

func stripOuterSVGTag(svg string) string {
	start := strings.Index(svg, ">")
	end := strings.LastIndex(svg, "</svg>")
	if start < 0 || end <= start {
		return ""
	}
	return svg[start+1 : end]
}

func renderStoryStaticHTML(story StorySpec, evalRes *StoryEvaluation, steps []StoryStepExport, audit ExportDataAudit) string {
	title := story.Title
	if strings.TrimSpace(title) == "" {
		title = story.ID
	}
	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	b.WriteString("<meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'none'; style-src 'unsafe-inline'; img-src data:;\">\n")
	b.WriteString("<title>" + html.EscapeString(title) + "</title>\n")
	b.WriteString("<style>\n")
	b.WriteString(":root{color-scheme:light;font-family:\"MV Faseyha\",\"Faruma\",system-ui,-apple-system,sans-serif;}\n")
	b.WriteString("body{margin:0;padding:24px;background:#f8fafc;color:#111827;line-height:1.5;}\n")
	b.WriteString("main{max-width:920px;margin:0 auto;}\n")
	b.WriteString("section.step{background:#fff;border:1px solid #e2e8f0;border-radius:12px;padding:20px;margin:0 0 24px 0;break-inside:avoid;}\n")
	b.WriteString("figure{margin:12px 0;}\n")
	b.WriteString("figcaption{color:#475569;font-size:0.95rem;margin-top:8px;}\n")
	b.WriteString("table{width:100%;border-collapse:collapse;margin-top:12px;font-size:0.9rem;}\n")
	b.WriteString("th,td{border:1px solid #e2e8f0;padding:6px 8px;text-align:start;}\n")
	b.WriteString("th{background:#f1f5f9;}\n")
	b.WriteString("footer.audit{font-size:0.85rem;color:#475569;border-top:1px solid #cbd5e1;padding-top:12px;margin-top:24px;}\n")
	b.WriteString("@media (prefers-reduced-motion: reduce){*{animation:none !important;transition:none !important;}}\n")
	b.WriteString("@media print{body{background:#fff;padding:0;}section.step{page-break-inside:avoid;border-color:#94a3b8;}}\n")
	b.WriteString("</style>\n</head>\n<body>\n<main>\n")
	b.WriteString("<header><h1 dir=\"auto\"><bdi>" + html.EscapeString(title) + "</bdi></h1>")
	if story.Description != "" {
		b.WriteString("<p dir=\"auto\"><bdi>" + html.EscapeString(story.Description) + "</bdi></p>")
	}
	b.WriteString("</header>\n")

	for i, st := range steps {
		ev := evalRes.Steps[i]
		stepTitle := st.Title
		if strings.TrimSpace(stepTitle) == "" {
			stepTitle = fmt.Sprintf("Step %d", i+1)
		}
		b.WriteString("<section class=\"step\" aria-labelledby=\"step-h-" + fmt.Sprintf("%d", i+1) + "\">\n")
		b.WriteString("<h2 id=\"step-h-" + fmt.Sprintf("%d", i+1) + "\" dir=\"auto\"><bdi>" + html.EscapeString(stepTitle) + "</bdi></h2>\n")
		b.WriteString("<figure>\n")
		b.WriteString(st.SVG)
		b.WriteString("\n")
		if st.Caption != "" {
			b.WriteString("<figcaption dir=\"auto\"><bdi>" + html.EscapeString(st.Caption) + "</bdi></figcaption>\n")
		}
		b.WriteString("</figure>\n")

		if ev.Dashboard != nil {
			for _, pr := range ev.Dashboard.Panels {
				if pr.Table != nil && len(pr.Table.Columns) > 0 {
					b.WriteString("<table dir=\"auto\"><thead><tr>")
					for _, col := range pr.Table.Columns {
						b.WriteString("<th><bdi>" + html.EscapeString(col.Label) + "</bdi></th>")
					}
					b.WriteString("</tr></thead><tbody>")
					for _, row := range pr.Table.Rows {
						b.WriteString("<tr>")
						for _, cell := range row.Cells {
							b.WriteString("<td><bdi>" + html.EscapeString(cell.Display) + "</bdi></td>")
						}
						b.WriteString("</tr>")
					}
					b.WriteString("</tbody></table>\n")
				}
			}
		}
		b.WriteString("</section>\n")
	}

	b.WriteString("<footer class=\"audit\" dir=\"auto\">\n")
	b.WriteString("<strong>Offline Export Data Audit</strong>: ")
	b.WriteString("Included fields: <bdi>" + html.EscapeString(strings.Join(audit.IncludedFields, ", ")) + "</bdi>. ")
	b.WriteString("Stripped unselected/hidden fields: <bdi>" + html.EscapeString(strings.Join(audit.StrippedFields, ", ")) + "</bdi>. ")
	b.WriteString("Zero scripts, zero external requests, reduced-motion static output.\n")
	b.WriteString("</footer>\n</main>\n</body>\n</html>\n")
	return b.String()
}

func truncateRunes(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}
