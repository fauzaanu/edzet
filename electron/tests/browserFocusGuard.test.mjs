import assert from 'node:assert/strict';
import { EventEmitter } from 'node:events';
import test from 'node:test';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const {
  BrowserTabManager,
  isCdpSyntheticInputMethod,
  isHostUserInteractionEventType,
  isUserPointerFocusEventType,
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

function createFocusCoordinator() {
  let activeOwner = null;
  return {
    getActiveOwner: () => activeOwner,
    setActiveOwner: (owner) => {
      const prev = activeOwner;
      activeOwner = owner;
      if (prev && prev !== owner && typeof prev._onLostFocus === 'function') {
        prev._onLostFocus();
      }
      if (owner && prev !== owner && typeof owner._onGainedFocus === 'function') {
        owner._onGainedFocus();
      }
    },
    clearActiveOwner: (owner) => {
      if (activeOwner === owner) {
        activeOwner = null;
      }
    },
  };
}

function createFakeHostWindow(id, coordinator, { focused = true, contentSize = [1280, 840] } = {}) {
  const winEmitter = new EventEmitter();
  const wcEmitter = new EventEmitter();
  let destroyed = false;
  let winFocused = focused;
  let hostFocusCalls = 0;
  let ignoreNextFocusCall = false;
  const childViews = [];
  const addChildCalls = [];
  const removeChildCalls = [];

  const hostWc = Object.assign(wcEmitter, {
    id,
    isDestroyed: () => destroyed,
    isFocused: () => !destroyed && winFocused && coordinator.getActiveOwner() === hostWc,
    focus: () => {
      hostFocusCalls += 1;
      if (ignoreNextFocusCall) {
        ignoreNextFocusCall = false;
        return;
      }
      if (!destroyed) {
        coordinator.setActiveOwner(hostWc);
      }
    },
    _onGainedFocus: () => {
      wcEmitter.emit('focus');
    },
    _onLostFocus: () => {
      wcEmitter.emit('blur');
    },
  });

  const win = Object.assign(winEmitter, {
    webContents: hostWc,
    contentView: {
      addChildView: (view) => {
        addChildCalls.push(view);
        const idx = childViews.indexOf(view);
        if (idx >= 0) childViews.splice(idx, 1);
        childViews.push(view);
        if (typeof view._onAddedToWindow === 'function') {
          view._onAddedToWindow(win);
        }
      },
      removeChildView: (view) => {
        removeChildCalls.push(view);
        const idx = childViews.indexOf(view);
        if (idx >= 0) childViews.splice(idx, 1);
      },
    },
    isDestroyed: () => destroyed,
    isFocused: () => !destroyed && winFocused,
    setWindowFocused: (next) => {
      winFocused = next;
      if (next) winEmitter.emit('focus');
      else winEmitter.emit('blur');
    },
    setIgnoreNextHostFocusCall: (flag) => {
      ignoreNextFocusCall = flag;
    },
    getContentSize: () => [...contentSize],
    destroy: () => {
      destroyed = true;
      winEmitter.emit('closed');
    },
    stats: () => ({
      hostFocusCalls,
      childViews: [...childViews],
      addChildCalls: [...addChildCalls],
      removeChildCalls: [...removeChildCalls],
    }),
  });

  if (focused && !coordinator.getActiveOwner()) {
    coordinator.setActiveOwner(hostWc);
  }

  return win;
}

function createFakeTabFactory(coordinator, { stealFocusOnShow = false, stealFocusOnAddChild = false } = {}) {
  let nextWcId = 100;
  const createdViews = [];

  const createWebContentsView = () => {
    const wcId = nextWcId++;
    const wcEmitter = new EventEmitter();
    const dbgEmitter = new EventEmitter();
    let destroyed = false;
    let visible = false;
    let bounds = { x: 0, y: 0, width: 0, height: 0 };
    let url = 'about:blank';
    let title = '';
    let tabFocusCalls = 0;
    let setVisibleTrueCalls = 0;
    let debuggerAttached = false;
    let cdpCommandHandler = async () => ({});

    const wc = Object.assign(wcEmitter, {
      id: wcId,
      isDestroyed: () => destroyed,
      isFocused: () => !destroyed && coordinator.getActiveOwner() === wc,
      focus: () => {
        tabFocusCalls += 1;
        if (!destroyed) {
          coordinator.setActiveOwner(wc);
        }
      },
      _onGainedFocus: () => {
        wcEmitter.emit('focus');
      },
      _onLostFocus: () => {
        wcEmitter.emit('blur');
      },
      simulateFocusSteal: () => {
        if (!destroyed) {
          coordinator.setActiveOwner(wc);
        }
      },
      setUserAgent: () => {},
      setZoomFactor: () => {},
      setAudioMuted: () => {},
      loadURL: async (targetUrl) => {
        url = targetUrl;
      },
      reload: () => {},
      reloadIgnoringCache: () => {},
      stop: () => {},
      getURL: () => url,
      getTitle: () => title,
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
        if (!destroyed) {
          destroyed = true;
          coordinator.clearActiveOwner(wc);
          wcEmitter.emit('destroyed');
        }
      },
      debugger: Object.assign(dbgEmitter, {
        isAttached: () => debuggerAttached,
        attach: () => {
          debuggerAttached = true;
        },
        detach: () => {
          debuggerAttached = false;
        },
        sendCommand: async (method, params, sessionId) => {
          return await cdpCommandHandler(method, params, sessionId, wc);
        },
      }),
      setCdpCommandHandler: (fn) => {
        cdpCommandHandler = fn;
      },
    });

    const view = {
      webContents: wc,
      setVisible: (next) => {
        visible = Boolean(next);
        if (visible) {
          setVisibleTrueCalls += 1;
          if (stealFocusOnShow) {
            wc.simulateFocusSteal();
          }
        }
      },
      setBounds: (next) => {
        bounds = { ...next };
      },
      _onAddedToWindow: () => {
        if (stealFocusOnAddChild) {
          wc.simulateFocusSteal();
        }
      },
      stats: () => ({
        visible,
        bounds: { ...bounds },
        tabFocusCalls,
        setVisibleTrueCalls,
      }),
    };

    createdViews.push(view);
    return view;
  };

  return { createWebContentsView, createdViews };
}

function createHarness(options = {}) {
  let clock = 10_000;
  const coordinator = createFocusCoordinator();
  const mainWin = createFakeHostWindow(1, coordinator, {
    focused: options.mainWindowFocused ?? true,
  });
  const bridge = new FakeBridge();
  const sessions = new Map();
  const tabFactory = createFakeTabFactory(coordinator, {
    stealFocusOnShow: options.stealFocusOnShow ?? false,
    stealFocusOnAddChild: options.stealFocusOnAddChild ?? false,
  });

  const manager = new BrowserTabManager({
    bridge,
    getMainWindow: () => mainWin,
    originPolicy: new OriginPolicy(),
    isHeadlessTest: options.isHeadlessTest ?? false,
    createWebContentsView: tabFactory.createWebContentsView,
    getSessionFromPartition: (partition) => {
      if (!sessions.has(partition)) sessions.set(partition, createFakeSession());
      return sessions.get(partition);
    },
    now: () => clock,
  });
  manager.registerHandlers();
  manager.attachMainWindow(mainWin);

  return {
    coordinator,
    mainWin,
    bridge,
    manager,
    createdViews: tabFactory.createdViews,
    advanceTime: (ms) => {
      clock += ms;
    },
  };
}

function flushImmediate() {
  return new Promise((resolve) => setImmediate(resolve));
}

test('event type predicates distinguish genuine pointer focus intent from hover/scroll and CDP input', () => {
  for (const ok of ['mouseDown', 'pointerDown', 'touchStart', 'gestureTapDown', 'gestureTap', 'contextMenu']) {
    assert.equal(isUserPointerFocusEventType(ok), true, `expected ${ok} to authorize tab focus`);
    assert.equal(isHostUserInteractionEventType(ok), true, `expected ${ok} to count as host interaction`);
  }
  for (const nonFocus of ['mouseMove', 'mouseEnter', 'mouseLeave', 'mouseWheel', 'mouseUp', 'gestureScrollUpdate', 'keyUp', '', null, undefined]) {
    assert.equal(isUserPointerFocusEventType(nonFocus), false, `expected ${String(nonFocus)} NOT to authorize tab focus`);
  }
  assert.equal(isUserPointerFocusEventType('keyDown'), false);
  assert.equal(isHostUserInteractionEventType('keyDown'), true);
  assert.equal(isHostUserInteractionEventType('rawKeyDown'), true);
  assert.equal(isHostUserInteractionEventType('mouseMove'), false);
  assert.equal(isHostUserInteractionEventType('mouseWheel'), false);

  assert.equal(isCdpSyntheticInputMethod('Input.dispatchMouseEvent'), true);
  assert.equal(isCdpSyntheticInputMethod('Input.dispatchKeyEvent'), true);
  assert.equal(isCdpSyntheticInputMethod('Input.insertText'), true);
  assert.equal(isCdpSyntheticInputMethod('DOM.focus'), false);
  assert.equal(isCdpSyntheticInputMethod('Page.navigate'), false);
});

test('visible AI follow-mode tab cannot steal focus on openTab, setVisible, setBounds, navigate, or webpage autofocus', async () => {
  const { mainWin, bridge, manager, createdViews } = createHarness({
    stealFocusOnShow: true,
    stealFocusOnAddChild: true,
  });

  try {
    assert.equal(mainWin.webContents.isFocused(), true);

    await bridge.invoke('browser.openTab', {
      tabId: 'tab-follow-1',
      url: 'https://www.google.com',
      visible: true,
      bounds: { x: 400, y: 60, width: 600, height: 700 },
    });

    const view = createdViews[0];
    assert.equal(view.stats().visible, true);
    assert.equal(mainWin.webContents.isFocused(), true, 'openTab with visible:true must keep focus in mainWindow');
    assert.equal(view.webContents.isFocused(), false);

    // Simulate AI navigating to a page with <input autofocus> or JS element.focus()
    await bridge.invoke('browser.navigate', {
      tabId: 'tab-follow-1',
      url: 'https://news.ycombinator.com/login',
    });
    view.webContents.simulateFocusSteal();
    assert.equal(mainWin.webContents.isFocused(), true, 'visible tab autofocus must immediately bounce back to mainWindow');
    assert.equal(view.webContents.isFocused(), false);

    // Simulate repeated bounds updates (e.g. Chat textarea growing while user types)
    const addCountBefore = mainWin.stats().addChildCalls.length;
    const showCountBefore = view.stats().setVisibleTrueCalls;
    await bridge.invoke('browser.setBounds', {
      tabId: 'tab-follow-1',
      bounds: { x: 400, y: 60, width: 580, height: 700 },
    });
    await bridge.invoke('browser.setBounds', {
      tabId: 'tab-follow-1',
      bounds: { x: 400, y: 60, width: 560, height: 700 },
    });
    assert.equal(
      mainWin.stats().addChildCalls.length,
      addCountBefore,
      'setBounds on already-visible top tab must not redundantly reorder addChildView',
    );
    assert.equal(
      view.stats().setVisibleTrueCalls,
      showCountBefore,
      'setBounds on already-visible top tab must not redundantly call setVisible(true)',
    );
    assert.equal(mainWin.webContents.isFocused(), true);

    await flushImmediate();
    assert.equal(mainWin.webContents.isFocused(), true);
  } finally {
    manager.shutdownAll();
  }
});

test('hovering or scrolling over a visible browser tab while typing in Chat does NOT authorize focus theft', async () => {
  const { mainWin, bridge, manager, createdViews } = createHarness();

  try {
    await bridge.invoke('browser.openTab', {
      tabId: 'tab-hover',
      url: 'https://example.com',
      visible: true,
      bounds: { x: 400, y: 60, width: 600, height: 700 },
    });
    const wc = createdViews[0].webContents;

    wc.emit('before-mouse-event', {}, { type: 'mouseEnter', x: 10, y: 10 });
    wc.emit('before-mouse-event', {}, { type: 'mouseMove', x: 25, y: 40 });
    wc.emit('before-mouse-event', {}, { type: 'mouseWheel', x: 25, y: 40 });
    wc.emit('before-mouse-event', {}, { type: 'mouseUp', x: 25, y: 40 });
    wc.emit('input-event', {}, { type: 'gestureScrollUpdate' });

    // Page JS tries to grab focus after hover/scroll
    wc.simulateFocusSteal();
    assert.equal(mainWin.webContents.isFocused(), true);
    assert.equal(wc.isFocused(), false);
  } finally {
    manager.shutdownAll();
  }
});

test('hidden/background tabs never steal focus and ignore pointer events', async () => {
  const { mainWin, bridge, manager, createdViews } = createHarness();

  try {
    await bridge.invoke('browser.openTab', {
      tabId: 'tab-bg',
      url: 'https://example.com',
      visible: false,
      bounds: { x: 400, y: 60, width: 600, height: 700 },
    });
    const wc = createdViews[0].webContents;

    wc.emit('before-mouse-event', {}, { type: 'mouseDown', button: 'left', x: 20, y: 20 });
    wc.simulateFocusSteal();
    assert.equal(mainWin.webContents.isFocused(), true);
    assert.equal(wc.isFocused(), false);
  } finally {
    manager.shutdownAll();
  }
});

test('explicit user click inside visible WebContentsView keeps focus in browser (both event orderings) and revokes on return to Chat', async () => {
  const { mainWin, bridge, manager, createdViews } = createHarness();

  try {
    await bridge.invoke('browser.openTab', {
      tabId: 'tab-click',
      url: 'https://example.com',
      visible: true,
      bounds: { x: 400, y: 60, width: 600, height: 700 },
    });
    const wc = createdViews[0].webContents;

    // Ordering A: before-mouse-event (mouseDown) arrives before focus
    const hostFocusBefore = mainWin.stats().hostFocusCalls;
    wc.emit('before-mouse-event', {}, { type: 'mouseDown', button: 'left', x: 120, y: 90 });
    wc.simulateFocusSteal();
    await flushImmediate();
    assert.equal(wc.isFocused(), true, 'user mouseDown must allow focus to stay in browser tab');
    assert.equal(mainWin.webContents.isFocused(), false);
    assert.equal(mainWin.stats().hostFocusCalls, hostFocusBefore);

    // User clicks back into Chat (inside mainWindow.webContents)
    mainWin.webContents.emit('before-mouse-event', {}, { type: 'mouseDown', button: 'left', x: 80, y: 780 });
    mainWin.webContents.focus();
    assert.equal(mainWin.webContents.isFocused(), true);
    assert.equal(wc.isFocused(), false);

    // Now webpage tries to steal focus again via JS .focus() -> must bounce back to Chat!
    wc.simulateFocusSteal();
    assert.equal(mainWin.webContents.isFocused(), true, 'returning to Chat must immediately revoke browser focus authorization');
    assert.equal(wc.isFocused(), false);

    // Ordering B (macOS AppKit): wc focus fires BEFORE before-mouse-event mouseDown on first click
    wc.simulateFocusSteal();
    assert.equal(mainWin.webContents.isFocused(), true, 'focus before mouseDown initially bounces');
    wc.emit('before-mouse-event', {}, { type: 'mouseDown', button: 'left', x: 150, y: 120 });
    await flushImmediate();
    assert.equal(wc.isFocused(), true, 'first-click mouseDown immediately restores focus to clicked browser tab');
    assert.equal(mainWin.webContents.isFocused(), false);

    // Also verify before-input-event (gestureTapDown) after user returns to Chat via keyboard
    mainWin.webContents.emit('before-input-event', {}, { type: 'keyDown', key: 'a' });
    mainWin.webContents.focus();
    assert.equal(mainWin.webContents.isFocused(), true);

    wc.emit('before-input-event', {}, { type: 'gestureTapDown' });
    wc.simulateFocusSteal();
    await flushImmediate();
    assert.equal(wc.isFocused(), true, 'gestureTapDown authorizes focus in browser tab');
  } finally {
    manager.shutdownAll();
  }
});

test('AI agent CDP Input.dispatchMouseEvent, DOM.focus, and Page.bringToFront never authorize or steal focus', async () => {
  const { mainWin, bridge, manager, createdViews, advanceTime } = createHarness();

  try {
    await bridge.invoke('browser.openTab', {
      tabId: 'tab-cdp',
      url: 'https://example.com',
      visible: true,
      bounds: { x: 400, y: 60, width: 600, height: 700 },
    });
    const wc = createdViews[0].webContents;

    // Simulate Chromium firing before-mouse-event, input-event, and focus during CDP Input.dispatchMouseEvent
    wc.setCdpCommandHandler(async (method) => {
      if (method === 'Input.dispatchMouseEvent') {
        wc.emit('before-mouse-event', {}, { type: 'mouseDown', button: 'left', x: 200, y: 150 });
        wc.emit('input-event', {}, { type: 'mouseDown' });
        wc.simulateFocusSteal();
      } else if (method === 'DOM.focus' || method === 'Page.bringToFront') {
        wc.simulateFocusSteal();
      }
      return {};
    });

    await bridge.invoke('browser.cdpSendCommand', {
      tabId: 'tab-cdp',
      method: 'Input.dispatchMouseEvent',
      params: { type: 'mousePressed', x: 200, y: 150, button: 'left', clickCount: 1 },
    });
    assert.equal(mainWin.webContents.isFocused(), true, 'CDP Input.dispatchMouseEvent must NOT authorize or steal focus');
    assert.equal(wc.isFocused(), false);

    // Late synthetic mouseDown still inside CDP cooldown must also be ignored
    advanceTime(30);
    wc.emit('before-mouse-event', {}, { type: 'mouseDown', button: 'left', x: 200, y: 150 });
    wc.simulateFocusSteal();
    assert.equal(mainWin.webContents.isFocused(), true, 'CDP cooldown must ignore synthetic follow-up mouseDown');
    assert.equal(wc.isFocused(), false);

    await bridge.invoke('browser.cdpSendCommand', {
      tabId: 'tab-cdp',
      method: 'DOM.focus',
      params: { backendNodeId: 42 },
    });
    assert.equal(mainWin.webContents.isFocused(), true, 'CDP DOM.focus must NOT steal focus');
    assert.equal(wc.isFocused(), false);

    await bridge.invoke('browser.cdpSendCommand', {
      tabId: 'tab-cdp',
      method: 'Page.bringToFront',
    });
    assert.equal(mainWin.webContents.isFocused(), true, 'CDP Page.bringToFront must NOT steal focus');
    assert.equal(wc.isFocused(), false);

    // After cooldown passes, a genuine user click works normally
    advanceTime(200);
    wc.emit('before-mouse-event', {}, { type: 'mouseDown', button: 'left', x: 200, y: 150 });
    wc.simulateFocusSteal();
    await flushImmediate();
    assert.equal(wc.isFocused(), true, 'genuine user click after CDP finishes works normally');
  } finally {
    manager.shutdownAll();
  }
});

test('switching tabs and hiding a tab revoke authorization and protect mainWindow focus', async () => {
  const { mainWin, bridge, manager, createdViews } = createHarness({
    stealFocusOnShow: true,
  });

  try {
    await bridge.invoke('browser.openTab', {
      tabId: 'tab-1',
      url: 'https://example.com/1',
      visible: true,
      bounds: { x: 400, y: 60, width: 600, height: 700 },
    });
    await bridge.invoke('browser.openTab', {
      tabId: 'tab-2',
      url: 'https://example.com/2',
      visible: false,
      bounds: { x: 400, y: 60, width: 600, height: 700 },
    });

    const wc1 = createdViews[0].webContents;
    const wc2 = createdViews[1].webContents;

    // User clicks into tab 1
    wc1.emit('before-mouse-event', {}, { type: 'mouseDown', button: 'left', x: 50, y: 50 });
    assert.equal(wc1.isFocused(), true);

    // Hiding tab 1 restores focus to mainWindow and revokes tab 1 authorization
    await bridge.invoke('browser.setVisible', { tabId: 'tab-1', visible: false });
    assert.equal(mainWin.webContents.isFocused(), true);
    assert.equal(wc1.isFocused(), false);

    // Re-showing tab 1 programmatically (without new user click) must NOT steal focus
    await bridge.invoke('browser.setVisible', { tabId: 'tab-1', visible: true });
    assert.equal(mainWin.webContents.isFocused(), true);
    assert.equal(wc1.isFocused(), false);

    // Switching to tab 2 programmatically must NOT steal focus
    await bridge.invoke('browser.setVisible', { tabId: 'tab-2', visible: true });
    assert.equal(mainWin.webContents.isFocused(), true);
    assert.equal(wc2.isFocused(), false);
  } finally {
    manager.shutdownAll();
  }
});

test('detached browser window (reparentToWindow) bounces focus to its active host window and never steals OS focus from mainWindow', async () => {
  const { coordinator, mainWin, bridge, manager, createdViews } = createHarness();
  const detachedWin = createFakeHostWindow(2, coordinator, { focused: false });

  try {
    await bridge.invoke('browser.openTab', {
      tabId: 'tab-detach',
      url: 'https://example.com',
      visible: true,
      bounds: { x: 400, y: 60, width: 600, height: 700 },
    });
    const wc = createdViews[0].webContents;

    // Detach browser panel to secondary window while user stays focused in mainWindow Chat
    manager.reparentToWindow(detachedWin);
    await bridge.invoke('browser.setBounds', {
      tabId: 'tab-detach',
      bounds: { x: 0, y: 40, width: 920, height: 680 },
    });
    await bridge.invoke('browser.setVisible', { tabId: 'tab-detach', visible: true });

    const detachedFocusBefore = detachedWin.stats().hostFocusCalls;
    const mainFocusBefore = mainWin.stats().hostFocusCalls;
    // Detached window is NOT focused (user is typing in mainWindow Chat); webpage autofocus
    // inside detachedWin must NOT activate detachedWin or steal OS focus.
    wc.simulateFocusSteal();
    assert.equal(detachedWin.stats().hostFocusCalls, detachedFocusBefore);
    assert.equal(mainWin.stats().hostFocusCalls, mainFocusBefore);

    // Later user switches focus to detachedWin (e.g. clicking its titlebar) -> unauthorized tab
    // must immediately yield focus to detachedWin.webContents!
    mainWin.setWindowFocused(false);
    detachedWin.setWindowFocused(true);
    assert.equal(detachedWin.webContents.isFocused(), true);
    assert.equal(wc.isFocused(), false);

    // Webpage autofocus while detachedWin IS focused bounces back to detachedWin.webContents (not mainWindow)
    const mainFocusCallsMid = mainWin.stats().hostFocusCalls;
    wc.simulateFocusSteal();
    assert.equal(detachedWin.webContents.isFocused(), true);
    assert.equal(mainWin.stats().hostFocusCalls, mainFocusCallsMid);

    // Dock browser panel back to mainWindow
    detachedWin.setWindowFocused(false);
    mainWin.setWindowFocused(true);
    mainWin.webContents.focus();
    manager.reparentToWindow(mainWin);
    await bridge.invoke('browser.setBounds', {
      tabId: 'tab-detach',
      bounds: { x: 400, y: 60, width: 600, height: 700 },
    });
    await bridge.invoke('browser.setVisible', { tabId: 'tab-detach', visible: true });

    wc.simulateFocusSteal();
    assert.equal(mainWin.webContents.isFocused(), true, 'docked-back tab bounces unauthorized focus back to mainWindow');
    assert.equal(wc.isFocused(), false);
  } finally {
    manager.shutdownAll();
  }
});

test('setImmediate follow-up restores focus when synchronous hostWindow.webContents.focus() is ignored mid-becomeFirstResponder', async () => {
  const { mainWin, bridge, manager, createdViews } = createHarness();

  try {
    await bridge.invoke('browser.openTab', {
      tabId: 'tab-reentrant',
      url: 'https://example.com',
      visible: true,
      bounds: { x: 400, y: 60, width: 600, height: 700 },
    });
    const wc = createdViews[0].webContents;

    // Simulate macOS AppKit ignoring the first synchronous makeFirstResponder: call
    mainWin.setIgnoreNextHostFocusCall(true);
    wc.simulateFocusSteal();
    assert.equal(wc.isFocused(), true, 'tab momentarily kept focus when synchronous restore was ignored');

    // On the next event turn, setImmediate re-verifies and restores focus to mainWindow
    await flushImmediate();
    assert.equal(mainWin.webContents.isFocused(), true, 'setImmediate follow-up must restore mainWindow focus');
    assert.equal(wc.isFocused(), false);
  } finally {
    manager.shutdownAll();
  }
});

test('stale host focus event after user click does not revoke active browser focus, while silent dom-ready focus is bounced', async () => {
  const { coordinator, mainWin, bridge, manager, createdViews } = createHarness();

  try {
    await bridge.invoke('browser.openTab', {
      tabId: 'tab-edge',
      url: 'https://example.com',
      visible: true,
      bounds: { x: 400, y: 60, width: 600, height: 700 },
    });
    const wc = createdViews[0].webContents;

    // Ordering B user click in browser tab
    wc.simulateFocusSteal();
    wc.emit('before-mouse-event', {}, { type: 'mouseDown', button: 'left', x: 80, y: 80 });
    await flushImmediate();
    assert.equal(wc.isFocused(), true);

    // A stale delayed hostWc 'focus' event arriving while wc is focused must NOT revoke user click
    mainWin.webContents.emit('focus');
    wc.simulateFocusSteal();
    assert.equal(wc.isFocused(), true, 'stale delayed host focus must not revoke active focused browser tab');

    // Now user clicks back into Chat -> revokes authorization
    mainWin.webContents.emit('before-mouse-event', {}, { type: 'mouseDown', button: 'left', x: 40, y: 780 });
    mainWin.webContents.focus();
    assert.equal(mainWin.webContents.isFocused(), true);

    // Simulate Chromium silently making wc focused during load without emitting 'focus'
    coordinator.setActiveOwner({ _silentHolder: true }); // avoid firing wc focus event
    // Override isFocused temporarily via direct silent owner switch
    const origIsFocused = wc.isFocused;
    let silentFocused = true;
    wc.isFocused = () => silentFocused && coordinator.getActiveOwner() !== mainWin.webContents;
    wc.emit('dom-ready');
    assert.equal(mainWin.webContents.isFocused(), true, 'dom-ready must bounce silent unauthorized tab focus back to mainWindow');
    silentFocused = false;
    wc.isFocused = origIsFocused;
  } finally {
    manager.shutdownAll();
  }
});

test('headless test mode never invokes native focus restoration calls', async () => {
  const { mainWin, bridge, manager, createdViews } = createHarness({
    isHeadlessTest: true,
  });

  try {
    const initialCalls = mainWin.stats().hostFocusCalls;
    await bridge.invoke('browser.openTab', {
      tabId: 'tab-headless',
      url: 'https://example.com',
      visible: true,
      bounds: { x: 400, y: 60, width: 600, height: 700 },
    });
    createdViews[0].webContents.simulateFocusSteal();
    await flushImmediate();
    assert.equal(mainWin.stats().hostFocusCalls, initialCalls);
  } finally {
    manager.shutdownAll();
  }
});

test('20 rapid CDP Input.dispatchKeyEvent commands lease focus with 1 acquire + 1 delayed restore instead of 40 OS focus bounces', async () => {
  const coordinator = createFocusCoordinator();
  const mainWin = createFakeHostWindow(1, coordinator, { focused: true });
  const bridge = new FakeBridge();
  const sessions = new Map();
  const tabFactory = createFakeTabFactory(coordinator);
  let clock = 20_000;

  const manager = new BrowserTabManager({
    bridge,
    getMainWindow: () => mainWin,
    originPolicy: new OriginPolicy(),
    isHeadlessTest: false,
    cdpFocusLeaseIdleMs: 60,
    createWebContentsView: tabFactory.createWebContentsView,
    getSessionFromPartition: (partition) => {
      if (!sessions.has(partition)) sessions.set(partition, createFakeSession());
      return sessions.get(partition);
    },
    now: () => clock,
  });
  manager.registerHandlers();
  manager.attachMainWindow(mainWin);

  try {
    await bridge.invoke('browser.openTab', {
      tabId: 'tab-typing',
      url: 'https://example.com',
      visible: true,
      bounds: { x: 400, y: 60, width: 600, height: 700 },
    });
    const view = tabFactory.createdViews[0];
    const wc = view.webContents;
    const cdpMethods = [];
    wc.setCdpCommandHandler(async (method, params) => {
      cdpMethods.push({ method, params });
      return {};
    });

    assert.equal(mainWin.webContents.isFocused(), true);
    const hostFocusBefore = mainWin.stats().hostFocusCalls;
    const tabFocusBefore = view.stats().tabFocusCalls;

    // Dispatch 20 rapid key events (typing a 20-char burst including keyUp pairs).
    for (let i = 0; i < 20; i += 1) {
      await bridge.invoke('browser.cdpSendCommand', {
        tabId: 'tab-typing',
        method: 'Input.dispatchKeyEvent',
        params: { type: 'keyDown', key: 'a', text: 'a' },
      });
      await bridge.invoke('browser.cdpSendCommand', {
        tabId: 'tab-typing',
        method: 'Input.dispatchKeyEvent',
        params: { type: 'keyUp', key: 'a' },
      });
    }

    // Only 1 tab focus acquire and 0 premature host bounces during the burst!
    assert.equal(
      view.stats().tabFocusCalls - tabFocusBefore,
      1,
      '20 rapid CDP Input.dispatchKeyEvent commands must acquire tab focus once, not 20 times',
    );
    assert.equal(
      mainWin.stats().hostFocusCalls - hostFocusBefore,
      0,
      'host Chat focus must not bounce mid-typing burst',
    );
    assert.ok(
      cdpMethods.some(
        (m) => m.method === 'Emulation.setFocusEmulationEnabled' && m.params?.enabled === true,
      ),
      'Emulation.setFocusEmulationEnabled(true) must remain active during CDP session',
    );

    // Wait for the short idle lease timer to expire -> exactly 1 delayed restore to Chat!
    await new Promise((resolve) => setTimeout(resolve, 90));
    await flushImmediate();
    assert.equal(mainWin.webContents.isFocused(), true, 'host Chat focus must be restored after idle lease expires');
    assert.equal(wc.isFocused(), false);
    assert.equal(
      mainWin.stats().hostFocusCalls - hostFocusBefore,
      1,
      'expected exactly 1 delayed host focus restore after typing burst',
    );

    // Immediate restore on CDP detach during an active lease!
    await bridge.invoke('browser.cdpSendCommand', {
      tabId: 'tab-typing',
      method: 'Input.dispatchKeyEvent',
      params: { type: 'keyDown', key: 'b', text: 'b' },
    });
    assert.equal(wc.isFocused(), true, 'lease active immediately after keyDown');
    await bridge.invoke('browser.cdpDetach', { tabId: 'tab-typing' });
    assert.equal(mainWin.webContents.isFocused(), true, 'cdpDetach must immediately restore host Chat focus');
    assert.equal(wc.isFocused(), false);

    // Immediate restore on user pointer interaction in Chat during an active lease!
    await bridge.invoke('browser.cdpSendCommand', {
      tabId: 'tab-typing',
      method: 'Input.dispatchKeyEvent',
      params: { type: 'keyDown', key: 'c', text: 'c' },
    });
    assert.equal(wc.isFocused(), true, 'lease active immediately after keyDown');
    mainWin.webContents.emit('before-mouse-event', {}, { type: 'mouseDown', button: 'left', x: 50, y: 780 });
    assert.equal(mainWin.webContents.isFocused(), true, 'user pointer click in Chat must immediately revoke CDP lease and restore host focus');
    assert.equal(wc.isFocused(), false);
  } finally {
    manager.shutdownAll();
  }
});
