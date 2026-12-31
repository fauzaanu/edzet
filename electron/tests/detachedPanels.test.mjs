import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const {
  DETACHED_PANEL_BUILTIN_IDS,
  DetachedPanelManager,
  MIN_DETACHED_HEIGHT,
  MIN_DETACHED_WIDTH,
  buildDetachedPanelTitle,
  buildDetachedPanelUrl,
  isValidDetachedPanelId,
  loadDetachedPanelBounds,
  normalizeDetachedPanelId,
  saveDetachedPanelBoundsSync,
  validateDetachedPanelBounds,
} = require('../dist/detachedPanels.js');
const {
  CORE_CAPABILITY_HEADER,
  CORE_WINDOW_NAME_HEADER,
  createCoreCapabilityHeaderInjector,
  createDebouncedWindowStateSaver,
  createMainWindowSenderGuard,
  drainCoreStdout,
  loadWindowState,
  readCoreHandshakeFromStdout,
  resolveWindowStatePath,
  saveWindowStateSync,
} = require('../dist/main.js');
const { spawn } = require('node:child_process');

const EDZET_ORIGIN = 'http://127.0.0.1:41234';

function createFakeWindow(id, initialBounds = { x: 100, y: 100, width: 520, height: 720 }) {
  const listeners = new Map();
  let destroyed = false;
  let minimized = false;
  let focusCalls = 0;
  let showCalls = 0;
  let restoreCalls = 0;
  let closeCalls = 0;
  let destroyCalls = 0;
  let bounds = { ...initialBounds };

  const emit = (event) => {
    for (const fn of listeners.get(event) ?? []) {
      fn();
    }
  };

  return {
    webContents: { id },
    isDestroyed: () => destroyed,
    isMinimized: () => minimized,
    setMinimized: (val) => {
      minimized = val;
    },
    setBounds: (next) => {
      bounds = { ...next };
      emit('move');
      emit('resize');
    },
    getBounds: () => ({ ...bounds }),
    getNormalBounds: () => ({ ...bounds }),
    restore: () => {
      restoreCalls++;
      minimized = false;
    },
    show: () => {
      showCalls++;
    },
    focus: () => {
      focusCalls++;
    },
    close: () => {
      closeCalls++;
      if (!destroyed) {
        emit('close');
        destroyed = true;
        emit('closed');
      }
    },
    destroy: () => {
      destroyCalls++;
      if (!destroyed) {
        destroyed = true;
        emit('closed');
      }
    },
    on: (event, fn) => {
      if (!listeners.has(event)) listeners.set(event, []);
      listeners.get(event).push(fn);
    },
    stats: () => ({ focusCalls, showCalls, restoreCalls, closeCalls, destroyCalls, destroyed }),
  };
}

test('panel ID allowlist accepts built-ins and valid plugin:* IDs and rejects traversal, URLs, and injection', () => {
  for (const id of DETACHED_PANEL_BUILTIN_IDS) {
    assert.equal(isValidDetachedPanelId(id), true, `expected ${id} valid`);
    assert.equal(normalizeDetachedPanelId(id), id);
  }
  for (const id of ['plugin:notes:scratch', 'plugin:my_plugin-1:panel_a']) {
    assert.equal(isValidDetachedPanelId(id), true, `expected ${id} valid`);
    assert.equal(normalizeDetachedPanelId(id), id);
  }

  const invalid = [
    '',
    '   ',
    ' chat',
    'chat ',
    'CHAT',
    'unknown',
    'https://evil.example',
    'http://127.0.0.1:41234/',
    'javascript:alert(1)',
    '../etc/passwd',
    'chat&evil=1',
    'chat#hash',
    'plugin:',
    'plugin:UPPER:bad',
    'plugin:bad/slash',
    'plugin:bad?query=1',
    'plugin:' + 'a'.repeat(161),
    null,
    undefined,
    42,
    {},
  ];
  for (const bad of invalid) {
    assert.equal(isValidDetachedPanelId(bad), false, `expected reject for ${String(bad)}`);
    assert.throws(() => normalizeDetachedPanelId(bad), /Invalid detached panel ID/i);
  }

  assert.equal(
    buildDetachedPanelUrl(`${EDZET_ORIGIN}/some/path#ignored`, 'citations'),
    `${EDZET_ORIGIN}/?detachedPanel=citations`,
  );
  assert.equal(
    buildDetachedPanelUrl(EDZET_ORIGIN, 'plugin:notes:scratch'),
    `${EDZET_ORIGIN}/?detachedPanel=plugin%3Anotes%3Ascratch`,
  );
  assert.throws(() => buildDetachedPanelUrl('file:///etc/passwd', 'chat'));
  assert.throws(() => buildDetachedPanelUrl(EDZET_ORIGIN, '../evil'));

  assert.equal(buildDetachedPanelTitle('chat'), 'Chat — Edzet');
  assert.equal(buildDetachedPanelTitle('citations', 'Academic Citations'), 'Academic Citations — Edzet');
  assert.equal(buildDetachedPanelTitle('browser', 'Research\nTabs'), 'Research Tabs — Edzet');
  assert.equal(buildDetachedPanelTitle('usage'), 'Usage — Edzet');
  assert.equal(buildDetachedPanelTitle('controls'), 'Controls — Edzet');
});

test('usage and controls are first-class detached panels with expected default sizes and titles', () => {
  assert.ok(DETACHED_PANEL_BUILTIN_IDS.includes('usage'));
  assert.ok(DETACHED_PANEL_BUILTIN_IDS.includes('controls'));
  assert.equal(isValidDetachedPanelId('usage'), true);
  assert.equal(isValidDetachedPanelId('controls'), true);
  assert.equal(buildDetachedPanelTitle('usage'), 'Usage — Edzet');
  assert.equal(buildDetachedPanelTitle('controls'), 'Controls — Edzet');
  assert.equal(buildDetachedPanelUrl(EDZET_ORIGIN, 'usage'), `${EDZET_ORIGIN}/?detachedPanel=usage`);
  assert.equal(buildDetachedPanelUrl(EDZET_ORIGIN, 'controls'), `${EDZET_ORIGIN}/?detachedPanel=controls`);

  const screenLike = {
    getPrimaryDisplay: () => ({ workArea: { x: 0, y: 25, width: 1728, height: 1080 } }),
    getAllDisplays: () => [{ workArea: { x: 0, y: 25, width: 1728, height: 1080 } }],
  };

  assert.deepEqual(loadDetachedPanelBounds('', 'usage', screenLike, true), {
    width: 340,
    height: 480,
  });
  assert.deepEqual(loadDetachedPanelBounds('', 'controls', screenLike, true), {
    width: 320,
    height: 560,
  });

  const usageBounds = validateDetachedPanelBounds(null, screenLike, 'usage');
  assert.equal(usageBounds.width, 340);
  assert.equal(usageBounds.height, 480);

  const controlsBounds = validateDetachedPanelBounds(null, screenLike, 'controls');
  assert.equal(controlsBounds.width, 320);
  assert.equal(controlsBounds.height, 560);
});

test('validateDetachedPanelBounds supports multi-monitor restore and falls back to primary when second monitor disconnects', () => {
  const primaryDisplay = { workArea: { x: 0, y: 25, width: 1728, height: 1080 } };
  const secondaryDisplay = { workArea: { x: 1728, y: 0, width: 2560, height: 1415 } };

  const dualScreen = {
    getPrimaryDisplay: () => primaryDisplay,
    getAllDisplays: () => [primaryDisplay, secondaryDisplay],
  };
  const singleScreen = {
    getPrimaryDisplay: () => primaryDisplay,
    getAllDisplays: () => [primaryDisplay],
  };

  // Saved on external right monitor -> restored verbatim while connected.
  const onSecond = validateDetachedPanelBounds(
    { x: 2100, y: 120, width: 520, height: 780 },
    dualScreen,
    'chat',
  );
  assert.deepEqual(onSecond, { x: 2100, y: 120, width: 520, height: 780 });

  // External monitor disconnected -> gracefully centered on primary display!
  const recovered = validateDetachedPanelBounds(
    { x: 2100, y: 120, width: 520, height: 780 },
    singleScreen,
    'chat',
  );
  assert.equal(recovered.x, Math.round((1728 - 520) / 2));
  assert.equal(recovered.y, 25 + Math.round((1080 - 780) / 2));
  assert.equal(recovered.width, 520);
  assert.equal(recovered.height, 780);

  // Title bar buried above menu bar is pulled back into visible work area.
  const pulledDown = validateDetachedPanelBounds(
    { x: 200, y: -40, width: 480, height: 640 },
    singleScreen,
    'citations',
  );
  assert.equal(pulledDown.y, 25);
  assert.equal(pulledDown.x, 200);

  // Undersized dimensions clamp up to minimum detached dimensions.
  const clampedMin = validateDetachedPanelBounds(
    { x: 100, y: 100, width: 120, height: 100 },
    singleScreen,
    'outline',
  );
  assert.equal(clampedMin.width, MIN_DETACHED_WIDTH);
  assert.equal(clampedMin.height, MIN_DETACHED_HEIGHT);
});

test('detached panel bounds persist inside window-state.json without clobbering main window bounds', () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-detached-state-'));
  const statePath = resolveWindowStatePath(tmpDir);
  const screenLike = {
    getPrimaryDisplay: () => ({ workArea: { x: 0, y: 25, width: 1728, height: 1080 } }),
    getDisplayMatching: () => ({ workArea: { x: 0, y: 25, width: 1728, height: 1080 } }),
    getAllDisplays: () => [{ workArea: { x: 0, y: 25, width: 1728, height: 1080 } }],
  };
  try {
    saveWindowStateSync(statePath, { x: 80, y: 60, width: 1400, height: 880, maximized: false }, false);
    assert.equal(
      saveDetachedPanelBoundsSync(statePath, 'chat', { x: 900, y: 110, width: 490, height: 760 }, false),
      true,
    );
    assert.equal(
      saveDetachedPanelBoundsSync(statePath, 'citations', { x: 400, y: 140, width: 450, height: 680 }, false),
      true,
    );

    // Saving main window state later preserves persisted detached panel bounds!
    saveWindowStateSync(statePath, { x: 100, y: 70, width: 1440, height: 900, maximized: true }, false);
    assert.deepEqual(loadWindowState(statePath, screenLike, false), {
      x: 100,
      y: 70,
      width: 1440,
      height: 900,
      maximized: true,
    });
    assert.deepEqual(loadDetachedPanelBounds(statePath, 'chat', screenLike, false), {
      x: 900,
      y: 110,
      width: 490,
      height: 760,
    });
    assert.deepEqual(loadDetachedPanelBounds(statePath, 'citations', screenLike, false), {
      x: 400,
      y: 140,
      width: 450,
      height: 680,
    });
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test('DetachedPanelManager handles open, focus reuse, close -> dock-back, browser reparenting, and clean quit', () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-detached-mgr-'));
  const statePath = resolveWindowStatePath(tmpDir);
  const created = new Map();
  const events = [];
  const browserHostChanges = [];
  let nextWcId = 100;

  const manager = new DetachedPanelManager({
    getBaseUrl: () => EDZET_ORIGIN,
    getStatePath: () => statePath,
    screen: {
      getPrimaryDisplay: () => ({ workArea: { x: 0, y: 25, width: 1728, height: 1080 } }),
      getAllDisplays: () => [{ workArea: { x: 0, y: 25, width: 1728, height: 1080 } }],
    },
    isHeadlessTest: false,
    createWindow: (spec) => {
      const win = createFakeWindow(nextWcId++, spec.bounds);
      created.set(spec.panelId, { spec, win });
      return win;
    },
    onChanged: (ev) => events.push(ev),
    onBrowserWindowChanged: (win) => browserHostChanges.push(win),
  });

  try {
    // 1. Open Chat detached window.
    const openChat = manager.openDetachedPanel('chat', 'Chat');
    assert.equal(openChat.ok, true);
    assert.equal(openChat.focused, false);
    assert.deepEqual(openChat.detachedPanels, ['chat']);
    assert.equal(created.get('chat').spec.url, `${EDZET_ORIGIN}/?detachedPanel=chat`);

    // 2. Calling openDetachedPanel again focuses existing window instead of spawning a duplicate.
    created.get('chat').win.setMinimized(true);
    const focusChat = manager.openDetachedPanel('chat');
    assert.equal(focusChat.focused, true);
    assert.equal(created.get('chat').win.stats().restoreCalls, 1);
    assert.equal(created.get('chat').win.stats().focusCalls, 1);
    assert.deepEqual(manager.listDetachedPanels(), ['chat']);

    // 3. Moving the window buffers bounds in memory and persists on flush/close.
    created.get('chat').win.setBounds({ x: 300, y: 150, width: 510, height: 740 });
    assert.equal(manager.flushPendingBoundsSync(), true);
    assert.deepEqual(
      loadDetachedPanelBounds(statePath, 'chat', {
        getPrimaryDisplay: () => ({ workArea: { x: 0, y: 25, width: 1728, height: 1080 } }),
        getAllDisplays: () => [{ workArea: { x: 0, y: 25, width: 1728, height: 1080 } }],
      }, false),
      { x: 300, y: 150, width: 510, height: 740 },
    );

    // 4. Open Browser detached window -> triggers reparenting onto detached BrowserWindow.
    manager.openDetachedPanel('browser');
    assert.equal(browserHostChanges.length, 1);
    assert.equal(browserHostChanges[0], created.get('browser').win);
    assert.deepEqual(manager.listDetachedPanels().sort(), ['browser', 'chat']);

    // 5. User closes Browser window directly -> reparents back to null (mainWindow) and notifies main window.
    created.get('browser').win.close();
    assert.equal(browserHostChanges.at(-1), null);
    assert.equal(events.at(-1).panelId, 'browser');
    assert.equal(events.at(-1).action, 'closed');
    assert.deepEqual(events.at(-1).detachedPanels, ['chat']);

    // 6. Explicit dockPanelBack closes Chat window and emits 'docked-back'.
    manager.dockPanelBack('chat');
    assert.equal(events.at(-1).panelId, 'chat');
    assert.equal(events.at(-1).action, 'docked-back');
    assert.deepEqual(manager.listDetachedPanels(), []);

    // 7. Quit with multiple open detached windows destroys all cleanly without emitting dock-back churn.
    manager.openDetachedPanel('citations');
    manager.openDetachedPanel('history');
    const eventCountBeforeQuit = events.length;
    manager.closeAllForQuit();
    assert.deepEqual(manager.listDetachedPanels(), []);
    assert.equal(created.get('citations').win.stats().destroyed, true);
    assert.equal(created.get('history').win.stats().destroyed, true);
    assert.equal(events.length, eventCountBeforeQuit);
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test('capability header injector and IPC sender guard authorize detached panel windows while blocking untrusted views', () => {
  const capToken = 'd'.repeat(64);
  const mainWin = { isDestroyed: () => false, webContents: { id: 1 } };
  const detachedWin = { isDestroyed: () => false, webContents: { id: 42 } };
  const detachedWindows = [detachedWin];

  const inject = createCoreCapabilityHeaderInjector(
    () => mainWin,
    () => EDZET_ORIGIN,
    () => capToken,
    () => detachedWindows,
  );
  const assertSender = createMainWindowSenderGuard(
    () => mainWin,
    () => EDZET_ORIGIN,
    () => detachedWindows,
  );

  // Detached panel window receives X-Edzet-Core-Cap on core origin HTTP and WS requests.
  let out = null;
  inject(
    {
      url: `${EDZET_ORIGIN}/edzet-rpc/call`,
      webContentsId: 42,
      requestHeaders: { 'Content-Type': 'application/json' },
    },
    (res) => {
      out = res;
    },
  );
  assert.equal(out.requestHeaders[CORE_CAPABILITY_HEADER], capToken);
  assert.equal(out.requestHeaders[CORE_WINDOW_NAME_HEADER], 'detached-42');

  // Detached panel window passes IPC sender guard on Edzet origin.
  assert.doesNotThrow(() =>
    assertSender({
      sender: { id: 42 },
      senderFrame: { url: `${EDZET_ORIGIN}/?detachedPanel=chat` },
    }),
  );

  // Detached panel window is STILL blocked on off-origin frames or requests.
  assert.throws(
    () =>
      assertSender({
        sender: { id: 42 },
        senderFrame: { url: 'https://evil.example/' },
      }),
    /not the Edzet main window/i,
  );
  out = null;
  inject(
    {
      url: 'https://evil.example/steal',
      webContentsId: 42,
      requestHeaders: {},
    },
    (res) => {
      out = res;
    },
  );
  assert.deepEqual(out, {});

  // Unrelated WebContentsView (e.g. browser tab webContents id 999) is strictly denied.
  out = null;
  inject(
    {
      url: `${EDZET_ORIGIN}/edzet-rpc/call`,
      webContentsId: 999,
      requestHeaders: {},
    },
    (res) => {
      out = res;
    },
  );
  assert.deepEqual(out, {});
  assert.throws(
    () =>
      assertSender({
        sender: { id: 999 },
        senderFrame: { url: `${EDZET_ORIGIN}/` },
      }),
    /not the Edzet main window/i,
  );
});

test('dynamic file:<docId> detached windows validate IDs, use Document defaults, persist bounds, and dock back cleanly', () => {
  const validIds = ['file:doc-123', 'file:abc_456.edzet', 'file:proj/sub:doc-9'];
  for (const id of validIds) {
    assert.equal(isValidDetachedPanelId(id), true, `expected ${id} valid`);
    assert.equal(normalizeDetachedPanelId(id), id);
  }

  const invalidIds = [
    'file:',
    'file:../etc/passwd',
    'file:/leading-slash',
    'file:trailing-slash/',
    'file:has space',
    'file:bad?query=1',
    'file:bad#hash',
    'file:' + 'x'.repeat(201),
  ];
  for (const bad of invalidIds) {
    assert.equal(isValidDetachedPanelId(bad), false, `expected reject for ${bad}`);
    assert.throws(() => normalizeDetachedPanelId(bad), /Invalid detached panel ID/i);
  }

  assert.equal(
    buildDetachedPanelUrl(EDZET_ORIGIN, 'file:doc-123'),
    `${EDZET_ORIGIN}/?detachedPanel=file%3Adoc-123`,
  );
  assert.equal(buildDetachedPanelTitle('file:doc-123'), 'Document — Edzet');
  assert.equal(buildDetachedPanelTitle('file:doc-123', 'Quarterly Report'), 'Quarterly Report — Edzet');

  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-detached-file-'));
  const statePath = resolveWindowStatePath(tmpDir);
  const screenLike = {
    getPrimaryDisplay: () => ({ workArea: { x: 0, y: 25, width: 1728, height: 1080 } }),
    getAllDisplays: () => [{ workArea: { x: 0, y: 25, width: 1728, height: 1080 } }],
  };
  const created = new Map();
  const events = [];
  let nextWcId = 300;

  const manager = new DetachedPanelManager({
    getBaseUrl: () => EDZET_ORIGIN,
    getStatePath: () => statePath,
    screen: screenLike,
    isHeadlessTest: false,
    createWindow: (spec) => {
      const win = createFakeWindow(nextWcId++, spec.bounds);
      created.set(spec.panelId, { spec, win });
      return win;
    },
    onChanged: (ev) => events.push(ev),
  });

  try {
    // 1. Open detached file window with default 820x680 size and custom title.
    const opened = manager.openDetachedPanel('file:doc-123', 'Project Brief');
    assert.equal(opened.ok, true);
    assert.equal(opened.focused, false);
    assert.deepEqual(opened.detachedPanels, ['file:doc-123']);
    const entry = created.get('file:doc-123');
    assert.equal(entry.spec.title, 'Project Brief — Edzet');
    assert.equal(entry.spec.url, `${EDZET_ORIGIN}/?detachedPanel=file%3Adoc-123`);
    assert.equal(entry.spec.bounds.width, 820);
    assert.equal(entry.spec.bounds.height, 680);

    // 2. Re-opening focuses existing window without creating a duplicate.
    const refocused = manager.openDetachedPanel('file:doc-123', 'Project Brief');
    assert.equal(refocused.focused, true);
    assert.equal(entry.win.stats().focusCalls, 1);

    // 3. Moving/resizing persists bounds under window-state.json upon flush/close.
    entry.win.setBounds({ x: 240, y: 110, width: 900, height: 740 });
    assert.equal(manager.flushPendingBoundsSync(), true);
    assert.deepEqual(
      loadDetachedPanelBounds(statePath, 'file:doc-123', screenLike, false),
      { x: 240, y: 110, width: 900, height: 740 },
    );

    // 4. Docking back closes the window cleanly and emits 'docked-back'.
    const docked = manager.dockPanelBack('file:doc-123');
    assert.equal(docked.ok, true);
    assert.deepEqual(docked.detachedPanels, []);
    assert.equal(events.at(-1).panelId, 'file:doc-123');
    assert.equal(events.at(-1).action, 'docked-back');
    assert.equal(manager.getWindow('file:doc-123'), null);
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test('DetachedPanelManager debounces 50 rapid move/resize events with 0 sync I/O during drag, 1 coalesced async write, and sync flush on close', async () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-detached-debounce-'));
  const statePath = resolveWindowStatePath(tmpDir);
  const screenLike = {
    getPrimaryDisplay: () => ({ workArea: { x: 0, y: 25, width: 1728, height: 1080 } }),
    getAllDisplays: () => [{ workArea: { x: 0, y: 25, width: 1728, height: 1080 } }],
  };
  saveWindowStateSync(statePath, { x: 50, y: 40, width: 1320, height: 860, maximized: false }, false);

  const created = new Map();
  let nextWcId = 500;
  const manager = new DetachedPanelManager({
    getBaseUrl: () => EDZET_ORIGIN,
    getStatePath: () => statePath,
    screen: screenLike,
    isHeadlessTest: false,
    boundsSaveDebounceMs: 60,
    createWindow: (spec) => {
      const win = createFakeWindow(nextWcId++, spec.bounds);
      created.set(spec.panelId, win);
      return win;
    },
  });

  const origReadFileSync = fs.readFileSync;
  const origWriteFileSync = fs.writeFileSync;
  const origRenameSync = fs.renameSync;
  const origPromisesWriteFile = fs.promises.writeFile;
  const origPromisesRename = fs.promises.rename;

  let syncReadCount = 0;
  let syncWriteCount = 0;
  let syncRenameCount = 0;
  let asyncWriteCount = 0;
  let asyncRenameCount = 0;

  try {
    // Open window once (lazily populates in-memory bounds cache).
    manager.openDetachedPanel('chat');
    const chatWin = created.get('chat');

    fs.readFileSync = (...args) => {
      if (String(args[0] ?? '').startsWith(statePath)) syncReadCount += 1;
      return origReadFileSync(...args);
    };
    fs.writeFileSync = (...args) => {
      if (String(args[0] ?? '').startsWith(statePath)) syncWriteCount += 1;
      return origWriteFileSync(...args);
    };
    fs.renameSync = (...args) => {
      if (String(args[1] ?? '').startsWith(statePath)) syncRenameCount += 1;
      return origRenameSync(...args);
    };
    fs.promises.writeFile = async (...args) => {
      if (String(args[0] ?? '').startsWith(statePath)) asyncWriteCount += 1;
      return origPromisesWriteFile(...args);
    };
    fs.promises.rename = async (...args) => {
      if (String(args[1] ?? '').startsWith(statePath)) asyncRenameCount += 1;
      return origPromisesRename(...args);
    };

    // Simulate 50 rapid move/resize frames (each setBounds emits both 'move' and 'resize' = 100 events).
    for (let i = 1; i <= 50; i += 1) {
      chatWin.setBounds({ x: 100 + i, y: 80 + i, width: 500 + i, height: 700 + i });
    }

    // Zero synchronous disk reads/writes during drag!
    assert.equal(syncReadCount, 0, 'expected 0 sync reads during 50 rapid move/resize events');
    assert.equal(syncWriteCount, 0, 'expected 0 sync writes during 50 rapid move/resize events');
    assert.equal(syncRenameCount, 0, 'expected 0 sync renames during 50 rapid move/resize events');
    assert.equal(asyncWriteCount, 0, 'async write must wait for debounce');

    // Wait past debounce window + async write completion.
    await new Promise((resolve) => setTimeout(resolve, 110));
    await manager.waitForPendingBoundsWrite();

    assert.equal(syncReadCount, 0, 'expected 0 sync reads after async debounce flush');
    assert.equal(syncWriteCount, 0, 'expected 0 sync writes after async debounce flush');
    assert.equal(asyncWriteCount, 1, 'expected exactly 1 coalesced async write');
    assert.equal(asyncRenameCount, 1, 'expected exactly 1 atomic async rename');

    // Verify latest bounds persisted AND main window bounds preserved.
    const saved = JSON.parse(origReadFileSync(statePath, 'utf8'));
    assert.deepEqual(saved.detachedPanels.chat, { x: 150, y: 130, width: 550, height: 750 });
    assert.equal(saved.width, 1320);
    assert.equal(saved.height, 860);

    // Move again and immediately close before debounce expires -> sync flush persists latest bounds!
    chatWin.setBounds({ x: 220, y: 140, width: 610, height: 790 });
    chatWin.close();
    assert.equal(syncWriteCount, 1, 'closing window with pending bounds must flush synchronously once');
    assert.equal(syncRenameCount, 1, 'closing window must atomically rename once');

    const savedAfterClose = JSON.parse(origReadFileSync(statePath, 'utf8'));
    assert.deepEqual(savedAfterClose.detachedPanels.chat, { x: 220, y: 140, width: 610, height: 790 });
  } finally {
    fs.readFileSync = origReadFileSync;
    fs.writeFileSync = origWriteFileSync;
    fs.renameSync = origRenameSync;
    fs.promises.writeFile = origPromisesWriteFile;
    fs.promises.rename = origPromisesRename;
    manager.closeAllForQuit();
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test('createDebouncedWindowStateSaver coalesces rapid updates into single-flight async writes and flushes sync on close', async () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-main-saver-'));
  const statePath = resolveWindowStatePath(tmpDir);
  let asyncCalls = 0;
  let syncCalls = 0;
  let releaseFirstWrite = null;
  let inFlightNow = 0;
  let maxConcurrent = 0;

  try {
    const saver = createDebouncedWindowStateSaver({
      statePath,
      isHeadlessTest: false,
      debounceMs: 25,
      writeAsync: async (p, st, headless, shouldCommit) => {
        asyncCalls += 1;
        inFlightNow += 1;
        maxConcurrent = Math.max(maxConcurrent, inFlightNow);
        if (asyncCalls === 1) {
          await new Promise((resolve) => {
            releaseFirstWrite = resolve;
          });
        }
        inFlightNow -= 1;
        if (shouldCommit && !shouldCommit()) return false;
        return saveWindowStateSync(p, st, headless);
      },
      writeSync: (p, st, headless) => {
        syncCalls += 1;
        return saveWindowStateSync(p, st, headless);
      },
    });

    for (let i = 0; i < 30; i += 1) {
      saver.schedule({ x: 40 + i, y: 40 + i, width: 1280 + i, height: 840 + i, maximized: false });
    }
    assert.equal(syncCalls, 0);
    await new Promise((resolve) => setTimeout(resolve, 45));
    assert.equal(asyncCalls, 1, '30 rapid schedules must coalesce into 1 async write');

    // Trigger another move while first async write is still mid-flight.
    saver.schedule({ x: 200, y: 120, width: 1400, height: 900, maximized: false });
    await new Promise((resolve) => setTimeout(resolve, 40));
    assert.equal(asyncCalls, 1, 'single-flight guard must not start overlapping async write');

    releaseFirstWrite();
    await saver.waitForIdle();
    assert.equal(asyncCalls, 2, 'single-flight follow-up write must run cleanly after first completes');
    assert.equal(maxConcurrent, 1, 'at most one async write may be in flight at any time');

    const persisted = JSON.parse(fs.readFileSync(statePath, 'utf8'));
    assert.equal(persisted.x, 200);
    assert.equal(persisted.width, 1400);

    // Sync flush on close/quit writes immediately and cancels any pending timer.
    saver.schedule({ x: 310, y: 150, width: 1500, height: 920, maximized: true });
    assert.equal(saver.flushSync(), true);
    assert.equal(syncCalls, 1);
    const afterClose = JSON.parse(fs.readFileSync(statePath, 'utf8'));
    assert.equal(afterClose.x, 310);
    assert.equal(afterClose.maximized, true);
    saver.cancel();
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test('readCoreHandshakeFromStdout and drainCoreStdout drain >64KB post-handshake stdout without deadlocking child process', async () => {
  const script = [
    `process.stdout.write(JSON.stringify({ url: 'http://127.0.0.1:41234', shellWs: 'ws://127.0.0.1:41234/ws', shellToken: 'tok-123' }) + '\\n');`,
    // Write 256 KB (> 64 KB OS pipe buffer) after the handshake line.
    `const chunk = 'x'.repeat(8192) + '\\n';`,
    `let remaining = 32;`,
    `function pump() {`,
    `  while (remaining > 0) {`,
    `    remaining -= 1;`,
    `    if (!process.stdout.write(chunk)) {`,
    `      process.stdout.once('drain', pump);`,
    `      return;`,
    `    }`,
    `  }`,
    `  process.stdout.end();`,
    `}`,
    `setTimeout(pump, 10);`,
  ].join('\n');

  const child = spawn(process.execPath, ['-e', script], {
    stdio: ['ignore', 'pipe', 'pipe'],
  });

  try {
    const reader = readCoreHandshakeFromStdout(child.stdout, 5_000);
    const handshake = await reader.promise;
    assert.equal(handshake.url, 'http://127.0.0.1:41234');
    assert.equal(handshake.shellToken, 'tok-123');

    const exitCode = await new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        child.kill('SIGKILL');
        reject(new Error('child process deadlocked writing >64KB to stdout'));
      }, 4_000);
      child.once('exit', (code) => {
        clearTimeout(timer);
        resolve(code);
      });
    });
    assert.equal(exitCode, 0, 'child writing 256KB post-handshake stdout must exit cleanly');
  } finally {
    if (child.exitCode === null) {
      child.kill('SIGKILL');
    }
  }

  // Direct helper safety check on null/undefined.
  assert.doesNotThrow(() => drainCoreStdout(null));
  assert.doesNotThrow(() => drainCoreStdout(undefined));
});
