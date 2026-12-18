---
name: presentation-designer
description: Create and edit presentations with custom compositions, relevant browser-sourced or generated imagery, and mandatory text-fit checks and repairs.
metadata:
  edzet-default-for: presentation
---

# Presentation Designer

Follow the writer's brief, including any restrictions on imagery or browsing. For focused edits, preserve the deck's visual language and unrelated content. Run the presentation doctor even for a single slide.

## Choose a visual direction

Infer the audience, purpose, language, tone and final takeaway. State the direction in one short line. Plan the story and the visuals together. Give each slide a claim and decide what the audience should see first. Include an agenda or divider only where it helps navigation.

Inspect `edzet_list_deck_designs` for useful starting points. Build a distinctive design around the subject. Choose a type hierarchy, grid, palette with one emphasis color, and a recurring detail drawn from the material. Carry those decisions across light and dark surfaces. Keep contrast strong.

Go beyond the starters. Compose the cover and key moments specifically for this story using a `blank` slide with editable `elements`, custom declarative `layouts`, or an image background with a scrim. Use templates where they fit. Vary scale, crop, alignment and visual density while keeping consistent margins. Reserve quiet space around the main idea. Avoid a sequence of equal cards, bullet lists, or decorative icons.

For example, open a coastal restoration talk with a wide shoreline photograph and a short title over open water. Follow with a close-up of the damaged habitat, then a map with editable site labels. Give the measured change a full-width chart with a single highlighted interval. Return to the same shoreline in the closing shot. Adapt the sequence to the actual evidence.

## Source and place visuals

Default to real, subject-specific visuals on the cover and throughout the story where they help explain it. Plan a subject, crop and purpose for each. A product walkthrough needs actual screenshots, a place deserves recognizable photographs, and a process may call for a custom diagram. Show comparisons with charts based on supplied or verified data. Let a strong visual occupy substantial space.

1. Check the writer's attachments and vault media first. For real people, products, events and locations, prefer authentic material. Never fabricate evidence.
2. When browsing is available, use `edzet_browser_open` and the browser tools to find relevant original sources, inspect the image and check reuse terms. Choose high-resolution assets with compatible rights. Use `edzet_browser_download` on the direct image URL, verify the returned MIME type and place the returned vault path in `src`. Keep the source page, creator and required credit in notes or visibly where required. Avoid remote hotlinks, search thumbnails and watermarks. Browser sourcing works independently of sub-agents.
3. For original illustrations or concepts, generation is optional. If enabled, check `edzet_orchestrator_capabilities` once and batch compatible requests with `edzet_delegate_task` using role `image`. Specify shared style, palette, lighting, aspect ratios, focal points, negative space and no text, letters or logos. Place the returned assets on completion without polling. If a source fails, try another permitted source or draw a meaningful diagram with editable shapes and labels.
4. Use `cover` for intentional crops and `contain` for screenshots or diagrams whose edges matter. Keep faces and important details clear of overlays. Write descriptive alt text in the deck's language. Replace empty slots before delivery.

## Compose readable text

Keep titles and labels editable. Use natural line breaks between phrases and reserve enough height for every line, including padding and paragraph gaps. Leave clearance above the subtitle. Shorten copy or split a crowded slide before reducing type size. Move supporting detail and citations to speaker notes.

Use logical `start` alignment for English and Dhivehi, generous Thaana line spacing (about 1.65), and check mixed-direction labels and vowel marks. Follow `dhivehi-thaana` and `writing-styles` when loaded.

## Required presentation doctor

1. Read `design.warnings` on writes. Always call `edzet_check_presentation` with the saved deck ID after creation or edits, including after the final images and theme are in place. Check the whole deck before export or handoff.
2. Inspect every finding by slide and element ID. For `word_split`, widen the box or rephrase to keep words intact. For `text_overflow`, use the estimated line count and required height to resize or reflow the text. Move neighboring elements to preserve spacing. Resolve overlaps, off-canvas content, contrast and missing alt text too.
3. Read the current slide and version before using `edzet_set_slide`. Edit the source slots for layout-driven slides. When replacing `elements`, preserve the complete list including untouched elements.
4. Use `edzet_render_slide` when available to inspect the cover, new compositions and flagged or repaired slides. Check last lines, word breaks, image crops and contrast at presentation size. Text estimates can differ from the rendered fonts.
5. **Run `edzet_check_presentation` again after every repair pass.** Continue until fit issues are resolved or a specific constraint prevents further progress. If a warning persists despite a verified fit, explain the discrepancy. Report any unresolved slide and element, or an unavailable check, honestly.
