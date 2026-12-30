package docmodel

import (
	"encoding/json"
	"testing"
)

func TestAutomaticProfiles(t *testing.T) {
	t.Parallel()
	layout := DefaultLayout()
	for _, tc := range []struct{ dir, body, id, dv string }{
		{"auto", "# ފޮތް", "dhivehi", "MV Waheed"},
		{"rtl", "# Hello", "dhivehi", "MV Waheed"},
		{"ltr", "# ފޮތް", "english", "Faruma"},
		{"auto", "# Hello", "english", "Faruma"},
	} {
		d := Parse(tc.body, layout, Options{Direction: tc.dir})
		r := Resolve(d, ResolveBase{})
		if d.Layout.Profile != tc.id || r.Normal["enFont"] != "Source Serif 4" || r.Normal["dvFont"] != "Faruma" || r.Blocks[d.Blocks[0].Ref]["dvFont"] != tc.dv {
			t.Fatalf("unexpected profile for %s %s: %v %+v", tc.dir, tc.body, d.Layout.Profile, r)
		}
	}
	if layout.Profile != nil || layout.Styles != nil || layout.Defaults != nil {
		t.Fatal("auto selection mutated the source layout")
	}
}

func TestProfileCascadeAndReplacement(t *testing.T) {
	t.Parallel()
	raw := json.RawMessage(`{"dialect":2,"profile":{"id":"journal","name":"Journal","defaults":{"enFont":"Georgia","lineHeight":1.4},"styles":{"Normal":{"lineHeight":1.6},"Heading1":{"size":"19pt","color":"red"},"Lead":{"italic":true}}},"defaults":{"lineHeight":1.8},"styles":{"Heading1":{"color":"green"}}}`)
	layout, warnings := ParseLayoutJSON(raw)
	if len(warnings) != 0 {
		t.Fatal(warnings)
	}
	d := Parse("# Heading\n\n{color=blue}\n# Override\n\n{.Lead}\nBody", layout, Options{})
	r := Resolve(d, ResolveBase{})
	first := r.Blocks[d.Blocks[0].Ref]
	if r.Normal["enFont"] != "Georgia" || r.Normal["lineHeight"] != 1.8 || first["color"] != "#008000" || first["size"] != "380tw" || r.Blocks[d.Blocks[1].Ref]["color"] != "#0000ff" || r.Blocks[d.Blocks[2].Ref]["italic"] != true {
		t.Fatalf("unexpected cascade: %+v %+v", r.Normal, r.Blocks)
	}
	replaced, err := PatchLayout(raw, json.RawMessage(`{"profile":{"id":"plain","name":"Plain","defaults":{},"styles":{}}}`))
	if err != nil {
		t.Fatal(err)
	}
	layout, _ = ParseLayoutJSON(replaced)
	if layout.Styles["Lead"] != nil || layout.Styles["Heading1"].Props["color"] != "#008000" || layout.Defaults["enFont"] != nil {
		t.Fatalf("profile leaked properties: %s", replaced)
	}
	for _, bad := range []string{`"missing"`, `{}`, `{"id":"x","name":"X","defaults":{"size":"-1pt"},"styles":{}}`, `{"id":"x","name":"X","defaults":{},"styles":{"A":{"basedOn":"A"}}}`} {
		if _, err := PatchLayout(raw, json.RawMessage(`{"profile":`+bad+`}`)); err == nil {
			t.Errorf("accepted invalid profile: %s", bad)
		}
	}
}

func TestAutomaticProfilePreferences(t *testing.T) {
	t.Parallel()
	settings := ResolveBase{EnglishFont: "Georgia", DhivehiFont: "MV Faseyha", LineHeight: 2}
	for _, tc := range []struct {
		raw, dv, en string
		lh          float64
	}{
		{`{}`, "MV Faseyha", "Georgia", 2},
		{`{"defaults":{"enFont":"Helvetica","lineHeight":1.4},"styles":{"Heading1":{"dvFont":"Faruma"}}}`, "Faruma", "Helvetica", 1.4},
		{`{"profile":"dhivehi"}`, "MV Waheed", "Source Serif 4", 1.85},
	} {
		layout, _ := ParseLayoutJSON(json.RawMessage(tc.raw))
		doc := Parse("# ފޮތް", layout, Options{})
		r := Resolve(doc, settings)
		if r.Normal["enFont"] != tc.en || r.Normal["lineHeight"] != tc.lh || r.Block(doc.Blocks[0])["dvFont"] != tc.dv {
			t.Fatalf("%s => %v %v", tc.raw, r.Normal, r.Blocks)
		}
	}
}
