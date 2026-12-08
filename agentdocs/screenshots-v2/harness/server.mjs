// Starts the real Edzet frontend (frontend/src) on a Vite dev server with the
// Wails runtime replaced by an in-browser fake (mock/runtime.js). The app
// source is not modified: only `@wailsio/runtime` is aliased and the entry is
// wrapped by mock/entry.js, which seeds localStorage for the requested scene.
import { readFileSync, readdirSync, existsSync, statSync, createReadStream } from 'node:fs'
import { dirname, join, resolve, extname } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
export const repo = resolve(here, '../../..')
const frontend = join(repo, 'frontend')
const req = p => pathToFileURL(join(frontend, 'node_modules', p)).href
const { createServer } = await import(req('vite/dist/node/index.js'))
const { svelte } = await import(req('@sveltejs/vite-plugin-svelte/src/index.js'))

/** Binding ID → "Service.Method", read from the generated Wails bindings. */
function bindingIds() {
  const map = {}
  const walk = dir => {
    for (const name of readdirSync(dir)) {
      const path = join(dir, name)
      if (statSync(path).isDirectory()) walk(path)
      else if (name.endsWith('service.ts')) {
        const service = name.replace(/\.ts$/, '')
        const text = readFileSync(path, 'utf8')
        for (const m of text.matchAll(/export function (\w+)\([^]*?\$Call\.ByID\((\d+)/g)) map[m[2]] = `${service}.${m[1]}`
      }
    }
  }
  walk(join(frontend, 'bindings'))
  return map
}

const types = { '.js': 'text/javascript', '.css': 'text/css', '.json': 'application/json', '.svg': 'image/svg+xml', '.png': 'image/png', '.md': 'text/markdown' }
function serveDir(prefix, root) {
  return (req, res, next) => {
    if (!req.url.startsWith(prefix)) return next()
    const rel = decodeURIComponent(req.url.slice(prefix.length).split('?')[0])
    const path = resolve(root, rel)
    if (!path.startsWith(root) || !existsSync(path) || statSync(path).isDirectory()) { res.statusCode = 404; return res.end() }
    res.setHeader('Content-Type', types[extname(path)] ?? 'application/octet-stream')
    createReadStream(path).pipe(res)
  }
}

export async function start(port = 5199) {
  const version = readFileSync(join(repo, 'internal/version/VERSION'), 'utf8').trim()
  const server = await createServer({
    configFile: false,
    root: frontend,
    base: '/',
    logLevel: 'warn',
    define: { __EDZET_VERSION__: JSON.stringify(version), __MOCK_IDS__: JSON.stringify(bindingIds()) },
    resolve: { alias: { '@wailsio/runtime': join(here, 'mock/runtime.js') } },
    server: { port, strictPort: true, host: '127.0.0.1', fs: { allow: [repo] }, hmr: false },
    plugins: [
      svelte(),
      {
        name: 'edzet-mock',
        configureServer(s) {
          s.middlewares.use(serveDir('/edzet-plugins/', join(repo, 'internal/plugins/bundled')))
          s.middlewares.use(serveDir('/edzet-media/assets/', join(here, 'assets')))
          s.middlewares.use(serveDir('/edzet-media/', join(here, 'assets')))
        },
        transformIndexHtml(html) {
          return html.replace('/src/main.ts', '/@fs' + join(here, 'mock/entry.js'))
        },
      },
    ],
  })
  await server.listen()
  return server
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  await start()
  console.log('mock Edzet at http://127.0.0.1:5199/')
}
