import assert from 'node:assert/strict';
import { EventEmitter } from 'node:events';
import test from 'node:test';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const { BrowserTabManager } = require('../dist/browserTabs.js');
const { OriginPolicy } = require('../dist/urlPolicy.js');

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

function makeHostWin(id, width = 1280, height = 800) {
  const children = [];
  return Object.assign(new EventEmitter(), {
    id,
    children,
    webContents: Object.assign(new EventEmitter(), {
      id: id * 100,
      isDestroyed: () => false,
      isFocused: () => true,
      focus: () => {},
      send: () => {},
    }),
    contentView: {
      addChildView: (v) => {
        const idx = children.indexOf(v);
        if (idx >= 0) children.splice(idx, 1);
        children.push(v);
      },
      removeChildView: (v) => {
        const idx = children.indexOf(v);
        if (idx >= 0) children.splice(idx, 1);
      },
    },
    isDestroyed: () => false,
    isFocused: () => true,
    getContentSize: () => [width, height],
    getBounds: () => ({ x: 0, y: 0, width, height }),
  });
}

test('BrowserTabManager creates transparent bubblesOverlayView above webpage tabs, applies tight bounds, hides cleanly, and reparents', async () => {
  const handlers = new Map();
  const fakeBridge = {
    handle: (method, fn) => handlers.set(method, fn),
    onNotification: () => {},
    notify: () => {},
    isConnected: () => true,
    call: async () => ({}),
  };

  const mainWin = makeHostWin(1, 1280, 800);
  const detachedWin = makeHostWin(2, 1024, 740);
  const originPolicy = new OriginPolicy();
  const fakeSession = createFakeSession();

  let nextWcId = 20;
  const createdViews = [];
  const createWebContentsView = (opts) => {
    const wcId = nextWcId++;
    const wcEmitter = new EventEmitter();
    let currentUrl = 'about:blank';
    let destroyed = false;
    const sentMessages = [];
    const wc = Object.assign(wcEmitter, {
      id: wcId,
      options: opts,
      sentMessages,
      isDestroyed: () => destroyed,
      isFocused: () => false,
      focus: () => {},
      getUserAgent: () => 'Chrome/140.0.0.0',
      setUserAgent: () => {},
      setZoomFactor: () => {},
      setAudioMuted: () => {},
      loadURL: async (u) => {
        currentUrl = u;
        wcEmitter.emit('did-finish-load');
      },
      getURL: () => currentUrl,
      getTitle: () => 'Test',
      send: (channel, payload) => {
        sentMessages.push({ channel, payload });
      },
      navigationHistory: { canGoBack: () => false, canGoForward: () => false },
      setWindowOpenHandler: () => {},
      executeJavaScript: async () => undefined,
      close: () => {
        destroyed = true;
        wcEmitter.emit('destroyed');
      },
      debugger: Object.assign(new EventEmitter(), {
        isAttached: () => false,
        attach: () => {},
        detach: () => {},
      }),
    });
    const view = {
      options: opts,
      webContents: wc,
      backgroundColor: null,
      visible: false,
      bounds: { x: 0, y: 0, width: 0, height: 0 },
      setBackgroundColor: (color) => {
        view.backgroundColor = color;
      },
      setVisible: (v) => {
        view.visible = Boolean(v);
      },
      setBounds: (b) => {
        view.bounds = { ...b };
      },
    };
    createdViews.push(view);
    return view;
  };

  const relayedActions = [];
  const tabMgr = new BrowserTabManager({
    bridge: fakeBridge,
    getMainWindow: () => mainWin,
    getAppUrl: () => 'http://127.0.0.1:43123/',
    originPolicy,
    isHeadlessTest: true,
    onBubblesOverlayAction: (action) => relayedActions.push(action),
    createWebContentsView,
    getSessionFromPartition: () => fakeSession,
  });
  tabMgr.registerHandlers();
  tabMgr.attachMainWindow(mainWin);

  // 1. Open active webpage tab
  await handlers.get('browser.openTab')({
    tabId: 'tab-1',
    url: 'https://example.com',
    bounds: { x: 240, y: 44, width: 1040, height: 756 },
    visible: true,
  });
  const webView1 = createdViews[0];
  assert.equal(webView1.visible, true);

  // 2. Push visible bubbles overlay state -> lazily creates transparent WebContentsView
  const sampleState = {
    visible: true,
    compact: false,
    viewportRect: { x: 240, y: 44, width: 1040, height: 756 },
    activeNodeId: 'n1',
    activeTabId: 'tab-1',
    canSavePage: true,
    visibleItems: [
      {
        id: 'n1',
        parentId: null,
        depth: 0,
        title: 'Example',
        url: 'https://example.com',
        childCount: 0,
        collapsed: false,
        active: true,
      },
    ],
    flatItems: [
      {
        id: 'n1',
        parentId: null,
        depth: 0,
        title: 'Example',
        url: 'https://example.com',
        childCount: 0,
        collapsed: false,
        active: true,
      },
    ],
    theme: 'light',
    accentLight: '#0f766e',
    accentDark: '#2dd4bf',
    accentFill: '#0f766e',
    uiFont: 'system-ui',
  };
  tabMgr.updateBubblesOverlayState(sampleState);

  const overlayView = createdViews[1];
  assert.ok(overlayView, 'expected dedicated bubblesOverlayView');
  assert.equal(overlayView.backgroundColor, '#00000000', 'overlay must use #00000000 transparent background');
  assert.equal(overlayView.options?.transparent, true, 'overlay options must set transparent: true');
  assert.equal(overlayView.webContents.getURL(), 'http://127.0.0.1:43123/?browserBubblesOverlay=1');
  assert.ok(tabMgr.getBubblesOverlaySender(), 'authorized sender descriptor is exposed for preload IPC guard');
  assert.equal(tabMgr.getBubblesOverlaySender().webContents.id, overlayView.webContents.id);

  // Must stay hidden until tight bounds arrive (zero flash)
  assert.equal(overlayView.visible, false);

  // 3. Apply tight bounds -> becomes visible strictly at tight rect and sits ABOVE webpage tab in z-order
  tabMgr.markBubblesOverlayReady();
  tabMgr.setBubblesOverlayBounds({ x: 248, y: 56, width: 242, height: 184 });
  assert.equal(overlayView.visible, true);
  assert.deepEqual(overlayView.bounds, { x: 248, y: 56, width: 242, height: 184 });
  assert.ok(
    mainWin.children.indexOf(overlayView) > mainWin.children.indexOf(webView1),
    'bubblesOverlayView must be stacked above the active webpage tab',
  );

  // 4. Switching to another webpage tab preserves z-order (bubblesOverlayView stays ABOVE new active tab!)
  await handlers.get('browser.openTab')({
    tabId: 'tab-2',
    url: 'https://svelte.dev',
    bounds: { x: 240, y: 44, width: 1040, height: 756 },
    visible: true,
  });
  const webView2 = createdViews[2];
  assert.equal(webView2.visible, true);
  assert.ok(
    mainWin.children.indexOf(overlayView) > mainWin.children.indexOf(webView2),
    'bubblesOverlayView must remain stacked above newly promoted webpage tabs',
  );

  // 5. Action relay works cleanly
  tabMgr.dispatchBubblesOverlayAction({ type: 'switch', nodeId: 'n1' });
  assert.deepEqual(relayedActions, [{ type: 'switch', nodeId: 'n1' }]);

  // 6. Toggling Pages off hides the overlay and resets bounds to 0x0
  tabMgr.updateBubblesOverlayState({ ...sampleState, visible: false });
  assert.equal(overlayView.visible, false);
  assert.deepEqual(overlayView.bounds, { x: 0, y: 0, width: 0, height: 0 });

  // Re-show and verify zero-sized bounds also hide cleanly
  tabMgr.updateBubblesOverlayState(sampleState);
  tabMgr.setBubblesOverlayBounds({ x: 248, y: 56, width: 242, height: 184 });
  assert.equal(overlayView.visible, true);
  tabMgr.setBubblesOverlayBounds({ x: 0, y: 0, width: 0, height: 0 });
  assert.equal(overlayView.visible, false);

  // 7. Reparenting moves bubblesOverlayView cleanly to detached window above webpage tabs
  tabMgr.setBubblesOverlayBounds({ x: 248, y: 56, width: 242, height: 184 });
  tabMgr.reparentToWindow(detachedWin);
  assert.equal(mainWin.children.includes(overlayView), false);
  assert.equal(detachedWin.children.includes(overlayView), true);
  assert.ok(
    detachedWin.children.indexOf(overlayView) > detachedWin.children.indexOf(webView2),
    'reparented bubblesOverlayView stays stacked above reparented webpage tabs',
  );

  // 8. Shutdown destroys overlay cleanly
  tabMgr.shutdownAll();
  assert.equal(overlayView.webContents.isDestroyed(), true);
  assert.equal(tabMgr.getBubblesOverlaySender(), null);
});
