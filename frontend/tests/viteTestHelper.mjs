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

const CACHE_SCHEMA = 'edzet-vite-ssr-v1'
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

const LUCIDE_DIST = path.join(FRONTEND_ROOT, 'node_modules', '@lucide', 'svelte', 'dist')
const LUCIDE_ICONS_DIR = path.join(LUCIDE_DIST, 'icons')
let lucideAliasMap = null
let lucideContextExports = null

function getLucideAliasMap() {
  if (lucideAliasMap) return lucideAliasMap
  lucideAliasMap = new Map()
  for (const sub of ['icons/index.js', 'aliases/aliases.js', 'aliases/prefixed.js', 'aliases/suffixed.js']) {
    const file = path.join(LUCIDE_DIST, sub)
    if (!fs.existsSync(file)) continue
    const dir = path.dirname(file)
    const txt = fs.readFileSync(file, 'utf8')
    for (const m of txt.matchAll(
      /export\s*\{\s*(?:\/\*[\s\S]*?\*\/\s*)?default\s+as\s+(\w+)\s*\}\s*from\s*['"]([^'"]+)['"]/g,
    )) {
      let target = path.resolve(dir, m[2])
      if (target.endsWith('.js') && !fs.existsSync(target) && fs.existsSync(target.replace(/\.js$/, '.svelte'))) {
        target = target.replace(/\.js$/, '.svelte')
      }
      lucideAliasMap.set(m[1], target)
    }
  }
  return lucideAliasMap
}

function getLucideContextExports() {
  if (lucideContextExports) return lucideContextExports
  lucideContextExports = new Set()
  const ctxFile = path.join(LUCIDE_DIST, 'context.js')
  if (fs.existsSync(ctxFile)) {
    const txt = fs.readFileSync(ctxFile, 'utf8')
    for (const m of txt.matchAll(/export\s+(?:function|const|let|var)\s+(\w+)/g)) {
      lucideContextExports.add(m[1])
    }
  }
  return lucideContextExports
}

function resolveLucideSymbol(name) {
  if (name === 'Icon') {
    return { target: path.join(LUCIDE_DIST, 'Icon.svelte'), defaultImport: true }
  }
  if (name === 'defaultAttributes') {
    return { target: path.join(LUCIDE_DIST, 'utils', 'defaultAttributes.js'), defaultImport: true }
  }
  if (getLucideContextExports().has(name)) {
    return { target: path.join(LUCIDE_DIST, 'context.js'), defaultImport: false }
  }
  const kebab = name
    .replace(/([a-z0-9])([A-Z])/g, '$1-$2')
    .replace(/([A-Z]+)([A-Z][a-z])/g, '$1-$2')
    .replace(/([a-zA-Z])(\d)/g, '$1-$2')
    .toLowerCase()
  const directSvelte = path.join(LUCIDE_ICONS_DIR, `${kebab}.svelte`)
  if (fs.existsSync(directSvelte)) return { target: directSvelte, defaultImport: true }
  const directJs = path.join(LUCIDE_ICONS_DIR, `${kebab}.js`)
  if (fs.existsSync(directJs)) return { target: directJs, defaultImport: true }
  const aliasTarget = getLucideAliasMap().get(name)
  if (aliasTarget && fs.existsSync(aliasTarget)) return { target: aliasTarget, defaultImport: true }
  return null
}

/**
 * Vite plugin that rewrites named `@lucide/svelte` imports to direct per-icon
 * imports after Svelte/TypeScript compilation and before SSR module resolution.
 */
export function fastLucidePlugin() {
  return {
    name: 'edzet-fast-lucide-ssr',
    enforce: 'post',
    transform(code, id) {
      if (!code.includes('@lucide/svelte') || id.includes('node_modules/@lucide/svelte')) return null
      let changed = false
      const out = code.replace(
        /import\s*\{([^}]+)\}\s*from\s*['"]@lucide\/svelte['"]\s*;?/g,
        (full, inner) => {
          const lines = []
          for (const raw of inner.split(',')) {
            const part = raw.trim()
            if (!part || part.startsWith('type ')) continue
            const m = /^(\w+)(?:\s+as\s+(\w+))?$/.exec(part)
            if (!m) return full
            const [, orig, local = orig] = m
            const resolved = resolveLucideSymbol(orig)
            if (!resolved) return full
            if (resolved.defaultImport) {
              lines.push(`import ${local} from ${JSON.stringify(resolved.target)};`)
            } else if (local === orig) {
              lines.push(`import { ${orig} } from ${JSON.stringify(resolved.target)};`)
            } else {
              lines.push(`import { ${orig} as ${local} } from ${JSON.stringify(resolved.target)};`)
            }
          }
          changed = true
          return lines.join('\n')
        },
      )
      return changed ? { code: out, map: null } : null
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
