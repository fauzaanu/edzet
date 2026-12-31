import assert from 'node:assert/strict';
import { EventEmitter } from 'node:events';
import test from 'node:test';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const {
  BrowserTabManager,
  normalizeBrowserViewportPreset,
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

  async invoke(method, params) {
    const fn = this.handlers.get(method);
    if (!fn) throw new Error(`No handler registered for ${method}`);
    return await fn(params);
  }
}

function createFakeSession() {
  const emitter = new EventEmitter();
  const setUserAgentCalls = [];
  return Object.assign(emitter, {
    setUserAgent: (...args) => {
      setUserAgentCalls.push(args);
    },
    getSetUserAgentCalls: () => [...setUserAgentCalls],
    webRequest: {
      onBeforeSendHeaders: () => {},
      onBeforeRequest: () => {},
    },
    clearStorageData: async () => {},
    clearCache: async () => {},
  });
}

function createFakeHostWindow(contentSize = [1440, 1000]) {
  const winEmitter = new EventEmitter();
  const wcEmitter = new EventEmitter();
  let destroyed = false;
  return Object.assign(winEmitter, {
    webContents: Object.assign(wcEmitter, {
      id: 1,
      isDestroyed: () => destroyed,
      isFocused: () => true,
      focus: () => {},
    }),
    contentView: {
      addChildView: () => {},
      removeChildView: () => {},
    },
    isDestroyed: () => destroyed,
    isFocused: () => true,
    getContentSize: () => [...contentSize],
    destroy: () => {
      destroyed = true;
      winEmitter.emit('closed');
    },
  });
}

function createEmulationTabFactory({
  initialUserAgent = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36',
  throwOnEmulation = false,
  omitEmulationMethods = false,
} = {}) {
  let nextWcId = 200;
  const created = [];

  const createWebContentsView = () => {
    const wcId = nextWcId++;
    const wcEmitter = new EventEmitter();
    const dbgEmitter = new EventEmitter();
    let destroyed = false;
    let url = 'about:blank';
    let currentUA = initialUserAgent;
    const uaHistory = [];
    const enableCalls = [];
    let disableCalls = 0;

    const wc = Object.assign(wcEmitter, {
      id: wcId,
      isDestroyed: () => destroyed,
      isFocused: () => false,
      focus: () => {},
      getUserAgent: () => currentUA,
      setUserAgent: (ua) => {
        currentUA = ua || initialUserAgent;
        uaHistory.push(ua);
      },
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
      setWindowOpenHandler: () => {},
      findInPage: () => 1,
      stopFindInPage: () => {},
      openDevTools: () => {},
      inspectElement: () => {},
      close: () => {
        if (!destroyed) {
          destroyed = true;
          wcEmitter.emit('destroyed');
        }
      },
      debugger: Object.assign(dbgEmitter, {
        isAttached: () => false,
        attach: () => {},
        detach: () => {},
        sendCommand: async () => ({}),
      }),
    });

    if (!omitEmulationMethods) {
      wc.enableDeviceEmulation = (params) => {
        if (throwOnEmulation) {
          throw new Error('emulation failed');
        }
        enableCalls.push(params);
      };
      wc.disableDeviceEmulation = () => {
        if (throwOnEmulation) {
          throw new Error('disable failed');
        }
        disableCalls += 1;
      };
    }

    const view = {
      webContents: wc,
      setVisible: () => {},
      setBounds: () => {},
      getStats: () => ({
        currentUA,
        uaHistory: [...uaHistory],
        enableCalls: [...enableCalls],
        disableCalls,
      }),
      markDestroyed: () => {
        destroyed = true;
      },
    };
    created.push(view);
    return view;
  };

  return { createWebContentsView, created };
}

test('normalizeBrowserViewportPreset accepts desktop, tablet, mobile and falls back to desktop', () => {
  assert.equal(normalizeBrowserViewportPreset('desktop'), 'desktop');
  assert.equal(normalizeBrowserViewportPreset('tablet'), 'tablet');
  assert.equal(normalizeBrowserViewportPreset('mobile'), 'mobile');
  assert.equal(normalizeBrowserViewportPreset(' MOBILE '), 'mobile');
  assert.equal(normalizeBrowserViewportPreset('Tablet'), 'tablet');
  assert.equal(normalizeBrowserViewportPreset('unknown'), 'desktop');
  assert.equal(normalizeBrowserViewportPreset(null), 'desktop');
  assert.equal(normalizeBrowserViewportPreset(undefined), 'desktop');
  assert.equal(normalizeBrowserViewportPreset(123), 'desktop');
});

test('BrowserTabManager applies mobile/tablet emulation, updates height on setBounds, applies to new tabs, and restores desktop UA', async () => {
  const bridge = new FakeBridge();
  const hostWin = createFakeHostWindow([1440, 1000]);
  const initialUA =
    'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36';
  const factory = createEmulationTabFactory({ initialUserAgent: initialUA });
  const fakeSession = createFakeSession();

  const manager = new BrowserTabManager({
    bridge,
    getMainWindow: () => hostWin,
    originPolicy: new OriginPolicy(),
    isHeadlessTest: true,
    createWebContentsView: factory.createWebContentsView,
    getSessionFromPartition: () => fakeSession,
  });
  manager.registerHandlers();

  assert.equal(manager.getViewportPreset(), 'desktop');

  await bridge.invoke('browser.openTab', {
    tabId: 'tab-1',
    url: 'https://example.com',
    visible: true,
    bounds: { x: 0, y: 44, width: 900, height: 700 },
  });

  const tab1View = factory.created[0];
  assert.equal(fakeSession.getSetUserAgentCalls().length, 0);
  assert.equal(tab1View.getStats().enableCalls.length, 0);
  assert.equal(tab1View.getStats().uaHistory.length, 0);
  assert.equal(tab1View.getStats().currentUA, initialUA);

  // Switch to mobile: enables 390px emulation with height >= 660 and mobile UA.
  assert.equal(manager.setViewportPreset('mobile'), 'mobile');
  assert.equal(manager.getViewportPreset(), 'mobile');
  let stats1 = tab1View.getStats();
  assert.equal(stats1.enableCalls.length, 1);
  assert.deepEqual(stats1.enableCalls[0], {
    screenPosition: 'mobile',
    screenSize: { width: 390, height: 700 },
    viewSize: { width: 390, height: 700 },
    viewPosition: { x: 0, y: 0 },
    deviceScaleFactor: 0,
    scale: 1,
  });
  assert.match(stats1.currentUA, /Mobile Safari/i);
  assert.doesNotMatch(stats1.currentUA, /electron|edzet/i);

  // Resizing bounds updates emulated height dynamically.
  await bridge.invoke('browser.setBounds', {
    tabId: 'tab-1',
    bounds: { x: 0, y: 44, width: 500, height: 860 },
  });
  stats1 = tab1View.getStats();
  assert.equal(stats1.enableCalls.length, 2);
  assert.deepEqual(stats1.enableCalls[1].screenSize, { width: 390, height: 860 });
  assert.deepEqual(stats1.enableCalls[1].viewSize, { width: 390, height: 860 });

  // Small bounds height respects the 660px floor in mobile mode.
  await bridge.invoke('browser.setBounds', {
    tabId: 'tab-1',
    bounds: { x: 0, y: 44, width: 500, height: 420 },
  });
  stats1 = tab1View.getStats();
  assert.deepEqual(stats1.enableCalls.at(-1).screenSize, { width: 390, height: 660 });
  assert.deepEqual(stats1.enableCalls.at(-1).viewSize, { width: 390, height: 660 });

  // Newly created tab inherits active mobile preset immediately.
  await bridge.invoke('browser.openTab', {
    tabId: 'tab-2',
    url: 'https://example.org',
    visible: true,
    bounds: { x: 0, y: 44, width: 500, height: 810 },
  });
  const tab2View = factory.created[1];
  const stats2Mobile = tab2View.getStats();
  assert.equal(stats2Mobile.enableCalls.length, 1);
  assert.deepEqual(stats2Mobile.enableCalls[0], {
    screenPosition: 'mobile',
    screenSize: { width: 390, height: 810 },
    viewSize: { width: 390, height: 810 },
    viewPosition: { x: 0, y: 0 },
    deviceScaleFactor: 0,
    scale: 1,
  });
  assert.match(stats2Mobile.currentUA, /Mobile Safari/i);

  // Switch to tablet: applies 768px width, height >= 720, and tablet UA across all tabs.
  assert.equal(manager.setViewportPreset('tablet'), 'tablet');
  const stats1Tablet = tab1View.getStats();
  assert.deepEqual(stats1Tablet.enableCalls.at(-1), {
    screenPosition: 'mobile',
    screenSize: { width: 768, height: 720 },
    viewSize: { width: 768, height: 720 },
    viewPosition: { x: 0, y: 0 },
    deviceScaleFactor: 0,
    scale: 1,
  });
  assert.match(stats1Tablet.currentUA, /Pixel Tablet/i);
  assert.doesNotMatch(stats1Tablet.currentUA, /Mobile Safari/i);
  assert.doesNotMatch(stats1Tablet.currentUA, /electron|edzet/i);

  const stats2Tablet = tab2View.getStats();
  assert.deepEqual(stats2Tablet.enableCalls.at(-1), {
    screenPosition: 'mobile',
    screenSize: { width: 768, height: 810 },
    viewSize: { width: 768, height: 810 },
    viewPosition: { x: 0, y: 0 },
    deviceScaleFactor: 0,
    scale: 1,
  });

  // Switch back to desktop: calls disableDeviceEmulation and clears UA override cleanly on both tabs.
  assert.equal(manager.setViewportPreset('desktop'), 'desktop');
  assert.equal(tab1View.getStats().disableCalls, 1);
  assert.equal(tab1View.getStats().uaHistory.at(-1), '');
  assert.equal(tab1View.getStats().currentUA, initialUA);
  assert.equal(tab2View.getStats().disableCalls, 1);
  assert.equal(tab2View.getStats().uaHistory.at(-1), '');
  assert.equal(tab2View.getStats().currentUA, initialUA);

  // Calling setViewportPreset('desktop') again when already desktop does NOT touch wc.setUserAgent.
  const uaCallsBeforeRedundantDesktop = tab1View.getStats().uaHistory.length;
  assert.equal(manager.setViewportPreset('desktop'), 'desktop');
  assert.equal(tab1View.getStats().uaHistory.length, uaCallsBeforeRedundantDesktop);

  // Subsequent setBounds in desktop mode does not re-enable emulation.
  const enableCountBefore = tab1View.getStats().enableCalls.length;
  await bridge.invoke('browser.setBounds', {
    tabId: 'tab-1',
    bounds: { x: 0, y: 44, width: 1000, height: 900 },
  });
  assert.equal(tab1View.getStats().enableCalls.length, enableCountBefore);
});

test('BrowserTabManager viewport preset handles destroyed webContents and missing/throwing emulation APIs safely', async () => {
  const bridge = new FakeBridge();
  const hostWin = createFakeHostWindow([1440, 1000]);
  const throwingFactory = createEmulationTabFactory({ throwOnEmulation: true });
  const fakeSession = createFakeSession();

  const manager = new BrowserTabManager({
    bridge,
    getMainWindow: () => hostWin,
    originPolicy: new OriginPolicy(),
    isHeadlessTest: true,
    createWebContentsView: throwingFactory.createWebContentsView,
    getSessionFromPartition: () => fakeSession,
  });
  manager.registerHandlers();

  await bridge.invoke('browser.openTab', {
    tabId: 'tab-throw',
    url: 'https://example.com',
    visible: true,
    bounds: { x: 0, y: 44, width: 800, height: 700 },
  });

  assert.doesNotThrow(() => manager.setViewportPreset('mobile'));
  assert.doesNotThrow(() => manager.setViewportPreset('desktop'));

  // Destroyed webContents is skipped without throwing.
  throwingFactory.created[0].markDestroyed();
  assert.doesNotThrow(() => manager.setViewportPreset('tablet'));
  assert.doesNotThrow(() => manager.setViewportPreset('desktop'));

  // Missing enableDeviceEmulation/disableDeviceEmulation methods do not throw.
  const bridge2 = new FakeBridge();
  const omitFactory = createEmulationTabFactory({ omitEmulationMethods: true });
  const manager2 = new BrowserTabManager({
    bridge: bridge2,
    getMainWindow: () => hostWin,
    originPolicy: new OriginPolicy(),
    isHeadlessTest: true,
    createWebContentsView: omitFactory.createWebContentsView,
    getSessionFromPartition: () => fakeSession,
  });
  manager2.registerHandlers();

  await bridge2.invoke('browser.openTab', {
    tabId: 'tab-omit',
    url: 'https://example.com',
    visible: true,
  });
  assert.doesNotThrow(() => manager2.setViewportPreset('mobile'));
  assert.doesNotThrow(() => manager2.setViewportPreset('desktop'));
});
