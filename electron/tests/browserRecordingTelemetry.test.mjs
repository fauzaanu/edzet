import assert from 'node:assert/strict';
import { EventEmitter } from 'node:events';
import test from 'node:test';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const {
  BrowserTabManager,
  buildRecordingFocusTelemetryScript,
  buildRecordingFocusTelemetryTeardownScript,
} = require('../dist/browserTabs.js');
const { OriginPolicy } = require('../dist/urlPolicy.js');

class FakeBridge {
  constructor() {
    this.handlers = new Map();
    this.notifications = [];
  }

  handle(method, fn) {
    this.handlers.set(method, fn);
  }

  onNotification(_method, _fn) {}

  notify(method, params) {
    this.notifications.push({ method, params });
  }

  isConnected() {
    return true;
  }

  async invoke(method, params) {
    const fn = this.handlers.get(method);
    if (!fn) throw new Error(`No handler registered for ${method}`);
    return await fn(params);
  }
}

function createFakeSession() {
  const emitter = new EventEmitter();
  return Object.assign(emitter, {
    setUserAgent: () => {},
    webRequest: {
      onBeforeSendHeaders: () => {},
      onBeforeRequest: () => {},
    },
    clearStorageData: async () => {},
    clearCache: async () => {},
  });
}

function createFakeWindow(width = 1600, height = 900) {
  const winEmitter = new EventEmitter();
  const hostWc = Object.assign(new EventEmitter(), {
    id: 1,
    isDestroyed: () => false,
    isFocused: () => true,
    focus: () => {},
  });
  return Object.assign(winEmitter, {
    webContents: hostWc,
    contentView: {
      addChildView: () => {},
      removeChildView: () => {},
    },
    isDestroyed: () => false,
    isFocused: () => true,
    getContentSize: () => [width, height],
    getContentBounds: () => ({ x: 0, y: 0, width, height }),
  });
}

function createHarness() {
  const bridge = new FakeBridge();
  const mainWin = createFakeWindow(1600, 900);
  const fakeSession = createFakeSession();
  const originPolicy = new OriginPolicy();
  originPolicy.blockOriginUrl('http://127.0.0.1:43210');

  let nextWcId = 300;
  const createdViews = [];

  const createWebContentsView = () => {
    const wcId = nextWcId++;
    const wcEmitter = new EventEmitter();
    const dbgEmitter = new EventEmitter();
    let destroyed = false;
    let url = 'about:blank';
    let debuggerAttached = false;
    let attachCount = 0;
    const executedScripts = [];

    const wc = Object.assign(wcEmitter, {
      id: wcId,
      isDestroyed: () => destroyed,
      isFocused: () => false,
      focus: () => {},
      setUserAgent: () => {},
      getUserAgent: () => 'Mozilla/5.0 Chrome/136.0.0.0 Safari/537.36',
      setZoomFactor: () => {},
      setAudioMuted: () => {},
      loadURL: async (targetUrl) => {
        url = targetUrl;
      },
      reload: () => {},
      reloadIgnoringCache: () => {},
      stop: () => {},
      getURL: () => url,
      setURLForTest: (nextUrl) => {
        url = nextUrl;
      },
      getTitle: () => '',
      executeJavaScript: async (script) => {
        executedScripts.push(script);
        return undefined;
      },
      navigationHistory: {
        canGoBack: () => false,
        canGoForward: () => false,
        goBack: () => {},
        goForward: () => {},
      },
      setWindowOpenHandler: () => {},
      enableDeviceEmulation: () => {},
      disableDeviceEmulation: () => {},
      findInPage: () => 1,
      stopFindInPage: () => {},
      openDevTools: () => {},
      inspectElement: () => {},
      close: () => {
        destroyed = true;
        wcEmitter.emit('destroyed');
      },
      debugger: Object.assign(dbgEmitter, {
        isAttached: () => debuggerAttached,
        attach: () => {
          debuggerAttached = true;
          attachCount += 1;
        },
        detach: () => {
          debuggerAttached = false;
        },
        sendCommand: async () => ({}),
      }),
      executedScripts,
      attachCount: () => attachCount,
    });

    const view = {
      webContents: wc,
      setVisible: () => {},
      setBounds: () => {},
    };
    createdViews.push(view);
    return view;
  };

  const manager = new BrowserTabManager({
    bridge,
    getMainWindow: () => mainWin,
    originPolicy,
    isHeadlessTest: true,
    createWebContentsView,
    getSessionFromPartition: () => fakeSession,
  });
  manager.registerHandlers();
  return { bridge, manager, createdViews };
}

test('browser.setRecordingTelemetryEnabled injects read-only telemetry without wc.debugger, maps coords, and tears down cleanly', async () => {
  const { bridge, manager, createdViews } = createHarness();
  await bridge.invoke('browser.openTab', {
    tabId: 'tab-1',
    url: 'https://studio.example.com/generate',
    visible: true,
    bounds: { x: 200, y: 100, width: 1000, height: 700 },
  });
  const wc = createdViews[0].webContents;
  assert.equal(wc.executedScripts.length, 0, 'must not inject telemetry while recording is inactive');
  assert.equal(wc.debugger.isAttached(), false);
  assert.equal(wc.attachCount(), 0);

  // Enable recording telemetry
  const enableRes = await bridge.invoke('browser.setRecordingTelemetryEnabled', { active: true });
  assert.deepEqual(enableRes, { ok: true, active: true });
  assert.equal(manager.isRecordingTelemetryEnabled(), true);
  assert.equal(wc.executedScripts.length, 1);
  assert.equal(wc.debugger.isAttached(), false, 'wc.debugger must stay detached');
  assert.equal(wc.attachCount(), 0, 'wc.debugger.attach must never be called');

  // Extract random unforgeable channel prefix from the injected script
  const match = wc.executedScripts[0].match(/var PREFIX = ("__EDZET_REC_FOCUS__:[^"]+");/);
  assert.ok(match, 'injected script must contain unique recording focus channel prefix');
  const prefix = JSON.parse(match[1]);

  // Simulate semantic composer focus message emitted from webpage
  wc.emit('console-message', {
    message:
      prefix +
      JSON.stringify({
        kind: 'focus',
        focusKind: 'composer',
        label: 'form',
        vw: 1000,
        vh: 700,
        containerRect: [200, 500, 600, 140],
        targetRect: [220, 520, 460, 80],
      }),
  });

  const focusNotifs = bridge.notifications.filter((n) => n.method === 'browser.recordingFocusRect');
  assert.equal(focusNotifs.length, 1);
  const ev = focusNotifs[0].params;
  assert.equal(ev.type, 'browser_focus_rect');
  assert.equal(ev.pane, 'workspace');
  assert.equal(ev.focusKind, 'composer');
  assert.equal(ev.label, 'form');
  // Window is 1600x900, tab bounds=(200,100,1000,700), containerRect=(200,500,600,140)
  // => window px=(400, 600, 600, 140) => norm=(0.25, 0.6667, 0.375, 0.1556)
  assert.ok(Math.abs(ev.rect[0] - 0.25) < 1e-4);
  assert.ok(Math.abs(ev.rect[1] - 600 / 900) < 1e-4);
  assert.ok(Math.abs(ev.rect[2] - 0.375) < 1e-4);
  assert.ok(Math.abs(ev.rect[3] - 140 / 900) < 1e-4);
  assert.equal(ev.targetRect.length, 4);

  // Simulate blur/submit message
  wc.emit('console-message', {
    message: prefix + JSON.stringify({ kind: 'blur', focusKind: 'page', label: 'submit' }),
  });
  const afterBlur = bridge.notifications.filter((n) => n.method === 'browser.recordingFocusRect');
  assert.equal(afterBlur.length, 2);
  assert.equal(afterBlur[1].params.type, 'browser_focus_blur');
  assert.equal(afterBlur[1].params.focusKind, 'page');

  // Disable recording telemetry -> runs cleanup script and stops forwarding messages
  const disableRes = await bridge.invoke('browser.setRecordingTelemetryEnabled', { active: false });
  assert.deepEqual(disableRes, { ok: true, active: false });
  assert.equal(wc.executedScripts.length, 2);
  assert.match(wc.executedScripts[1], /__edzetRecFocusCleanup/);

  wc.emit('console-message', {
    message:
      prefix +
      JSON.stringify({
        kind: 'focus',
        focusKind: 'card',
        label: 'section',
        vw: 1000,
        vh: 700,
        containerRect: [100, 100, 400, 200],
        targetRect: [120, 120, 360, 160],
      }),
  });
  const afterDisable = bridge.notifications.filter((n) => n.method === 'browser.recordingFocusRect');
  assert.equal(afterDisable.length, 2, 'must ignore telemetry after recording stops');
  assert.equal(wc.debugger.isAttached(), false);
  assert.equal(wc.attachCount(), 0);
});

test('recording telemetry strictly skips sensitive auth origins and tears down on auth navigation', async () => {
  const { bridge, createdViews } = createHarness();
  await bridge.invoke('browser.openTab', {
    tabId: 'auth-tab',
    url: 'https://accounts.google.com/v3/signin',
    visible: true,
    bounds: { x: 0, y: 0, width: 1200, height: 800 },
  });
  const authWc = createdViews[0].webContents;

  await bridge.invoke('browser.setRecordingTelemetryEnabled', { active: true });
  assert.equal(authWc.executedScripts.length, 0, 'must NEVER inject into accounts.google.com');
  assert.equal(authWc.debugger.isAttached(), false);
  assert.equal(authWc.attachCount(), 0);

  // Also test navigating from a normal site to a login.* auth origin tears down immediately
  await bridge.invoke('browser.openTab', {
    tabId: 'normal-tab',
    url: 'https://app.example.com/dashboard',
    visible: true,
    bounds: { x: 0, y: 0, width: 1200, height: 800 },
  });
  const normalWc = createdViews[1].webContents;
  normalWc.emit('did-finish-load');
  assert.equal(normalWc.executedScripts.length, 1, 'injected on visible normal tab after load while recording');
  const match = normalWc.executedScripts[0].match(/var PREFIX = ("__EDZET_REC_FOCUS__:[^"]+");/);
  const prefix = JSON.parse(match[1]);

  normalWc.setURLForTest('https://login.microsoftonline.com/oauth2/authorize');
  normalWc.emit('will-navigate', { preventDefault: () => {} }, 'https://login.microsoftonline.com/oauth2/authorize');
  assert.equal(normalWc.executedScripts.length, 2, 'must run teardown script on auth navigation');
  assert.match(normalWc.executedScripts[1], /__edzetRecFocusCleanup/);

  // Even a stray message from an auth URL must be dropped
  normalWc.emit('console-message', {
    message:
      prefix +
      JSON.stringify({
        kind: 'focus',
        focusKind: 'form',
        label: 'form',
        vw: 1200,
        vh: 800,
        containerRect: [300, 200, 400, 300],
        targetRect: [320, 240, 360, 40],
      }),
  });
  const focusNotifs = bridge.notifications.filter(
    (n) => n.method === 'browser.recordingFocusRect' && n.params.type === 'browser_focus_rect',
  );
  assert.equal(focusNotifs.length, 0);
  assert.equal(normalWc.debugger.isAttached(), false);
  assert.equal(normalWc.attachCount(), 0);
});

test('buildRecordingFocusTelemetryScript is strictly read-only and never reads input values or text content', () => {
  const script = buildRecordingFocusTelemetryScript('__TEST__:');
  assert.equal(/\.value\b/.test(script), false, 'must never read input .value');
  assert.equal(/\.innerText\b|\.textContent\b|\.innerHTML\b/.test(script), false, 'must never read page text');
  assert.match(script, /__edzetRecFocusCleanup/);
  assert.match(buildRecordingFocusTelemetryTeardownScript(), /__edzetRecFocusCleanup/);
});
