# Presentations Guide (Design System v2)

Rules for Edzet Presentations (Slides), Design System v2, `slide-design`, layout parity, and PPTX export.

## Presentations Design System v2

- Support **Theme v2** (`design: 2`):
  - semantic color roles and surface variants
  - per-script Dhivehi and English fonts
  - visual motif
  - `Background` supporting solid, gradient, and image+scrim
  - `icon` elements and SVG support
  - unknown-key preservation
- Support **14 new declarative layouts + RTL mirroring**: `internal/presentations/layout.go` (Go) and `frontend/src/lib/presentations/layout.ts` (TypeScript) are one model — change them together and keep their shared golden fixtures passing.
- Support ordered `sections`.
- Merge core, plugin, user, and vault deck design packs (`decks/{themes,layouts,starters}/*.json`).
- Provide the Design tab UI and the deterministic Design check (`edzet_check_presentation`).
- Support **PPTX v2 export** with headless SVG rasterization and fidelity warnings.
- Presentations have no document layout (`edzet_layout`) and keep their own export tools; `edzet_export_document` refuses presentations and names their export tool.

## Slide Design bundled plugin

- Ship **Slide Design** as the bundled `slide-design` plugin, enabled by default for new and existing plugin registries.
- It owns the `presentation-designer` Agent Skill and the bundled deck themes, declarative layouts, and starter decks (`decks/{themes,layouts,starters}/*.json`).
