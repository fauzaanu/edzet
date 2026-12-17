package remote

import (
	"context"
	"fmt"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/chat"
)

type largeCatalog struct {
	phoneAI
	models []ai.Model
}

func (a largeCatalog) ListModels(context.Context, string) []ai.Model { return a.models }

func BenchmarkPhoneModelSelection(b *testing.B) {
	d := largeCatalog{}
	for i := 0; i < 1000; i++ {
		d.models = append(d.models, ai.Model{ID: fmt.Sprintf("model-%d", i), Label: "Example", Efforts: []string{"low", "high"}})
	}
	a := access{ai: d}
	b.ReportAllocs()
	for b.Loop() {
		thread := chat.Thread{Harness: "synthetic", Model: "model-999", Effort: "high"}
		if !a.selectChatSettings(b.Context(), &thread, command{}) {
			b.Fatal("selection denied")
		}
	}
}
