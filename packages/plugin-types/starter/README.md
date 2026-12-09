# Edzet Starter Plugin

A minimal, zero-build Edzet Plugins 3.0 template with full TypeScript checking via JSDoc.

## Try it in Edzet

1. Open **Plugins** in the Edzet top bar.
2. Click **Add Local Folder…** and select this folder.
3. Review what the plugin can do in the trust dialog and enable it.
4. Open the Command Palette and run **Starter: Greet**, or click the word count under the page.

## Type checking

```bash
npm install --save-dev @edzet/plugin-types typescript
npx tsc --noEmit
```
