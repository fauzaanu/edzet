// Zero-Vite native TypeScript module loader for pure `.ts` frontend unit tests.
// Uses Node 26's synchronous `module.registerHooks` + esbuild (already bundled
// with Vite) with an atomic disk cache in `os.tmpdir()`.
import crypto from 'node:crypto'
import fs from 'node:fs'
import { registerHooks } from 'node:module'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { transformSync } from 'esbuild'

const FRONTEND_ROOT = path.resolve(fileURLToPath(new URL('..', import.meta.url)))
const TS_CACHE_DIR = path.join(os.tmpdir(), 'edzet-ts-loader-cache-v1')

let installed = false
let cacheReady = false
const activePlugins = []

function ensureCacheDir() {
  if (cacheReady) return
  fs.mkdirSync(TS_CACHE_DIR, { recursive: true })
  cacheReady = true
}

function tryFile(candidate) {
  try {
    return fs.statSync(candidate).isFile() ? candidate : null
  } catch {
    return null
  }
}

export function installTsLoader() {
  if (installed) return
  installed = true
  ensureCacheDir()

  registerHooks({
    resolve(specifier, context, nextResolve) {
      for (const plugin of activePlugins) {
        if (typeof plugin?.resolveId === 'function') {
          const hit = plugin.resolveId(specifier, context.parentURL)
          if (typeof hit === 'string') {
            if (hit.startsWith('\0')) {
              return { url: `edzet-virtual:${encodeURIComponent(hit)}`, shortCircuit: true }
            }
            return { url: hit.startsWith('file://') ? hit : pathToFileURL(hit).href, shortCircuit: true }
          }
        }
      }

      if (specifier.startsWith('.') || specifier.startsWith('/')) {
        const cleanSpec = specifier.split('?')[0]
        const base = context.parentURL?.startsWith('file://')
          ? path.dirname(fileURLToPath(context.parentURL))
          : FRONTEND_ROOT
        const raw = cleanSpec.startsWith('/') && !cleanSpec.startsWith(FRONTEND_ROOT)
          ? path.join(FRONTEND_ROOT, cleanSpec.slice(1))
          : path.resolve(base, cleanSpec)

        const exact = tryFile(raw)
        if (exact) return { url: pathToFileURL(exact).href, shortCircuit: true }

        if (raw.endsWith('.js')) {
          const tsSibling = tryFile(raw.slice(0, -3) + '.ts')
          if (tsSibling) return { url: pathToFileURL(tsSibling).href, shortCircuit: true }
        }

        for (const ext of ['.ts', '.mts', '.js', '.mjs', '/index.ts', '/index.js']) {
          const found = tryFile(raw + ext)
          if (found) return { url: pathToFileURL(found).href, shortCircuit: true }
        }
      }
      return nextResolve(specifier, context)
    },

    load(url, context, nextLoad) {
      if (url.startsWith('edzet-virtual:')) {
        const id = decodeURIComponent(url.slice('edzet-virtual:'.length))
        for (const plugin of activePlugins) {
          if (typeof plugin?.load === 'function') {
            const source = plugin.load(id)
            if (typeof source === 'string') {
              return { format: 'module', source, shortCircuit: true }
            }
          }
        }
      }

      if (url.startsWith('file://')) {
        const cleanUrl = url.split('?')[0]
        if (cleanUrl.endsWith('.ts') || cleanUrl.endsWith('.mts')) {
          const filePath = fileURLToPath(cleanUrl)
          const st = fs.statSync(filePath, { bigint: true })
          const hash = crypto
            .createHash('sha1')
            .update(`${filePath}|${st.mtimeNs}|${st.size}`)
            .digest('hex')
          const cacheFile = path.join(TS_CACHE_DIR, `${hash}.mjs`)

          let code
          try {
            code = fs.readFileSync(cacheFile, 'utf8')
          } catch {
            const src = fs.readFileSync(filePath, 'utf8')
            code = transformSync(src, {
              loader: 'ts',
              format: 'esm',
              target: 'node22',
              sourcefile: filePath,
            }).code
            const tmp = `${cacheFile}.${process.pid}.${Math.random().toString(36).slice(2, 8)}.tmp`
            try {
              fs.writeFileSync(tmp, code)
              fs.renameSync(tmp, cacheFile)
            } catch {
              try { fs.unlinkSync(tmp) } catch {}
            }
          }
          return { format: 'module', source: code, shortCircuit: true }
        }
      }
      return nextLoad(url, context)
    },
  })
}

/**
 * Load a pure TypeScript module relative to `frontend/` (e.g. `'/src/lib/spreadsheets/analysis.ts'`)
 * directly via Node's native ESM loader without booting a Vite dev server.
 */
export async function loadTsModule(specifier) {
  installTsLoader()
  const target = specifier.startsWith('/')
    ? pathToFileURL(path.join(FRONTEND_ROOT, specifier.slice(1))).href
    : specifier
  return import(target)
}

/**
 * Drop-in replacement for Vite's `createServer()` in pure-TypeScript unit tests
 * that have no `.svelte` / `.svelte.ts` dependencies.
 */
export async function createTsLoaderServer(options = {}) {
  installTsLoader()
  const added = (options.plugins ?? []).flat(Infinity).filter(Boolean)
  for (const p of added) activePlugins.push(p)
  return {
    ssrLoadModule: loadTsModule,
    async close() {
      for (const p of added) {
        const idx = activePlugins.indexOf(p)
        if (idx >= 0) activePlugins.splice(idx, 1)
      }
    },
  }
}
