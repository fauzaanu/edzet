# `@edzet/plugin-types`

Standalone TypeScript definitions and a minimal starter template for **Edzet Plugins 3.0**.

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

## One runtime, trust on enable

Every plugin runs as an ES module in the Edzet webview and is trusted from the moment the user enables it. `isolation: "sandbox"` is retired: the field is ignored with a deprecation warning. Confinement is enforced in Go:

- `api.data`: the plugin's own folders only, opened through `os.Root`.
- `api.secrets`: the operating system's secure storage, per plugin.
- `api.net`: outbound only, rate limited. `api.oauth`: PKCE in the system browser.
- No process execution, no listening ports, no starting Edzet Chat or inline AI runs.
- Declare standalone vault files in `fileFormats` and bind their editors with `api.editor.registerFileFormatEditor`. Keep private artifacts in `api.data`.

## Regenerating

`index.d.ts` is generated from `frontend/src/lib/plugins/types.ts`:

```bash
npm run generate --prefix packages/plugin-types
```

See `docs/PLUGINS.md` and `docs/PLUGIN_SECURITY.md` in the Edzet repository for the full API reference and security model.
