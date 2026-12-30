import { readFileSync, writeFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { defineConfig } from 'vite'

const version = readFileSync(new URL('../internal/version/VERSION', import.meta.url), 'utf8').trim()

export default defineConfig({
  base: './',
  define: { __EDZET_VERSION__: JSON.stringify(version) },
  resolve: {
    alias: {
      '@lucide/svelte': fileURLToPath(new URL('./src/lib/ui/icons/solarExports.ts', import.meta.url)),
    },
  },
  plugins: [
    svelte(),
    {
      name: 'go-embed-placeholder',
      closeBundle() {
        writeFileSync(new URL('./dist/.gitkeep', import.meta.url), '')
      },
    },
  ],
})
