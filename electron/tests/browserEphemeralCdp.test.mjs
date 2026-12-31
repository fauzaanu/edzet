import assert from 'node:assert/strict';
import { EventEmitter } from 'node:events';
import test from 'node:test';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const { BrowserTabManager } = require('../dist/browserTabs.js');
const { OriginPolicy, isSensitiveAuthUrl } = require('../dist/urlPolicy.js');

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
  let beforeRequestHandler = null;
  return Object.assign(emitter, {
    setUserAgent: () => {},
    webRequest: {
      onBeforeSendHeaders: () => {},
      onBeforeRequest: (fn) => {
        beforeRequestHandler = fn;
      },
    },
    clearStorageData: async () => {},
    clearCache: async () => {},
    runBeforeRequest: (details) =>
      new Promise((resolve) => {
        if (!beforeRequestHandler) {
          resolve({ cancel: false });
          return;
        }
        beforeRequestHandler(details, (resp) => resolve(resp || { cancel: false }));
      }),
  });
}

function createFakeWindow() {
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
    getContentSize: () => [1280, 840],
  });
}

function createHarness() {
  const bridge = new FakeBridge();
  const mainWin = createFakeWindow();
  const fakeSession = createFakeSession();
  const originPolicy = new OriginPolicy();
  originPolicy.blockOriginUrl('http://127.0.0.1:43210');

  let nextWcId = 200;
  const createdViews = [];

  const createWebContentsView = () => {
    const wcId = nextWcId++;
    const wcEmitter = new EventEmitter();
    const dbgEmitter = new EventEmitter();
    let destroyed = false;
    let url = 'about:blank';
    let debuggerAttached = false;
    let attachCount = 0;
    let detachCount = 0;
    let nextScriptId = 1;
    const sentCommands = [];
    const lifecycleLog = [];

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
        lifecycleLog.push(`loadURL:${targetUrl}:attached=${debuggerAttached}`);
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
      capturePage: async () => ({
        isEmpty: () => false,
        toJPEG: () => Buffer.from('fake-jpeg-bytes'),
      }),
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
          lifecycleLog.push('debugger.attach');
        },
        detach: () => {
          debuggerAttached = false;
          detachCount += 1;
          lifecycleLog.push('debugger.detach');
        },
        sendCommand: async (method, params) => {
          sentCommands.push({ method, params, attachedAtCall: debuggerAttached });
          lifecycleLog.push(`cmd:${method}`);
          if (method === 'Page.addScriptToEvaluateOnNewDocument') {
            return { identifier: String(nextScriptId++) };
          }
          return {};
        },
      }),
      stats: () => ({
        attachCount,
        detachCount,
        sentCommands: [...sentCommands],
        lifecycleLog: [...lifecycleLog],
      }),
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

  return { bridge, manager, fakeSession, createdViews, originPolicy };
}

test('isSensitiveAuthUrl identifies major auth origins without false positives', () => {
  assert.equal(isSensitiveAuthUrl('https://accounts.google.com/v3/signin'), true);
  assert.equal(isSensitiveAuthUrl('https://accounts.youtube.com/accounts/CheckConnection'), true);
  assert.equal(isSensitiveAuthUrl('https://ogs.google.com/widget/app/so'), true);
  assert.equal(isSensitiveAuthUrl('https://login.microsoftonline.com/common/oauth2/v2.0/authorize'), true);
  assert.equal(isSensitiveAuthUrl('https://appleid.apple.com/auth/authorize'), true);
  assert.equal(isSensitiveAuthUrl('https://tenant.auth0.com/u/login'), true);
  assert.equal(isSensitiveAuthUrl('https://github.com/login'), true);

  assert.equal(isSensitiveAuthUrl('https://example.com/'), false);
  assert.equal(isSensitiveAuthUrl('https://accounts.google.com.evil.com/'), false);
  assert.equal(isSensitiveAuthUrl('https://github.com/edzet/edzet'), false);
  assert.equal(isSensitiveAuthUrl('about:blank'), false);
});

test('normal human tab open, navigation, and viewport preview never attach wc.debugger', async () => {
  const { bridge, manager, createdViews } = createHarness();

  try {
    await bridge.invoke('browser.openTab', {
      tabId: 'tab-human',
      url: 'https://example.com/home',
      visible: true,
      bounds: { x: 0, y: 0, width: 1000, height: 700 },
    });
    const wc = createdViews[0].webContents;
    assert.equal(wc.debugger.isAttached(), false);

    await bridge.invoke('browser.navigate', {
      tabId: 'tab-human',
      url: 'https://example.org/docs',
    });
    wc.emit('did-start-navigation', {}, 'https://example.org/docs', false, true);
    wc.emit('did-navigate', {}, 'https://example.org/docs');
    wc.emit('did-finish-load');

    const preview = await bridge.invoke('browser.captureViewportPreview', {
      tabId: 'tab-human',
    });
    assert.ok(preview.dataUrl.startsWith('data:image/jpeg;base64,'));
    assert.equal(wc.debugger.isAttached(), false);
    assert.equal(wc.stats().attachCount, 0);
  } finally {
    manager.shutdownAll();
  }
});

test('CDP attaches on demand and removes tracked new-document scripts before detaching', async () => {
  const { bridge, manager, createdViews } = createHarness();

  try {
    await bridge.invoke('browser.openTab', {
      tabId: 'tab-ai',
      url: 'https://example.com/app',
      visible: true,
    });
    const wc = createdViews[0].webContents;
    assert.equal(wc.debugger.isAttached(), false);

    await bridge.invoke('browser.cdpSendCommand', {
      tabId: 'tab-ai',
      method: 'Runtime.addBinding',
      params: { name: '__edzetAnnotationEvent' },
    });
    const addRes = await bridge.invoke('browser.cdpSendCommand', {
      tabId: 'tab-ai',
      method: 'Page.addScriptToEvaluateOnNewDocument',
      params: { source: 'window.__test = true;' },
    });
    assert.equal(addRes.identifier, '1');
    assert.equal(wc.debugger.isAttached(), true);

    await bridge.invoke('browser.cdpDetach', { tabId: 'tab-ai' });
    assert.equal(wc.debugger.isAttached(), false);

    const log = wc.stats().lifecycleLog;
    const removeScriptIdx = log.indexOf('cmd:Page.removeScriptToEvaluateOnNewDocument');
    const removeBindingIdx = log.indexOf('cmd:Runtime.removeBinding');
    const detachIdx = log.indexOf('debugger.detach');
    assert.ok(removeScriptIdx >= 0, 'expected Page.removeScriptToEvaluateOnNewDocument on detach');
    assert.ok(removeBindingIdx >= 0, 'expected Runtime.removeBinding on detach');
    assert.ok(removeScriptIdx < detachIdx, 'script removal must occur before debugger.detach()');
    assert.ok(removeBindingIdx < detachIdx, 'binding removal must occur before debugger.detach()');
  } finally {
    manager.shutdownAll();
  }
});

test('navigating to accounts.google.com immediately cleans up scripts and detaches debugger before commit', async () => {
  const { bridge, manager, createdViews } = createHarness();

  try {
    await bridge.invoke('browser.openTab', {
      tabId: 'tab-auth',
      url: 'https://example.com/',
      visible: true,
    });
    const wc = createdViews[0].webContents;

    // 1. Direct browser.navigate to accounts.google.com detaches BEFORE loadURL.
    await bridge.invoke('browser.cdpSendCommand', {
      tabId: 'tab-auth',
      method: 'Page.addScriptToEvaluateOnNewDocument',
      params: { source: 'window.__overlay = 1;' },
    });
    assert.equal(wc.debugger.isAttached(), true);

    await bridge.invoke('browser.navigate', {
      tabId: 'tab-auth',
      url: 'https://accounts.google.com/v3/signin',
    });
    assert.equal(wc.debugger.isAttached(), false);
    const log = wc.stats().lifecycleLog;
    assert.ok(
      log.includes('loadURL:https://accounts.google.com/v3/signin:attached=false'),
      `expected debugger detached before loadURL, log=${JSON.stringify(log)}`,
    );
    const detachEvent = bridge.notifications.find(
      (n) => n.method === 'browser.cdpDetached' && n.params.tabId === 'tab-auth' && n.params.reason === 'auth_navigation',
    );
    assert.ok(detachEvent, 'expected browser.cdpDetached notification with reason=auth_navigation');

    // 2. Link click / redirect triggering will-navigate to accounts.google.com detaches synchronously.
    await bridge.invoke('browser.cdpSendCommand', {
      tabId: 'tab-auth',
      method: 'Page.addScriptToEvaluateOnNewDocument',
      params: { source: 'window.__overlay = 2;' },
    });
    assert.equal(wc.debugger.isAttached(), true);

    const willNavEvent = { defaultPrevented: false, preventDefault() { this.defaultPrevented = true; } };
    wc.emit('will-navigate', willNavEvent, 'https://accounts.google.com/o/oauth2/v2/auth');
    assert.equal(willNavEvent.defaultPrevented, false);
    assert.equal(wc.debugger.isAttached(), false);

    // 3. did-start-navigation to login.microsoftonline.com also detaches synchronously.
    await bridge.invoke('browser.cdpSendCommand', {
      tabId: 'tab-auth',
      method: 'Page.addScriptToEvaluateOnNewDocument',
      params: { source: 'window.__overlay = 3;' },
    });
    assert.equal(wc.debugger.isAttached(), true);
    wc.emit('did-start-navigation', {}, 'https://login.microsoftonline.com/common/oauth2/v2.0/authorize', false, true);
    assert.equal(wc.debugger.isAttached(), false);

    const removeCmds = wc
      .stats()
      .sentCommands.filter((c) => c.method === 'Page.removeScriptToEvaluateOnNewDocument');
    assert.equal(removeCmds.length, 3, 'expected all 3 tracked script identifiers to be removed prior to detach');
  } finally {
    manager.shutdownAll();
  }
});

test('ad blocker bypasses sensitive auth origins while preserving normal ad blocking and loopback confinement', async () => {
  const { bridge, manager, fakeSession, createdViews } = createHarness();

  try {
    await bridge.invoke('browser.setAdBlockSnapshot', {
      version: 1,
      enabled: true,
      allowlist: [],
      plainBlockDomains: ['tracker.example.net', 'ogs.google.com'],
      plainAllowDomains: [],
    });

    await bridge.invoke('browser.openTab', {
      tabId: 'tab-adblock',
      url: 'https://news.example.com/article',
      visible: true,
    });
    const wc = createdViews[0].webContents;

    // Normal page blocks ad tracker subresource.
    const blockedOnNews = await fakeSession.runBeforeRequest({
      webContentsId: wc.id,
      resourceType: 'script',
      url: 'https://tracker.example.net/ads.js',
    });
    assert.equal(blockedOnNews.cancel, true, 'expected tracker blocked on normal page');

    // Auth subresource host (ogs.google.com) is bypassed even when embedded on another page.
    const ogsOnNews = await fakeSession.runBeforeRequest({
      webContentsId: wc.id,
      resourceType: 'script',
      url: 'https://ogs.google.com/widget/app/so',
    });
    assert.equal(ogsOnNews.cancel, false, 'expected ogs.google.com auth subresource not to be ad-blocked');

    // When tab is on accounts.google.com, ad blocker is bypassed for all subresources.
    wc.setURLForTest('https://accounts.google.com/v3/signin');
    const subOnGoogleAuth = await fakeSession.runBeforeRequest({
      webContentsId: wc.id,
      resourceType: 'script',
      url: 'https://tracker.example.net/signin-helper.js',
    });
    assert.equal(subOnGoogleAuth.cancel, false, 'expected ad blocker bypassed on accounts.google.com');

    // OriginPolicy loopback confinement MUST still block Edzet MCP loopback even on auth pages!
    const loopbackOnGoogleAuth = await fakeSession.runBeforeRequest({
      webContentsId: wc.id,
      resourceType: 'xhr',
      url: 'http://127.0.0.1:43210/mcp',
    });
    assert.equal(loopbackOnGoogleAuth.cancel, true, 'loopback confinement must stay enforced on auth pages');
  } finally {
    manager.shutdownAll();
  }
});
