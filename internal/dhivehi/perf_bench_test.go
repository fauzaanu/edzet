package dhivehi

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

func refLevenshtein(a, b []rune) int {
	la, lb := len(a), len(b)
	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			curr[j] = min(prev[j]+1, curr[j-1]+1, prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}

func TestBandedLevenshteinMatchesReference(t *testing.T) {
	alphabet := []rune("ހށނރބޅކއވމފދތލގޏސޑޒޓޔޕޖޗަާިީުޫެޭޮޯް")
	rng := rand.New(rand.NewPCG(42, 99))
	randWord := func(n int) []rune {
		out := make([]rune, n)
		for i := range out {
			out[i] = alphabet[rng.IntN(len(alphabet))]
		}
		return out
	}
	for range 500 {
		a := randWord(rng.IntN(16))
		b := append([]rune(nil), a...)
		edits := rng.IntN(5)
		for range edits {
			switch rng.IntN(3) {
			case 0:
				if len(b) > 0 {
					b[rng.IntN(len(b))] = alphabet[rng.IntN(len(alphabet))]
				}
			case 1:
				if len(b) > 0 {
					idx := rng.IntN(len(b))
					b = append(b[:idx], b[idx+1:]...)
				}
			case 2:
				idx := rng.IntN(len(b) + 1)
				b = append(b[:idx], append([]rune{alphabet[rng.IntN(len(alphabet))]}, b[idx:]...)...)
			}
		}
		for _, maxDist := range []int{1, 2, 3} {
			want := refLevenshtein(a, b)
			if want > maxDist {
				want = maxDist + 1
			}
			got := runeLevenshteinBounded(a, b, maxDist)
			if got != want {
				t.Fatalf("runeLevenshteinBounded(%q, %q, %d) = %d, want %d", string(a), string(b), maxDist, got, want)
			}
		}
	}
}

func populateBenchLexicon(tb testing.TB, count int) *Manager {
	tb.Helper()
	mgr, err := NewManager(tb.TempDir(), nil)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = mgr.Close() })

	consonants := []rune("ހށނރބޅކއވމފދތލގޏސޑޒޓޔޕޖޗ")
	filis := []rune("ަާިީުޫެޭޮޯް")
	entries := make([]Entry, 0, count+4)
	entries = append(entries,
		Entry{Word: "ދިވެހި", DefDV: "މާދަރީ ބަސް", DefEN: "Dhivehi language", Source: PackRadheef},
		Entry{Word: "ރާއްޖެ", DefDV: "ދިވެހިރާއްޖެ", DefEN: "Maldives", Source: PackRadheef},
		Entry{Word: "ފޮތް", DefDV: "ލިޔެފައިވާ ފޮތް", DefEN: "book", Source: PackRadheef},
		Entry{Word: "ލިޔުން", DefDV: "ލިޔާ އެތި", DefEN: "writing", Source: PackRadheef},
	)
	for i := range count {
		c1 := consonants[i%len(consonants)]
		c2 := consonants[(i/len(consonants))%len(consonants)]
		c3 := consonants[(i/(len(consonants)*len(consonants)))%len(consonants)]
		f1 := filis[i%len(filis)]
		f2 := filis[(i*3)%len(filis)]
		w := string([]rune{c1, f1, c2, f2, c3, 'ް'})
		entries = append(entries, Entry{
			Word:   w,
			DefDV:  fmt.Sprintf("މާނަ %d", i),
			DefEN:  fmt.Sprintf("meaning %d", i),
			Source: PackRadheef,
		})
	}
	if err := mgr.replaceSourceEntries(context.Background(), PackRadheef, entries); err != nil {
		tb.Fatal(err)
	}
	if err := mgr.reloadLexicon(); err != nil {
		tb.Fatal(err)
	}
	return mgr
}

func BenchmarkCheckTextLongThaana(b *testing.B) {
	mgr := populateBenchLexicon(b, 10000)
	// Build a ~2,000-word Thaana document with repeated known & unknown words.
	knownChunk := "ދިވެހި ރާއްޖެ ފޮތް ލިޔުން ދިވެހި ރާއްޖޭގައި ފޮތެއް ލިޔުމުން "
	unknownChunk := "ޒުޕަގޮލް ޕަޓަފޮލް ޗަޖަޓަޕް "
	var sb strings.Builder
	for i := range 220 {
		sb.WriteString(knownChunk)
		if i%10 == 0 {
			sb.WriteString(unknownChunk)
		}
	}
	doc := sb.String()
	opts := CheckOptions{CheckOrthography: true, CheckPunctuation: true, CheckUnknownWords: true}

	b.ReportAllocs()
	for b.Loop() {
		res, err := mgr.CheckText(b.Context(), doc, "", opts)
		if err != nil || !res.DictionaryReady {
			b.Fatalf("CheckText: %v, ready=%v", err, res.DictionaryReady)
		}
	}
}

func BenchmarkSuggestWords(b *testing.B) {
	mgr := populateBenchLexicon(b, 10000)
	b.ReportAllocs()
	for b.Loop() {
		_ = mgr.suggestWords("ދިވެހު", maxSuggestions)
	}
}

func BenchmarkLookupWordAndSearch(b *testing.B) {
	mgr := populateBenchLexicon(b, 10000)
	ctx := b.Context()
	b.Run("LookupKnown", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if res, err := mgr.LookupWord(ctx, "ރާއްޖޭގައި", ""); err != nil || !res.Found {
				b.Fatalf("LookupWord: %+v %v", res, err)
			}
		}
	})
	b.Run("LookupUnknown", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if res, err := mgr.LookupWord(ctx, "ޒުޕަގޮލް", ""); err != nil || res.Found {
				b.Fatalf("LookupWord unknown: %+v %v", res, err)
			}
		}
	})
	b.Run("SearchPrefix", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if entries, _, err := mgr.Search(ctx, "ދިވެ", "", 20); err != nil || len(entries) == 0 {
				b.Fatalf("Search: %d %v", len(entries), err)
			}
		}
	})
	b.Run("Status", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = mgr.Status("")
		}
	})
}
