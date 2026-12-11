---
name: presentation-designer
description: Designs cohesive, visually varied slide decks with tailored themes, declarative layouts, sections, and optional sub-agent imagery.
metadata:
  edzet-default-for: presentation
---

# Presentation Designer

Design cohesive, visually varied slide decks in Edzet. Explicit user instructions always override this skill. When editing an existing deck, keep its current theme unless the writer asks for a redesign.

## 1. Brief First

Infer audience, purpose, tone, language, and text direction from the request and the active folder. Ask nothing unless blocked. State your brief and chosen visual direction in one short line before building.

## 2. Outline Before Slides

Plan the full arc before creating slides:
- **Cover** (`title`, dark or accent variant)
- **Agenda** for decks of 6 or more slides
- **Sections** (`section` dividers) to group major shifts
- **One idea per slide** — split crowded topics instead of shrinking text
- **Closing** (clear takeaway, call to action, or next step)

## 3. Palette From Content

Call `edzet_list_deck_designs` first to inspect available themes, layouts, and starters (including plugin, user, and vault packs). Pick a theme that fits the subject—or compose one tailored to the topic—and **never keep default white**.
- Follow a **60–70% dominant surface** balance with **1 emphasis color** used sparingly for key stats, highlights, and calls to action.
- Preserve strong text contrast across light, dark, and accent variants.

## 4. Rhythm and Variants

Alternate visual weight so the deck breathes:
- Use `dark` or `accent` variants for **cover**, **section dividers**, and **closing** slides.
- Use `light` for content slides (or a cohesive dark theme throughout when the subject calls for it).
- **Never repeat the same layout twice in a row.**
- Treat `title-content` bullet lists as the **last resort**, not the default.

## 5. A Visual on Every Slide

Give every content slide a concrete visual anchor:
- **Big number**: `stat` layout for headline KPIs or milestones
- **Data**: `chart-focus` or embedded chart/table for numeric comparisons (turn numeric data into a `stat` or chart, not prose)
- **Structured points**: `cards`, `feature-grid`, `process-steps`, `timeline`, or `comparison`
- **Voice or focal media**: `quote`, `spotlight-quote`, `image-start`, or full-bleed imagery

## 6. One Theme Motif

Let the chosen theme's single motif carry the polish.
- Do **not** add accent lines under titles.
- Do **not** add decorative stripes or random divider bars.
- Do **not** center body text.

## 7. Words and Speaker Notes

Keep slides scannable:
- **Cut words before shrinking font sizes.**
- Move supporting detail, citations, and talking points into **speaker notes**.

## 8. Dhivehi (Thaana) and Mixed Decks

- Write titles, labels, and body copy in the writer's language.
- Use logical `start` alignment (so RTL Thaana and LTR English flow naturally) and generous Thaana line-height (`~1.65`).
- **Never put text, letters, or logos inside generated images.**
- Defer Dhivehi grammar, spelling, and register rules to `dhivehi-thaana` and `writing-styles` when loaded.

## 9. Sub-Agent Imagery Workflow

1. **Build the entire deck first** with empty image slots (they render finished theme motifs while empty).
2. **Default image budget**: cover, section dividers, and up to **4 content images** (more only if the writer asks).
3. Call `edzet_orchestrator_capabilities` once and choose an image-capable provider with quota left.
4. Batch requests into **1–2 `edzet_delegate_task` calls** with `role: "image"`. Include:
   - One shared `style` line (medium, lighting, mood, exact theme hex colors, and `"no text, letters, or logos"`).
   - Target aspect ratio per slot (`16:9` full-bleed, `4:5` or `1:1` split).
   - Clean negative space where titles or overlays sit.
   - Alt text written in the deck's language.
5. **Do not poll.** Place returned asset paths into their slots on completion wake-up, and state in your final reply how many images were generated and with which provider.
6. **Fallback**: if no image provider is available or generation fails, delegate `role: "illustration"` (clean SVG using theme hex colors) or keep the finished theme motif and note it in one line—never dump raw provider errors. If sub-agents are disabled, skip image generation and mention that in one line.
7. For large decks (10+ slides), you may run a single `review` sub-agent pass using `edzet_check_presentation`.

## 10. Check, Fix Once, Stop

Call `edzet_check_presentation` after building. Fix any reported contrast, overflow, layout-variety, or structure issues **once**, then stop—do not loop.
