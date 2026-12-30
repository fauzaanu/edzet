package annotations

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestOverlayScriptEmbedded(t *testing.T) {
	script := OverlayScript()
	if strings.TrimSpace(script) == "" {
		t.Fatal("OverlayScript() returned empty string")
	}
	for _, want := range []string{
		BindingName,
		"window.__edzetOverlay",
		"attachShadow({ mode: 'closed' })",
		"new CSSStyleSheet()",
		"adoptedStyleSheets",
		"replaceSync(OVERLAY_CSS)",
		"pinBanner.hidden = true",
		"selectionPill.hidden = true",
		"popoverEl.hidden = true",
		"hoverBox.hidden = true",
		`width="14" height="14"`,
		"setAnnotations",
		"startPinMode",
		"cancelPinMode",
		"addNoteAtPoint",
		"focusAnnotation",
		"setPinsVisible",
		"setCosmeticCSS",
		"edzet-pop-dot",
		"prefers-color-scheme: dark",
		"#087450",
		"rgba(15, 23, 42, 0.045)",
		"rgba(255, 255, 255, 0.06)",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("OverlayScript() missing expected token %q", want)
		}
	}
	if strings.Contains(script, "edzet-pop-bar") {
		t.Error("OverlayScript() must not contain legacy edzet-pop-bar top stripe")
	}

	// Hard ban: no directional accent border stripes on .edzet-pop-quote or .edzet-popover.
	for _, selector := range []string{".edzet-pop-quote {", ".edzet-popover {"} {
		start := strings.Index(script, selector)
		if start < 0 {
			t.Fatalf("OverlayScript() missing CSS rule %q", selector)
		}
		end := strings.Index(script[start:], "}")
		if end < 0 {
			t.Fatalf("OverlayScript() unterminated CSS rule %q", selector)
		}
		ruleBody := script[start : start+end+1]
		for _, forbidden := range []string{
			"border-inline-start",
			"border-inline-end",
			"border-left",
			"border-right",
			"border-top: 3px",
			"border-top: 2px",
			"border-bottom: 3px",
			"border-bottom: 2px",
		} {
			if strings.Contains(ruleBody, forbidden) {
				t.Errorf("OverlayScript() rule %q must not use directional accent stripe %q", selector, forbidden)
			}
		}
	}
	for _, forbidden := range []string{
		"border-inline-start",
		"border-left:",
		"border-right:",
		"border-top: 3px",
	} {
		if strings.Contains(script, forbidden) {
			t.Errorf("OverlayScript() must not contain directional accent border %q", forbidden)
		}
	}

	// Ensure every inline <svg tag in overlay.js has explicit width and height attributes
	// so no icon can ever expand full-width even if stylesheets fail to apply.
	rest := script
	for {
		idx := strings.Index(rest, "<svg")
		if idx < 0 {
			break
		}
		rest = rest[idx:]
		end := strings.Index(rest, ">")
		if end < 0 {
			t.Fatal("unterminated <svg tag in overlay.js")
		}
		openTag := rest[:end+1]
		if !strings.Contains(openTag, "width=") || !strings.Contains(openTag, "height=") {
			t.Errorf("overlay.js <svg> tag missing explicit width/height attributes: %s", openTag)
		}
		rest = rest[end+1:]
	}
}

func TestNormalizeColor(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ColorAmber},
		{"amber", ColorAmber},
		{"BLUE", ColorBlue},
		{"  green  ", ColorGreen},
		{"rose", ColorRose},
		{"violet", ColorViolet},
		{"magenta", ColorAmber},
		{"#ff0000", ColorAmber},
	}
	for _, tc := range cases {
		if got := NormalizeColor(tc.in); got != tc.want {
			t.Errorf("NormalizeColor(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestOverlayAnnotationJSONContract(t *testing.T) {
	raw := `{
		"id": "c1",
		"node": "n2",
		"selector": "main p:nth-of-type(4)",
		"exact": "Grid-scale battery installations doubled globally in 2025.",
		"elementLabel": "Comparison Table — Cycle Life",
		"prefix": "According to IEA, ",
		"suffix": " across utility grids",
		"rect": { "x": 0.5, "y": 0.25 },
		"color": "amber",
		"pageLevel": false,
		"unanchored": false,
		"quote": "Grid-scale battery installations doubled globally in 2025.",
		"body": "Use this stat in the intro paragraph."
	}`

	var ann OverlayAnnotation
	if err := json.Unmarshal([]byte(raw), &ann); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if ann.ID != "c1" || ann.Node != "n2" || ann.Selector != "main p:nth-of-type(4)" {
		t.Fatalf("unexpected core fields: %+v", ann)
	}
	if ann.Rect == nil || ann.Rect.X != 0.5 || ann.Rect.Y != 0.25 {
		t.Fatalf("unexpected rect: %+v", ann.Rect)
	}
	if ann.ElementLabel != "Comparison Table — Cycle Life" || ann.Color != "amber" {
		t.Fatalf("unexpected label/color: %+v", ann)
	}

	out, err := json.Marshal(ann)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("re-unmarshal failed: %v", err)
	}
	for _, key := range []string{
		"id", "node", "selector", "exact", "elementLabel",
		"prefix", "suffix", "rect", "color", "pageLevel",
		"unanchored", "quote", "body",
	} {
		if _, ok := m[key]; !ok {
			t.Errorf("marshaled JSON missing expected contract key %q", key)
		}
	}
}

func TestParseOverlayEvent(t *testing.T) {
	t.Run("ready", func(t *testing.T) {
		evt, err := ParseOverlayEvent(`{"type":"ready"}`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if evt.Type != EventReady {
			t.Fatalf("Type = %q, want %q", evt.Type, EventReady)
		}
	})

	t.Run("create with default color normalization", func(t *testing.T) {
		evt, err := ParseOverlayEvent(`{
			"type": "create",
			"annotation": {
				"node": "n1",
				"selector": "article > p:nth-of-type(2)",
				"exact": "Solar output rose 34%",
				"elementLabel": "Paragraph",
				"prefix": "In 2025, ",
				"suffix": " year-over-year",
				"rect": {"x": 0.4, "y": 0.6},
				"color": "unknown",
				"pageLevel": false,
				"unanchored": false,
				"quote": "Solar output rose 34%",
				"body": "މުހިންމު ތަފާސްހިސާބު"
			}
		}`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if evt.Type != EventCreate || evt.Annotation == nil {
			t.Fatalf("unexpected event: %+v", evt)
		}
		if evt.Annotation.Color != ColorAmber {
			t.Errorf("Color = %q, want %q", evt.Annotation.Color, ColorAmber)
		}
		if evt.Annotation.Body != "މުހިންމު ތަފާސްހިސާބު" {
			t.Errorf("Body = %q, want Dhivehi text preserved", evt.Annotation.Body)
		}
	})

	t.Run("heal", func(t *testing.T) {
		evt, err := ParseOverlayEvent(`{"type":"heal","id":"c1","selector":"main > p:nth-of-type(5)","rect":{"x":0.9,"y":0.2}}`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if evt.Type != EventHeal || evt.ID != "c1" || evt.Selector != "main > p:nth-of-type(5)" {
			t.Fatalf("unexpected heal event: %+v", evt)
		}
		if evt.Rect == nil || evt.Rect.X != 0.9 || evt.Rect.Y != 0.2 {
			t.Fatalf("unexpected heal rect: %+v", evt.Rect)
		}
	})

	t.Run("repin", func(t *testing.T) {
		evt, err := ParseOverlayEvent(`{"type":"repin","id":"c2","selector":"#summary","elementLabel":"Summary","exact":"Key findings","prefix":"","suffix":"","rect":{"x":0.5,"y":0.5}}`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if evt.Type != EventRepin || evt.ID != "c2" || evt.Selector != "#summary" || evt.ElementLabel != "Summary" {
			t.Fatalf("unexpected repin event: %+v", evt)
		}
	})

	t.Run("anchor_status", func(t *testing.T) {
		evt, err := ParseOverlayEvent(`{"type":"anchor_status","statuses":{"c1":"anchored","c2":"unanchored","c3":"page_level"}}`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if evt.Statuses["c1"] != AnchorStatusAnchored ||
			evt.Statuses["c2"] != AnchorStatusUnanchored ||
			evt.Statuses["c3"] != AnchorStatusPageLevel {
			t.Fatalf("unexpected statuses: %+v", evt.Statuses)
		}
	})

	t.Run("pin_mode_changed", func(t *testing.T) {
		evt, err := ParseOverlayEvent(`{"type":"pin_mode_changed","active":true,"repinId":"c9"}`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !evt.Active || evt.RepinID != "c9" {
			t.Fatalf("unexpected pin_mode_changed event: %+v", evt)
		}
	})

	t.Run("context_target", func(t *testing.T) {
		evt, err := ParseOverlayEvent(`{"type":"context_target","x":312.5,"y":180.25}`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if evt.X != 312.5 || evt.Y != 180.25 {
			t.Fatalf("unexpected coordinates: %+v", evt)
		}
	})

	t.Run("update normalizes color", func(t *testing.T) {
		evt, err := ParseOverlayEvent(`{"type":"update","id":"c1","body":"Updated","color":"VIOLET"}`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if evt.Color != ColorViolet || evt.Body != "Updated" {
			t.Fatalf("unexpected update event: %+v", evt)
		}
	})

	t.Run("error cases", func(t *testing.T) {
		badPayloads := []string{
			"",
			"   ",
			"{not-json}",
			`{}`,
			`{"type":""}`,
			`{"type":"create"}`,
			`{"type":"update","body":"no id"}`,
			`{"type":"delete"}`,
			`{"type":"repin","selector":"p"}`,
			`{"type":"heal","selector":"p"}`,
		}
		for _, raw := range badPayloads {
			if _, err := ParseOverlayEvent(raw); err == nil {
				t.Errorf("ParseOverlayEvent(%q) expected error, got nil", raw)
			}
		}
	})
}

func TestBuildSetAnnotationsJS(t *testing.T) {
	// Nil slice should serialize as [] rather than null.
	jsNil, err := BuildSetAnnotationsJS(nil, true, "")
	if err != nil {
		t.Fatalf("BuildSetAnnotationsJS(nil) error: %v", err)
	}
	if !strings.Contains(jsNil, "setAnnotations([], {\"visible\":true})") {
		t.Errorf("unexpected JS for nil annotations: %s", jsNil)
	}

	// Verify escaping of quotes, script close tags, unicode line separators, and no caller mutation.
	input := []OverlayAnnotation{
		{
			ID:           `c1"');alert(1);//`,
			Node:         "n2",
			Selector:     `main > p[data-x="</script>"]`,
			Exact:        "Line 1\u2028Line 2\u2029",
			ElementLabel: "Test",
			Color:        "",
			Body:         "Note with `backticks` & 'quotes'",
		},
	}
	js, err := BuildSetAnnotationsJS(input, false, `node-"1"`)
	if err != nil {
		t.Fatalf("BuildSetAnnotationsJS error: %v", err)
	}
	if input[0].Color != "" {
		t.Errorf("BuildSetAnnotationsJS mutated caller slice color to %q", input[0].Color)
	}
	if strings.Contains(js, "</script>") {
		t.Errorf("expected </script> to be JSON-escaped in output: %s", js)
	}
	if strings.ContainsRune(js, '\u2028') || strings.ContainsRune(js, '\u2029') {
		t.Errorf("expected U+2028/U+2029 to be escaped in output: %s", js)
	}
	if !strings.Contains(js, `"color":"amber"`) {
		t.Errorf("expected empty color to default to amber: %s", js)
	}
	if !strings.Contains(js, `"visible":false`) || !strings.Contains(js, `"activeNodeId":"node-\"1\""`) {
		t.Errorf("expected escaped options in output: %s", js)
	}
}

func TestBuildCommandHelpers(t *testing.T) {
	jsStart, err := BuildStartPinModeJS("")
	if err != nil || jsStart != "window.__edzetOverlay && window.__edzetOverlay.startPinMode()" {
		t.Errorf("BuildStartPinModeJS(\"\") = (%q, %v)", jsStart, err)
	}

	jsRepin, err := BuildStartPinModeJS(`id'"+alert(1)`)
	if err != nil {
		t.Fatalf("BuildStartPinModeJS error: %v", err)
	}
	if !strings.Contains(jsRepin, `startPinMode("id'\"+alert(1)")`) {
		t.Errorf("unexpected repin JS: %s", jsRepin)
	}

	if got := BuildCancelPinModeJS(); got != "window.__edzetOverlay && window.__edzetOverlay.cancelPinMode()" {
		t.Errorf("BuildCancelPinModeJS() = %q", got)
	}

	if got := BuildAddNoteAtPointJS(120.5, 240.25); got != "window.__edzetOverlay && window.__edzetOverlay.addNoteAtPoint(120.5, 240.25)" {
		t.Errorf("BuildAddNoteAtPointJS() = %q", got)
	}
	if got := BuildAddNoteAtPointJS(math.NaN(), math.Inf(1)); got != "window.__edzetOverlay && window.__edzetOverlay.addNoteAtPoint(0, 0)" {
		t.Errorf("BuildAddNoteAtPointJS(NaN, Inf) = %q", got)
	}

	jsFocus, err := BuildFocusAnnotationJS("c42")
	if err != nil || jsFocus != `window.__edzetOverlay && window.__edzetOverlay.focusAnnotation("c42")` {
		t.Errorf("BuildFocusAnnotationJS() = (%q, %v)", jsFocus, err)
	}

	if got := BuildSetPinsVisibleJS(true); got != "window.__edzetOverlay && window.__edzetOverlay.setPinsVisible(true)" {
		t.Errorf("BuildSetPinsVisibleJS(true) = %q", got)
	}
	if got := BuildSetPinsVisibleJS(false); got != "window.__edzetOverlay && window.__edzetOverlay.setPinsVisible(false)" {
		t.Errorf("BuildSetPinsVisibleJS(false) = %q", got)
	}

	jsCSS, err := BuildSetCosmeticCSSJS(".ad-banner, [data-ad='1'] {\n  display: none !important;\n}</style>")
	if err != nil {
		t.Fatalf("BuildSetCosmeticCSSJS error: %v", err)
	}
	if strings.Contains(jsCSS, "</style>") || !strings.Contains(jsCSS, "setCosmeticCSS(") {
		t.Errorf("unexpected cosmetic CSS JS: %s", jsCSS)
	}
}
