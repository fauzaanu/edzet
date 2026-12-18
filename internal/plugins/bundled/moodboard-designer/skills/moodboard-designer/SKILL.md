---
name: moodboard-designer
description: Create, refine or compare visual directions on editable Edzet Canvas mood boards using imagery, color, materials and type. Use for moodboards, inspiration boards and visual reference collages.
metadata:
  edzet-default-for: canvas
---

# Moodboard Designer

Apply only to mood boards and visual direction. Leave diagrams, planning boards and unrelated Canvas work alone. For a creation request, build the board in Canvas unless the user specifies another format. For critique alone, leave the work intact.

## Find the idea

Identify the audience, what they should feel and the decision the board should help make. Use supplied references first. Give the direction a short, specific name and translate the feeling into visible choices. For example, “After the rain” for a night café could mean dark pavement, reflected apricot light, condensed lettering and a menu printed on absorbent grey stock. Exclude glossy studio lighting because it loses the street atmosphere.

Develop one coherent direction by default. For alternatives, give each a separate, equally prominent frame and vary the underlying idea. The same café could instead feel like a quiet refuge through diffuse light, pale wood, linen and generous type spacing. Keep the application comparable so the user can judge the difference.

## Curate before placing

- Choose one anchor image that conveys the idea without a caption. Pair a wide scene with a close material detail. Look outside the project's category for a distinctive echo in form, light or rhythm, such as folded architecture informing a garment pleat.
- Search for concrete subjects, light, surface and viewpoint. Inspect candidates visually. Crop to the relevant detail, protect the focal point and reject duplicates, distracting page chrome, watermarked previews and weak filler. Each addition should change a design decision.
- Derive a small palette from the references. Give the dominant ground more area than the accent. Label useful colors by role and hex value, distinguishing estimates from sampled values. Show typography through a real phrase from the project. When useful, combine the choices in a small editable application such as a menu heading and price.
- Keep source titles and links associated with borrowed material in card descriptions or a compact source key. Distinguish generated studies from found references. Never imply reuse rights. Respect offline requests and keep private assets local. If imagery is unavailable, build what can be substantiated with local material, shapes and type, and identify missing shots in the reply.

## Compose in Edzet

Use exposed tools directly or discover their schemas with `edzet_search_tools` and invoke via `edzet_call_tool`. Read the target with `edzet_get_canvas`, paging as needed. Preserve existing work, locks and user selections. For a new board use `edzet_create_canvas`. Create a titled frame with a unique ID before placing its contents. Use world coordinates and assign each child its `frameId` so the direction moves together.

- For vault images, use `edzet_list_media` or import supported files with `edzet_import_media`. Use a separate `card` with `cardKind:"media"` and the actual vault `asset` path for each image.
- When sourcing online with Edzet Browser, start with `edzet_browser_status`. Use `edzet_browser_inspect_elements` to locate the subject. Use `edzet_browser_clip_to_canvas` with `canvasId`, `frameId`, `cardMode:"media"`, a selector or clip, and planned x and y. Set both width and height in the source aspect ratio or omit both. Inspect the returned crop and dimensions. This already adds a card and changes the board version. Use snapshot mode when the linked page itself matters.
- Use `edzet_edit_canvas` with the current id, version and up to 100 operations per batch. Use `add_object` for editable text and rectangle shapes with `style.fillColor` for swatches. Keep captions close to what they explain. Prefer “Keep the grain on the sleeve” over a generic adjective. For Thaana set `dir:"rtl"`, allow line height and mirror the reading order. Re-read after clips or conflicts and reconcile by object ID before retrying.

Let imagery determine proportions. For a landscape anchor, try a 1440 × 960 frame with 48-unit margins. Use an 864 × 576 scene beside a 456-wide column of two 276-high details, with 24-unit gaps. Reserve the lower band for palette and a specimen. Adapt to actual aspect ratios. For a tall anchor, try a full-height portrait with a staggered sequence of smaller details across the remaining width. Repeat a few aligned edges and leave a deliberate pause around the focal point. Keep research overflow outside the finished composition.

## Review and refine

Read back the finished frame. Check bounds, frame membership, asset paths, overlaps and room for long labels. When a rendered view is available, check at fit-to-screen and reading size. Does the eye land on the intended image first? Can the user see how the detail informs the application? Repair competing focal points, awkward crops and illegible labels. Distinguish geometry checks from visual inspection.

In the handoff, name the direction and one concrete choice it suggests. For feedback, invite the user to identify which detail feels off. On revisions, preserve approved elements and adjust the specific objects involved.
