// Shared fast Vite SSR server factory for headless frontend tests.
//
// Why this exists:
// 1. `@lucide/svelte` is a barrel exporting 1,500+ `.svelte` icons plus 3,000+
//    alias files. In Vite SSR mode (no tree-shaking), importing a single icon
//    from `@lucide/svelte` compiles ~4,570 files per test process. Rewriting
//    named `@lucide/svelte` imports to their exact icon modules cuts a typical
//    test module graph from ~4,700 modules down to ~170 with identical runtime
//    components.
// 2. Every `node --test` file runs in an isolated Node process, so Vite's
//    in-memory SSR transform cache starts cold on every file. Caching
//    `environments.ssr.transformRequest` outputs on disk in `os.tmpdir()`,
//    keyed by `(file path, mtimeNs, size, compiler/plugin signature)`, lets
//    parallel test workers share compiled `.svelte`/`.svelte.ts`/`.ts` modules
//    safely with atomic writes and automatic invalidation on any source edit.
import crypto from 'node:crypto'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

export const FRONTEND_ROOT = path.resolve(fileURLToPath(new URL('..', import.meta.url)))

const CACHE_SCHEMA = 'edzet-vite-ssr-v2-solar'
const PKG_VERSIONS = (() => {
  try {
    const pkg = JSON.parse(fs.readFileSync(path.join(FRONTEND_ROOT, 'package.json'), 'utf8'))
    const d = { ...(pkg.dependencies ?? {}), ...(pkg.devDependencies ?? {}) }
    return `${d.vite ?? ''}|${d.svelte ?? ''}|${d['@sveltejs/vite-plugin-svelte'] ?? ''}|${d['@lucide/svelte'] ?? ''}`
  } catch {
    return 'unknown'
  }
})()

const SSR_CACHE_DIR = path.join(
  os.tmpdir(),
  `edzet-vite-ssr-${crypto.createHash('sha1').update(`${CACHE_SCHEMA}|${PKG_VERSIONS}`).digest('hex').slice(0, 12)}`,
)
let serverSeq = 0

let cacheDirReady = false
function ensureCacheDir() {
  if (cacheDirReady) return
  fs.mkdirSync(SSR_CACHE_DIR, { recursive: true })
  cacheDirReady = true
}

const SOLAR_EXPORTS = path.join(FRONTEND_ROOT, 'src', 'lib', 'ui', 'icons', 'solarExports.ts')

/**
 * Vite plugin that aliases `@lucide/svelte` directly to Edzet's offline Solar
 * icon exports in SSR tests (matching vite.config.ts and avoiding loading the
 * 4,500+ file @lucide/svelte barrel).
 */
export function fastLucidePlugin() {
  return {
    name: 'edzet-fast-lucide-ssr',
    enforce: 'pre',
    resolveId(id) {
      if (id === '@lucide/svelte') return SOLAR_EXPORTS
      return null
    },
  }
}

function isStandardCoreRuntimeStub(plugin) {
  if (!plugin || typeof plugin.resolveId !== 'function' || typeof plugin.transform === 'function') {
    return false
  }
  const src = String(plugin.resolveId)
  // Matches plugins whose resolveId only maps core/runtime -> '\0edzet-runtime'
  // (plus optional virtual '/edzet-plugins/' prefix which never appears in src/ files).
  if (!src.includes('core\\/runtime') || !src.includes('\\0edzet-runtime')) return false
  const stripped = src
    .replace(/resolveId\s*\([^)]*\)\s*\{/, '')
    .replace(/if\s*\([^)]*core\\\/runtime[^)]*\)\s*return\s*['"]\\0edzet-runtime['"]\s*;?/g, '')
    .replace(/if\s*\([^)]*\/edzet-plugins\/[^)]*\)\s*return\s*['"]\\0['"]\s*\+\s*\w+\s*;?/g, '')
    .replace(/if\s*\([^)]*core\\\/runtime[^)]*\)\s*\{\s*return\s*['"]\\0edzet-runtime['"]\s*;?\s*\}/g, '')
    .replace(/[{}()\s;]/g, '')
  return stripped.length === 0
}

function computeCacheSignature({ plugins = [], define, svelteOptions }) {
  const flatPlugins = plugins.flat(Infinity).filter(Boolean)
  const parts = [
    CACHE_SCHEMA,
    PKG_VERSIONS,
    JSON.stringify(define ?? null),
    JSON.stringify(svelteOptions ?? null),
  ]
  for (const p of flatPlugins) {
    if (!p || p.name === 'edzet-fast-lucide-ssr') continue
    if (typeof p.name === 'string' && p.name.startsWith('vite-plugin-svelte')) continue
    if (isStandardCoreRuntimeStub(p)) {
      parts.push('std-core-runtime-stub')
      continue
    }
    parts.push(
      JSON.stringify({
        name: p.name ?? '',
        enforce: p.enforce ?? '',
        resolveId: typeof p.resolveId === 'function' ? String(p.resolveId) : '',
        transform: typeof p.transform === 'function' ? String(p.transform) : '',
      }),
    )
  }
  return crypto.createHash('sha1').update(parts.join('\n')).digest('hex').slice(0, 16)
}

function resolveDiskPath(url, root) {
  if (!url || url.startsWith('\0') || url.startsWith('/@id/') || url.startsWith('/@vite/')) return null
  const clean = url.split('?')[0]
  if (clean.startsWith('/@fs/')) return clean.slice(4)
  if (clean.startsWith('/src/') || clean.startsWith('/bindings/') || clean.startsWith('/node_modules/')) {
    return path.join(root, clean)
  }
  if (clean.startsWith(root + path.sep)) return clean
  return null
}

function attachSsrDiskCache(server, root, cacheSig) {
  const ssrEnv = server.environments?.ssr
  if (!ssrEnv || typeof ssrEnv.transformRequest !== 'function') return
  ensureCacheDir()

  const origTR = ssrEnv.transformRequest.bind(ssrEnv)
  const memoryHits = new Map()

  ssrEnv.transformRequest = async (url, opts) => {
    const filePath = resolveDiskPath(url, root)
    if (!filePath) return origTR(url, opts)

    let stat
    try {
      stat = fs.statSync(filePath, { bigint: true })
    } catch {
      return origTR(url, opts)
    }
    if (!stat.isFile()) return origTR(url, opts)

    const rawKey = `${cacheSig}|${url}|${stat.mtimeNs}|${stat.size}`
    const hash = crypto.createHash('sha1').update(rawKey).digest('hex')
    const cacheFile = path.join(SSR_CACHE_DIR, `${hash}.json`)

    let cached = memoryHits.get(hash)
    if (!cached) {
      try {
        cached = JSON.parse(fs.readFileSync(cacheFile, 'utf8'))
        memoryHits.set(hash, cached)
      } catch {
        cached = null
      }
    }

    if (cached) {
      const mod = await ssrEnv.moduleGraph.ensureEntryFromUrl(url)
      mod.transformResult = cached
      return cached
    }

    let res
    try {
      res = await origTR(url, opts)
    } catch (err) {
      // Self-heal if a ?svelte&type=style virtual CSS sub-module missed cache while its parent
      // `.svelte` file hit cache (so vite-plugin-svelte's in-memory CSS map was not populated).
      if (url.includes('?svelte&type=style')) {
        const parentUrl = url.split('?')[0]
        await origTR(parentUrl, opts)
        res = await origTR(url, opts)
      } else {
        throw err
      }
    }

    if (res && typeof res.code === 'string') {
      const toSave = {
        code: res.code,
        map: null,
        deps: res.deps ?? [],
        dynamicDeps: res.dynamicDeps ?? [],
      }
      memoryHits.set(hash, toSave)
      const tmp = `${cacheFile}.${process.pid}.${Math.random().toString(36).slice(2, 8)}.tmp`
      try {
        fs.writeFileSync(tmp, JSON.stringify(toSave))
        fs.renameSync(tmp, cacheFile)
      } catch {
        try { fs.unlinkSync(tmp) } catch {}
      }
    }
    return res
  }
}

/**
 * Create a fast Vite SSR test server with:
 * - `@lucide/svelte` per-icon import rewriting (`fastLucidePlugin`)
 * - Atomic content-validated disk cache for SSR transforms
 * - Shared `os.tmpdir()` Vite cacheDir
 *
 * Accepts the same options as Vite's `createServer`, plus:
 * - `useSvelte` (default: `true` if `plugins` does not already include `svelte()`, or pass `svelteOptions`)
 * - `svelteOptions`: forwarded to `svelte(svelteOptions)`
 */
export async function createFastViteServer(options = {}) {
  const {
    root = FRONTEND_ROOT,
    plugins: callerPlugins = [],
    useSvelte = true,
    svelteOptions,
    define,
    cacheDir,
    ...rest
  } = options

  const flatCaller = callerPlugins.flat(Infinity).filter(Boolean)
  const hasSvelte = flatCaller.some(p => typeof p?.name === 'string' && p.name.startsWith('vite-plugin-svelte'))
  const hasFastLucide = flatCaller.some(p => p?.name === 'edzet-fast-lucide-ssr')

  const plugins = [
    ...flatCaller,
    ...(useSvelte && !hasSvelte ? [svelte(svelteOptions)] : []),
    ...(hasFastLucide ? [] : [fastLucidePlugin()]),
  ]

  const sveltePluginObj = flatCaller.find(p => typeof p?.name === 'string' && p.name === 'vite-plugin-svelte')
  const effectiveSvelteOpts = !useSvelte && !hasSvelte
    ? 'no-svelte'
    : hasSvelte
      ? (sveltePluginObj?.api?.options?.compilerOptions ?? 'caller-svelte')
      : (svelteOptions ?? null)

  const cacheSig = computeCacheSignature({
    plugins: flatCaller,
    define,
    svelteOptions: effectiveSvelteOpts,
  })

  // Each Vite server gets its own isolated temp cacheDir (cleaned up on close)
  // so parallel Node test processes never race on Vite's internal deps cleanup,
  // while our atomic SSR_CACHE_DIR is safely shared across all workers.
  const ownCacheDir = !cacheDir || (typeof cacheDir === 'string' && cacheDir.includes('node_modules/.vite-'))
  const effectiveCacheDir = ownCacheDir
    ? path.join(os.tmpdir(), `edzet-vite-run-${process.pid}-${++serverSeq}`)
    : cacheDir

  const server = await createServer({
    root,
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    define,
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
    ...rest,
    cacheDir: effectiveCacheDir,
    plugins,
  })

  attachSsrDiskCache(server, root, cacheSig)
  if (ownCacheDir) {
    const origClose = server.close.bind(server)
    server.close = async () => {
      try {
        return await origClose()
      } finally {
        try { fs.rmSync(effectiveCacheDir, { recursive: true, force: true }) } catch {}
      }
    }
  }
  return server
}
