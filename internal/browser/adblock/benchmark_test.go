package adblock

import (
	"encoding/json"
	"testing"
)

func BenchmarkShouldBlock_AllowedBenign(b *testing.B) {
	eng := NewEngine(Options{})
	req := "https://cdn.example.com/assets/js/app.bundle.min.js?v=2026"
	page := "https://www.example.com/articles/hello-world"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if eng.ShouldBlock("tab-1", req, page, "script") {
			b.Fatal("unexpected block")
		}
	}
}

func BenchmarkShouldBlock_BlockedPureDomain(b *testing.B) {
	eng := NewEngine(Options{})
	req := "https://securepubads.g.doubleclick.net/tag/js/gpt.js"
	page := "https://news.example.com/story/123"
	// Prime tab counter so steady-state hot path is measured.
	eng.ShouldBlock("tab-1", req, page, "script")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !eng.ShouldBlock("tab-1", req, page, "script") {
			b.Fatal("expected block")
		}
	}
}

func BenchmarkShouldBlock_BlockedThirdPartyRule(b *testing.B) {
	eng := NewEngine(Options{})
	req := "https://static.hotjar.com/c/hotjar-12345.js?sv=6"
	page := "https://shop.example.com/checkout"
	eng.ShouldBlock("tab-1", req, page, "script")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !eng.ShouldBlock("tab-1", req, page, "script") {
			b.Fatal("expected block")
		}
	}
}

func BenchmarkShouldBlock_MainFrameFastExit(b *testing.B) {
	eng := NewEngine(Options{})
	req := "https://news.example.com/frontpage"
	page := "https://news.example.com/frontpage"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if eng.ShouldBlock("tab-1", req, page, "main_frame") {
			b.Fatal("main_frame must not be blocked")
		}
	}
}

func BenchmarkShouldBlock_Parallel(b *testing.B) {
	eng := NewEngine(Options{})
	eng.ShouldBlock("tab-1", "https://doubleclick.net/a.js", "https://example.com/", "script")
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			if i%4 == 0 {
				_ = eng.ShouldBlock("tab-1", "https://ad.doubleclick.net/tag.js", "https://news.example.com/", "script")
			} else {
				_ = eng.ShouldBlock("tab-1", "https://cdn.example.com/static/main.js", "https://news.example.com/", "script")
			}
			i++
		}
	})
}

func BenchmarkCosmeticCSS_GenericFastPath(b *testing.B) {
	eng := NewEngine(Options{})
	page := "https://news.example.com/article/42"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if eng.CosmeticCSS(page) == "" {
			b.Fatal("expected non-empty CSS")
		}
	}
}

func BenchmarkSnapshotExportAndJSON(b *testing.B) {
	eng := NewEngine(Options{})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		snap := eng.Snapshot()
		if _, err := json.Marshal(snap); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRecordBlocked(b *testing.B) {
	eng := NewEngine(Options{})
	eng.RecordBlocked("tab-1", 1)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		eng.RecordBlocked("tab-1", 5)
	}
}
