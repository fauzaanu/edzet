# `@edzet/plugin-types`

Standalone TypeScript definitions and a minimal starter template for **Edzet Plugins 2.0**.

## Installation

```bash
npm install --save-dev @edzet/plugin-types
```

Or copy the `starter/` directory from this package to bootstrap a zero-build JavaScript plugin with full editor autocomplete and type checking via JSDoc.

## Quick start (JSDoc, no build step)

Edzet loads plugin entry files directly as browser ES modules. You can write plain JavaScript and still get full TypeScript checking:

```js
// index.js
/** @type {import('@edzet/plugin-types').PluginModule} */
export default {
  activate(api) {
    api.commands.registerCommand({
      id: 'greet',
      name: 'Greet Writer',
      shortcut: 'Mod+Shift+G',
      run: () => {
        api.ui.notify('Hello from my plugin!')
      },
    })
  },
}
```

## TypeScript usage

If you compile TypeScript to a single ES module bundle (`index.js`):

```ts
import type { EdzetPluginAPI, PluginModule } from '@edzet/plugin-types'

const plugin: PluginModule = {
  activate(api: EdzetPluginAPI) {
    api.ui.registerStatusItem({
      id: 'ready',
      text: 'Ready',
      align: 'right',
    })
  },
}

export default plugin
```

## Manifest (`edzet-plugin.json`)

Every plugin declares its metadata, permissions, and optional schema in `edzet-plugin.json`:

```json
{
  "apiVersion": 1,
  "id": "my-plugin",
  "name": "My Plugin",
  "version": "1.0.0",
  "description": "Adds a helpful command and status item.",
  "icon": "Sparkles",
  "entry": "index.js",
  "isolation": "host",
  "permissions": ["ui:chrome", "storage"],
  "settingsSchema": [
    {
      "key": "greeting",
      "label": "Greeting",
      "type": "string",
      "default": "Hello"
    }
  ]
}
```

## Isolation: `host` vs `sandbox`

- **`isolation: "host"` (default):** Runs as an ES module in the Edzet webview. Supports all APIs including DOM-based panels, custom document views, modals, block renderers, sidebar badges, and synchronous `markdown:*` hooks.
- **`isolation: "sandbox"`:** Runs inside an opaque-origin `<iframe sandbox="allow-scripts">` with `connect-src 'none'` and communicates over a `MessageChannel` JSON-RPC bridge. Entry must be a single self-contained file; all API calls are async; DOM-based UI registration and synchronous `markdown:*` hooks are unavailable.

See `docs/PLUGINS.md` and `docs/PLUGIN_SECURITY.md` in the Edzet repository for the full API reference and security model.
