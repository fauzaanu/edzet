package mcp

import (
	"fmt"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/plugins"
	"edzet/internal/skills"
	"edzet/internal/store"
)

func BenchmarkLoopbackGrantWithAttachment(b *testing.B) {
	dir := b.TempDir()
	st, err := store.Open(b.Context(), dir)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = st.Close() })
	ws := app.NewWorkspace(st, app.EventPublisher(func(app.WorkspaceChangedEvent) {}))
	mgr := plugins.NewManager(dir, nil)
	sm := skills.NewManager(dir, ws.OpenVaultPath, nil)
	loop, err := StartLoopback(ws, app.NewExports(ws, dir), mgr, sm)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = loop.Close() })

	files := []ai.AttachedFile{{
		ChatAttachment: ai.ChatAttachment{
			Path: "notes.md",
			Name: "notes.md",
			Kind: "text",
		},
	}}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_, revoke := loop.Grant(b.Context(), false, files, func(ai.Event) {})
		revoke()
	}
}

func BenchmarkFitSchemasBroad(b *testing.B) {
	tools := make([]discoveredTool, 100)
	for i := range tools {
		tools[i] = discoveredTool{
			Name:        fmt.Sprintf("edzet_tool_%03d", i),
			Category:    "documents",
			Description: "A detailed description of an Edzet workspace tool for testing schema fitting budget limits.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":      map[string]any{"type": "string", "description": "Document identifier"},
					"title":   map[string]any{"type": "string", "description": "Document title"},
					"body":    map[string]any{"type": "string", "description": "Markdown body content"},
					"version": map[string]any{"type": "integer", "description": "Optimistic concurrency version"},
				},
				"required": []string{"id", "version"},
			},
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		res := fitSchemas(tools)
		if len(res.Tools) == 0 || len(res.Omitted) == 0 {
			b.Fatalf("unexpected fit result: tools=%d omitted=%d", len(res.Tools), len(res.Omitted))
		}
	}
}
