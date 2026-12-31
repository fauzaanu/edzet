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

function createLifecycleAwareTabFactory() {
  let nextWcId = 400;
  const created = [];

  const createWebContentsView = () => {
    const wcId = nextWcId++;
    const wcEmitter = new EventEmitter();
    const dbgEmitter = new EventEmitter();
    let destroyed = false;
    let crashed = false;
    let osPid = 0; // Fresh WebContentsView has no RenderWidgetHostView yet (osPid === 0)
    let url = 'about:blank';
    let currentUA = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Chrome/140.0.0.0 Safari/537.36';
    const eventsOrder = [];
    const enableCalls = [];
    let disableCalls = 0;

    const wc = Object.assign(wcEmitter, {
      id: wcId,
      isDestroyed: () => destroyed,
      isCrashed: () => crashed,
      getOSProcessId: () => osPid,
      isFocused: () => false,
      focus: () => {},
      getUserAgent: () => currentUA,
      setUserAgent: (ua) => {
        currentUA = ua || 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Chrome/140.0.0.0 Safari/537.36';
        eventsOrder.push(`setUserAgent:${ua ? 'override' : 'clear'}`);
      },
      setZoomFactor: () => {},
      setAudioMuted: () => {},
      loadURL: async (targetUrl) => {
        url = targetUrl;
        eventsOrder.push(`loadURL:${targetUrl}`);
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
      enableDeviceEmulation: (params) => {
        // Simulate Electron 45 SIGSEGV guard: fail loudly if called with osPid <= 0 or crashed.
        if (destroyed || crashed || osPid <= 0) {
          throw new Error(`FATAL Electron 45 SIGSEGV: enableDeviceEmulation called while destroyed=${destroyed} crashed=${crashed} osPid=${osPid}`);
        }
        enableCalls.push(params);
        eventsOrder.push('enableDeviceEmulation');
      },
      disableDeviceEmulation: () => {
        if (destroyed || crashed || osPid <= 0) {
          throw new Error(`FATAL Electron 45 SIGSEGV: disableDeviceEmulation called while destroyed=${destroyed} crashed=${crashed} osPid=${osPid}`);
        }
        disableCalls += 1;
        eventsOrder.push('disableDeviceEmulation');
      },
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

    const view = {
      webContents: wc,
      setVisible: () => {},
      setBounds: () => {},
      simulateRendererReady: (pid = 5000 + wcId) => {
        crashed = false;
        osPid = pid;
        wcEmitter.emit('dom-ready');
      },
      simulateRendererCrash: () => {
        crashed = true;
        osPid = 0;
        wcEmitter.emit('render-process-gone', {}, { reason: 'crashed', exitCode: 11 });
      },
      getStats: () => ({
        currentUA,
        eventsOrder: [...eventsOrder],
        enableCalls: [...enableCalls],
        disableCalls,
      }),
    };
    created.push(view);
    return view;
  };

  return { createWebContentsView, created };
}

test('Electron 45 SIGSEGV regression: defers device emulation until renderer is live and never calls native emulation on fresh or crashed views', async () => {
  const bridge = new FakeBridge();
  const hostWin = createFakeHostWindow([1440, 1000]);
  const factory = createLifecycleAwareTabFactory();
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

  // Switch to mobile BEFORE opening a new tab (exact user crash sequence #1/#2).
  manager.setViewportPreset('mobile');

  await bridge.invoke('browser.openTab', {
    tabId: 'tab-fresh-mobile',
    url: 'https://example.com',
    visible: true,
    bounds: { x: 0, y: 44, width: 390, height: 760 },
  });

  const view1 = factory.created[0];
  let stats1 = view1.getStats();
  // Mobile UA MUST be set before loadURL so initial HTTP request uses mobile UA,
  // while enableDeviceEmulation MUST NOT be called while osPid === 0!
  assert.match(stats1.currentUA, /Mobile Safari/i);
  assert.equal(stats1.enableCalls.length, 0);
  assert.equal(stats1.disableCalls, 0);
  assert.deepEqual(stats1.eventsOrder.slice(0, 2), [
    'setUserAgent:override',
    'loadURL:https://example.com',
  ]);

  // Calling setBounds before renderer is ready must still skip native enableDeviceEmulation.
  await bridge.invoke('browser.setBounds', {
    tabId: 'tab-fresh-mobile',
    bounds: { x: 0, y: 44, width: 390, height: 820 },
  });
  assert.equal(view1.getStats().enableCalls.length, 0);

  // Once renderer is live (osPid > 0) and dom-ready fires, emulation flushes automatically!
  view1.simulateRendererReady(4242);
  stats1 = view1.getStats();
  assert.equal(stats1.enableCalls.length, 1);
  assert.deepEqual(stats1.enableCalls[0].screenSize, { width: 390, height: 820 });

  // Simulate renderer crash (render-process-gone): toggling presets, setBounds, and
  // browser.setViewport MUST NOT call enableDeviceEmulation or disableDeviceEmulation.
  view1.simulateRendererCrash();
  manager.setViewportPreset('desktop');
  manager.setViewportPreset('tablet');
  await bridge.invoke('browser.setBounds', {
    tabId: 'tab-fresh-mobile',
    bounds: { x: 0, y: 44, width: 768, height: 780 },
  });
  await bridge.invoke('browser.setViewport', {
    tabId: 'tab-fresh-mobile',
    viewport: { preset: 'mobile', width: 390, height: 844, deviceScaleFactor: 3, mobile: true },
  });
  await bridge.invoke('browser.setViewport', {
    tabId: 'tab-fresh-mobile',
    viewport: { preset: 'responsive' },
  });
  assert.equal(view1.getStats().enableCalls.length, 1);
  assert.equal(view1.getStats().disableCalls, 0);

  // After renderer recovers, tablet preset flushes automatically on dom-ready.
  view1.simulateRendererReady(4343);
  stats1 = view1.getStats();
  assert.equal(stats1.enableCalls.length, 2);
  assert.deepEqual(stats1.enableCalls[1].screenSize, { width: 768, height: 780 });

  // Reset global preset to desktop and test explicit per-tab mobile viewport on openTab
  // (used when DefaultAgentViewport === 'mobile').
  manager.setViewportPreset('desktop');
  assert.equal(view1.getStats().disableCalls, 1);

  await bridge.invoke('browser.openTab', {
    tabId: 'tab-agent-mobile',
    url: 'https://example.org',
    visible: true,
    viewport: { preset: 'mobile', width: 390, height: 844, deviceScaleFactor: 3, mobile: true },
    bounds: { x: 0, y: 44, width: 390, height: 844 },
  });
  const view2 = factory.created[1];
  assert.match(view2.getStats().currentUA, /Mobile Safari/i);
  assert.equal(view2.getStats().enableCalls.length, 0);

  view2.simulateRendererReady(4444);
  const stats2 = view2.getStats();
  assert.equal(stats2.enableCalls.length, 1);
  assert.deepEqual(stats2.enableCalls[0].screenSize, { width: 390, height: 844 });
  assert.equal(stats2.enableCalls[0].deviceScaleFactor, 3);
});

test('dirty-checked bounds, UA, device emulation, overlay z-order, and setViewportBoundsDirect eliminate resize churn', async () => {
  const bridge = new FakeBridge();
  const winEmitter = new EventEmitter();
  const wcEmitter = new EventEmitter();
  const childViews = [];
  let addChildViewCalls = 0;
  let contentSize = [1440, 1000];
  const hostWin = Object.assign(winEmitter, {
    webContents: Object.assign(wcEmitter, {
      id: 1,
      isDestroyed: () => false,
      isFocused: () => true,
      focus: () => {},
      send: () => {},
    }),
    contentView: {
      addChildView: (view) => {
        addChildViewCalls += 1;
        const idx = childViews.indexOf(view);
        if (idx >= 0) childViews.splice(idx, 1);
        childViews.push(view);
      },
      removeChildView: (view) => {
        const idx = childViews.indexOf(view);
        if (idx >= 0) childViews.splice(idx, 1);
      },
    },
    isDestroyed: () => false,
    isFocused: () => true,
    getContentSize: () => [...contentSize],
  });

  let nextWcId = 600;
  const createdViews = [];
  const createWebContentsView = () => {
    const wcId = nextWcId++;
    const wcEm = new EventEmitter();
    let destroyed = false;
    let currentUA = 'Mozilla/5.0 Chrome/140.0.0.0 Safari/537.36';
    const uaCalls = [];
    const enableCalls = [];
    const boundsCalls = [];
    let visible = false;

    const wc = Object.assign(wcEm, {
      id: wcId,
      isDestroyed: () => destroyed,
      isFocused: () => false,
      focus: () => {},
      send: () => {},
      getUserAgent: () => currentUA,
      setUserAgent: (ua) => {
        currentUA = ua;
        uaCalls.push(ua);
      },
      setZoomFactor: () => {},
      setAudioMuted: () => {},
      loadURL: async () => {},
      getURL: () => 'https://example.com',
      getTitle: () => 'Example',
      navigationHistory: { canGoBack: () => false, canGoForward: () => false },
      setWindowOpenHandler: () => {},
      enableDeviceEmulation: (params) => {
        enableCalls.push(params);
      },
      disableDeviceEmulation: () => {},
      close: () => {
        destroyed = true;
        wcEm.emit('destroyed');
      },
      debugger: Object.assign(new EventEmitter(), {
        isAttached: () => false,
        attach: () => {},
        detach: () => {},
        sendCommand: async () => ({}),
      }),
    });

    const view = {
      webContents: wc,
      setBackgroundColor: () => {},
      setVisible: (v) => {
        visible = Boolean(v);
      },
      setBounds: (rect) => {
        boundsCalls.push({ ...rect });
      },
      stats: () => ({
        visible,
        uaCalls: [...uaCalls],
        enableCalls: [...enableCalls],
        boundsCalls: [...boundsCalls],
      }),
    };
    createdViews.push(view);
    return view;
  };

  const fakeSession = createFakeSession();
  const manager = new BrowserTabManager({
    bridge,
    getMainWindow: () => hostWin,
    getAppUrl: () => 'http://127.0.0.1:41234/',
    originPolicy: new OriginPolicy(),
    isHeadlessTest: true,
    resizeEmulationDebounceMs: 30,
    createWebContentsView,
    getSessionFromPartition: () => fakeSession,
  });
  manager.registerHandlers();
  manager.attachMainWindow(hostWin);

  try {
    await bridge.invoke('browser.openTab', {
      tabId: 'tab-perf',
      url: 'https://example.com',
      visible: true,
      bounds: { x: 200, y: 44, width: 800, height: 700 },
    });
    const tabView = createdViews[0];

    // Mount bubbles overlay above active webpage tab.
    manager.updateBubblesOverlayState({
      visible: true,
      compact: false,
      viewportRect: { x: 200, y: 44, width: 800, height: 700 },
      activeNodeId: 'n1',
      activeTabId: 'tab-perf',
      canSavePage: true,
      visibleItems: [],
      flatItems: [],
      theme: 'light',
      accentLight: '#0f766e',
      accentDark: '#2dd4bf',
      accentFill: '#0f766e',
      uiFont: 'system-ui',
    });
    manager.setBubblesOverlayBounds({ x: 210, y: 56, width: 220, height: 180 });
    const overlayView = createdViews[1];

    // Switch to mobile preset (1 UA set + 1 emulation enable).
    manager.setViewportPreset('mobile');
    assert.equal(tabView.stats().uaCalls.length, 1);
    assert.equal(tabView.stats().enableCalls.length, 1);

    const boundsBefore = tabView.stats().boundsCalls.length;
    const overlayBoundsBefore = overlayView.stats().boundsCalls.length;
    const addChildBefore = addChildViewCalls;
    const uaBefore = tabView.stats().uaCalls.length;
    const enableBefore = tabView.stats().enableCalls.length;

    // 1. 25 repeated identical setBounds / setViewportBoundsDirect / resize events -> ZERO redundant native calls!
    for (let i = 0; i < 25; i += 1) {
      await bridge.invoke('browser.setBounds', {
        tabId: 'tab-perf',
        bounds: { x: 200, y: 44, width: 800, height: 700 },
      });
      manager.setViewportBoundsDirect({ x: 200, y: 44, width: 800, height: 700 }, true);
      manager.setBubblesOverlayBounds({ x: 210, y: 56, width: 220, height: 180 });
      hostWin.emit('resize');
    }

    assert.equal(tabView.stats().boundsCalls.length, boundsBefore, 'identical bounds must skip view.setBounds');
    assert.equal(overlayView.stats().boundsCalls.length, overlayBoundsBefore, 'identical overlay bounds must skip view.setBounds');
    assert.equal(addChildViewCalls, addChildBefore, 'z-order already top must skip contentView.addChildView');
    assert.equal(tabView.stats().uaCalls.length, uaBefore, 'identical preset must never re-call wc.setUserAgent');
    assert.equal(tabView.stats().enableCalls.length, enableBefore, 'identical dimensions must never re-call enableDeviceEmulation');

    // 2. Rapid height changes via direct preload IPC coalesce device emulation into 1 debounced call and 0 UA calls!
    for (let h = 710; h <= 850; h += 10) {
      assert.equal(
        manager.setViewportBoundsDirect({ x: 200, y: 44, width: 800, height: h }, true),
        true,
      );
    }
    assert.equal(tabView.stats().uaCalls.length, uaBefore, 'resize must never re-call wc.setUserAgent');
    assert.equal(
      tabView.stats().enableCalls.length,
      enableBefore,
      'rapid direct-IPC height drags must be coalesced before debounce settles',
    );

    await new Promise((resolve) => setTimeout(resolve, 60));
    assert.equal(
      tabView.stats().enableCalls.length,
      enableBefore + 1,
      'coalesced mobile height update must call enableDeviceEmulation exactly once',
    );
    assert.deepEqual(tabView.stats().enableCalls.at(-1).screenSize, { width: 390, height: 850 });
    assert.equal(tabView.stats().uaCalls.length, uaBefore, 'coalesced emulation flush must still never re-call setUserAgent');

    // 3. Direct IPC visible: false hides the active tab view cleanly.
    assert.equal(manager.setViewportBoundsDirect({ x: 200, y: 44, width: 800, height: 850 }, false), true);
    assert.equal(tabView.stats().visible, false);
    assert.equal(manager.setViewportBoundsDirect({ x: 200, y: 44, width: 800, height: 850 }, true), true);
    assert.equal(tabView.stats().visible, true);
  } finally {
    manager.shutdownAll();
  }
});
