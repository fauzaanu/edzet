import { fileURLToPath } from 'node:url'
import { appearancePlugin } from './appearance.mjs'
import { readFileSync, writeFileSync } from 'node:fs'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { defineConfig } from 'vite'

const version = readFileSync(new URL('../internal/version/VERSION', import.meta.url), 'utf8').trim()

export default defineConfig({
  base: './',
  define: { __EDZET_VERSION__: JSON.stringify(version) },
  plugins: [
    appearancePlugin(fileURLToPath(new URL('./src', import.meta.url))),
    svelte(),
    {
      name: 'go-embed-placeholder',
      closeBundle() {
        writeFileSync(new URL('./dist/.gitkeep', import.meta.url), '')
      },
    },
  ],
})
