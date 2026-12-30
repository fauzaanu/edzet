package docmodel

import (
	"reflect"
	"strings"
	"testing"
)

func TestInlineDelimiterEdgeCases(t *testing.T) {
	t.Parallel()
	cases := []string{
		"*a $`b$ *c* `d",
		"[a [b] c",
		"[a [b](https://example.com) c",
		"foo_bar_baz _notclosed _also_not _ok_",
		"***a**b ***c*d",
		"$$a$$ $$unclosed $$still",
		"$10 $20 $30 $x$",
		"`a` `b `c",
		"~~a ~~b~~ ~~c",
		"==a ==b== ==c",
		"\\*a *b* \\*c",
		"[a](x[b](y[c](z",
	}
	layout := DefaultLayout()
	for _, input := range cases {
		// Verify parsing completes cleanly and produces deterministic output.
		d1 := Parse(input, layout, Options{Dialect: 2})
		d2 := Parse(input, layout, Options{Dialect: 2})
		if !reflect.DeepEqual(d1.Blocks, d2.Blocks) {
			t.Fatalf("non-deterministic parse for %q", input)
		}
	}
	// Specific correctness check: *a $`b$ *c* `d must still parse *c* as emph!
	d := Parse("*a $`b$ *c* `d", layout, Options{Dialect: 2})
	if len(d.Blocks) != 1 {
		t.Fatalf("expected 1 block, got %d", len(d.Blocks))
	}
	foundEmph := false
	for _, in := range d.Blocks[0].Inlines {
		if in.Kind == InlineEmph && PlainText(in.Children) == "c" {
			foundEmph = true
		}
	}
	if !foundEmph {
		t.Fatalf("expected *c* to parse as InlineEmph in %q, got %#v", "*a $`b$ *c* `d", d.Blocks[0].Inlines)
	}
	// Specific correctness check: [a [b](https://example.com) c must still parse inner link!
	dLink := Parse("[a [b](https://example.com) c", layout, Options{Dialect: 2})
	foundLink := false
	for _, in := range dLink.Blocks[0].Inlines {
		if in.Kind == InlineLink && in.Href == "https://example.com" {
			foundLink = true
		}
	}
	if !foundLink {
		t.Fatalf("expected inner link to parse in [a [b](https://example.com) c")
	}
}

func TestFindSpecIndexedParity(t *testing.T) {
	t.Parallel()
	load()
	for ctx, groups := range schema.Contexts {
		groupSet := map[string]bool{}
		for _, g := range groups {
			groupSet[g] = true
		}
		for _, spec := range schema.Properties {
			var want *propSpec
			for _, s := range schema.Properties {
				if s.Name != spec.Name {
					continue
				}
				for _, g := range s.Groups {
					if groupSet[g] {
						want = s
						break
					}
				}
				if want != nil {
					break
				}
			}
			got := findSpec(ctx, spec.Name)
			if got != want {
				t.Fatalf("findSpec(%q, %q) = %v, want %v", ctx, spec.Name, got, want)
			}
		}
	}
}

func BenchmarkParseAdversarialDelimiters(b *testing.B) {
	cases := []struct {
		name  string
		input string
	}{
		{"UnmatchedUnderscores_20KB", strings.Repeat("foo_bar ", 2500)},
		{"UnmatchedStars_20KB", strings.Repeat("*word ", 3300)},
		{"UnmatchedDollars_20KB", strings.Repeat("$10 ", 5000)},
		{"UnmatchedBrackets_20KB", strings.Repeat("[item ", 3300)},
		{"NestedBracketsOneClose_20KB", strings.Repeat("[a ", 3300) + "]"},
		{"UnmatchedBackticks_20KB", strings.Repeat("`tok ", 4000)},
		{"UnmatchedTildes_20KB", strings.Repeat("~~tok ", 3300)},
	}
	layout := DefaultLayout()
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				_ = Parse(tc.input, layout, Options{Dialect: 2})
			}
		})
	}
}

func BenchmarkFindSpecAndRun(b *testing.B) {
	layout := DefaultLayout()
	doc := Parse("Hello **bold** and *italic* [colored]{color=#112233} plain text.\n", layout, Options{Dialect: 2})
	res := Resolve(doc, ResolveBase{})
	blk := doc.Blocks[0]
	var spanPath []*Inline
	for _, in := range blk.Inlines {
		if in.Kind == InlineSpan {
			spanPath = []*Inline{in}
			break
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = res.Run(blk, spanPath)
	}
}
