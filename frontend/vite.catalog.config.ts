import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { defineConfig } from 'vite'

const path = (relative: string) => fileURLToPath(new URL(relative, import.meta.url))

export default defineConfig({
  root: path('./catalog'),
  base: './',
  publicDir: false,
  resolve: {
    alias: {
      $lib: path('./src/lib'),
      '@lucide/svelte': path('./src/lib/ui/icons/solarExports.ts'),
    },
  },
  server: { fs: { allow: ['.', '../design', '../android/app/src', '../internal/fonts/assets'].map(path) } },
  build: { outDir: path('./dist-catalog'), emptyOutDir: true, assetsInlineLimit: 0 },
  plugins: [
    svelte({ configFile: false }),
    {
      // Only the desktop hosts need substitutes. Keep the real component bodies,
      // menu portals and dialog implementation for the interactive specimens.
      name: 'edzet-catalog-hosts',
      enforce: 'pre',
      resolveId(id, importer) {
        if (importer?.endsWith('/ui/overlay.svelte.ts') &&
          ['../browser/feature.svelte', '../stores/browser.svelte'].includes(id)) {
          return path('./catalog/hosts.svelte.ts')
        }
        if (importer?.endsWith('/components/ChatOptionsModal.svelte')) {
          if (id === '../ui') return path('./catalog/chat-ui.ts')
          if (['../studioView', '../api/skills', '../stores/skillsManager.svelte'].includes(id)) {
            return path('./catalog/hosts.svelte.ts')
          }
        }
      },
    },
  ],
})
