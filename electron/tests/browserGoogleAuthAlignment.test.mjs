import assert from 'node:assert/strict';
import { EventEmitter } from 'node:events';
import fs from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const { BrowserTabManager } = require('../dist/browserTabs.js');
const { OriginPolicy } = require('../dist/urlPolicy.js');
const {
  buildCleanBrowserUserAgent,
  buildLowEntropyClientHints,
} = require('../dist/userAgent.js');

const __dirname = path.dirname(fileURLToPath(import.meta.url));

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
  const setUserAgentCalls = [];
  let beforeSendHeadersFilter = null;
  let beforeSendHeadersHandler = null;
  let beforeRequestHandler = null;

  return Object.assign(emitter, {
    setUserAgent: (...args) => {
      setUserAgentCalls.push(args);
    },
    webRequest: {
      onBeforeSendHeaders: (filterOrFn, maybeFn) => {
        if (typeof filterOrFn === 'function') {
          beforeSendHeadersFilter = null;
          beforeSendHeadersHandler = filterOrFn;
        } else {
          beforeSendHeadersFilter = filterOrFn;
          beforeSendHeadersHandler = maybeFn;
        }
      },
      onBeforeRequest: (fn) => {
        beforeRequestHandler = fn;
      },
    },
    clearStorageData: async () => {},
    clearCache: async () => {},
    getSetUserAgentCalls: () => [...setUserAgentCalls],
    getBeforeSendHeadersFilter: () => beforeSendHeadersFilter,
    runBeforeSendHeaders: (details) =>
      new Promise((resolve) => {
        if (!beforeSendHeadersHandler) {
          resolve({});
          return;
        }
        beforeSendHeadersHandler(details, (resp) => resolve(resp || {}));
      }),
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

function createFakeHostWindow() {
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

function createHarness({
  isHeadlessTest = true,
  nativeElectronUserAgent = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Edzet/0.6.1 Chrome/156.0.8078.159 Electron/45.8.2 Safari/537.36',
} = {}) {
  const bridge = new FakeBridge();
  const mainWin = createFakeHostWindow();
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
    const uaCalls = [];
    let windowOpenHandler = null;

    const wc = Object.assign(wcEmitter, {
      id: wcId,
      isDestroyed: () => destroyed,
      isFocused: () => false,
      focus: () => {},
      setUserAgent: (ua) => {
        uaCalls.push(ua);
      },
      getUserAgent: () => buildCleanBrowserUserAgent(process.versions.chrome),
      setZoomFactor: () => {},
      setAudioMuted: () => {},
      loadURL: async (targetUrl) => {
        url = targetUrl;
      },
      reload: () => {},
      reloadIgnoringCache: () => {},
      stop: () => {},
      getURL: () => url,
      getTitle: () => '',
      navigationHistory: {
        canGoBack: () => false,
        canGoForward: () => false,
        goBack: () => {},
        goForward: () => {},
      },
      setWindowOpenHandler: (handler) => {
        windowOpenHandler = handler;
      },
      getWindowOpenHandler: () => windowOpenHandler,
      getUaCalls: () => [...uaCalls],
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
        isAttached: () => false,
        attach: () => {},
        detach: () => {},
        sendCommand: async () => ({}),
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
    isHeadlessTest,
    nativeElectronUserAgent,
    createWebContentsView,
    getSessionFromPartition: () => fakeSession,
  });
  manager.registerHandlers();

  return { bridge, manager, fakeSession, createdViews, originPolicy, nativeElectronUserAgent };
}

test('BrowserTabManager avoids sess.setUserAgent and desktop wc.setUserAgent, routes native Electron UA to accounts.google.com, and injects navigation Client Hints', async () => {
  const { bridge, manager, fakeSession, createdViews, nativeElectronUserAgent } = createHarness();
  const cleanUa = buildCleanBrowserUserAgent(process.versions.chrome);
  const expectedHints = buildLowEntropyClientHints(process.versions.chrome, process.platform);

  try {
    await bridge.invoke('browser.openTab', {
      tabId: 'tab-google',
      url: 'https://accounts.google.com/v3/signin/identifier',
      visible: true,
    });

    const wc = createdViews[0].webContents;
    assert.equal(
      fakeSession.getSetUserAgentCalls().length,
      0,
      'sess.setUserAgent must NOT be called on persist:edzet-* sessions',
    );
    assert.equal(
      wc.getUaCalls().length,
      0,
      'wc.setUserAgent must NOT be called for normal desktop tabs',
    );
    assert.deepEqual(fakeSession.getBeforeSendHeadersFilter(), {
      urls: ['http://*/*', 'https://*/*'],
    });

    // 1. Google Accounts mainFrame gets native Electron UA + navigation low-entropy Client Hints.
    const googleMain = await fakeSession.runBeforeSendHeaders({
      webContentsId: wc.id,
      url: 'https://accounts.google.com/v3/signin/identifier',
      resourceType: 'mainFrame',
      requestHeaders: { 'User-Agent': cleanUa, Accept: 'text/html' },
    });
    assert.equal(googleMain.requestHeaders['User-Agent'], nativeElectronUserAgent);
    assert.equal(googleMain.requestHeaders['sec-ch-ua'], expectedHints['sec-ch-ua']);
    assert.equal(googleMain.requestHeaders['sec-ch-ua-mobile'], '?0');
    assert.equal(googleMain.requestHeaders['sec-ch-ua-platform'], expectedHints['sec-ch-ua-platform']);

    // 2. Google Accounts XHR gets native Electron UA without adding navigation hints.
    const googleXhr = await fakeSession.runBeforeSendHeaders({
      webContentsId: wc.id,
      url: 'https://accounts.google.com/_/signin/sl/lookup',
      resourceType: 'xhr',
      requestHeaders: { 'User-Agent': cleanUa },
    });
    assert.equal(googleXhr.requestHeaders['User-Agent'], nativeElectronUserAgent);
    assert.equal(googleXhr.requestHeaders['sec-ch-ua'], undefined);

    // 3. Non-Google trustworthy mainFrame gets clean Chrome UA + low-entropy Client Hints.
    const teamsMain = await fakeSession.runBeforeSendHeaders({
      webContentsId: wc.id,
      url: 'https://teams.microsoft.com/v2/',
      resourceType: 'mainFrame',
      requestHeaders: { 'User-Agent': nativeElectronUserAgent, Accept: 'text/html' },
    });
    assert.equal(teamsMain.requestHeaders['User-Agent'], cleanUa);
    assert.equal(teamsMain.requestHeaders['sec-ch-ua'], expectedHints['sec-ch-ua']);
    assert.equal(teamsMain.requestHeaders['sec-ch-ua-mobile'], '?0');
    assert.equal(teamsMain.requestHeaders['sec-ch-ua-platform'], expectedHints['sec-ch-ua-platform']);

    // 4. Non-Google HTTPS XHR with clean UA is left untouched.
    const teamsXhr = await fakeSession.runBeforeSendHeaders({
      webContentsId: wc.id,
      url: 'https://teams.microsoft.com/api/auth',
      resourceType: 'xhr',
      requestHeaders: { 'User-Agent': cleanUa },
    });
    assert.deepEqual(teamsXhr, {});

    // 5. Loopback subFrame gets Client Hints; insecure http://example.com does not.
    const localSub = await fakeSession.runBeforeSendHeaders({
      webContentsId: wc.id,
      url: 'http://localhost:3000/embed',
      resourceType: 'subFrame',
      requestHeaders: { 'User-Agent': cleanUa },
    });
    assert.equal(localSub.requestHeaders['sec-ch-ua'], expectedHints['sec-ch-ua']);

    const insecureMain = await fakeSession.runBeforeSendHeaders({
      webContentsId: wc.id,
      url: 'http://example.com/',
      resourceType: 'mainFrame',
      requestHeaders: { 'User-Agent': cleanUa },
    });
    assert.deepEqual(insecureMain, {});
  } finally {
    manager.shutdownAll();
  }
});

test('BrowserTabManager allows sandboxed new-window OAuth popups and hardens did-create-window popups', async () => {
  const { bridge, manager, fakeSession, createdViews } = createHarness({ isHeadlessTest: true });

  try {
    await bridge.invoke('browser.openTab', {
      tabId: 'tab-oauth',
      url: 'https://app.example.com/login',
      visible: true,
    });
    const wc = createdViews[0].webContents;
    const handler = wc.getWindowOpenHandler();
    assert.equal(typeof handler, 'function');

    // 1. new-window OAuth popup returns { action: 'allow' } with sandboxed webPreferences (preserves window.opener).
    const oauthDecision = handler({
      url: 'https://accounts.google.com/o/oauth2/v2/auth?client_id=abc',
      disposition: 'new-window',
    });
    assert.deepEqual(oauthDecision, {
      action: 'allow',
      overrideBrowserWindowOptions: {
        show: false,
        webPreferences: {
          contextIsolation: true,
          nodeIntegration: false,
          sandbox: true,
        },
      },
    });
    assert.equal(
      bridge.notifications.filter((n) => n.method === 'browser.popupRequested').length,
      0,
      'allowed new-window popup must not also emit detached browser.popupRequested',
    );

    // 2. about:blank popup is denied cleanly without opening a tab.
    assert.deepEqual(handler({ url: 'about:blank', disposition: 'new-window' }), { action: 'deny' });
    assert.equal(
      bridge.notifications.filter((n) => n.method === 'browser.popupRequested').length,
      0,
    );

    // 3. Blocked origin or disallowed scheme with new-window is denied.
    assert.deepEqual(
      handler({ url: 'http://127.0.0.1:43210/api/secret', disposition: 'new-window' }),
      { action: 'deny' },
    );
    assert.deepEqual(handler({ url: 'file:///etc/passwd', disposition: 'new-window' }), {
      action: 'deny',
    });

    // 4. foreground-tab and background-tab still forward to browser.popupRequested and deny native window.
    assert.deepEqual(
      handler({ url: 'https://docs.example.com/guide', disposition: 'foreground-tab' }),
      { action: 'deny' },
    );
    assert.deepEqual(
      handler({ url: 'https://docs.example.com/bg', disposition: 'background-tab' }),
      { action: 'deny' },
    );
    const popupNotes = bridge.notifications.filter((n) => n.method === 'browser.popupRequested');
    assert.equal(popupNotes.length, 2);
    assert.equal(popupNotes[0].params.url, 'https://docs.example.com/guide');
    assert.equal(popupNotes[0].params.background, false);
    assert.equal(popupNotes[1].params.url, 'https://docs.example.com/bg');
    assert.equal(popupNotes[1].params.background, true);

    // 5. did-create-window hardens the OAuth popup against nested popups & blocked origins.
    let nestedHandler = null;
    const popupWc = Object.assign(new EventEmitter(), {
      id: 901,
      isDestroyed: () => false,
      setWindowOpenHandler: (fn) => {
        nestedHandler = fn;
      },
    });
    wc.emit('did-create-window', { webContents: popupWc });

    assert.equal(typeof nestedHandler, 'function');
    assert.deepEqual(
      nestedHandler({ url: 'https://accounts.google.com/nested', disposition: 'new-window' }),
      { action: 'deny' },
    );

    const allowedNav = { defaultPrevented: false, preventDefault() { this.defaultPrevented = true; } };
    popupWc.emit('will-navigate', allowedNav, 'https://accounts.google.com/v3/signin/challenge/pwd');
    assert.equal(allowedNav.defaultPrevented, false);

    const blockedNav = { defaultPrevented: false, preventDefault() { this.defaultPrevented = true; } };
    popupWc.emit('will-navigate', blockedNav, 'http://127.0.0.1:43210/internal');
    assert.equal(blockedNav.defaultPrevented, true);

    const blockedRedirect = { defaultPrevented: false, preventDefault() { this.defaultPrevented = true; } };
    popupWc.emit('will-redirect', blockedRedirect, 'file:///etc/passwd', false, true);
    assert.equal(blockedRedirect.defaultPrevented, true);

    // Session onBeforeRequest also enforces originPolicy for the popup webContentsId.
    const blockedReq = await fakeSession.runBeforeRequest({
      webContentsId: 901,
      resourceType: 'xhr',
      url: 'http://127.0.0.1:43210/mcp',
    });
    assert.equal(blockedReq.cancel, true);

    const allowedReq = await fakeSession.runBeforeRequest({
      webContentsId: 901,
      resourceType: 'xhr',
      url: 'https://accounts.google.com/_/signin/sl/lookup',
    });
    assert.equal(allowedReq.cancel, false);

    popupWc.emit('destroyed');
  } finally {
    manager.shutdownAll();
  }
});

test('non-headless new-window OAuth popups stay visible and main.ts captures nativeElectronUserAgent before overwriting app.userAgentFallback', async () => {
  const { bridge, manager, createdViews } = createHarness({ isHeadlessTest: false });
  try {
    await bridge.invoke('browser.openTab', {
      tabId: 'tab-oauth-visible',
      url: 'https://app.example.com/',
      visible: true,
    });
    const decision = createdViews[0].webContents.getWindowOpenHandler()({
      url: 'https://accounts.google.com/o/oauth2/v2/auth',
      disposition: 'new-window',
    });
    assert.deepEqual(decision, {
      action: 'allow',
      overrideBrowserWindowOptions: {
        webPreferences: {
          contextIsolation: true,
          nodeIntegration: false,
          sandbox: true,
        },
      },
    });
  } finally {
    manager.shutdownAll();
  }

  const mainSrc = fs.readFileSync(path.join(__dirname, '..', 'src', 'main.ts'), 'utf8');
  const captureIdx = mainSrc.indexOf('nativeElectronUserAgent = app.userAgentFallback;');
  const overwriteIdx = mainSrc.indexOf('app.userAgentFallback = buildCleanBrowserUserAgent(');
  assert.ok(captureIdx > 0, 'main.ts must capture nativeElectronUserAgent from app.userAgentFallback');
  assert.ok(overwriteIdx > captureIdx, 'nativeElectronUserAgent must be captured BEFORE overwriting app.userAgentFallback');
  assert.match(mainSrc, /new BrowserTabManager\(\{[\s\S]*nativeElectronUserAgent,/);
});
