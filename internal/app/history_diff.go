package app

import (
	"context"
	"strings"

	"edzet/internal/browser/trail"
	"edzet/internal/canvas"
	"edzet/internal/design"
	"edzet/internal/model"
	"edzet/internal/presentations"
	"edzet/internal/spreadsheets"
)

// PreviewRevision returns a bounded, mode-aware preview of a revision.
// Spreadsheets are parsed in Go and capped so raw multi-megabyte workbooks
// never cross the Wails IPC boundary.
func (w *Workspace) PreviewRevision(ctx context.Context, revisionID string) (model.RevisionPreview, error) {
	rev, err := w.store.GetRevision(ctx, revisionID)
	if err != nil {
		return model.RevisionPreview{}, err
	}
	snap := rev.Snapshot
	preview := model.RevisionPreview{
		Revision:  rev.ToSummary(),
		Kind:      snap.Kind,
		Title:     snap.Title,
		Direction: snap.Direction,
	}
	switch snap.Kind {
	case model.DocumentPresentation:
		deck, err := presentations.Parse(snap.Body)
		if err != nil {
			preview.Body = snap.Body
			return preview, nil
		}
		preview.Deck = presentations.BuildPreview(deck)
	case model.DocumentSpreadsheet:
		wb := spreadsheets.FromStored(snap.Body)
		preview.Workbook = spreadsheets.BuildPreview(wb, spreadsheets.DefaultPreviewMaxRows, spreadsheets.DefaultPreviewMaxCols)
	case model.DocumentBrowser:
		_, cleanBody, _ := trail.SplitStored(snap.Body)
		preview.Body = cleanBody
	case model.DocumentDesign:
		preview.Design = design.BuildPreview(snap.Body)
	case model.DocumentCanvas:
		preview.Canvas = canvas.BuildPreview(snap.Body)
	default:
		preview.Body = snap.Body
		preview.Layout = snap.Layout
		preview.HTMLCSS = snap.HTMLCSS
	}
	return preview, nil
}

// CompareRevisionWithCurrent compares a saved revision against the live document.
func (w *Workspace) CompareRevisionWithCurrent(ctx context.Context, documentID, revisionID string) (model.RevisionDiff, error) {
	return w.CompareRevisions(ctx, documentID, revisionID, "")
}

// CompareRevisions compares fromRevID against toRevID (or against the current
// live document when toRevID is empty) using mode-aware diffing for Docs,
// Slides, and Spreadsheets.
func (w *Workspace) CompareRevisions(ctx context.Context, documentID, fromRevID, toRevID string) (model.RevisionDiff, error) {
	fromRev, err := w.store.GetRevision(ctx, fromRevID)
	if err != nil {
		return model.RevisionDiff{}, err
	}
	if documentID != "" && fromRev.DocumentID != documentID {
		return model.RevisionDiff{}, invalid("revision does not belong to document")
	}
	docID := fromRev.DocumentID
	fromSnap := fromRev.Snapshot

	var toSnap model.DocumentSnapshot
	if toRevID != "" {
		toRev, err := w.store.GetRevision(ctx, toRevID)
		if err != nil {
			return model.RevisionDiff{}, err
		}
		if toRev.DocumentID != docID {
			return model.RevisionDiff{}, invalid("target revision belongs to a different document")
		}
		toSnap = toRev.Snapshot
	} else {
		doc, err := w.store.GetDocument(ctx, docID)
		if err != nil {
			return model.RevisionDiff{}, err
		}
		toSnap = model.DocumentSnapshot{
			Kind:      doc.Kind,
			Title:     doc.Title,
			Body:      doc.Body,
			HTMLCSS:   doc.HTMLCSS,
			Direction: doc.Direction,
			Layout:    doc.Layout,
		}
	}

	kind := toSnap.Kind
	if kind == "" {
		kind = fromSnap.Kind
	}

	result := model.RevisionDiff{
		DocumentID:       docID,
		Kind:             kind,
		FromRevisionID:   fromRevID,
		ToRevisionID:     toRevID,
		TitleChanged:     fromSnap.Title != toSnap.Title,
		FromTitle:        fromSnap.Title,
		ToTitle:          toSnap.Title,
		DirectionChanged: fromSnap.Direction != toSnap.Direction,
		LayoutChanged:    string(model.LayoutJSON(fromSnap.Layout)) != string(model.LayoutJSON(toSnap.Layout)),
		CSSChanged:       !equalStringPtr(fromSnap.HTMLCSS, toSnap.HTMLCSS),
	}

	switch kind {
	case model.DocumentPresentation:
		fromDeck, errA := presentations.Parse(fromSnap.Body)
		toDeck, errB := presentations.Parse(toSnap.Body)
		if errA == nil && errB == nil {
			result.Slides = presentations.Diff(fromDeck, toDeck)
			return result, nil
		}
	case model.DocumentSpreadsheet:
		fromWB := spreadsheets.FromStored(fromSnap.Body)
		toWB := spreadsheets.FromStored(toSnap.Body)
		result.Spreadsheet = spreadsheets.DiffWorkbooks(fromWB, toWB, spreadsheets.DefaultDiffMaxCells)
		return result, nil
	case model.DocumentBrowser:
		_, fromSnap.Body, _ = trail.SplitStored(fromSnap.Body)
		_, toSnap.Body, _ = trail.SplitStored(toSnap.Body)
	case model.DocumentDesign:
		result.Design = design.Diff(fromSnap.Body, toSnap.Body)
	case model.DocumentCanvas:
		result.Canvas = canvas.Diff(fromSnap.Body, toSnap.Body)
		return result, nil
	}

	added, removed := countLineDiff(fromSnap.Body, toSnap.Body)
	result.Doc = &model.DocumentDiff{
		FromBody:     fromSnap.Body,
		ToBody:       toSnap.Body,
		AddedLines:   added,
		RemovedLines: removed,
	}
	return result, nil
}

const maxLCSCells = 4_000_000

func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	normalized := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	return strings.Split(normalized, "\n")
}

func countLineDiff(fromText, toText string) (added, removed int) {
	if fromText == toText {
		return 0, 0
	}
	a := splitLines(fromText)
	b := splitLines(toText)
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	endA, endB := len(a), len(b)
	for endA > start && endB > start && a[endA-1] == b[endB-1] {
		endA--
		endB--
	}
	midA := a[start:endA]
	midB := b[start:endB]
	n, m := len(midA), len(midB)
	if n == 0 {
		return m, 0
	}
	if m == 0 {
		return 0, n
	}
	if (n+1)*(m+1) > maxLCSCells {
		return m, n
	}
	prev := make([]int, m+1)
	curr := make([]int, m+1)
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if midA[i] == midB[j] {
				curr[j] = prev[j+1] + 1
			} else if prev[j] >= curr[j+1] {
				curr[j] = prev[j]
			} else {
				curr[j] = curr[j+1]
			}
		}
		prev, curr = curr, prev
		clear(curr)
	}
	lcs := prev[0]
	return m - lcs, n - lcs
}
