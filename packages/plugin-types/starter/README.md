# Edzet Starter Plugin

A minimal, zero-build Edzet Plugins 2.0 template with full TypeScript checking via JSDoc.

## Try it in Edzet

1. Open **Plugins** in the Edzet masthead.
2. Click **Add Local Folder…** and select this folder.
3. Review the declared permissions and enable the plugin.
4. Open the Command Palette and run **Starter: Greet**.

## Type checking

```bash
npm install --save-dev @edzet/plugin-types typescript
npx tsc --noEmit
```
