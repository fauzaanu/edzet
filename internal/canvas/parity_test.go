package canvas

import (
	"strings"
	"testing"
)

func TestCardTargetExtendedFieldsAndIndexHelpers(t *testing.T) {
	scene := NewScene()
	scene.Objects = []Object{
		{
			ID:       "card_chart",
			Type:     TypeCard,
			CardKind: CardSpreadsheet,
			DocID:    "sheet-1",
			Title:    "Revenue Chart",
			X:        10,
			Y:        20,
			Width:    360,
			Height:   260,
			Target: &CardTarget{
				Mode:      "chart",
				SheetName: "Summary",
				RangeRef:  "A1:C5",
				ChartID:   "ch-1",
			},
		},
		{
			ID:       "card_browser",
			Type:     TypeCard,
			CardKind: CardBrowser,
			DocID:    "browser-1",
			URL:      "https://example.com/reef",
			Title:    "Coral Reef Report",
			X:        400,
			Y:        20,
			Width:    320,
			Height:   224,
			Target: &CardTarget{
				BrowserDocID:  "browser-1",
				TrailNodeID:   "n2",
				AnnotationID:  "c1",
				FaviconURL:    "https://example.com/favicon.ico",
				SnapshotAsset: "assets/snap-1.jpg",
				CapturedAt:    "2026-12-18T12:00:00Z",
				Excerpt:       "Atoll reef recovery increased by 18%",
				AnchorColor:   "amber",
				Selector:        "#reef-summary-card",
				ElementLabel:    "Reef Summary Card",
				LockAspectRatio: true,
			},
		},
	}

	serialized, err := Serialize(scene)
	if err != nil {
		t.Fatalf("Serialize failed: %v", err)
	}
	parsed := ParseBody(serialized)
	if parsed.Corrupt || parsed.ReadOnly {
		t.Fatalf("ParseBody returned corrupt/readOnly: %+v", parsed)
	}
	if len(parsed.Scene.Objects) != 2 {
		t.Fatalf("expected 2 objects, got %d", len(parsed.Scene.Objects))
	}
	if got := parsed.Scene.Objects[0].Target; got == nil || got.ChartID != "ch-1" || got.Mode != "chart" {
		t.Fatalf("chart target lost on round-trip: %+v", got)
	}
	if got := parsed.Scene.Objects[1].Target; got == nil || got.BrowserDocID != "browser-1" || got.SnapshotAsset != "assets/snap-1.jpg" || got.AnchorColor != "amber" || got.Excerpt != "Atoll reef recovery increased by 18%" || got.Selector != "#reef-summary-card" || got.ElementLabel != "Reef Summary Card" || !got.LockAspectRatio {
		t.Fatalf("browser target lost on round-trip: %+v", got)
	}

	// Reject unsafe snapshotAsset path traversal
	bad := scene.Clone()
	bad.Objects[1].Target.SnapshotAsset = "../secret.jpg"
	if err := ValidateScene(bad); err == nil {
		t.Fatal("expected ValidateScene to reject traversal snapshotAsset")
	}

	// Verify asset, backlink, search text, and MatchObjectID indexing
	assets := ExtractAssetPaths(serialized)
	if len(assets) != 1 || assets[0] != "assets/snap-1.jpg" {
		t.Fatalf("ExtractAssetPaths = %v", assets)
	}
	backlinks := ExtractBacklinkDocIDs(serialized)
	if len(backlinks) != 2 || backlinks[0] != "sheet-1" || backlinks[1] != "browser-1" {
		t.Fatalf("ExtractBacklinkDocIDs = %v", backlinks)
	}
	searchText := ExtractSearchText(serialized)
	if !strings.Contains(searchText, "Atoll reef recovery increased by 18%") {
		t.Fatalf("ExtractSearchText missing browser excerpt: %q", searchText)
	}
	if hitID := MatchObjectID(serialized, "recovery increased"); hitID != "card_browser" {
		t.Fatalf("MatchObjectID = %q, want card_browser", hitID)
	}
}

func TestJSONCanvasChartAndBrowserDowngradeRoundTrip(t *testing.T) {
	scene := NewScene()
	scene.Objects = []Object{
		{
			ID:       "c_chart",
			Type:     TypeCard,
			CardKind: CardSpreadsheet,
			DocID:    "wb1",
			Title:    "Budget",
			X:        0,
			Y:        0,
			Width:    320,
			Height:   240,
			Target: &CardTarget{
				Mode:      "chart",
				SheetName: "Q1",
				ChartID:   "chart_rev",
			},
		},
		{
			ID:       "c_web",
			Type:     TypeCard,
			CardKind: CardBrowser,
			URL:      "https://edzet.com/docs",
			Title:    "Edzet Docs",
			X:        360,
			Y:        0,
			Width:    320,
			Height:   220,
			Target: &CardTarget{
				BrowserDocID:  "b1",
				SnapshotAsset: "assets/edzet.jpg",
			},
		},
	}

	raw, report, err := ExportJSONCanvasWithResolver(scene, func(docID string) string {
		if docID == "wb1" {
			return "Budget.edzet"
		}
		return ""
	})
	if err != nil {
		t.Fatalf("ExportJSONCanvasWithResolver failed: %v", err)
	}
	if !report.Lossy {
		t.Fatal("expected lossy report for chart and browser metadata")
	}
	if !strings.Contains(string(raw), `"#Q1!chart:chart_rev"`) {
		t.Fatalf("expected chart subpath in exported JSON Canvas: %s", raw)
	}
	if !strings.Contains(string(raw), `"type": "link"`) {
		t.Fatalf("expected browser card exported as link node: %s", raw)
	}

	// Re-import and verify chart subpath parsing
	imported, _, err := ImportJSONCanvas(raw, func(filePath string) (string, string, string, bool) {
		if filePath == "Budget.edzet" {
			return "wb1", CardSpreadsheet, "", true
		}
		return "", "", "", false
	})
	if err != nil {
		t.Fatalf("ImportJSONCanvas failed: %v", err)
	}
	var chartObj *Object
	for i := range imported.Objects {
		if imported.Objects[i].ID == "c_chart" {
			chartObj = &imported.Objects[i]
			break
		}
	}
	if chartObj == nil || chartObj.Target == nil || chartObj.Target.Mode != "chart" || chartObj.Target.SheetName != "Q1" || chartObj.Target.ChartID != "chart_rev" {
		t.Fatalf("re-imported chart target mismatch: %+v", chartObj)
	}
}
