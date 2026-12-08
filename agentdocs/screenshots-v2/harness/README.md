# Screenshot harness (issue #72)

Renders the real frontend (`frontend/src`, unchanged) headlessly against an
in-browser mock backend and writes 1600×1000 CSS-px PNGs at 2x to `out/`.
Nothing calls an AI provider, a CLI or the network: AI runs are scripted event
sequences played back locally.

```sh
cd agentdocs/screenshots-v2/harness
npm i                      # playwright-core 1.65.2 (uses the cached Chromium 1255)
node gen-assets.mjs        # slide illustrations (plain SVG, no AI) into assets/
node shoot.mjs             # every scene; or: node shoot.mjs chat model-picker
```

Then copy `out/*.png` to `docs/screenshots/` and web sizes to the site:
`sips -Z 1600 out/<name>.png --out ../../../site/public/img/<name>.png`.

## How it works

- `server.mjs` starts Vite on `frontend/` with `@wailsio/runtime` aliased to
  `mock/runtime.js`, swaps the entry for `mock/entry.js`, and serves
  `/edzet-plugins/` from `internal/plugins/bundled` and `/edzet-media/` from
  `assets/`. Binding IDs are read from `frontend/bindings` at start.
- `mock/backend.js` answers each `Service.Method` with data from
  `../content/content.json`. Unhandled calls return null and are listed per
  shot as "unmocked calls".
- `mock/entry.js` seeds localStorage for the `?scene=` (chat transcript, model
  choices, chat width, workspace mode), loads `/src/main.ts`, and exposes the
  stores on `window.__app`.
- `window.__mock.next = { chat|inline: { thinking, text, tools, hold } }`
  scripts the next AI run (`hold: true` keeps it running for the glow shot).

## Mockup adjustments

- Fonts: headless Chromium's `system-ui` cascade picks MV Boli for Thaana, so
  each page overrides `--ui-font` / `--writing-font` to put Faruma straight
  after the Latin face. Faruma must be installed; nothing is bundled.
- `model-picker`: the sheet's 468px height cap is lifted so all four
  providers show under the writer's picks.
- `inline-diff`: the paragraph is the polished sample with five phrases put
  back in the plain sample's wording, so Polish returns the polished text as a
  word diff (the full plain→polished rewrite is over the 60% threshold and
  shows as a replace preview instead).
- Quota, plans and paths are invented; no real accounts or tokens appear.
