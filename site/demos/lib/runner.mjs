import fs from 'node:fs'
import path from 'node:path'
import { activateProcessByPid, applyWindowBounds, isProcessAlive, sleep } from './cdp.mjs'
import {
  UI_FIELD_BOUNDS,
  extractKeyframesWithFfmpeg,
  formatBytes,
  formatShowcaseConfig,
  formatTimeoutMs,
  formatUiConfig,
  formatWindowConfig,
  normalizePrompts,
  probeVideo,
  readPngDimensions,
  resolveOutputPath,
  resolveShowcaseConfig,
  resolveTimeoutMs,
  resolveUiConfig,
  resolveWindowConfig,
  syncPosterDimensionsInFile,
} from './validate.mjs'

const ALWAYS_ENABLED_PLUGINS = ['recorder']

export async function rpcCall(cdp, service, method, args = [], timeoutMs = 90000) {
  return cdp.evaluate(
    async (svc, meth, params) => {
      const response = await fetch(`${window.location.origin}/edzet-rpc/call`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'X-Edzet-Window-Name': 'main',
        },
        body: JSON.stringify({ service: svc, method: meth, args: params }),
      })
      if (!response.ok) {
        let msg = `RPC ${svc}.${meth} failed (${response.status})`
        try {
          const body = await response.json()
          if (body?.message) msg = `${svc}.${meth}: ${body.message}`
        } catch {
          const txt = await response.text().catch(() => '')
          if (txt) msg = `${svc}.${meth}: ${txt}`
        }
        throw new Error(msg)
      }
      if (response.status === 204) return null
      const ct = response.headers.get('Content-Type') || ''
      if (ct.includes('application/json')) return await response.json()
      const text = await response.text()
      return text === '' ? null : text
    },
    [service, method, args],
    { timeoutMs },
  )
}

export async function installEventTap(cdp) {
  await cdp.evaluate(() => {
    if (window.__edzetDemoTap?.ws && window.__edzetDemoTap.ws.readyState <= 1) {
      return true
    }
    const wsOrigin = window.location.origin.replace(/^http/i, 'ws')
    const state = {
      ws: null,
      ready: false,
      seq: 0,
      events: [],
    }

    function connect() {
      const ws = new WebSocket(`${wsOrigin}/edzet-rpc/events`)
      state.ws = ws
      ws.addEventListener('open', () => {
        state.ready = true
      })
      ws.addEventListener('message', ev => {
        try {
          const frame = JSON.parse(String(ev.data))
          if (frame?.type === 'event' && frame.name) {
            state.events.push({
              seq: ++state.seq,
              at: Date.now(),
              name: frame.name,
              data: frame.data,
            })
            if (state.events.length > 4000) {
              state.events.splice(0, state.events.length - 2000)
            }
          }
        } catch {
          // Ignore non-JSON frames.
        }
      })
      ws.addEventListener('close', () => {
        state.ready = false
      })
    }

    connect()
    window.__edzetDemoTap = state
    return true
  })

  const deadline = Date.now() + 10000
  while (Date.now() < deadline) {
    const ready = await cdp.evaluate(() => Boolean(window.__edzetDemoTap?.ready))
    if (ready) return
    await sleep(100)
  }
  throw new Error('Timed out connecting event tap to /edzet-rpc/events')
}

export async function getEventCursor(cdp) {
  return cdp.evaluate(() => window.__edzetDemoTap?.seq ?? 0)
}

export async function readEventsSince(cdp, sinceSeq, names = null) {
  return cdp.evaluate(
    (seq, filterNames) => {
      const list = window.__edzetDemoTap?.events ?? []
      const allowed = Array.isArray(filterNames) ? new Set(filterNames) : null
      return list.filter(e => e.seq > seq && (!allowed || allowed.has(e.name)))
    },
    [sinceSeq, names],
  )
}

export async function waitForAppReady(cdp, timeoutMs = 45000) {
  const deadline = Date.now() + timeoutMs
  while (Date.now() < deadline) {
    const ok = await cdp.evaluate(() => {
      const hasRoot = Boolean(document.querySelector('.left-rail, #bottom-chat, .document-tree'))
      return document.readyState === 'complete' && hasRoot
    })
    if (ok) {
      await sleep(500)
      return
    }
    await sleep(250)
  }
  throw new Error(`Timed out after ${timeoutMs}ms waiting for Edzet UI shell to mount`)
}

export async function verifyRecorderPermissions(cdp) {
  await rpcCall(cdp, 'PluginService', 'SetPluginEnabled', ['recorder', true]).catch(() => {})
  await sleep(300)
  const perms = await rpcCall(cdp, 'RecorderService', 'CheckPermissions', [])
  if (!perms || perms.granted !== true) {
    const lines = [
      'Screen Recording permission is NOT granted to Edzet.app.',
      `  screenRecording : ${perms?.screenRecording ?? 'unknown'}`,
      `  needsRelaunch   : ${Boolean(perms?.needsRelaunch)}`,
      `  isAdHocSigned   : ${Boolean(perms?.isAdHocSigned)}`,
    ]
    if (perms?.hint) lines.push(`  hint            : ${perms.hint}`)
    if (perms?.nativeHint) lines.push(`  nativeHint      : ${perms.nativeHint}`)
    lines.push(
      'Action: Open System Settings -> Privacy & Security -> Screen & System Audio Recording, enable Edzet.app (toggle off/on after a fresh local build), then re-run this script.',
    )
    throw new Error(lines.join('\n'))
  }
  return perms
}

/**
 * Best-effort focus helper that NEVER aborts if another macOS window holds focus.
 * ScreenCaptureKit captures the isolated Edzet window cleanly regardless of focus,
 * and pure DOM InputEvent + .click() work reliably even when unfocused.
 */
export async function ensureWindowFocused(
  cdp,
  {
    pid = null,
    activatePid = activateProcessByPid,
    tryActivate = false,
    timeoutMs = 1500,
    sleepFn = sleep,
    logger = console,
  } = {},
) {
  let activated = false
  const checkFocused = async () =>
    cdp
      .evaluate(() => {
        if (!document.hasFocus()) {
          try {
            window.focus()
          } catch {
            // Ignore.
          }
        }
        return Boolean(document.hasFocus())
      })
      .catch(() => false)

  if (await checkFocused()) {
    return { focused: true, activated }
  }

  if (tryActivate && pid) {
    try {
      activated = Boolean(activatePid(pid))
    } catch {
      activated = false
    }
    if (activated) {
      await sleepFn(200)
      if (await checkFocused()) {
        return { focused: true, activated }
      }
    }
  }

  const deadline = Date.now() + Math.max(0, Number(timeoutMs) || 0)
  while (Date.now() < deadline) {
    if (await checkFocused()) {
      return { focused: true, activated }
    }
    await sleepFn(200)
  }

  logger?.log?.(
    '[focus] Isolated Edzet window is not frontmost; continuing anyway (ScreenCaptureKit + DOM input work cleanly while unfocused).',
  )
  return { focused: false, activated }
}

const ACCENT_PRESETS = {
  emerald: '#087450',
  green: '#087450',
  teal: '#0d9488',
  blue: '#2563eb',
  indigo: '#4f46e5',
  violet: '#7c3aed',
  amber: '#d97706',
  rose: '#e11d48',
  slate: '#475569',
}

export function normalizeAccentHex(accent) {
  const raw = String(accent ?? '').trim()
  if (/^#[0-9a-fA-F]{6}$/.test(raw)) return raw.toLowerCase()
  const mapped = ACCENT_PRESETS[raw.toLowerCase()]
  if (mapped) return mapped
  return '#087450'
}

export async function updateWorkspaceSettings(cdp, entries) {
  if (!Array.isArray(entries) || entries.length === 0) return []
  const current = (await rpcCall(cdp, 'WorkspaceService', 'GetSettings', [])) || []
  const versionByKey = new Map(current.map(item => [item.key, Number(item.version ?? 0)]))
  const payload = entries.map(({ key, value }) => ({
    key,
    value,
    version: versionByKey.get(key) ?? 0,
  }))
  return rpcCall(cdp, 'WorkspaceService', 'UpdateSettings', [payload])
}

export async function applyThemeAndAccent(cdp, { theme = 'light', accent = 'emerald' }) {
  const accentHex = normalizeAccentHex(accent)
  await updateWorkspaceSettings(cdp, [
    { key: 'theme', value: theme },
    { key: 'accentColor', value: accentHex },
  ])
  await cdp.evaluate(async nextTheme => {
    const source = nextTheme === 'dark' || nextTheme === 'light' || nextTheme === 'system' ? nextTheme : 'light'
    await window.__edzetElectron?.setThemeSource?.(source)
  }, [theme])
  await sleep(300)
}

export function buildAppearanceOverrides(existing, uiConfig) {
  const base = existing && typeof existing === 'object' && !Array.isArray(existing) ? { ...existing } : {}
  for (const spec of Object.values(UI_FIELD_BOUNDS)) {
    delete base[spec.key]
  }
  const resolved = resolveUiConfig(uiConfig, null)
  for (const [field, spec] of Object.entries(UI_FIELD_BOUNDS)) {
    if (resolved[field] === undefined) continue
    const clamped = Math.min(spec.max, Math.max(spec.min, resolved[field]))
    base[spec.key] = spec.integer ? Math.round(clamped) : clamped
  }
  return base
}

export async function applyUiAppearance(cdp, uiConfig) {
  const resolved = resolveUiConfig(uiConfig, null)
  const managedKeys = Object.values(UI_FIELD_BOUNDS).map(spec => spec.key)
  const desiredEntries = Object.entries(UI_FIELD_BOUNDS)
    .filter(([field]) => resolved[field] !== undefined)
    .map(([field, spec]) => {
      const clamped = Math.min(spec.max, Math.max(spec.min, resolved[field]))
      return [spec.key, spec.integer ? Math.round(clamped) : clamped]
    })

  return cdp.evaluate(
    (keysToClear, entries) => {
      const storageKey = 'edzet.appearance.v1'
      let current = {}
      try {
        const parsed = JSON.parse(localStorage.getItem(storageKey) || 'null')
        if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
          current = { ...parsed }
        }
      } catch {
        current = {}
      }
      for (const k of keysToClear) {
        delete current[k]
      }
      for (const [k, v] of entries) {
        current[k] = v
      }
      localStorage.setItem(storageKey, JSON.stringify(current))
      return current
    },
    [managedKeys, desiredEntries],
  )
}

export async function verifyUiAppearance(cdp, uiConfig) {
  const resolved = resolveUiConfig(uiConfig, null)
  const metrics = await cdp.evaluate(() => {
    const rootStyle = getComputedStyle(document.documentElement)
    const chatEl = document.querySelector('#bottom-chat')
    const chatRect = chatEl ? chatEl.getBoundingClientRect() : null
    const composerEl = document.querySelector('textarea[aria-label="Chat message"]')
    const composerFontSize = composerEl ? parseFloat(getComputedStyle(composerEl).fontSize) : null
    const fontSizeUiRaw = rootStyle.getPropertyValue('--font-size-ui').trim()
    const appearanceFontRaw = rootStyle.getPropertyValue('--appearance-ui-font-size').trim()
    const uiFontScaleRaw = rootStyle.getPropertyValue('--ui-font-scale').trim()
    const iconSizeRaw = rootStyle.getPropertyValue('--ui-icon-size').trim()
    const chatWidthVar = chatEl ? getComputedStyle(chatEl).getPropertyValue('--chat-width').trim() : ''
    let storedAppearance = null
    try {
      storedAppearance = JSON.parse(localStorage.getItem('edzet.appearance.v1') || 'null')
    } catch {
      storedAppearance = null
    }
    return {
      chatWidth: chatRect ? Number(chatRect.width.toFixed(1)) : null,
      chatWidthVar,
      fontSizeUi: fontSizeUiRaw ? parseFloat(fontSizeUiRaw) : null,
      appearanceFontSize: appearanceFontRaw ? parseFloat(appearanceFontRaw) : null,
      uiFontScale: uiFontScaleRaw ? parseFloat(uiFontScaleRaw) : null,
      composerFontSize: Number.isFinite(composerFontSize) ? Number(composerFontSize.toFixed(2)) : null,
      uiIconSize: iconSizeRaw ? parseFloat(iconSizeRaw) : null,
      storedAppearance,
    }
  })

  if (resolved.chatWidth !== undefined) {
    if (!Number.isFinite(metrics.chatWidth) || metrics.chatWidth <= 0) {
      throw new Error(`Expected visible #bottom-chat panel with width ~${resolved.chatWidth}px, got ${metrics.chatWidth}`)
    }
    // Account for viewport clamping on narrow screens, but fail if width didn't hydrate at all.
    if (Math.abs(metrics.chatWidth - resolved.chatWidth) > 8 && metrics.storedAppearance?.['chat-width'] !== resolved.chatWidth) {
      throw new Error(
        `Chat panel width mismatch: measured ${metrics.chatWidth}px, expected ${resolved.chatWidth}px (stored=${JSON.stringify(metrics.storedAppearance)})`,
      )
    }
  }
  if (resolved.uiFontSize !== undefined) {
    if (!Number.isFinite(metrics.fontSizeUi) || Math.abs(metrics.fontSizeUi - resolved.uiFontSize) > 0.15) {
      throw new Error(
        `UI font size mismatch: measured --font-size-ui=${metrics.fontSizeUi}px, expected ${resolved.uiFontSize}px`,
      )
    }
  }
  if (resolved.uiIconSize !== undefined) {
    if (!Number.isFinite(metrics.uiIconSize) || Math.abs(metrics.uiIconSize - resolved.uiIconSize) > 0.15) {
      throw new Error(
        `UI icon size mismatch: measured --ui-icon-size=${metrics.uiIconSize}px, expected ${resolved.uiIconSize}px`,
      )
    }
  }
  return metrics
}

export async function configurePlugins(cdp, pluginConfig) {
  const enable = new Set(ALWAYS_ENABLED_PLUGINS)
  const disable = new Set()

  if (Array.isArray(pluginConfig)) {
    for (const id of pluginConfig) enable.add(id)
  } else if (pluginConfig && typeof pluginConfig === 'object') {
    for (const id of pluginConfig.enable ?? []) enable.add(id)
    for (const id of pluginConfig.disable ?? []) {
      if (!ALWAYS_ENABLED_PLUGINS.includes(id)) disable.add(id)
    }
  }

  for (const id of disable) {
    await rpcCall(cdp, 'PluginService', 'SetPluginEnabled', [id, false]).catch(() => {})
  }
  for (const id of enable) {
    await rpcCall(cdp, 'PluginService', 'SetPluginEnabled', [id, true])
  }
  await sleep(500)
}

export async function setupScenarioProject(cdp, { vaultRoot, demo }) {
  const projectName = demo.setup?.project || demo.title.replace(/[^A-Za-z0-9 _-]+/g, '').trim() || demo.id
  const projectDir = path.join(vaultRoot, projectName)
  fs.mkdirSync(projectDir, { recursive: true })

  // Write seeded files directly into the isolated project folder before opening/refreshing.
  const seedFiles = demo.setup?.seedFiles ?? []
  for (const file of seedFiles) {
    const targetPath = path.resolve(projectDir, file.path)
    if (!targetPath.startsWith(projectDir + path.sep) && targetPath !== projectDir) {
      throw new Error(`Unsafe seed file path "${file.path}" escapes project directory`)
    }
    fs.mkdirSync(path.dirname(targetPath), { recursive: true })
    fs.writeFileSync(targetPath, file.content, 'utf8')
  }

  const opened = await rpcCall(cdp, 'WorkspaceService', 'OpenFolder', [projectDir])
  await rpcCall(cdp, 'WorkspaceService', 'RefreshVault', [])

  // Unregister/hide default edzet-documents and any previous demo project cards so sidebar stays clean.
  const cards = (await rpcCall(cdp, 'WorkspaceService', 'ListFolderCards', [])) || []
  const resolvedProjectDir = fs.realpathSync(projectDir)
  for (const card of cards) {
    if (!card?.path) continue
    let cardReal = card.path
    try {
      cardReal = fs.realpathSync(card.path)
    } catch {
      // Keep raw path when folder no longer exists.
    }
    if (cardReal !== resolvedProjectDir) {
      await rpcCall(cdp, 'WorkspaceService', 'RemoveFolderCard', [card.path]).catch(() => {})
    }
  }

  await sleep(400)

  const projectId = opened?.workspace?.id || opened?.Workspace?.id
  const docs = projectId
    ? (await rpcCall(cdp, 'WritingService', 'ListProjectDocuments', [projectId])) || []
    : []

  // Trust any seeded spreadsheet workbooks marked `trust: true`.
  for (const file of seedFiles) {
    if (!file.trust) continue
    const match = findDocumentBySeedPath(docs, file.path, seedFiles)
    if (match?.id) {
      await rpcCall(cdp, 'SpreadsheetService', 'SetWorkbookScriptTrust', [match.id, true])
    }
  }

  return { projectDir, projectId, docs }
}

export function extractFrontmatterTitle(content) {
  if (typeof content !== 'string') return null
  const fm = /^---\r?\n([\s\S]*?)\r?\n---/.exec(content)
  if (!fm) return null
  const titleMatch = /^title:\s*(.+?)\s*$/m.exec(fm[1])
  if (!titleMatch) return null
  return titleMatch[1].replace(/^["']|["']$/g, '').trim() || null
}

export function findDocumentBySeedPath(docs, targetPath, seedFiles = []) {
  if (!Array.isArray(docs) || !targetPath) return null
  const clean = targetPath.replace(/^\/+/, '').replace(/\\/g, '/')
  const base = path.basename(clean)
  const stem = base.replace(/\.(edzet|md|fuse|dives)$/i, '')
  const matchingSeed = Array.isArray(seedFiles)
    ? seedFiles.find(f => String(f?.path || '').replace(/^\/+/, '').replace(/\\/g, '/') === clean)
    : null
  const seedTitle = extractFrontmatterTitle(matchingSeed?.content)
  return (
    docs.find(d => d.path === clean || d.relPath === clean || d.filePath === clean) ||
    (seedTitle ? docs.find(d => (d.title || '').toLowerCase() === seedTitle.toLowerCase()) : null) ||
    docs.find(d => (d.title || '').toLowerCase() === stem.toLowerCase()) ||
    docs.find(d => (d.title || '').toLowerCase() === base.toLowerCase()) ||
    docs.find(d => String(d.title || '').toLowerCase().includes(stem.toLowerCase())) ||
    (docs.length === 1 && Array.isArray(seedFiles) && seedFiles.length === 1 ? docs[0] : null) ||
    null
  )
}

export async function openProjectFile(cdp, docs, filePath, seedFiles = []) {
  const doc = findDocumentBySeedPath(docs, filePath, seedFiles)
  const stem = path.basename(filePath).replace(/\.(edzet|md|fuse|dives)$/i, '')
  const titleHints = [doc?.title, stem].filter(Boolean)

  const deadline = Date.now() + 8000
  let lastAttempt = null
  while (Date.now() < deadline) {
    lastAttempt = await cdp.evaluate(
      async (docId, hints) => {
        // Ensure the left sidebar files view is visible.
        const filesBtn = document.getElementById('files-toggle')
        if (filesBtn && filesBtn.getAttribute('aria-pressed') !== 'true') {
          filesBtn.click()
          await new Promise(r => setTimeout(r, 250))
        }

        // Expand only collapsed project cards or folder rows — never trigger "+" or menu popovers.
        const collapsedFolders = document.querySelectorAll(
          '.document-tree .ft-item[data-folder][aria-expanded="false"], .document-tree .project-title[aria-expanded="false"]',
        )
        for (const btn of collapsedFolders) {
          btn.click()
        }
        if (collapsedFolders.length > 0) {
          await new Promise(r => setTimeout(r, 200))
        }

        if (docId) {
          const direct = document.querySelector(`.ft-item[data-document="${CSS.escape(docId)}"]`)
          if (direct) {
            direct.scrollIntoView({ block: 'nearest' })
            direct.click()
            return { ok: true, by: 'data-document', id: docId }
          }
        }

        const items = [...document.querySelectorAll('.ft-item[data-document], .ft-item')]
        for (const hint of hints) {
          const targetLower = String(hint || '').toLowerCase()
          if (!targetLower) continue
          const byTitle = items.find(el => {
            const text = (el.textContent || '').trim().toLowerCase()
            const title = (el.getAttribute('title') || '').toLowerCase()
            return text === targetLower || title.includes(targetLower)
          })
          if (byTitle) {
            byTitle.scrollIntoView({ block: 'nearest' })
            byTitle.click()
            return { ok: true, by: 'title', text: byTitle.textContent?.trim() }
          }
        }
        return {
          ok: false,
          count: items.length,
          visible: items.map(el => (el.textContent || '').trim()).filter(Boolean).slice(0, 12),
        }
      },
      [doc?.id || null, titleHints],
    )
    if (lastAttempt?.ok) break
    await sleep(300)
  }

  if (!lastAttempt?.ok) {
    throw new Error(
      `Could not open project file "${filePath}" in sidebar (visible items: ${lastAttempt?.count ?? 0}: ${JSON.stringify(lastAttempt?.visible || [])})`,
    )
  }
  await sleep(600)
  return doc
}

export async function ensureProjectVisibleInSidebar(cdp, projectName) {
  await cdp.evaluate(async targetProject => {
    const filesBtn = document.getElementById('files-toggle')
    if (filesBtn && filesBtn.getAttribute('aria-pressed') !== 'true') {
      filesBtn.click()
      await new Promise(r => setTimeout(r, 250))
    }

    const activeTitle = document.querySelector('.document-tree .project.active .project-title')
    if (activeTitle) {
      if (activeTitle.getAttribute('aria-expanded') === 'false') {
        activeTitle.click()
        await new Promise(r => setTimeout(r, 200))
      }
      return { ok: true, active: (activeTitle.querySelector('.project-name')?.textContent || '').trim() }
    }

    const targetLower = String(targetProject || '').trim().toLowerCase()
    const titles = [...document.querySelectorAll('.document-tree .project-title')]
    const match =
      (targetLower
        ? titles.find(el => (el.querySelector('.project-name')?.textContent || '').trim().toLowerCase() === targetLower)
        : null) || titles[0]
    if (match) {
      match.click()
      await new Promise(r => setTimeout(r, 300))
      if (match.getAttribute('aria-expanded') === 'false') {
        match.click()
        await new Promise(r => setTimeout(r, 200))
      }
      return { ok: true, selected: (match.querySelector('.project-name')?.textContent || '').trim() }
    }
    return { ok: false }
  }, [projectName || ''])
  await sleep(300)
}

export async function openDeclarativeView(cdp, viewName) {
  if (!viewName) return
  const result = await cdp.evaluate(async view => {
    const wait = ms => new Promise(r => setTimeout(r, ms))

    const clickVisible = selectors => {
      for (const sel of selectors) {
        const el = document.querySelector(sel)
        if (el && !el.disabled && el.offsetParent !== null) {
          el.click()
          return true
        }
      }
      return false
    }

    const clickByText = (selector, pattern) => {
      const rx = new RegExp(pattern, 'i')
      for (const el of document.querySelectorAll(selector)) {
        if (el.disabled || el.offsetParent === null) continue
        const label = (el.getAttribute('aria-label') || el.getAttribute('title') || el.textContent || '').trim()
        if (rx.test(label)) {
          el.click()
          return true
        }
      }
      return false
    }

    const ensureControlsOpen = async () => {
      if (document.querySelector('[data-controls-panel]')) return true
      const toggle = document.getElementById('controls-toggle')
      if (!toggle) return false
      toggle.click()
      await wait(250)
      return Boolean(document.querySelector('[data-controls-panel]'))
    }

    const ensureSettingsSection = async tabLabel => {
      if (!document.querySelector('.settings-view')) {
        await ensureControlsOpen()
        const settingsBtn = document.getElementById('settings-toggle')
        if (!settingsBtn) return false
        settingsBtn.click()
        await wait(450)
      }
      const tab = [...document.querySelectorAll('.settings-view [role="tab"]')].find(el =>
        new RegExp(`^${tabLabel}$`, 'i').test((el.getAttribute('aria-label') || el.textContent || '').trim()),
      )
      if (tab) {
        tab.click()
        await wait(350)
        return true
      }
      return Boolean(document.querySelector('.settings-view'))
    }

    switch (view) {
      case 'html-design': {
        if (document.querySelector('section.designer:not([hidden])')) return true
        if (clickByText('header.masthead button.plugin-button, header.masthead button', '^(HTML|HTML Design)$')) return true
        // Expand workspace tools rail if collapsed, then click the HTML Design view button.
        clickByText('header.masthead button.rail-toggle[aria-expanded="false"], button', 'Expand workspace tools')
        await wait(250)
        return clickByText('header.masthead button.plugin-button, header.masthead button, button', '^(HTML|HTML Design)$')
      }
      case 'citations': {
        if (document.querySelector('.citations-panel')) return true
        if (clickVisible(['[data-panel="citations"]', 'button[aria-label*="Citations"]'])) return true
        await ensureControlsOpen()
        return clickByText('[data-controls-panel] button', 'Citations')
      }
      case 'browser': {
        if (document.querySelector('.browser-side-pane, [aria-label="Browser workspace"], [aria-label="Browser side pane"]')) {
          return true
        }
        if (clickVisible(['#browser-pane-toggle'])) return true
        await ensureControlsOpen()
        return clickByText('[data-controls-panel] button', '^Browser$')
      }
      case 'browser-extensions': {
        if (!document.querySelector('[aria-label="Browser workspace"], [aria-label="Browser side pane"]')) {
          if (!clickVisible(['#browser-pane-toggle'])) {
            await ensureControlsOpen()
            clickByText('[data-controls-panel] button', '^Browser$')
          }
          await wait(500)
        }
        if (document.querySelector('[aria-label="Browser extensions"]')) return true
        return clickVisible(['[data-browser-tool="extensions"]', 'button[aria-label="Extensions"]'])
      }
      case 'appearance': {
        return ensureSettingsSection('Appearance')
      }
      case 'plugins': {
        if (document.querySelector('.plugins-view, [aria-label="Close Plugins"]')) return true
        await ensureControlsOpen()
        return clickVisible(['#plugins-toggle'])
      }
      case 'mcp': {
        if (document.querySelector('[aria-label="MCP connection status"]')) return true
        await ensureControlsOpen()
        return clickVisible(['#mcp-toggle'])
      }
      case 'skills': {
        return ensureSettingsSection('Skills')
      }
      case 'recorder': {
        if (clickVisible(['[data-panel*="recorder"]', 'button[aria-label*="Recorder"]'])) return true
        await ensureControlsOpen()
        return clickByText('[data-controls-panel] button', 'Recorder')
      }
      case 'voice-usage': {
        if (clickVisible(['#usage-rail-toggle', '[data-panel="usage"]'])) return true
        await ensureControlsOpen()
        return clickVisible(['#usage-toggle'])
      }
      case 'dhivehi-dictionary': {
        if (clickVisible(['button[aria-label*="Dictionary"]', '[data-panel*="dhivehi"]'])) return true
        await ensureControlsOpen()
        return clickByText('[data-controls-panel] button', 'Dictionary')
      }
      case 'panels': {
        if (clickByText('button', 'Panel layout|Docking|Layout options')) return true
        await ensureControlsOpen()
        return true
      }
      default:
        return false
    }
  }, [viewName])

  if (!result) {
    throw new Error(`Could not open declarative view "${viewName}" in UI`)
  }
  await sleep(600)
}

export async function preconfigureChatThreadAndModel(cdp, { projectId, harness, model, subagentsEnabled = true }) {
  // Set default harness at workspace settings level.
  if (harness) {
    await updateWorkspaceSettings(cdp, [{ key: 'defaultHarness', value: harness }]).catch(() => {})
  }

  // Persist provider + model preference in localStorage so ModelPicker hydrates directly with it on reload.
  if (harness) {
    await cdp.evaluate(
      (h, m) => {
        try {
          const key = 'edzet.ai-defaults.v1'
          const cur = JSON.parse(localStorage.getItem(key) || 'null') || {}
          const next = {
            ...cur,
            provider: h,
            models: { ...(cur.models || {}), ...(m ? { [h]: m } : {}) },
          }
          localStorage.setItem(key, JSON.stringify(next))
        } catch {
          // Ignore localStorage restrictions.
        }
      },
      [harness, model || ''],
    )
  }

  // Ensure the active project chat thread has the requested harness/model.
  if (projectId) {
    const page = await rpcCall(cdp, 'ChatService', 'ListThreads', [{ projectId, limit: 10 }]).catch(() => null)
    const threads = page?.threads || page?.items || []
    let activeThread = threads[0]
    if (!activeThread) {
      activeThread = await rpcCall(cdp, 'ChatService', 'CreateThread', [
        {
          projectId,
          harness: harness || '',
          model: model || '',
          subagentsEnabled,
        },
      ]).catch(() => null)
    }
    if (activeThread?.id) {
      const settings = { subagentsEnabled }
      if (harness) settings.harness = harness
      if (model) settings.model = model
      await rpcCall(cdp, 'ChatService', 'UpdateSettings', [activeThread.id, settings]).catch(() => {})
      return activeThread.id
    }
  }
  return null
}

export async function ensureChatReadyAndConfigured(cdp, { projectId, harness, model, subagentsEnabled = true }) {
  // Make sure Chat sidebar is open and composer textarea is mounted.
  await cdp.evaluate(async () => {
    const ta = document.querySelector('textarea[aria-label="Chat message"]')
    if (!ta || ta.offsetParent === null) {
      const chatToggle = document.getElementById('chat-toggle')
      if (chatToggle) chatToggle.click()
      await new Promise(r => setTimeout(r, 350))
    }
  })

  const threadId = await preconfigureChatThreadAndModel(cdp, { projectId, harness, model, subagentsEnabled })

  const deadline = Date.now() + 10000
  while (Date.now() < deadline) {
    const ready = await cdp.evaluate(() => {
      const ta = document.querySelector('textarea[aria-label="Chat message"]')
      return Boolean(ta && ta.offsetParent !== null && !ta.disabled)
    })
    if (ready) return threadId
    await sleep(200)
  }
  throw new Error('Chat composer textarea[aria-label="Chat message"] did not become ready')
}

/**
 * Splits prompt text into code-point-safe chunks for Node-driven DOM typing,
 * keeping '\n' as its own chunk so insertLineBreak events fire cleanly.
 */
export function chunkPromptText(text, chunkSize = 2) {
  const size = Math.max(1, Math.round(Number(chunkSize) || 1))
  const chars = Array.from(String(text ?? ''))
  const chunks = []
  let buf = ''
  let bufCount = 0

  for (const ch of chars) {
    if (ch === '\n') {
      if (buf) {
        chunks.push(buf)
        buf = ''
        bufCount = 0
      }
      chunks.push('\n')
      continue
    }
    buf += ch
    bufCount += 1
    if (bufCount >= size) {
      chunks.push(buf)
      buf = ''
      bufCount = 0
    }
  }
  if (buf) chunks.push(buf)
  return chunks
}

/**
 * 100% Dictation-Free Smooth Typing via Pure DOM InputEvent, paced in Node.js.
 * Zero Cocoa/HIToolbox key events are sent, and ZERO setTimeout loops run inside
 * the renderer (preventing Chromium background-tab 1000ms timer throttling when
 * another window holds focus), while still triggering Svelte's reactive binding
 * and Edzet's recorder telemetry (typing_start / typing_end).
 */
export async function typePromptViaDomInput(
  cdp,
  text,
  { delayMs = 20, chunkSize = 2, sleepFn = sleep } = {},
) {
  const promptText = String(text ?? '')
  const init = await cdp.evaluate(
    () => {
      const ta = document.querySelector('textarea[aria-label="Chat message"]')
      if (!ta) return { ok: false, reason: 'missing textarea[aria-label="Chat message"]' }
      const descriptor = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')
      if (!descriptor?.set) return { ok: false, reason: 'missing HTMLTextAreaElement value setter' }
      ta.focus()
      if (ta.value !== '') {
        descriptor.set.call(ta, '')
        ta.dispatchEvent(new InputEvent('input', { bubbles: true, inputType: 'deleteContentBackward', data: null }))
      }
      return { ok: true, length: ta.value.length }
    },
    [],
    { timeoutMs: 10000 },
  )

  if (!init?.ok) {
    throw new Error(`Failed to type prompt via DOM InputEvent: ${init?.reason || 'unknown error'}`)
  }

  const chunks = chunkPromptText(promptText, chunkSize)
  let lastLen = 0
  for (let i = 0; i < chunks.length; i++) {
    const chunk = chunks[i]
    const res = await cdp.evaluate(
      piece => {
        const ta = document.querySelector('textarea[aria-label="Chat message"]')
        if (!ta) return { ok: false, reason: 'missing textarea[aria-label="Chat message"]' }
        const descriptor = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')
        if (!descriptor?.set) return { ok: false, reason: 'missing HTMLTextAreaElement value setter' }
        const isBreak = piece === '\n'
        descriptor.set.call(ta, ta.value + piece)
        ta.dispatchEvent(
          new InputEvent('input', {
            bubbles: true,
            inputType: isBreak ? 'insertLineBreak' : 'insertText',
            data: isBreak ? null : piece,
          }),
        )
        ta.scrollTop = ta.scrollHeight
        return { ok: true, length: ta.value.length }
      },
      [chunk],
      { timeoutMs: 10000 },
    )
    if (!res?.ok) {
      throw new Error(`Failed to type prompt via DOM InputEvent: ${res?.reason || 'unknown error'}`)
    }
    lastLen = res.length
    if (delayMs > 0 && i < chunks.length - 1) {
      await sleepFn(delayMs * Array.from(chunk).length)
    }
  }

  return { ok: true, length: lastLen, chunks: chunks.length }
}

export async function clickSendButton(cdp) {
  const res = await cdp.evaluate(() => {
    const selectors = [
      'button[aria-label="Send"]',
      '.send-btn',
      'button.send[type="submit"]',
      '#bottom-chat button[type="submit"]',
    ]
    for (const sel of selectors) {
      const btn = document.querySelector(sel)
      if (btn && !btn.disabled) {
        btn.click()
        return { ok: true, selector: sel }
      }
    }
    return { ok: false }
  })
  if (!res?.ok) {
    throw new Error('Could not find enabled Send button in chat composer')
  }
}

export function isTerminalAiRunEvent(data) {
  if (!data || typeof data !== 'object') return false
  const kind = String(data.kind || '').toLowerCase()
  const status = String(data.status || '').toLowerCase()
  if (['done', 'completed', 'failed', 'cancelled', 'error'].includes(kind)) {
    return true
  }
  if (kind === 'status' && ['done', 'completed', 'failed', 'cancelled', 'error'].includes(status)) {
    return true
  }
  return false
}

export function isSubagentActiveStatus(status) {
  const s = String(status || '').toLowerCase()
  return s === 'queued' || s === 'running' || s === 'pending' || s === 'starting'
}

export function formatElapsedClock(ms) {
  const totalSec = Math.max(0, Math.floor((Number(ms) || 0) / 1000))
  const mins = Math.floor(totalSec / 60)
  const secs = totalSec % 60
  return `${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}`
}

function countProjectFiles(projectDir) {
  if (!projectDir || !fs.existsSync(projectDir)) return 0
  let count = 0
  const walk = dir => {
    let entries
    try {
      entries = fs.readdirSync(dir, { withFileTypes: true })
    } catch {
      return
    }
    for (const entry of entries) {
      if (entry.name.startsWith('.')) continue
      if (entry.isDirectory()) {
        walk(path.join(dir, entry.name))
      } else if (entry.isFile()) {
        count += 1
      }
    }
  }
  walk(projectDir)
  return count
}

export async function waitForAiRunCompletion(
  cdp,
  {
    sinceSeq,
    timeoutMs = 0,
    demoId = '',
    threadId = null,
    pid = null,
    isAliveFn = isProcessAlive,
    projectDir = null,
    quietSettleMs = 2500,
    heartbeatIntervalMs = 8000,
    pollIntervalMs = 250,
    sleepFn = sleep,
    logger = console,
  },
) {
  const startAt = Date.now()
  const hasDeadline = Number.isFinite(Number(timeoutMs)) && Number(timeoutMs) > 0
  const deadline = hasDeadline ? startAt + Number(timeoutMs) : Infinity
  let cursor = sinceSeq
  let activeParentRunId = null
  let terminalEvent = null
  let seenCount = 0
  let toolCallCount = 0
  let lastLoggedState = ''
  const recentKinds = []
  const seenToolCalls = new Set()

  // Track sub-agents and parent wake continuations cleanly so multi-subagent runs
  // never stop early when the initial parent turn pauses to await children.
  const subagents = new Map()
  const subagentRunIds = new Set()
  const lastLoggedByRun = new Map()
  let wakeCount = 0
  let hadSubagentsSinceLastParentRun = false
  let waitingForWakeSince = null
  let loggedWaitingOnSubagents = false
  let lastSubagentPollAt = 0
  let lastHeartbeatAt = startAt
  let lastNonTerminalEventAt = startAt
  let quietSince = null
  let completed = false

  const assertInstanceHealthy = () => {
    if (pid && !isAliveFn(pid)) {
      throw new Error(
        `Isolated Edzet.app process (PID ${pid}) exited unexpectedly during AI run (${formatElapsedClock(Date.now() - startAt)} elapsed)`,
      )
    }
    if (typeof cdp?.isOpen === 'function' && !cdp.isOpen()) {
      throw new Error(
        `CDP WebSocket closed unexpectedly during AI run (${formatElapsedClock(Date.now() - startAt)} elapsed; isolated Edzet.app may have crashed)`,
      )
    }
  }

  const syncSubagentsFromRpc = async () => {
    if (!threadId) return
    const list = await rpcCall(cdp, 'ChatService', 'ListSubagents', [threadId]).catch(() => null)
    if (!Array.isArray(list)) return
    for (const sub of list) {
      if (!sub?.taskId) continue
      const prev = subagents.get(sub.taskId)
      const childRunId = sub.childRunId || sub.runId || prev?.childRunId || ''
      if (childRunId) subagentRunIds.add(childRunId)
      const nextStatus = sub.status || prev?.status || ''
      if (isSubagentActiveStatus(nextStatus)) {
        hadSubagentsSinceLastParentRun = true
      }
      subagents.set(sub.taskId, {
        taskId: sub.taskId,
        role: sub.role || prev?.role || '',
        title: sub.title || prev?.title || '',
        status: nextStatus,
        childRunId,
        childThreadId: sub.childThreadId || prev?.childThreadId || '',
      })
      if (prev && prev.status !== nextStatus) {
        const elapsed = ((Date.now() - startAt) / 1000).toFixed(1)
        logger.log(
          `[${demoId || 'ai'}] +${elapsed}s subagent ${sub.taskId} (${sub.role || prev.role || 'general'}${sub.title || prev.title ? `: ${sub.title || prev.title}` : ''}) -> ${nextStatus}`,
        )
      }
    }
  }

  const inspectDomRunState = async () => {
    return cdp
      .evaluate(() => {
        const stopBtn = document.querySelector('#bottom-chat button[aria-label="Stop"]')
        const hasStop = Boolean(stopBtn && stopBtn.offsetParent !== null)
        const branches = [...document.querySelectorAll('#bottom-chat .agents .branch')]
        let domRunningSubagents = 0
        for (const branch of branches) {
          if (branch.querySelector('.cancel-task, .status.live')) {
            domRunningSubagents += 1
          }
        }
        // Also check collapsed grouped agent headers if branches are hidden.
        if (domRunningSubagents === 0) {
          const liveHeadStatuses = document.querySelectorAll('#bottom-chat .agents-head .status.live')
          for (const el of liveHeadStatuses) {
            const parsed = Number.parseInt((el.textContent || '').trim(), 10)
            domRunningSubagents += Number.isFinite(parsed) && parsed > 0 ? parsed : 1
          }
        }
        const wakeBadges = document.querySelectorAll('#bottom-chat .woke').length
        return { hasStop, domRunningSubagents, wakeBadges }
      })
      .catch(() => ({ hasStop: false, domRunningSubagents: 0, wakeBadges: 0 }))
  }

  const countLiveSubagents = () => {
    let live = 0
    for (const sub of subagents.values()) {
      if (isSubagentActiveStatus(sub.status)) live += 1
    }
    return live
  }

  const recordToolActivity = (runId, data, kind, toolName) => {
    const isToolKind = kind === 'mcp' || kind.includes('tool') || Boolean(toolName)
    if (!isToolKind) return
    const callId = data.toolCallId || data.callId || data.id
    if (callId) {
      const key = `${runId}:${callId}`
      if (!seenToolCalls.has(key)) {
        seenToolCalls.add(key)
        toolCallCount += 1
      }
    } else {
      toolCallCount += 1
    }
  }

  while (Date.now() < deadline) {
    assertInstanceHealthy()

    if (threadId && Date.now() - lastSubagentPollAt >= 2000) {
      lastSubagentPollAt = Date.now()
      await syncSubagentsFromRpc()
    }

    const events = await readEventsSince(cdp, cursor, ['ai:run', 'chat:subagent', 'chat:changed'])
    let sawNonTerminalThisTick = false

    for (const ev of events) {
      cursor = Math.max(cursor, ev.seq)
      const data = Array.isArray(ev.data) ? ev.data[0] : ev.data
      if (!data || typeof data !== 'object') continue

      if (ev.name === 'chat:subagent') {
        const taskId = String(data.taskId || '')
        if (!taskId) continue
        if (threadId && data.parentThreadId && data.parentThreadId !== threadId) continue
        const prev = subagents.get(taskId)
        const status = String(data.status || '')
        const childRunId = String(data.childRunId || data.runId || prev?.childRunId || '')
        if (childRunId) subagentRunIds.add(childRunId)
        subagents.set(taskId, {
          taskId,
          role: data.role || prev?.role || '',
          title: data.title || prev?.title || '',
          status,
          childRunId,
          childThreadId: data.childThreadId || prev?.childThreadId || '',
        })
        hadSubagentsSinceLastParentRun = true
        if (isSubagentActiveStatus(status)) {
          sawNonTerminalThisTick = true
          lastNonTerminalEventAt = Date.now()
          quietSince = null
        }
        if (prev?.status !== status) {
          const elapsed = ((Date.now() - startAt) / 1000).toFixed(1)
          logger.log(
            `[${demoId || 'ai'}] +${elapsed}s subagent ${taskId} (${data.role || 'general'}${data.title ? `: ${data.title}` : ''}) -> ${status}${childRunId ? ` [run=${childRunId.slice(0, 8)}]` : ''}`,
          )
        }
        continue
      }

      if (ev.name === 'chat:changed') {
        if (threadId && data.threadId && data.threadId !== threadId) continue
        if (data.operation === 'wake' && data.runId) {
          wakeCount += 1
          activeParentRunId = data.runId
          terminalEvent = null
          hadSubagentsSinceLastParentRun = false
          waitingForWakeSince = null
          loggedWaitingOnSubagents = false
          quietSince = null
          sawNonTerminalThisTick = true
          lastNonTerminalEventAt = Date.now()
          const elapsed = ((Date.now() - startAt) / 1000).toFixed(1)
          logger.log(`[${demoId || 'ai'}] +${elapsed}s parent woke after sub-agents (wake #${wakeCount}, runId=${data.runId})`)
        } else if (data.operation === 'messages' && data.runId && !activeParentRunId && !subagentRunIds.has(data.runId)) {
          activeParentRunId = data.runId
        }
        continue
      }

      // ev.name === 'ai:run'
      seenCount += 1
      const runId = String(data.runId || '')
      let isSubRun = Boolean(runId && subagentRunIds.has(runId))
      if (!isSubRun && runId && activeParentRunId && runId !== activeParentRunId && subagents.size > 0) {
        await syncSubagentsFromRpc()
        isSubRun = subagentRunIds.has(runId)
      }

      const kind = String(data.kind || '')
      const status = String(data.status || '')
      const toolName = String(data.toolName || '')
      const stateKey = toolName ? `${kind}:${toolName}` : status ? `${kind}:${status}` : kind
      const isTerminal = isTerminalAiRunEvent(data)

      recordToolActivity(runId, data, kind, toolName)

      if (!isTerminal) {
        sawNonTerminalThisTick = true
        lastNonTerminalEventAt = Date.now()
        quietSince = null
      }

      if (isSubRun) {
        const prevSubState = lastLoggedByRun.get(runId)
        if (
          stateKey !== prevSubState &&
          (kind === 'status' || kind === 'mcp' || kind.includes('tool') || kind === 'done' || kind === 'error' || kind === 'failed')
        ) {
          lastLoggedByRun.set(runId, stateKey)
          const elapsed = ((Date.now() - startAt) / 1000).toFixed(1)
          logger.log(`[${demoId || 'ai'}] +${elapsed}s sub-run (${runId.slice(0, 8)}) -> ${stateKey}`)
        }
        continue
      }

      recentKinds.push(stateKey)
      if (recentKinds.length > 12) recentKinds.shift()

      if (runId && !activeParentRunId) {
        activeParentRunId = runId
      }

      // Treat a new non-subagent run as a parent continuation / After-sub-agents wake turn.
      if (runId && terminalEvent && runId !== activeParentRunId && countLiveSubagents() === 0 && !isTerminal) {
        wakeCount += 1
        activeParentRunId = runId
        terminalEvent = null
        hadSubagentsSinceLastParentRun = false
        waitingForWakeSince = null
        loggedWaitingOnSubagents = false
        quietSince = null
        const elapsed = ((Date.now() - startAt) / 1000).toFixed(1)
        logger.log(`[${demoId || 'ai'}] +${elapsed}s detected parent continuation run (runId=${runId})`)
      }

      if (
        stateKey !== lastLoggedState &&
        (kind === 'status' || kind === 'mcp' || kind.includes('tool') || kind === 'done' || kind === 'error' || kind === 'failed' || seenCount === 1)
      ) {
        lastLoggedState = stateKey
        const elapsed = ((Date.now() - startAt) / 1000).toFixed(1)
        logger.log(`[${demoId || 'ai'}] +${elapsed}s ai:run (${activeParentRunId || '?'}) -> ${stateKey}${data.harness ? ` [${data.harness}]` : ''}`)
      }

      if (isTerminal) {
        if (!activeParentRunId || !runId || runId === activeParentRunId) {
          terminalEvent = data
        }
      }
    }

    const now = Date.now()
    if (heartbeatIntervalMs > 0 && now - lastHeartbeatAt >= heartbeatIntervalMs) {
      lastHeartbeatAt = now
      const liveSubs = countLiveSubagents()
      const filesCount = countProjectFiles(projectDir)
      const phaseLabel =
        waitingForWakeSince !== null
          ? 'Working (awaiting synthesis)'
          : wakeCount > 0 && !terminalEvent
            ? 'Working (synthesizing)'
            : 'Working'
      logger.log(
        `[${formatElapsedClock(now - startAt)}] ${phaseLabel}... sub-agents: ${liveSubs} running · tools: ${toolCallCount} · files: ${filesCount}`,
      )
    }

    if (terminalEvent) {
      const finalStatus = String(terminalEvent.status || terminalEvent.kind || '').toLowerCase()
      if (['failed', 'error', 'cancelled'].includes(finalStatus)) {
        completed = true
        break
      }

      if (Date.now() - lastSubagentPollAt >= 500) {
        lastSubagentPollAt = Date.now()
        await syncSubagentsFromRpc()
      }

      const domState = await inspectDomRunState()
      const liveSubCount = Math.max(countLiveSubagents(), domState.domRunningSubagents)

      if (liveSubCount > 0) {
        hadSubagentsSinceLastParentRun = true
        waitingForWakeSince = null
        quietSince = null
        if (!loggedWaitingOnSubagents) {
          loggedWaitingOnSubagents = true
          const elapsed = ((Date.now() - startAt) / 1000).toFixed(1)
          logger.log(`[${demoId || 'ai'}] +${elapsed}s parent turn paused; waiting for ${liveSubCount} active sub-agent(s) and parent wake...`)
        }
        await sleepFn(Math.max(50, pollIntervalMs))
        continue
      }

      // If Stop button is visible while waiting on wake/synthesis, the follow-up turn is running!
      if (domState.hasStop) {
        quietSince = null
        if (waitingForWakeSince !== null) {
          // A wake/synthesis turn is visibly active in the composer.
          terminalEvent = null
          hadSubagentsSinceLastParentRun = false
          waitingForWakeSince = null
          loggedWaitingOnSubagents = false
        }
        await sleepFn(pollIntervalMs)
        continue
      }

      // If sub-agents ran during this turn, give the backend a short grace window to fire `a.wake`.
      if (hadSubagentsSinceLastParentRun) {
        quietSince = null
        if (waitingForWakeSince === null) {
          waitingForWakeSince = Date.now()
          const elapsed = ((Date.now() - startAt) / 1000).toFixed(1)
          logger.log(`[${demoId || 'ai'}] +${elapsed}s all ${subagents.size} sub-agent(s) settled; checking for parent wake...`)
        }
        if (Date.now() - waitingForWakeSince < 4500) {
          await sleepFn(pollIntervalMs)
          continue
        }
        hadSubagentsSinceLastParentRun = false
        waitingForWakeSince = null
      }

      if (sawNonTerminalThisTick) {
        quietSince = null
        await sleepFn(pollIntervalMs)
        continue
      }

      // Require a clean quiet settle window (default 2500ms) with no Stop button,
      // 0 running sub-agents (RPC + DOM), and no new non-terminal ai:run events.
      if (quietSince === null) {
        quietSince = Date.now()
      }
      if (Date.now() - quietSince < quietSettleMs || Date.now() - lastNonTerminalEventAt < quietSettleMs) {
        await sleepFn(pollIntervalMs)
        continue
      }

      completed = true
      break
    }

    // If no ai:run event has arrived after 6s, check if the composer displayed an inline error.
    if (seenCount === 0 && Date.now() - startAt > 6000) {
      const uiDiag = await cdp
        .evaluate(() => {
          const err = document.querySelector('#bottom-chat .error[role="alert"], .composer .error[role="alert"]')
          const stopBtn = document.querySelector('#bottom-chat button[aria-label="Stop"]')
          const sendBtn = document.querySelector('button[aria-label="Send"]')
          const ta = document.querySelector('textarea[aria-label="Chat message"]')
          return {
            errorText: err ? (err.textContent || '').trim() : '',
            hasStop: Boolean(stopBtn && stopBtn.offsetParent !== null),
            sendDisabled: sendBtn ? Boolean(sendBtn.disabled) : null,
            taLen: ta ? ta.value.length : -1,
          }
        })
        .catch(() => null)
      if (uiDiag?.errorText) {
        throw new Error(`Chat composer reported error before AI run started: ${uiDiag.errorText}`)
      }
    }
    await sleepFn(pollIntervalMs)
  }

  if (!completed || !terminalEvent) {
    const diag = await cdp.evaluate(() => {
      const err = document.querySelector('#bottom-chat .error[role="alert"], .composer .error[role="alert"]')
      const stopBtn = document.querySelector('#bottom-chat button[aria-label="Stop"]')
      const modelSlot = document.querySelector('.model-slot')
      const ta = document.querySelector('textarea[aria-label="Chat message"]')
      return {
        errorText: err ? (err.textContent || '').trim() : '',
        hasStop: Boolean(stopBtn && stopBtn.offsetParent !== null),
        modelLabel: modelSlot ? (modelSlot.textContent || '').trim().replace(/\s+/g, ' ') : '',
        taLen: ta ? ta.value.length : -1,
        tapReady: Boolean(window.__edzetDemoTap?.ready),
        tapSeq: window.__edzetDemoTap?.seq ?? 0,
      }
    }).catch(() => ({}))
    const subStates = [...subagents.values()].map(s => `${s.role || 'general'}:${s.title || s.taskId}=${s.status}`)
    throw new Error(
      `Timed out after ${timeoutMs}ms waiting for AI run & sub-agents to finish (seenRunId=${activeParentRunId || 'none'}, aiEvents=${seenCount}, tools=${toolCallCount}, subagents=${JSON.stringify(subStates)}, wakes=${wakeCount}, recent=${JSON.stringify(recentKinds)}, ui=${JSON.stringify(diag)})`,
    )
  }

  const finalStatus = String(terminalEvent.status || terminalEvent.kind || '').toLowerCase()
  if (['failed', 'error', 'cancelled'].includes(finalStatus)) {
    throw new Error(
      `AI run ${activeParentRunId || ''} ended with status "${finalStatus}": ${terminalEvent.text || 'no details'}`,
    )
  }

  // Give rendered charts/layouts/canvas a brief beat to finish painting.
  await sleepFn(900)
  return {
    runId: activeParentRunId,
    terminalEvent,
    subagents: [...subagents.values()],
    wakeCount,
    toolCallCount,
  }
}

export const waitForAIComplete = waitForAiRunCompletion

export async function runPostActions(cdp, actions, docs, seedFiles = []) {
  if (!Array.isArray(actions) || actions.length === 0) return
  for (const action of actions) {
    switch (action.type) {
      case 'waitMs':
        await sleep(action.ms)
        break
      case 'openPanel':
        await openDeclarativeView(cdp, action.panel)
        break
      case 'openFile':
        await openProjectFile(cdp, docs, action.path, seedFiles)
        break
      case 'clickSelector': {
        const clicked = await cdp.evaluate(
          (sel, textIncludes) => {
            const nodes = [...document.querySelectorAll(sel)]
            const match = textIncludes
              ? nodes.find(el => (el.textContent || '').toLowerCase().includes(textIncludes.toLowerCase()))
              : nodes[0]
            if (!match) return false
            match.scrollIntoView({ block: 'nearest' })
            match.click()
            return true
          },
          [action.selector, action.textIncludes || null],
        )
        if (!clicked) {
          throw new Error(`postAction clickSelector did not match "${action.selector}"`)
        }
        await sleep(400)
        break
      }
      case 'openPresenterView': {
        const opened = await cdp.evaluate(async () => {
          const wait = ms => new Promise(r => setTimeout(r, ms))
          const presentBtn = [...document.querySelectorAll('button')].find(
            el =>
              !el.disabled &&
              el.offsetParent !== null &&
              ((el.getAttribute('aria-label') || '').trim() === 'Present' ||
                (el.textContent || '').trim() === 'Present'),
          )
          if (!presentBtn) return { ok: false, reason: 'Present button not found' }
          presentBtn.click()
          await wait(300)
          const presenterItem = [...document.querySelectorAll('[role="menuitem"], button')].find(
            el => el.offsetParent !== null && /Presenter view/i.test((el.textContent || '').trim()),
          )
          if (!presenterItem) return { ok: false, reason: 'Presenter view menu item not found' }
          presenterItem.click()
          await wait(600)
          return { ok: true }
        })
        if (!opened?.ok) {
          throw new Error(`openPresenterView failed: ${opened?.reason || 'unknown'}`)
        }
        const steps = Number(action.advanceSlides || 0)
        const slideDelayMs = Number(action.slideDelayMs || 1400)
        for (let s = 0; s < steps; s++) {
          await sleep(slideDelayMs)
          await cdp.evaluate(() => {
            const nextBtn = document.querySelector('button[aria-label="Next slide"]')
            if (nextBtn && !nextBtn.disabled) nextBtn.click()
          })
        }
        await sleep(800)
        break
      }
      default:
        throw new Error(`Unsupported postAction type: ${action.type}`)
    }
  }
}

export async function waitForExportCompletion(cdp, { jobId, sinceSeq, timeoutMs = 180000 }) {
  const deadline = Date.now() + timeoutMs
  let cursor = sinceSeq

  while (Date.now() < deadline) {
    const events = await readEventsSince(cdp, cursor, ['recorder:export_progress'])
    for (const ev of events) {
      cursor = Math.max(cursor, ev.seq)
      const data = Array.isArray(ev.data) ? ev.data[0] : ev.data
      if (!data) continue
      if (jobId && data.jobId && data.jobId !== jobId) continue
      if (data.status === 'done') return data
      if (data.status === 'failed' || data.status === 'cancelled') {
        throw new Error(`Recorder export ${data.status}: ${data.error || 'no details'}`)
      }
    }
    await sleep(300)
  }
  throw new Error(`Timed out after ${timeoutMs}ms waiting for recorder export job ${jobId || ''}`)
}

function atomicCopyFile(srcPath, destPath) {
  fs.mkdirSync(path.dirname(destPath), { recursive: true })
  const tmpDest = `${destPath}.tmp-${process.pid}-${Date.now()}`
  fs.copyFileSync(srcPath, tmpDest)
  fs.renameSync(tmpDest, destPath)
}

export const ADAPTIVE_AUTOTRIM_TIERS = Object.freeze([
  Object.freeze({
    maxWorkMs: 60_000,
    categories: Object.freeze({
      typing: Object.freeze({ action: 'speed', speed: 3.0, minMs: 600, scope: 'all' }),
      ai_thinking: Object.freeze({ action: 'speed', speed: 6.0, minMs: 600 }),
      agent_browsing: Object.freeze({ action: 'speed', speed: 3.0 }),
      agent_tools: Object.freeze({ action: 'speed', speed: 2.0 }),
    }),
  }),
  Object.freeze({
    maxWorkMs: 180_000,
    categories: Object.freeze({
      typing: Object.freeze({ action: 'speed', speed: 4.0, minMs: 600, scope: 'all' }),
      ai_thinking: Object.freeze({ action: 'speed', speed: 8.0, minMs: 600 }),
      agent_browsing: Object.freeze({ action: 'speed', speed: 6.0 }),
      agent_tools: Object.freeze({ action: 'speed', speed: 3.0 }),
    }),
  }),
  Object.freeze({
    maxWorkMs: 420_000,
    categories: Object.freeze({
      typing: Object.freeze({ action: 'speed', speed: 5.0, minMs: 600, scope: 'all' }),
      ai_thinking: Object.freeze({ action: 'speed', speed: 10.0, minMs: 600 }),
      agent_browsing: Object.freeze({ action: 'speed', speed: 8.0 }),
      agent_tools: Object.freeze({ action: 'speed', speed: 4.0 }),
    }),
  }),
  Object.freeze({
    maxWorkMs: Infinity,
    categories: Object.freeze({
      typing: Object.freeze({ action: 'speed', speed: 6.0, minMs: 600, scope: 'all' }),
      ai_thinking: Object.freeze({ action: 'speed', speed: 12.0, minMs: 600 }),
      agent_browsing: Object.freeze({ action: 'speed', speed: 10.0 }),
      agent_tools: Object.freeze({ action: 'speed', speed: 5.0 }),
    }),
  }),
])

export const LONG_WORK_PHASE_THRESHOLD_MS = 60_000
export const LONG_RUN_AUTOTRIM_OVERRIDES = ADAPTIVE_AUTOTRIM_TIERS[1].categories

/**
 * Classifies a workspace document into its canonical showcase category.
 * Standard documents that carry a saved HTML Design stylesheet (`htmlCss`)
 * are promoted to `'html-design'` so the walkthrough shows their rendered preview.
 */
export function classifyShowcaseKind(doc) {
  if (!doc || typeof doc !== 'object') return 'document'
  const raw = String(doc.showcaseKind || doc.kind || 'document').trim().toLowerCase()
  if (raw === 'html-design' || raw === 'html_design' || raw === 'htmldesign') return 'html-design'
  if (raw === 'spreadsheet' || raw === 'sheet' || raw === 'sheets') return 'spreadsheet'
  if (raw === 'presentation' || raw === 'slides' || raw === 'deck') return 'presentation'
  if (raw === 'design' || raw === 'poster' || raw === 'artboard') return 'design'
  if (raw === 'canvas' || raw === 'board') return 'canvas'
  if (raw === 'browser' || raw === 'reading-trail' || raw === 'web') return raw
  if (
    raw === '' ||
    raw === 'document' ||
    raw === 'letter' ||
    raw === 'story' ||
    raw === 'essay' ||
    raw === 'article' ||
    raw === 'note' ||
    raw === 'custom'
  ) {
    const hasHtmlCss =
      (typeof doc.htmlCss === 'string' && doc.htmlCss.trim().length > 0) ||
      doc.hasHtmlDesign === true
    return hasHtmlCss ? 'html-design' : 'document'
  }
  return raw
}

/**
 * Filters out excluded workspace kinds (such as browser/reading-trail tabs) and
 * sorts documents into the configured showcase walkthrough order:
 *   document -> html-design -> spreadsheet -> presentation -> design -> canvas
 */
export function orderShowcaseFiles(docs, showcaseConfig = null) {
  if (!Array.isArray(docs) || docs.length === 0) return []
  const cfg = resolveShowcaseConfig(showcaseConfig, null)
  const excludeSet = new Set(cfg.excludeKinds.map(k => String(k).trim().toLowerCase()))
  const orderIndex = new Map(cfg.order.map((k, idx) => [String(k).trim().toLowerCase(), idx]))

  const decorated = []
  docs.forEach((doc, idx) => {
    if (!doc || typeof doc !== 'object') return
    if (doc.deletedAt) return
    const rawKind = String(doc.kind || 'document').trim().toLowerCase()
    const showcaseKind = classifyShowcaseKind(doc)
    if (excludeSet.has(rawKind) || excludeSet.has(showcaseKind)) return
    const rank = orderIndex.has(showcaseKind) ? orderIndex.get(showcaseKind) : cfg.order.length
    decorated.push({
      doc: { ...doc, showcaseKind },
      rank,
      createdAt: String(doc.createdAt || ''),
      position: Number.isFinite(Number(doc.position)) ? Number(doc.position) : idx,
      idx,
    })
  })

  decorated.sort((a, b) => {
    if (a.rank !== b.rank) return a.rank - b.rank
    if (a.createdAt && b.createdAt && a.createdAt !== b.createdAt) {
      return a.createdAt < b.createdAt ? -1 : 1
    }
    if (a.position !== b.position) return a.position - b.position
    return a.idx - b.idx
  })

  return decorated.map(entry => entry.doc)
}

export function isDocModifiedSinceSnapshot(doc, prev) {
  if (!prev) return true
  if (Number(doc.version ?? 0) !== Number(prev.version ?? 0)) return true
  if (String(doc.updatedAt || '') !== String(prev.updatedAt || '')) return true
  if (typeof doc.body === 'string' && prev.bodyLen !== undefined && doc.body.length !== prev.bodyLen) {
    return true
  }
  if (String(doc.htmlCss || '') !== String(prev.htmlCss || '')) return true
  return false
}

/**
 * Selects all newly created or newly modified non-browser workspace files
 * relative to `beforeSnapshot` and returns them sorted in showcase order.
 */
export function selectShowcaseFiles(afterDocs, beforeSnapshot = null, showcaseConfig = null) {
  if (!Array.isArray(afterDocs) || afterDocs.length === 0) return []
  const beforeIds =
    beforeSnapshot?.ids instanceof Set
      ? beforeSnapshot.ids
      : beforeSnapshot instanceof Set
        ? beforeSnapshot
        : null
  const beforeById = beforeSnapshot?.byId instanceof Map ? beforeSnapshot.byId : null

  const candidates = afterDocs.filter(doc => {
    if (!doc || typeof doc !== 'object' || doc.deletedAt) return false
    if (!beforeIds) return true
    if (!doc.id || !beforeIds.has(doc.id)) return true
    if (beforeById) {
      return isDocModifiedSinceSnapshot(doc, beforeById.get(doc.id))
    }
    return false
  })

  return orderShowcaseFiles(candidates, showcaseConfig)
}

/**
 * Splits any CutSegment overlapping `[startMs, endMs]` at the exact boundaries
 * and forces everything inside `[startMs, endMs]` to `action: 'keep', speed: 1.0`.
 * Preserves the exact 100% contiguous timeline partition (`0..durationMediaMs`)
 * with zero gaps, zero overlaps, and leaves segments outside the protected range untouched.
 */
export function protectRangeInCuts(cuts, startMs, endMs) {
  if (!cuts || typeof cuts !== 'object') return cuts
  if (!Array.isArray(cuts.segments) || cuts.segments.length === 0) {
    return { ...cuts, segments: [] }
  }

  const sorted = cuts.segments
    .filter(seg => seg && Number.isFinite(Number(seg.srcStartMs)) && Number.isFinite(Number(seg.srcEndMs)))
    .map(seg => ({
      ...seg,
      srcStartMs: Math.round(Number(seg.srcStartMs)),
      srcEndMs: Math.round(Number(seg.srcEndMs)),
    }))
    .filter(seg => seg.srcEndMs > seg.srcStartMs)
    .sort((a, b) => a.srcStartMs - b.srcStartMs || a.srcEndMs - b.srcEndMs)

  if (sorted.length === 0) {
    return { ...cuts, segments: [] }
  }

  const timelineStart = sorted[0].srcStartMs
  const timelineEnd = sorted[sorted.length - 1].srcEndMs
  const rawStart = Number(startMs)
  const rawEnd = Number(endMs)
  if (!Number.isFinite(rawStart) || !Number.isFinite(rawEnd)) {
    return { ...cuts, segments: sorted }
  }

  const pStart = Math.max(timelineStart, Math.min(timelineEnd, Math.round(rawStart)))
  const pEnd = Math.max(timelineStart, Math.min(timelineEnd, Math.round(rawEnd)))
  if (pEnd <= pStart) {
    return { ...cuts, segments: sorted }
  }

  const rawOut = []
  for (const seg of sorted) {
    const s = seg.srcStartMs
    const e = seg.srcEndMs
    if (e <= pStart || s >= pEnd) {
      rawOut.push({ ...seg })
      continue
    }
    if (s < pStart) {
      rawOut.push({ ...seg, srcStartMs: s, srcEndMs: pStart })
    }
    const ovStart = Math.max(s, pStart)
    const ovEnd = Math.min(e, pEnd)
    if (ovEnd > ovStart) {
      rawOut.push({
        ...seg,
        srcStartMs: ovStart,
        srcEndMs: ovEnd,
        action: 'keep',
        speed: 1.0,
        reason: 'showcase',
      })
    }
    if (e > pEnd) {
      rawOut.push({ ...seg, srcStartMs: pEnd, srcEndMs: e })
    }
  }

  // Coalesce adjacent protected 'showcase' segments into one seamless 1x span
  // while keeping work-phase segments completely untouched.
  const merged = []
  for (const seg of rawOut) {
    if (seg.srcEndMs <= seg.srcStartMs) continue
    const prev = merged[merged.length - 1]
    if (
      prev &&
      prev.srcEndMs === seg.srcStartMs &&
      prev.action === 'keep' &&
      seg.action === 'keep' &&
      prev.speed === 1.0 &&
      seg.speed === 1.0 &&
      prev.reason === 'showcase' &&
      seg.reason === 'showcase' &&
      (prev.paneOverride || '') === (seg.paneOverride || '') &&
      JSON.stringify(prev.customCropRect || null) === JSON.stringify(seg.customCropRect || null)
    ) {
      prev.srcEndMs = seg.srcEndMs
      continue
    }
    merged.push(seg)
  }

  const renumbered = merged.map((seg, idx) => ({
    ...seg,
    id: `s${idx + 1}`,
  }))

  return {
    ...cuts,
    segments: renumbered,
  }
}

/**
 * Builds RecorderService.AutoTrim options with smooth multi-tier adaptive pacing
 * so ANY run (from a 25s single edit to a 12-minute multi-subagent build) lands
 * in a punchy ~35-75s work phase while keeping the End-of-Take Showcase at 1x.
 *
 * Supports both positional `(preset, rawWorkMs, overrides)` and object-arg
 * `({ preset, workPhaseDurationMs, demoOverrides, defaultOverrides })` calls.
 */
export function buildAutoTrimOptions(presetOrOpts = {}, rawWorkMsArg = 0, overridesArg = null) {
  let preset = 'demo'
  let rawWorkMs = 0
  let defaultOverrides = null
  let demoOverrides = null

  if (presetOrOpts && typeof presetOrOpts === 'object' && !Array.isArray(presetOrOpts)) {
    preset = presetOrOpts.preset || 'demo'
    rawWorkMs = Number(presetOrOpts.workPhaseDurationMs ?? presetOrOpts.rawWorkMs ?? 0)
    defaultOverrides = presetOrOpts.defaultOverrides || null
    demoOverrides = presetOrOpts.demoOverrides || presetOrOpts.overrides || null
  } else {
    preset = presetOrOpts || 'demo'
    rawWorkMs = Number(rawWorkMsArg ?? 0)
    demoOverrides = overridesArg || null
  }

  const opts = {
    preset,
    useVisualStatic: true,
  }

  const categories = {}
  if (preset !== 'raw') {
    const workMs = Number.isFinite(rawWorkMs) && rawWorkMs > 0 ? rawWorkMs : 0
    const tier = ADAPTIVE_AUTOTRIM_TIERS.find(t => workMs <= t.maxWorkMs) || ADAPTIVE_AUTOTRIM_TIERS[ADAPTIVE_AUTOTRIM_TIERS.length - 1]
    if (preset === 'demo' || workMs > 60_000) {
      for (const [k, rule] of Object.entries(tier.categories)) {
        categories[k] = { ...rule }
      }
    }
  }

  for (const layer of [defaultOverrides, demoOverrides]) {
    if (!layer || typeof layer !== 'object' || Array.isArray(layer)) continue
    for (const [cat, rule] of Object.entries(layer)) {
      if (!rule || typeof rule !== 'object') continue
      categories[cat] = { ...(categories[cat] || {}), ...rule }
    }
  }

  if (Object.keys(categories).length > 0) {
    opts.categories = categories
  }
  return opts
}

export function computeCutsBreakdown(cuts, fallbackTotalSec = 0) {
  const segs = Array.isArray(cuts?.segments) ? cuts.segments : []
  let workRawMs = 0
  let workTrimmedMs = 0
  let showcaseRawMs = 0
  let showcaseTrimmedMs = 0

  for (const seg of segs) {
    if (!seg) continue
    const spanMs = Math.max(0, Number(seg.srcEndMs || 0) - Number(seg.srcStartMs || 0))
    if (spanMs <= 0) continue
    const isShowcase = String(seg.reason || '').toLowerCase() === 'showcase'
    const action = String(seg.action || 'keep').toLowerCase()
    const speed = action === 'speed' ? Math.max(1.0, Number(seg.speed || 1.0)) : 1.0
    const outMs = action === 'cut' ? 0 : spanMs / speed
    if (isShowcase) {
      showcaseRawMs += spanMs
      showcaseTrimmedMs += outMs
    } else {
      workRawMs += spanMs
      workTrimmedMs += outMs
    }
  }

  return {
    workRawSec: Number((workRawMs / 1000).toFixed(2)),
    workTrimmedSec: Number((workTrimmedMs / 1000).toFixed(2)),
    showcaseRawSec: Number((showcaseRawMs / 1000).toFixed(2)),
    showcaseDurationSec: Number((showcaseTrimmedMs / 1000).toFixed(2)),
    totalTrimmedSec: segs.length > 0
      ? Number(((workTrimmedMs + showcaseTrimmedMs) / 1000).toFixed(2))
      : Number((Number(fallbackTotalSec) || 0).toFixed(2)),
  }
}

export async function snapshotProjectDocuments(cdp, projectId) {
  let docs = []
  if (projectId) {
    docs = (await rpcCall(cdp, 'WritingService', 'ListProjectDocuments', [projectId]).catch(() => [])) || []
  }
  if (!Array.isArray(docs) || docs.length === 0) {
    const domDocs = await cdp
      .evaluate(() =>
        [...document.querySelectorAll('.document-tree .ft-item[data-document]')].map(el => ({
          id: el.getAttribute('data-document') || '',
          title: (el.textContent || '').trim(),
          kind: el.getAttribute('data-kind') || 'document',
        })),
      )
      .catch(() => [])
    if (Array.isArray(domDocs) && domDocs.length > 0 && docs.length === 0) {
      docs = domDocs.filter(d => d.id)
    }
  }
  const byId = new Map()
  for (const doc of docs) {
    if (!doc?.id) continue
    byId.set(doc.id, {
      id: doc.id,
      version: Number(doc.version ?? 0),
      updatedAt: String(doc.updatedAt || ''),
      bodyLen: typeof doc.body === 'string' ? doc.body.length : 0,
      htmlCss: typeof doc.htmlCss === 'string' ? doc.htmlCss : '',
    })
  }
  return {
    ids: new Set(byId.keys()),
    byId,
    docs,
  }
}

export async function getRecordingElapsedMs(cdp, recordingStartedAtMs) {
  try {
    const state = await rpcCall(cdp, 'RecorderService', 'GetState', [], 5000)
    if (state && Number.isFinite(Number(state.elapsedMs)) && Number(state.elapsedMs) > 0) {
      return Math.round(Number(state.elapsedMs))
    }
  } catch {
    // Fall back to wall-clock elapsed time.
  }
  return Math.max(0, Math.round(Date.now() - recordingStartedAtMs))
}

/**
 * Collapses the expanded workspace tools rail (Document tools / Canvas tools)
 * via its pure DOM `«` toggle button (`header.masthead.docked.expanded button.rail-toggle[aria-expanded="true"]`)
 * so wide views such as Spreadsheet + Charts or Canvas get ~130px more horizontal room.
 */
export async function collapseWorkspaceToolsRail(cdp, { sleepFn = sleep } = {}) {
  const res = await cdp
    .evaluate(() => {
      const btn =
        document.querySelector('header.masthead.docked.expanded button.rail-toggle[aria-expanded="true"]') ||
        document.querySelector('header.masthead button.rail-toggle[aria-expanded="true"]') ||
        document.querySelector('header.masthead button[aria-label="Collapse workspace tools"]') ||
        document.querySelector('button[aria-label="Collapse workspace tools"]')
      if (!btn || btn.disabled || btn.offsetParent === null) {
        return { collapsed: false }
      }
      btn.click()
      return { collapsed: true }
    })
    .catch(() => ({ collapsed: false }))

  if (res?.collapsed) {
    await sleepFn(250)
  }
  return { collapsed: Boolean(res?.collapsed) }
}

/**
 * Activates Edzet's HTML Design rendered preview for a document with saved `htmlCss`.
 * Handles both the collapsed icon-only rail (`header.masthead button.plugin-button[aria-label="HTML"]`)
 * and the expanded `Document tools` rail via pure DOM `.click()`, then waits for
 * `section.designer:not([hidden]) iframe` to mount.
 */
export async function activateHtmlDesignPreview(cdp, { sleepFn = sleep, timeoutMs = 3500 } = {}) {
  const initial = await cdp
    .evaluate(() => {
      const designer = document.querySelector('section.designer:not([hidden])')
      const iframe = designer?.querySelector('iframe') || null
      if (designer && iframe) {
        return { alreadyOpen: true, clicked: false, hasDesigner: true, hasIframe: true }
      }

      const findHtmlBtn = () => {
        const scoped = [...document.querySelectorAll('header.masthead button.plugin-button, header.masthead button')]
        const pool = scoped.length > 0 ? scoped : [...document.querySelectorAll('button')]
        return pool.find(el => {
          if (el.disabled || el.offsetParent === null) return false
          const aria = (el.getAttribute('aria-label') || '').trim()
          const title = (el.getAttribute('title') || '').trim()
          const text = (el.textContent || '').trim()
          return (
            /^(HTML|HTML Design)$/i.test(aria) ||
            /^(HTML|HTML Design)$/i.test(title) ||
            /^(HTML|HTML Design)$/i.test(text)
          )
        })
      }

      const btn = findHtmlBtn()
      if (btn) {
        const wasPressed = btn.getAttribute('aria-pressed') === 'true'
        if (!wasPressed) {
          btn.click()
          return { alreadyOpen: false, clicked: true, needExpand: false }
        }
        return { alreadyOpen: true, clicked: false, needExpand: false }
      }
      return { alreadyOpen: false, clicked: false, needExpand: true }
    })
    .catch(() => ({ alreadyOpen: false, clicked: false, needExpand: false }))

  if (initial?.alreadyOpen && initial?.hasIframe) {
    return { ok: true, alreadyOpen: true, clicked: false, hasIframe: true }
  }

  let clicked = Boolean(initial?.clicked)
  if (initial?.needExpand) {
    const expanded = await cdp
      .evaluate(() => {
        const expand =
          document.querySelector('header.masthead button.rail-toggle[aria-expanded="false"]') ||
          document.querySelector('button[aria-label="Expand workspace tools"]')
        if (!expand || expand.disabled || expand.offsetParent === null) return false
        expand.click()
        return true
      })
      .catch(() => false)

    if (expanded) {
      await sleepFn(250)
      const secondTry = await cdp
        .evaluate(() => {
          const scoped = [...document.querySelectorAll('header.masthead button.plugin-button, header.masthead button')]
          const pool = scoped.length > 0 ? scoped : [...document.querySelectorAll('button')]
          const btn = pool.find(el => {
            if (el.disabled || el.offsetParent === null) return false
            const aria = (el.getAttribute('aria-label') || '').trim()
            const title = (el.getAttribute('title') || '').trim()
            const text = (el.textContent || '').trim()
            return (
              /^(HTML|HTML Design)$/i.test(aria) ||
              /^(HTML|HTML Design)$/i.test(title) ||
              /^(HTML|HTML Design)$/i.test(text)
            )
          })
          if (!btn) return { clicked: false }
          if (btn.getAttribute('aria-pressed') !== 'true') {
            btn.click()
            return { clicked: true }
          }
          return { clicked: false, pressed: true }
        })
        .catch(() => ({ clicked: false }))
      if (secondTry?.clicked) clicked = true
    }
  }

  const deadline = Date.now() + Math.max(200, Number(timeoutMs) || 3500)
  let state = { hasDesigner: false, hasIframe: false }
  while (Date.now() < deadline) {
    state = await cdp
      .evaluate(() => {
        const designer = document.querySelector('section.designer:not([hidden])')
        const iframe = designer?.querySelector('iframe') || null
        return {
          hasDesigner: Boolean(designer),
          hasIframe: Boolean(iframe),
        }
      })
      .catch(() => ({ hasDesigner: false, hasIframe: false }))
    if (state.hasDesigner && state.hasIframe) {
      await sleepFn(350)
      return { ok: true, alreadyOpen: Boolean(initial?.alreadyOpen), clicked, hasIframe: true }
    }
    await sleepFn(120)
  }

  return {
    ok: Boolean(state.hasDesigner),
    alreadyOpen: Boolean(initial?.alreadyOpen),
    clicked,
    hasIframe: Boolean(state.hasIframe),
  }
}

/**
 * Smoothly scrolls a sandboxed HTML Design preview `<iframe sandbox="" srcdoc="...">`
 * using Node-paced CDP `mouseWheel` events (zero CDP key events).
 */
export async function smoothScrollHtmlDesignIframe(
  cdp,
  { scrollStepMs = 1400, totalDeltaY = 720, steps = 16, sleepFn = sleep } = {},
) {
  if (typeof cdp?.send !== 'function') return { scrolled: false, reason: 'no-cdp-send' }
  const rect = await cdp
    .evaluate(() => {
      const iframe = document.querySelector('section.designer:not([hidden]) iframe')
      if (!iframe) return null
      const r = iframe.getBoundingClientRect()
      if (!r || r.width < 40 || r.height < 40) return null
      return {
        x: Math.round(r.left + r.width / 2),
        y: Math.round(r.top + r.height / 2),
        width: Math.round(r.width),
        height: Math.round(r.height),
      }
    })
    .catch(() => null)

  if (!rect) return { scrolled: false, reason: 'no-iframe' }

  const stepCount = Math.max(4, Math.min(32, Math.round(steps)))
  const stepDelayMs = Math.max(25, Math.round(scrollStepMs / stepCount))
  const ease = t => (t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2)

  let prevPos = 0
  for (let i = 1; i <= stepCount; i++) {
    const nextPos = ease(i / stepCount) * totalDeltaY
    const dy = Math.round(nextPos - prevPos)
    prevPos = nextPos
    if (dy > 0) {
      await cdp
        .send('Input.dispatchMouseEvent', {
          type: 'mouseWheel',
          x: rect.x,
          y: rect.y,
          deltaX: 0,
          deltaY: dy,
        })
        .catch(() => {})
    }
    if (i < stepCount) {
      await sleepFn(stepDelayMs)
    }
  }
  return { scrolled: true, rect }
}

/**
 * Prepares a Spreadsheet showcase view:
 * 1. Expands the embedded Charts drawer when collapsed.
 * 2. When Charts are open (`aside.charts:not(.collapsed)`), collapses the expanded
 *    left `Document tools` rail via pure DOM `.click()` so the grid + Charts drawer
 *    gain ~130px more horizontal breathing room.
 */
export async function prepareSpreadsheetShowcase(cdp, { sleepFn = sleep } = {}) {
  const expandedRes = await cdp
    .evaluate(() => {
      const collapsedCharts = document.querySelector('.spreadsheet aside.charts.collapsed')
      if (!collapsedCharts) return { chartsExpanded: false }
      const chartsBtn = [...document.querySelectorAll('.spreadsheet .status-row button')].find(el =>
        /charts/i.test((el.textContent || el.getAttribute('aria-label') || '').trim()),
      )
      if (chartsBtn && !chartsBtn.disabled) {
        chartsBtn.click()
        return { chartsExpanded: true }
      }
      return { chartsExpanded: false }
    })
    .catch(() => ({ chartsExpanded: false }))

  if (expandedRes?.chartsExpanded) {
    await sleepFn(300)
  }

  const hasChartsOpen = await cdp
    .evaluate(() => Boolean(document.querySelector('.spreadsheet aside.charts:not(.collapsed)')))
    .catch(() => false)

  let railCollapsed = false
  if (hasChartsOpen) {
    const collapsed = await collapseWorkspaceToolsRail(cdp, { sleepFn })
    railCollapsed = Boolean(collapsed?.collapsed)
  }

  return {
    chartsExpanded: Boolean(expandedRes?.chartsExpanded),
    hasChartsOpen: Boolean(hasChartsOpen),
    railCollapsed,
  }
}

/**
 * Fits all objects on an active Canvas board cleanly into the viewport by:
 * 1. Waiting for CanvasWorkspace's toolbar (`button[aria-label="Fit all objects"]`)
 *    and board objects to finish mounting.
 * 2. Collapsing the expanded tools rail (if open) so the board has maximum width.
 * 3. Clicking Canvas's native Fit-all toolbar button via pure DOM `.click()` (zero keyboard events).
 */
export async function fitCanvasToView(cdp, { sleepFn = sleep, timeoutMs = 2500 } = {}) {
  const deadline = Date.now() + Math.max(300, Number(timeoutMs) || 2500)
  let ready = { hasButton: false, objectCount: null }
  let firstButtonAt = 0

  while (Date.now() < deadline) {
    ready = await cdp
      .evaluate(() => {
        const btn =
          document.querySelector('.canvas-workspace button[aria-label="Fit all objects"]') ||
          document.querySelector('button[aria-label="Fit all objects"]') ||
          document.querySelector('.canvas-workspace button[title^="Fit all"]')
        const hasButton = Boolean(btn && !btn.disabled && btn.offsetParent !== null)
        const countEl = document.querySelector('.canvas-workspace .count-label')
        const countText = (countEl?.textContent || '').trim()
        const match = /(\d+)\s+objects?\b/i.exec(countText)
        const objectCount = match ? Number(match[1]) : null
        return { hasButton, objectCount }
      })
      .catch(() => ({ hasButton: false, objectCount: null }))

    if (ready.hasButton) {
      if (!firstButtonAt) firstButtonAt = Date.now()
      // Once objects have loaded (count > 0), or after a brief settle for empty boards, proceed.
      if ((ready.objectCount !== null && ready.objectCount > 0) || Date.now() - firstButtonAt >= 600) {
        break
      }
    }
    await sleepFn(120)
  }

  if (!ready.hasButton) {
    return { fitted: false, railCollapsed: false, objectCount: ready.objectCount }
  }

  const collapsed = await collapseWorkspaceToolsRail(cdp, { sleepFn })
  const clicked = await cdp
    .evaluate(() => {
      const btn =
        document.querySelector('.canvas-workspace button[aria-label="Fit all objects"]') ||
        document.querySelector('button[aria-label="Fit all objects"]') ||
        document.querySelector('.canvas-workspace button[title^="Fit all"]')
      if (!btn || btn.disabled || btn.offsetParent === null) return false
      btn.click()
      return true
    })
    .catch(() => false)

  if (clicked) {
    await sleepFn(350)
  }

  return {
    fitted: Boolean(clicked),
    railCollapsed: Boolean(collapsed?.collapsed),
    objectCount: ready.objectCount,
  }
}

/**
 * Automatic End-of-Take Showcase Walkthrough of every LLM-created or newly
 * modified non-browser workspace file, driven 100% by pure DOM sidebar clicks
 * and eased requestAnimationFrame scrolling (zero keyboard events).
 */
export async function showcaseCreatedFiles(
  cdp,
  {
    projectId,
    beforeSnapshot = null,
    showcaseConfig = null,
    recordingStartedAtMs = Date.now(),
    demoId = '',
    logger = console,
  },
) {
  const cfg = resolveShowcaseConfig(showcaseConfig, null)
  if (!cfg.enabled) {
    return { performed: false, startRelMs: null, endRelMs: null, files: [] }
  }

  const afterSnap = await snapshotProjectDocuments(cdp, projectId)
  const files = selectShowcaseFiles(afterSnap.docs, beforeSnapshot, cfg)
  if (files.length === 0) {
    logger.log(`[${demoId || 'showcase'}] Showcase Walkthrough skipped (no newly created or modified non-browser files).`)
    return { performed: false, startRelMs: null, endRelMs: null, files: [] }
  }

  const startWallMs = Date.now()
  const startRelMs = await getRecordingElapsedMs(cdp, recordingStartedAtMs)
  logger.log(
    `[${demoId || 'showcase'}] Starting Showcase Walkthrough (${files.length} file(s): ${files.map(f => `${f.title || f.id} [${f.showcaseKind}]`).join(' -> ')}) at +${(startRelMs / 1000).toFixed(1)}s...`,
  )

  const walked = []
  for (const file of files) {
    const clicked = await cdp
      .evaluate(
        async (docId, docTitle) => {
          const filesBtn = document.getElementById('files-toggle')
          if (filesBtn && filesBtn.getAttribute('aria-pressed') !== 'true') {
            filesBtn.click()
            await new Promise(r => setTimeout(r, 200))
          }

          const collapsed = document.querySelectorAll(
            '.document-tree .ft-item[data-folder][aria-expanded="false"], .document-tree .project-title[aria-expanded="false"]',
          )
          for (const btn of collapsed) {
            btn.click()
          }
          if (collapsed.length > 0) {
            await new Promise(r => setTimeout(r, 200))
          }

          if (docId) {
            const direct = document.querySelector(`.ft-item[data-document="${CSS.escape(docId)}"]`)
            if (direct) {
              direct.scrollIntoView({ block: 'nearest' })
              direct.click()
              return { ok: true, by: 'data-document' }
            }
          }

          const targetLower = String(docTitle || '').trim().toLowerCase()
          if (targetLower) {
            const items = [...document.querySelectorAll('.ft-item[data-document], .ft-item')]
            const match = items.find(el => {
              const text = (el.textContent || '').trim().toLowerCase()
              const title = (el.getAttribute('title') || '').toLowerCase()
              return text === targetLower || title.includes(targetLower)
            })
            if (match) {
              match.scrollIntoView({ block: 'nearest' })
              match.click()
              return { ok: true, by: 'title' }
            }
          }
          return { ok: false }
        },
        [file.id || null, file.title || ''],
      )
      .catch(() => ({ ok: false }))

    if (!clicked?.ok) {
      logger.log(`[${demoId || 'showcase'}] Showcase skipped "${file.title || file.id}" (not clickable in sidebar).`)
      continue
    }

    // Let Svelte mount the newly selected file view cleanly.
    await sleep(350)

    // If this document has a saved HTML Design stylesheet, ensure its rendered HTML preview is visible.
    let htmlDesignState = null
    if (file.showcaseKind === 'html-design') {
      htmlDesignState = await activateHtmlDesignPreview(cdp)
      logger.log(
        `[${demoId || 'showcase'}] HTML Design preview for "${file.title || file.id}": ok=${htmlDesignState.ok}, hasIframe=${htmlDesignState.hasIframe}, clicked=${htmlDesignState.clicked}`,
      )
    }

    // For spreadsheets, expand the embedded Charts drawer and collapse Document tools rail for horizontal breathing room.
    if (file.showcaseKind === 'spreadsheet') {
      const sheetState = await prepareSpreadsheetShowcase(cdp)
      if (sheetState.railCollapsed || sheetState.chartsExpanded) {
        logger.log(
          `[${demoId || 'showcase'}] Spreadsheet framing for "${file.title || file.id}": chartsOpen=${sheetState.hasChartsOpen}, chartsExpanded=${sheetState.chartsExpanded}, railCollapsed=${sheetState.railCollapsed}`,
        )
      }
    }

    // For Canvas boards, collapse expanded tools rail (if open) and click Fit all objects so the entire board frames cleanly.
    if (file.showcaseKind === 'canvas') {
      const canvasState = await fitCanvasToView(cdp)
      logger.log(
        `[${demoId || 'showcase'}] Canvas fit-to-view for "${file.title || file.id}": fitted=${canvasState.fitted}, railCollapsed=${canvasState.railCollapsed}, objects=${canvasState.objectCount ?? 'unknown'}`,
      )
    }

    // Reset primary scroll position to top and let the viewer take in the top cleanly (~900ms).
    await cdp
      .evaluate(kind => {
        const candidates =
          kind === 'spreadsheet'
            ? [
                document.querySelector('.spreadsheet .scroller'),
                document.querySelector('.spreadsheet aside.charts:not(.collapsed)'),
              ]
            : [document.querySelector('main.writing-pane'), document.querySelector('.plugin-view-host')]
        for (const el of candidates) {
          if (el) el.scrollTop = 0
        }
      }, [file.showcaseKind])
      .catch(() => {})

    const topPauseMs = 900
    await sleep(topPauseMs)

    // Smooth gentle scroll when the active pane has vertical overflow (> 80px), else hold cleanly.
    const scrollResult = await cdp
      .evaluate(
        async (kind, scrollStepMs) => {
          const wait = ms => new Promise(r => setTimeout(r, ms))
          const smoothScrollTo = (el, targetTop, durationMs) =>
            new Promise(resolve => {
              const startTop = el.scrollTop
              const delta = targetTop - startTop
              if (Math.abs(delta) < 4 || durationMs <= 0) {
                el.scrollTop = targetTop
                resolve()
                return
              }
              const t0 = performance.now()
              const step = now => {
                const rawT = Math.min(1, (now - t0) / durationMs)
                const eased =
                  rawT < 0.5 ? 4 * rawT * rawT * rawT : 1 - Math.pow(-2 * rawT + 2, 3) / 2
                el.scrollTop = startTop + delta * eased
                if (rawT < 1) {
                  requestAnimationFrame(step)
                } else {
                  el.scrollTop = targetTop
                  resolve()
                }
              }
              requestAnimationFrame(step)
            })

          if (kind === 'spreadsheet') {
            let scrolledAny = false
            const scroller = document.querySelector('.spreadsheet .scroller')
            if (scroller && scroller.scrollHeight > scroller.clientHeight + 80) {
              const maxScroll = scroller.scrollHeight - scroller.clientHeight
              const target = Math.min(maxScroll, Math.round(scroller.clientHeight * 1.4))
              await smoothScrollTo(scroller, target, scrollStepMs)
              scrolledAny = true
            }

            const chartsPanel = document.querySelector('.spreadsheet aside.charts:not(.collapsed)')
            const chartCards = chartsPanel ? [...chartsPanel.querySelectorAll('[data-chart-id], .chart-card')] : []
            if (chartsPanel && chartCards.length > 0) {
              if (chartsPanel.scrollHeight > chartsPanel.clientHeight + 40) {
                const maxChartScroll = chartsPanel.scrollHeight - chartsPanel.clientHeight
                await smoothScrollTo(chartsPanel, maxChartScroll, Math.min(scrollStepMs, 1300))
                scrolledAny = true
              } else {
                // Ensure the first chart card is centered cleanly in view.
                chartCards[0].scrollIntoView({ behavior: 'smooth', block: 'nearest' })
              }
            }
            return { scrolled: scrolledAny, chartsCount: chartCards.length }
          }

          if (kind === 'canvas' || kind === 'design' || kind === 'presentation') {
            return { scrolled: false }
          }

          // Document or HTML Design view: pick visible scrollable container.
          let targetEl = null
          if (kind === 'html-design') {
            const designer = document.querySelector('section.designer:not([hidden])')
            if (designer) {
              const iframe = designer.querySelector('iframe')
              try {
                const iDoc = iframe?.contentDocument
                const iScroll = iDoc?.scrollingElement || iDoc?.documentElement
                if (iScroll && iScroll.scrollHeight > iScroll.clientHeight + 80) {
                  targetEl = iScroll
                }
              } catch {
                // Sandboxed srcdoc iframe — cannot access cross-origin contentDocument.
              }
              if (!targetEl && designer.scrollHeight > designer.clientHeight + 80) {
                targetEl = designer
              }
            }
          }

          if (!targetEl) {
            const pluginHost = document.querySelector('.plugin-view-host')
            const writingPane = document.querySelector('main.writing-pane')
            if (pluginHost && pluginHost.offsetParent !== null && pluginHost.scrollHeight > pluginHost.clientHeight + 80) {
              targetEl = pluginHost
            } else if (writingPane && writingPane.scrollHeight > writingPane.clientHeight + 80) {
              targetEl = writingPane
            }
          }

          if (!targetEl) {
            return { scrolled: false }
          }

          const maxScroll = targetEl.scrollHeight - targetEl.clientHeight
          if (maxScroll <= targetEl.clientHeight * 2.2) {
            await smoothScrollTo(targetEl, maxScroll, scrollStepMs)
          } else {
            await smoothScrollTo(targetEl, Math.round(maxScroll * 0.55), scrollStepMs)
            await wait(350)
            await smoothScrollTo(targetEl, maxScroll, Math.round(scrollStepMs * 0.85))
          }
          return { scrolled: true, maxScroll }
        },
        [file.showcaseKind, cfg.scrollStepMs],
        { timeoutMs: Math.max(15000, cfg.scrollStepMs * 4 + 5000) },
      )
      .catch(() => ({ scrolled: false }))

    let didScroll = Boolean(scrollResult?.scrolled)
    if (!didScroll && file.showcaseKind === 'html-design' && htmlDesignState?.hasIframe) {
      const iframeScroll = await smoothScrollHtmlDesignIframe(cdp, { scrollStepMs: cfg.scrollStepMs })
      if (iframeScroll?.scrolled) {
        didScroll = true
      }
    }

    if (didScroll) {
      await sleep(1200)
    } else {
      await sleep(Math.max(400, cfg.holdMs - topPauseMs))
    }

    walked.push({
      id: file.id,
      title: file.title || file.id,
      kind: file.kind || 'document',
      showcaseKind: file.showcaseKind,
      scrolled: didScroll,
    })
  }

  const endWallMs = Date.now()
  const endRelMs = await getRecordingElapsedMs(cdp, recordingStartedAtMs)
  logger.log(
    `[${demoId || 'showcase'}] Showcase Walkthrough complete (${walked.length} file(s), +${(startRelMs / 1000).toFixed(1)}s..+${(endRelMs / 1000).toFixed(1)}s).`,
  )

  return {
    performed: walked.length > 0,
    startRelMs,
    endRelMs,
    wallDurationMs: Math.max(0, endWallMs - startWallMs),
    files: walked,
  }
}

export async function recordSingleDemo({
  cdp,
  demo,
  defaults,
  repoRoot,
  dirs,
  instance = null,
  pid = null,
  overrides = {},
  logger = console,
}) {
  const harness = overrides.harness || demo.harness || defaults.harness || 'codex'
  const model = overrides.model || demo.model || defaults.model || 'gpt-6.2-sol'
  const preset = overrides.preset || demo.preset || defaults.preset || 'demo'
  const timeoutMs = resolveTimeoutMs(overrides.timeoutMs, demo.timeoutMs, defaults.timeoutMs, {
    overrideExplicit: Boolean(overrides.timeoutExplicit),
  })
  const typingDelayMs = demo.typingDelayMs || defaults.typingDelayMs || 20
  const theme = demo.setup?.theme || defaults.theme || 'light'
  const accent = demo.setup?.accent || defaults.accent || 'emerald'
  const windowConfig = resolveWindowConfig(overrides.window, demo.window, defaults.window)
  const uiConfig = resolveUiConfig(demo.ui, defaults.ui)
  const showcaseConfig = resolveShowcaseConfig(demo.showcase, defaults.showcase)
  const prompts = normalizePrompts(demo)
  const trackedPid = pid || instance?.pid || null
  const syncHtml = overrides.syncHtml !== false

  const outVideo = resolveOutputPath(repoRoot, demo.outVideo)
  const outPoster = resolveOutputPath(repoRoot, demo.outPoster)

  logger.log(
    `\n[${demo.id}] Setting up "${demo.title}" (${harness} / ${model}, preset=${preset}, timeout=${formatTimeoutMs(timeoutMs)}, window=${formatWindowConfig(windowConfig)}, ui=${formatUiConfig(uiConfig)}, showcase=${formatShowcaseConfig(showcaseConfig)})...`,
  )

  await applyThemeAndAccent(cdp, { theme, accent })
  await applyUiAppearance(cdp, uiConfig)
  await configurePlugins(cdp, demo.setup?.plugins)
  const { projectDir, projectId, docs } = await setupScenarioProject(cdp, {
    vaultRoot: dirs.vaultDir,
    demo,
  })
  await preconfigureChatThreadAndModel(cdp, {
    projectId,
    harness,
    model,
    subagentsEnabled: demo.setup?.subagentsEnabled !== false,
  })

  // Reload the renderer so Svelte hydrates cleanly into the newly opened project folder,
  // plugins, chat thread settings, and theme with zero stale state from boot or any prior scenario.
  await cdp.send('Page.reload', { ignoreCache: false })
  await waitForAppReady(cdp)
  await installEventTap(cdp)
  const windowGeo = await applyWindowBounds(cdp, windowConfig)
  logger.log(
    `[${demo.id}] Window bounds verified: outer=${windowGeo.outerWidth}x${windowGeo.outerHeight}, inner=${windowGeo.innerWidth}x${windowGeo.innerHeight}, avail=${windowGeo.availWidth}x${windowGeo.availHeight}, dpr=${windowGeo.devicePixelRatio}`,
  )

  if (demo.setup?.openFile) {
    await openProjectFile(cdp, docs, demo.setup.openFile, demo.setup?.seedFiles)
  } else {
    await ensureProjectVisibleInSidebar(cdp, demo.setup?.project || demo.title)
  }
  if (demo.setup?.openView) {
    await openDeclarativeView(cdp, demo.setup.openView)
  }

  const threadId = await ensureChatReadyAndConfigured(cdp, {
    projectId,
    harness,
    model,
    subagentsEnabled: demo.setup?.subagentsEnabled !== false,
  })
  const uiMetrics = await verifyUiAppearance(cdp, uiConfig)
  logger.log(
    `[${demo.id}] UI appearance verified: chatWidth=${uiMetrics.chatWidth}px (var=${uiMetrics.chatWidthVar || '—'}), --font-size-ui=${uiMetrics.fontSizeUi}px (composer=${uiMetrics.composerFontSize}px, scale=${uiMetrics.uiFontScale}), --ui-icon-size=${uiMetrics.uiIconSize}px`,
  )
  const pickerLabel = await cdp
    .evaluate(() => (document.querySelector('.model-slot')?.textContent || '').trim().replace(/\s+/g, ' '))
    .catch(() => '')
  if (pickerLabel) {
    logger.log(`[${demo.id}] ModelPicker active: ${pickerLabel}`)
  }

  if (overrides.background === false) {
    await ensureWindowFocused(cdp, { pid: trackedPid, tryActivate: true, logger })
  } else {
    logger.log(`[${demo.id}] Background capture mode active (not stealing macOS focus).`)
  }
  await sleep(400)

  // Snapshot existing project document IDs & versions before sending prompts so
  // the end-of-take Showcase Walkthrough knows every LLM-created / modified file.
  const beforeDocSnapshot = await snapshotProjectDocuments(cdp, projectId)

  // Start recording take via Edzet's own Screen Recorder.
  logger.log(`[${demo.id}] Starting recording take...`)
  const recordingStartedAtMs = Date.now()
  const startedTake = await rpcCall(cdp, 'RecorderService', 'StartRecording', [
    {
      hideFloatingHud: true,
      fps: 30,
      desktopAudio: false,
      microphone: false,
      title: `${demo.id} — ${demo.title}`,
    },
  ])
  let takeId = startedTake?.takeId || null
  let recordingActive = true
  let rawDetail = null
  let showcaseReport = { performed: false, startRelMs: null, endRelMs: null, files: [] }
  const turnReports = []

  try {
    await sleep(600)

    // Execute one or multiple turns in a single continuous take.
    for (let i = 0; i < prompts.length; i++) {
      const promptText = prompts[i]
      logger.log(`[${demo.id}] Turn ${i + 1}/${prompts.length}: typing ${promptText.length} chars via DOM InputEvent...`)
      const cursorBeforeSend = await getEventCursor(cdp)
      await typePromptViaDomInput(cdp, promptText, { delayMs: typingDelayMs })
      await sleep(250)
      await clickSendButton(cdp)
      logger.log(`[${demo.id}] Turn ${i + 1}/${prompts.length}: waiting for AI completion (timeout=${formatTimeoutMs(timeoutMs)})...`)
      const turnRes = await waitForAiRunCompletion(cdp, {
        sinceSeq: cursorBeforeSend,
        timeoutMs,
        demoId: demo.id,
        threadId,
        pid: trackedPid,
        projectDir,
        logger,
      })
      turnReports.push(turnRes)
    }

    // Automatic End-of-Take Showcase Walkthrough of every LLM-created / modified
    // non-browser file while recording is still active (protected at 1x in Auto-Trim).
    if (showcaseConfig.enabled) {
      showcaseReport = await showcaseCreatedFiles(cdp, {
        projectId,
        beforeSnapshot: beforeDocSnapshot,
        showcaseConfig,
        recordingStartedAtMs,
        demoId: demo.id,
        logger,
      })
    }

    if (demo.postActions?.length) {
      logger.log(`[${demo.id}] Running ${demo.postActions.length} post-action(s)...`)
      await runPostActions(cdp, demo.postActions, docs, demo.setup?.seedFiles)
    }

    await sleep(600)
    logger.log(`[${demo.id}] Stopping recording...`)
    rawDetail = await rpcCall(cdp, 'RecorderService', 'StopRecording', [])
    recordingActive = false
    takeId = rawDetail?.meta?.takeId || takeId
    if (!takeId) {
      throw new Error('StopRecording did not return a takeId')
    }
  } catch (err) {
    if (recordingActive) {
      await rpcCall(cdp, 'RecorderService', 'CancelRecording', []).catch(() => {})
    }
    throw err
  }

  // Inspect created project files and sub-agents after recording has stopped (zero recording delay).
  const createdFiles = []
  try {
    const walk = (dir, prefix = '') => {
      for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
        if (entry.name.startsWith('.')) continue
        const full = path.join(dir, entry.name)
        const rel = prefix ? `${prefix}/${entry.name}` : entry.name
        if (entry.isDirectory()) {
          walk(full, rel)
        } else if (entry.isFile()) {
          const stat = fs.statSync(full)
          createdFiles.push({ path: rel, bytes: stat.size })
        }
      }
    }
    if (fs.existsSync(projectDir)) walk(projectDir)
  } catch {
    // Best-effort diagnostics.
  }
  const finalDocs = projectId
    ? (await rpcCall(cdp, 'WritingService', 'ListProjectDocuments', [projectId]).catch(() => [])) || []
    : []
  const subagentSummary = turnReports.flatMap(r => r.subagents || [])
  const totalWakes = turnReports.reduce((acc, r) => acc + (r.wakeCount || 0), 0)
  logger.log(
    `[${demo.id}] Project files (${createdFiles.length}): ${createdFiles.map(f => `${f.path} (${f.bytes}B)`).join(', ') || 'none'}`,
  )
  if (finalDocs.length > 0) {
    logger.log(
      `[${demo.id}] Project documents (${finalDocs.length}): ${finalDocs.map(d => `${d.title || d.path || d.id} [${d.kind || 'document'}]`).join(', ')}`,
    )
  }
  if (subagentSummary.length > 0 || totalWakes > 0) {
    logger.log(
      `[${demo.id}] Sub-agents (${subagentSummary.length}, wakes=${totalWakes}): ${subagentSummary.map(s => `${s.role || 'general'}:${s.title || s.taskId}=${s.status}`).join(', ')}`,
    )
  }

  const rawDurationSec = Number(((rawDetail?.meta?.durationMediaMs || 0) / 1000).toFixed(2))
  const markerList = Array.isArray(rawDetail?.markers) ? rawDetail.markers : []
  const markerCount = rawDetail?.meta?.markerCount ?? markerList.length
  const markerBreakdown = {}
  for (const m of markerList) {
    const key = String(m?.type || 'unknown')
    markerBreakdown[key] = (markerBreakdown[key] || 0) + 1
  }
  const markerSummary = Object.entries(markerBreakdown)
    .map(([k, v]) => `${k}=${v}`)
    .join(', ')
  logger.log(
    `[${demo.id}] Raw take: ${rawDurationSec}s (${rawDetail?.meta?.capture?.width || 0}x${rawDetail?.meta?.capture?.height || 0}), ${markerCount} marker(s)${markerSummary ? ` [${markerSummary}]` : ''}`,
  )

  // Analyze activity, auto-trim, protect showcase at 1x, configure frameless canvas, and export MP4.
  const rawDurationMs = Math.round(Number(rawDetail?.meta?.durationMediaMs || 0))
  const workPhaseDurationMs =
    showcaseReport.performed && Number.isFinite(showcaseReport.startRelMs)
      ? Math.min(rawDurationMs, showcaseReport.startRelMs)
      : rawDurationMs

  const autoTrimOpts = buildAutoTrimOptions({
    preset,
    workPhaseDurationMs,
    demoOverrides: demo.autoTrimOverrides,
    defaultOverrides: defaults.autoTrimOverrides,
  })

  logger.log(
    `[${demo.id}] Analyzing activity & applying Auto-Trim (preset=${preset}${autoTrimOpts.categories ? `, categoryOverrides=${Object.keys(autoTrimOpts.categories).join(',')}` : ''})...`,
  )
  await rpcCall(cdp, 'RecorderService', 'AnalyzeTakeActivity', [takeId], 180000)
  let trimmedCuts = await rpcCall(
    cdp,
    'RecorderService',
    'AutoTrim',
    [takeId, autoTrimOpts],
    120000,
  )

  if (showcaseReport.performed && rawDurationMs > 0) {
    let protectStartMs = Number.isFinite(showcaseReport.startRelMs) ? showcaseReport.startRelMs : 0
    if (protectStartMs >= rawDurationMs && showcaseReport.wallDurationMs > 0) {
      protectStartMs = Math.max(0, rawDurationMs - showcaseReport.wallDurationMs - 600)
    }
    protectStartMs = Math.max(0, Math.min(rawDurationMs, protectStartMs))
    const protectEndMs = rawDurationMs
    if (protectEndMs > protectStartMs) {
      trimmedCuts = protectRangeInCuts(trimmedCuts, protectStartMs, protectEndMs)
      logger.log(
        `[${demo.id}] Protected Showcase Walkthrough at 1x real time (${(protectStartMs / 1000).toFixed(1)}s..${(protectEndMs / 1000).toFixed(1)}s).`,
      )
    }
  }

  const framelessCuts = {
    ...trimmedCuts,
    takeId,
    canvas: {
      ...(trimmedCuts?.canvas || {}),
      aspectRatio: 'source',
      paddingPct: 0,
      cornerRadiusPx: 0,
      shadow: 'none',
      outro: null,
      excludeRecordingHud: true,
    },
    camera: [],
  }
  await rpcCall(cdp, 'RecorderService', 'SaveCuts', [takeId, framelessCuts])

  const tmpExportPath = path.join(dirs.exportsDir, `${demo.id}-${Date.now()}.mp4`)
  const exportCursor = await getEventCursor(cdp)
  logger.log(`[${demo.id}] Exporting frameless web MP4...`)
  const job = await rpcCall(cdp, 'RecorderService', 'StartExport', [
    {
      takeId,
      outputPath: tmpExportPath,
      aspectRatio: 'source',
      format: 'mp4',
      exportProfile: 'web',
      includeAudio: false,
      endCard: null,
    },
  ])

  let exportedPath = job?.outputPath || tmpExportPath
  if (job?.status !== 'done') {
    const doneEvt = await waitForExportCompletion(cdp, {
      jobId: job?.jobId,
      sinceSeq: exportCursor,
      timeoutMs: 240000,
    })
    exportedPath = doneEvt?.outputPath || exportedPath
  }

  atomicCopyFile(exportedPath, outVideo)

  // Extract poster PNG from the exported video's final frame via RecorderService.ExtractFrame.
  logger.log(`[${demo.id}] Extracting end-frame poster PNG...`)
  const resolvedExportedPath = fs.existsSync(exportedPath) ? fs.realpathSync(exportedPath) : exportedPath
  const frameRes = await rpcCall(cdp, 'RecorderService', 'ExtractFrame', [
    {
      sourcePath: resolvedExportedPath,
      atMs: 'end',
    },
  ])
  if (!frameRes?.outputPath || !fs.existsSync(frameRes.outputPath)) {
    throw new Error(`RecorderService.ExtractFrame did not produce a PNG for ${demo.id}`)
  }
  atomicCopyFile(frameRes.outputPath, outPoster)

  const probe = probeVideo(outVideo)
  if (probe.hasAudio) {
    throw new Error(`Expected silent MP4 (no audio stream) for ${demo.id}, but audio stream was present`)
  }

  const posterDims = readPngDimensions(outPoster) || { width: probe.width, height: probe.height }
  const sitePublicRoot = path.resolve(repoRoot, 'site', 'public')
  const isUnderSitePublic =
    outVideo.startsWith(sitePublicRoot + path.sep) || outPoster.startsWith(sitePublicRoot + path.sep)

  let htmlSynced = false
  if (syncHtml && isUnderSitePublic) {
    const indexHtmlPath = path.join(sitePublicRoot, 'index.html')
    if (fs.existsSync(indexHtmlPath) && posterDims.width > 0 && posterDims.height > 0) {
      const syncRes = syncPosterDimensionsInFile(indexHtmlPath, demo.id, posterDims.width, posterDims.height)
      htmlSynced = syncRes.updated
      logger.log(
        `[${demo.id}] HTML poster sync (${path.relative(repoRoot, indexHtmlPath)} #${demo.id}): ${
          syncRes.updated
            ? `updated width="${posterDims.width}" height="${posterDims.height}"`
            : `already ${posterDims.width}x${posterDims.height} (or no matching article)`
        }`,
      )
    }
  }

  let keyframes = []
  if (overrides.keyframes) {
    keyframes = extractKeyframesWithFfmpeg(
      outVideo,
      path.resolve(overrides.keyframes),
      demo.id,
      probe.durationSec,
    )
  }

  const breakdown = computeCutsBreakdown(framelessCuts, probe.durationSec)
  const previewUrl = isUnderSitePublic ? `http://127.0.0.1:4321/#${demo.id}` : null

  logger.log(
    `[${demo.id}] Done -> work ${breakdown.workRawSec}s -> ${breakdown.workTrimmedSec}s | showcase 1x: ${breakdown.showcaseDurationSec}s | total MP4: ${probe.durationSec}s (${formatBytes(probe.bytes)}, ${probe.width}x${probe.height} ${probe.codec} @ ${probe.fps}fps, audio=none)`,
  )
  if (previewUrl) {
    logger.log(`[${demo.id}] Preview -> ${previewUrl}`)
  }

  return {
    id: demo.id,
    title: demo.title,
    outVideo,
    outPoster,
    probe,
    posterDims,
    rawDurationSec,
    breakdown,
    htmlSynced,
    previewUrl,
    markerCount,
    markerBreakdown,
    windowGeo,
    uiMetrics,
    createdFiles,
    finalDocs,
    showcaseReport,
    subagentSummary,
    totalWakes,
    posterBytes: fs.statSync(outPoster).size,
    keyframes,
  }
}
