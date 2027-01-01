import fs from 'node:fs'
import net from 'node:net'
import os from 'node:os'
import path from 'node:path'
import { spawnSync } from 'node:child_process'

export function sleep(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}

export async function pickFreePort(host = '127.0.0.1') {
  return new Promise((resolve, reject) => {
    const srv = net.createServer()
    srv.unref()
    srv.on('error', reject)
    srv.listen(0, host, () => {
      const addr = srv.address()
      const port = typeof addr === 'object' && addr ? addr.port : 0
      srv.close(err => {
        if (err) reject(err)
        else resolve(port)
      })
    })
  })
}

export function createIsolatedRunDirs({ prefix = 'edzet-demos', baseDir = '/tmp' } = {}) {
  const resolvedBase = fs.existsSync(baseDir) ? fs.realpathSync(baseDir) : path.resolve(baseDir)
  const stamp = `${process.pid}-${Date.now()}`
  const root = path.join(resolvedBase, `${prefix}-${stamp}`)
  const dataDir = path.join(root, 'data')
  const electronDir = path.join(root, 'electron')
  const initVaultDir = path.join(root, 'init-vault')
  const vaultDir = path.join(root, 'vault')
  const exportsDir = path.join(root, 'exports')
  for (const dir of [root, dataDir, electronDir, initVaultDir, vaultDir, exportsDir]) {
    fs.mkdirSync(dir, { recursive: true, mode: 0o700 })
  }
  return { root, dataDir, electronDir, initVaultDir, vaultDir, exportsDir }
}

export function buildIsolatedLaunchEnv(baseEnv, { dataDir, electronDir, vaultDir }) {
  const env = { ...baseEnv }
  // Critical: parent Electron/ACP processes may set ELECTRON_RUN_AS_NODE=1,
  // which breaks launching a real GUI Edzet.app instance.
  delete env.ELECTRON_RUN_AS_NODE
  env.EDZET_DATA_DIR = dataDir
  env.EDZET_USER_DATA = electronDir
  if (vaultDir) {
    env.EDZET_VAULT_DIR = vaultDir
  }
  return env
}

export function seedInitialWindowState(electronDir, windowConfig = { maximize: true }) {
  const statePath = path.join(electronDir, 'window-state.json')
  const maximize =
    windowConfig?.maximize !== false && !(Number.isFinite(windowConfig?.width) && Number.isFinite(windowConfig?.height))
  const state = maximize
    ? { width: 1920, height: 1080, maximized: true }
    : {
        width: Math.round(windowConfig.width),
        height: Math.round(windowConfig.height),
        maximized: false,
      }
  fs.mkdirSync(electronDir, { recursive: true })
  fs.writeFileSync(statePath, JSON.stringify(state, null, 2), 'utf8')
  return { statePath, state }
}

export async function getWindowGeometry(cdp) {
  return cdp.evaluate(() => ({
    availLeft: Math.round(Number(window.screen?.availLeft ?? 0)),
    availTop: Math.round(Number(window.screen?.availTop ?? 0)),
    availWidth: Math.round(Number(window.screen?.availWidth ?? window.screen?.width ?? 0)),
    availHeight: Math.round(Number(window.screen?.availHeight ?? window.screen?.height ?? 0)),
    outerWidth: Math.round(Number(window.outerWidth ?? 0)),
    outerHeight: Math.round(Number(window.outerHeight ?? 0)),
    innerWidth: Math.round(Number(window.innerWidth ?? 0)),
    innerHeight: Math.round(Number(window.innerHeight ?? 0)),
    screenX: Math.round(Number(window.screenX ?? 0)),
    screenY: Math.round(Number(window.screenY ?? 0)),
    devicePixelRatio: Number(window.devicePixelRatio ?? 1),
  }))
}

async function setWindowBoundsViaBrowserCdp({ cdp, port, targetId, bounds }) {
  const applyOnClient = async (client, tid) => {
    const info = await client.send('Browser.getWindowForTarget', tid ? { targetId: tid } : {}, 10000)
    if (!info || typeof info.windowId !== 'number') {
      throw new Error('Browser.getWindowForTarget returned no windowId')
    }
    await client.send('Browser.setWindowBounds', { windowId: info.windowId, bounds }, 10000)
    return info.windowId
  }

  // First try directly on the existing CDP connection.
  try {
    return await applyOnClient(cdp, targetId)
  } catch {
    // Fall back to the browser-level WebSocket endpoint from /json/version.
  }

  if (!port) {
    throw new Error('Browser CDP port unavailable for Browser.setWindowBounds')
  }
  const res = await fetch(`http://127.0.0.1:${port}/json/version`, { signal: AbortSignal.timeout(3000) })
  if (!res.ok) {
    throw new Error(`Failed to fetch /json/version (${res.status})`)
  }
  const meta = await res.json()
  if (!meta?.webSocketDebuggerUrl) {
    throw new Error('/json/version did not include webSocketDebuggerUrl')
  }
  const browserClient = new CDPClient(meta.webSocketDebuggerUrl)
  await browserClient.connect(8000)
  try {
    return await applyOnClient(browserClient, targetId)
  } finally {
    browserClient.close()
  }
}

export async function applyWindowBounds(
  cdp,
  windowConfig = { maximize: true },
  { port = cdp?.port, targetId = cdp?.targetId } = {},
) {
  let geo = await getWindowGeometry(cdp)
  const maximize =
    windowConfig?.maximize !== false && !(Number.isFinite(windowConfig?.width) && Number.isFinite(windowConfig?.height))

  const isMaximizedSatisfied = g =>
    g.availWidth > 0 &&
    g.availHeight > 0 &&
    g.outerWidth >= g.availWidth - 16 &&
    g.outerHeight >= g.availHeight - 40

  if (maximize) {
    if (!isMaximizedSatisfied(geo)) {
      const exactBounds = {
        left: geo.availLeft,
        top: geo.availTop,
        width: geo.availWidth,
        height: geo.availHeight,
        windowState: 'normal',
      }
      let cdpApplied = false
      try {
        await setWindowBoundsViaBrowserCdp({ cdp, port, targetId, bounds: exactBounds })
        cdpApplied = true
      } catch {
        // Fallback below.
      }
      await sleep(350)
      geo = await getWindowGeometry(cdp)

      if (!isMaximizedSatisfied(geo)) {
        try {
          await setWindowBoundsViaBrowserCdp({
            cdp,
            port,
            targetId,
            bounds: { windowState: 'maximized' },
          })
          cdpApplied = true
          await sleep(350)
          geo = await getWindowGeometry(cdp)
        } catch {
          // Fallback below.
        }
      }

      if (!isMaximizedSatisfied(geo) && !cdpApplied) {
        await cdp.evaluate(
          (l, t, w, h) => {
            window.moveTo(l, t)
            window.resizeTo(w, h)
          },
          [geo.availLeft, geo.availTop, geo.availWidth, geo.availHeight],
        )
        await sleep(350)
        geo = await getWindowGeometry(cdp)
      }
    }

    if (!isMaximizedSatisfied(geo)) {
      throw new Error(
        `Failed to maximize isolated Edzet window to full usable screen: got ${geo.outerWidth}x${geo.outerHeight}, expected >= ${geo.availWidth - 16}x${geo.availHeight - 40} (avail ${geo.availWidth}x${geo.availHeight})`,
      )
    }
    return { ...geo, mode: 'maximize' }
  }

  const targetW = Math.min(Math.round(windowConfig.width), Math.max(640, geo.availWidth || windowConfig.width))
  const targetH = Math.min(Math.round(windowConfig.height), Math.max(480, geo.availHeight || windowConfig.height))
  const left = geo.availLeft + Math.max(0, Math.round((geo.availWidth - targetW) / 2))
  const top = geo.availTop + Math.max(0, Math.round((geo.availHeight - targetH) / 2))

  const isExactSatisfied = g =>
    Math.abs(g.outerWidth - targetW) <= 32 && Math.abs(g.outerHeight - targetH) <= 64

  if (!isExactSatisfied(geo)) {
    let cdpApplied = false
    try {
      await setWindowBoundsViaBrowserCdp({
        cdp,
        port,
        targetId,
        bounds: { left, top, width: targetW, height: targetH, windowState: 'normal' },
      })
      cdpApplied = true
    } catch {
      // Fallback below.
    }
    await sleep(350)
    geo = await getWindowGeometry(cdp)

    if (!isExactSatisfied(geo) && !cdpApplied) {
      await cdp.evaluate(
        (l, t, w, h) => {
          window.moveTo(l, t)
          window.resizeTo(w, h)
        },
        [left, top, targetW, targetH],
      )
      await sleep(350)
      geo = await getWindowGeometry(cdp)
    }
  }

  return { ...geo, mode: `${targetW}x${targetH}` }
}

export function parseSingletonLockPid(symlinkTarget) {
  if (typeof symlinkTarget !== 'string' || !symlinkTarget.trim()) return null
  const match = /-(\d+)$/.exec(symlinkTarget.trim())
  if (!match) return null
  const pid = Number(match[1])
  return Number.isInteger(pid) && pid > 1 ? pid : null
}

export function readSingletonLockPid(electronDir) {
  const lockPath = path.join(electronDir, 'SingletonLock')
  try {
    const target = fs.readlinkSync(lockPath)
    return parseSingletonLockPid(target)
  } catch {
    return null
  }
}

export function findIsolatedPidByPort(port) {
  const needle = `--remote-debugging-port=${port}`
  const res = spawnSync('pgrep', ['-f', '--', needle], { encoding: 'utf8' })
  if (res.status !== 0 || !res.stdout) return null
  const pids = res.stdout
    .split(/\s+/)
    .map(s => Number(s.trim()))
    .filter(n => Number.isInteger(n) && n > 1 && n !== process.pid)
  return pids[0] ?? null
}

export function isPidAlive(pid) {
  if (!Number.isInteger(pid) || pid <= 1) return false
  try {
    process.kill(pid, 0)
    return true
  } catch (err) {
    return err?.code === 'EPERM'
  }
}

export const isProcessAlive = isPidAlive

export function activateProcessByPid(pid, { timeoutMs = 2500 } = {}) {
  if (!Number.isInteger(pid) || pid <= 1) return false
  try {
    const script = `tell application "System Events" to set frontmost of (first process whose unix id is ${pid}) to true`
    const res = spawnSync('osascript', ['-e', script], { encoding: 'utf8', timeout: timeoutMs })
    return res.status === 0
  } catch {
    return false
  }
}

export function isSafeTempDir(dirPath) {
  if (typeof dirPath !== 'string' || !dirPath) return false
  const normalized = path.resolve(dirPath)
  const base = path.basename(normalized)
  const parent = path.dirname(normalized)
  const allowedParents = new Set(['/tmp', '/private/tmp', path.resolve(os.tmpdir())])
  return allowedParents.has(parent) && /^edzet-demos-\d+-\d+$/.test(base)
}

export function buildOpenLaunchArgs({ appPath, dirs, port, background = true }) {
  const bootVaultDir = dirs.initVaultDir || dirs.vaultDir
  const args = []
  if (background) {
    // `-g` launches Edzet quietly behind the user's active window without stealing macOS focus.
    args.push('-g')
  }
  args.push(
    '-n',
    '-a',
    appPath,
    '--env',
    `EDZET_DATA_DIR=${dirs.dataDir}`,
    '--env',
    `EDZET_USER_DATA=${dirs.electronDir}`,
    '--env',
    `EDZET_VAULT_DIR=${bootVaultDir}`,
    '--args',
    `--remote-debugging-port=${port}`,
    // Keep 30fps GPU painting and requestAnimationFrame showcase scrolling unthrottled while occluded.
    '--disable-renderer-backgrounding',
    '--disable-backgrounding-occluded-windows',
  )
  return args
}

export class IsolatedEdzetInstance {
  constructor({
    appPath,
    dirs,
    port,
    keepTmp = false,
    background = true,
    initialWindow = { maximize: true },
    logger = console,
  }) {
    this.appPath = appPath
    this.dirs = dirs
    this.port = port
    this.keepTmp = keepTmp
    this.background = background !== false
    this.initialWindow = initialWindow
    this.logger = logger
    this.pid = null
    this.cdp = null
    this.cleanedUp = false
    this._signalHandlers = []
  }

  installSignalHandlers() {
    const handleSignal = sig => {
      this.logger.error(`\n[cleanup] Received ${sig}; stopping isolated Edzet instance...`)
      this.cleanupSync()
      process.exit(sig === 'SIGINT' ? 130 : 143)
    }
    const onSigInt = () => handleSignal('SIGINT')
    const onSigTerm = () => handleSignal('SIGTERM')
    const onExit = () => this.cleanupSync()
    process.on('SIGINT', onSigInt)
    process.on('SIGTERM', onSigTerm)
    process.on('exit', onExit)
    this._signalHandlers = [
      ['SIGINT', onSigInt],
      ['SIGTERM', onSigTerm],
      ['exit', onExit],
    ]
  }

  removeSignalHandlers() {
    for (const [ev, fn] of this._signalHandlers) {
      process.off(ev, fn)
    }
    this._signalHandlers = []
  }

  async launch({ readyTimeoutMs = 45000 } = {}) {
    if (!fs.existsSync(this.appPath)) {
      throw new Error(`Signed Edzet.app not found at ${this.appPath}`)
    }
    seedInitialWindowState(this.dirs.electronDir, this.initialWindow)
    const bootVaultDir = this.dirs.initVaultDir || this.dirs.vaultDir
    const env = buildIsolatedLaunchEnv(process.env, {
      dataDir: this.dirs.dataDir,
      electronDir: this.dirs.electronDir,
      vaultDir: bootVaultDir,
    })

    // Launch via macOS `open -g -n -a` so ScreenCaptureKit TCC attributes cleanly to Edzet.app
    // without stealing focus from the user's active window (unless `--focus` / `background: false`).
    const openArgs = buildOpenLaunchArgs({
      appPath: this.appPath,
      dirs: this.dirs,
      port: this.port,
      background: this.background,
    })
    const launchRes = spawnSync('open', openArgs, { env, encoding: 'utf8' })
    if (launchRes.status !== 0) {
      throw new Error(
        `Failed to launch ${this.appPath} via open: ${(launchRes.stderr || launchRes.stdout || '').trim()}`,
      )
    }

    const target = await this.waitForMainPageTarget(readyTimeoutMs)
    this.trackPid()
    if (!this.background && this.pid) {
      // Only activate foreground focus when explicitly requested via `--focus`.
      activateProcessByPid(this.pid)
    }
    this.cdp = new CDPClient(target.webSocketDebuggerUrl, {
      port: this.port,
      targetId: target.id,
    })
    await this.cdp.connect()
    await this.cdp.send('Runtime.enable')
    await this.cdp.send('Page.enable')
    return this.cdp
  }

  trackPid() {
    const fromLock = readSingletonLockPid(this.dirs.electronDir)
    if (fromLock && isPidAlive(fromLock)) {
      this.pid = fromLock
      return this.pid
    }
    const fromPort = findIsolatedPidByPort(this.port)
    if (fromPort && isPidAlive(fromPort)) {
      this.pid = fromPort
      return this.pid
    }
    return this.pid
  }

  async waitForMainPageTarget(timeoutMs = 45000) {
    const deadline = Date.now() + timeoutMs
    const url = `http://127.0.0.1:${this.port}/json/list`
    let lastErr = null

    while (Date.now() < deadline) {
      this.trackPid()
      try {
        const res = await fetch(url, { signal: AbortSignal.timeout(2000) })
        if (res.ok) {
          const targets = await res.json()
          const page = targets.find(
            t =>
              t.type === 'page' &&
              typeof t.webSocketDebuggerUrl === 'string' &&
              !String(t.url || '').includes('browserBubblesOverlay=1') &&
              !String(t.url || '').includes('#edzet-audience') &&
              /^https?:\/\/127\.0\.0\.1:\d+/.test(String(t.url || '')),
          )
          if (page) return page
        }
      } catch (err) {
        lastErr = err
      }
      await sleep(300)
    }
    throw new Error(
      `Timed out after ${timeoutMs}ms waiting for Edzet CDP page target on 127.0.0.1:${this.port}` +
        (lastErr ? ` (${lastErr.message})` : ''),
    )
  }

  async close() {
    if (this.cleanedUp) return
    this.cleanedUp = true
    this.removeSignalHandlers()

    if (this.cdp) {
      try {
        this.cdp.close()
      } catch {
        // Ignore close errors.
      }
      this.cdp = null
    }

    const pid = this.pid || this.trackPid()
    if (pid && isPidAlive(pid)) {
      try {
        process.kill(pid, 'SIGTERM')
      } catch {
        // Already exited.
      }
      const deadline = Date.now() + 8000
      while (Date.now() < deadline && isPidAlive(pid)) {
        await sleep(150)
      }
      if (isPidAlive(pid)) {
        try {
          process.kill(pid, 'SIGKILL')
        } catch {
          // Already exited.
        }
        const killDeadline = Date.now() + 3000
        while (Date.now() < killDeadline && isPidAlive(pid)) {
          await sleep(100)
        }
      }
    }

    // Never delete EDZET_USER_DATA while our tracked isolated PID is still alive.
    if (!this.keepTmp && isSafeTempDir(this.dirs.root)) {
      if (!pid || !isPidAlive(pid)) {
        fs.rmSync(this.dirs.root, { recursive: true, force: true })
      }
    }
  }

  cleanupSync() {
    if (this.cleanedUp) return
    this.cleanedUp = true
    this.removeSignalHandlers()

    if (this.cdp) {
      try {
        this.cdp.close()
      } catch {
        // Ignore.
      }
      this.cdp = null
    }

    const pid = this.pid || this.trackPid()
    if (pid && isPidAlive(pid)) {
      try {
        process.kill(pid, 'SIGTERM')
      } catch {
        // Ignore.
      }
      const start = Date.now()
      while (Date.now() - start < 2500 && isPidAlive(pid)) {
        spawnSync('sleep', ['0.1'])
      }
      if (isPidAlive(pid)) {
        try {
          process.kill(pid, 'SIGKILL')
        } catch {
          // Ignore.
        }
        const killStart = Date.now()
        while (Date.now() - killStart < 1000 && isPidAlive(pid)) {
          spawnSync('sleep', ['0.05'])
        }
      }
    }

    if (!this.keepTmp && isSafeTempDir(this.dirs.root)) {
      if (!pid || !isPidAlive(pid)) {
        try {
          fs.rmSync(this.dirs.root, { recursive: true, force: true })
        } catch {
          // Best-effort temp cleanup.
        }
      }
    }
  }
}

export class CDPClient {
  constructor(wsUrl, { port = null, targetId = null } = {}) {
    this.wsUrl = wsUrl
    this.port = port
    this.targetId = targetId
    this.ws = null
    this.nextId = 1
    this.pending = new Map()
    this.eventListeners = new Map()
  }

  async connect(timeoutMs = 15000) {
    return new Promise((resolve, reject) => {
      const ws = new WebSocket(this.wsUrl)
      this.ws = ws
      let settled = false
      const timer = setTimeout(() => {
        if (settled) return
        settled = true
        try {
          ws.close()
        } catch {
          // Ignore.
        }
        reject(new Error(`CDP WebSocket connect timed out (${this.wsUrl})`))
      }, timeoutMs)

      ws.addEventListener('open', () => {
        if (settled) return
        settled = true
        clearTimeout(timer)
        resolve()
      })

      ws.addEventListener('error', event => {
        if (!settled) {
          settled = true
          clearTimeout(timer)
          reject(new Error(`CDP WebSocket error: ${event?.message || 'connection failed'}`))
        }
      })

      ws.addEventListener('close', () => {
        const err = new Error('CDP WebSocket closed')
        for (const entry of this.pending.values()) {
          clearTimeout(entry.timer)
          entry.reject(err)
        }
        this.pending.clear()
      })

      ws.addEventListener('message', event => {
        let msg
        try {
          msg = JSON.parse(typeof event.data === 'string' ? event.data : String(event.data))
        } catch {
          return
        }
        if (msg.id && this.pending.has(msg.id)) {
          const entry = this.pending.get(msg.id)
          this.pending.delete(msg.id)
          clearTimeout(entry.timer)
          if (msg.error) {
            entry.reject(new Error(`CDP ${entry.method} error: ${msg.error.message || JSON.stringify(msg.error)}`))
          } else {
            entry.resolve(msg.result)
          }
        } else if (msg.method) {
          const handlers = this.eventListeners.get(msg.method)
          if (handlers) {
            for (const fn of [...handlers]) {
              try {
                fn(msg.params)
              } catch {
                // Ignore listener exceptions.
              }
            }
          }
        }
      })
    })
  }

  send(method, params = {}, timeoutMs = 60000) {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
      return Promise.reject(new Error(`CDP socket not open for ${method}`))
    }
    const id = this.nextId++
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        this.pending.delete(id)
        reject(new Error(`CDP ${method} timed out after ${timeoutMs}ms`))
      }, timeoutMs)
      this.pending.set(id, { method, resolve, reject, timer })
      this.ws.send(JSON.stringify({ id, method, params }))
    })
  }

  on(method, handler) {
    let set = this.eventListeners.get(method)
    if (!set) {
      set = new Set()
      this.eventListeners.set(method, set)
    }
    set.add(handler)
    return () => set.delete(handler)
  }

  async evaluate(fnOrExpression, args = [], { timeoutMs = 60000 } = {}) {
    const expression =
      typeof fnOrExpression === 'function'
        ? `(${fnOrExpression.toString()})(...${JSON.stringify(args)})`
        : String(fnOrExpression)

    const res = await this.send(
      'Runtime.evaluate',
      {
        expression,
        awaitPromise: true,
        returnByValue: true,
      },
      timeoutMs,
    )
    if (res?.exceptionDetails) {
      const desc =
        res.exceptionDetails.exception?.description ||
        res.exceptionDetails.text ||
        'Unknown renderer evaluation exception'
      throw new Error(`Renderer evaluation failed: ${desc}`)
    }
    return res?.result?.value
  }

  isOpen() {
    return Boolean(this.ws && this.ws.readyState === WebSocket.OPEN)
  }

  close() {
    if (this.ws) {
      try {
        this.ws.close()
      } catch {
        // Ignore.
      }
      this.ws = null
    }
  }
}
