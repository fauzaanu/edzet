import assert from 'node:assert/strict';
import test from 'node:test';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const { WebSocketServer } = require('ws');
const { ShellBridge } = require('../dist/shellBridge.js');
const {
  RecorderPermissionsController,
  normalizeMediaAccessStatus,
  parseMediaSourceWindowId,
  resolveSystemSettingsUrl,
} = require('../dist/recorderPermissions.js');
const {
  RecorderTrayController,
  formatRecorderElapsed,
  buildRecorderTrayTitle,
} = require('../dist/recorderTray.js');

async function startMockBridgePair() {
  const token = 'r'.repeat(64);
  const receivedFromElectron = [];
  let serverSocket = null;
  let nextReqId = 1;
  const pending = new Map();

  const wss = new WebSocketServer({
    host: '127.0.0.1',
    port: 0,
    verifyClient: (info, done) => {
      done(info.req.headers['x-edzet-shell-token'] === token);
    },
  });

  await new Promise((resolve) => wss.once('listening', resolve));
  const address = wss.address();
  const url = `ws://127.0.0.1:${address.port}/edzet-shell/ws`;

  const connectedPromise = new Promise((resolve) => {
    wss.on('connection', (ws) => {
      serverSocket = ws;
      ws.on('message', (raw) => {
        const msg = JSON.parse(raw.toString('utf8'));
        receivedFromElectron.push(msg);
        if (msg.id && !msg.method && pending.has(msg.id)) {
          const entry = pending.get(msg.id);
          pending.delete(msg.id);
          if (msg.error) {
            entry.reject(new Error(msg.error.message || String(msg.error)));
          } else {
            entry.resolve(msg.result);
          }
        }
      });
      resolve();
    });
  });

  const bridge = new ShellBridge({ url, token });
  await bridge.connect(3000);
  await connectedPromise;

  return {
    bridge,
    receivedFromElectron,
    callElectron(method, params = {}) {
      const id = `go-${nextReqId++}`;
      return new Promise((resolve, reject) => {
        pending.set(id, { resolve, reject });
        serverSocket.send(JSON.stringify({ id, method, params }));
      });
    },
    notifyElectron(method, params = {}) {
      serverSocket.send(JSON.stringify({ method, params }));
    },
    async close() {
      bridge.close();
      if (serverSocket) {
        try {
          serverSocket.terminate();
        } catch {
          // ignore
        }
      }
      await new Promise((resolve) => wss.close(() => resolve()));
    },
  };
}

test('recorderPermissions helpers normalize statuses, parse CGWindowID, and allowlist settings URLs', () => {
  assert.equal(normalizeMediaAccessStatus('granted'), 'granted');
  assert.equal(normalizeMediaAccessStatus('not-determined'), 'not_determined');
  assert.equal(normalizeMediaAccessStatus('restricted'), 'denied');
  assert.equal(normalizeMediaAccessStatus('denied'), 'denied');
  assert.equal(normalizeMediaAccessStatus(''), 'unknown');

  assert.equal(parseMediaSourceWindowId('window:12345:0'), 12345);
  assert.equal(parseMediaSourceWindowId('screen:1:0'), 0);
  assert.equal(parseMediaSourceWindowId('window:0:0'), 0);
  assert.equal(parseMediaSourceWindowId('invalid'), 0);

  assert.equal(
    resolveSystemSettingsUrl('screen'),
    'x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture',
  );
  assert.equal(
    resolveSystemSettingsUrl('microphone'),
    'x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone',
  );
  assert.equal(
    resolveSystemSettingsUrl('javascript:alert(1)'),
    'x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture',
  );
});

test('RecorderPermissionsController handles check, request, settings, and targetWindow over ShellBridge', async () => {
  const pair = await startMockBridgePair();
  try {
    let screenStatus = 'denied';
    let micStatus = 'not-determined';
    let desktopCapturerProbed = 0;
    let micAsked = 0;
    const openedUrls = [];

    const mockWindow = {
      isDestroyed: () => false,
      getMediaSourceId: () => 'window:7788:0',
      getBounds: () => ({ x: 0, y: 0, width: 1200, height: 800 }),
    };

    const ctrl = new RecorderPermissionsController({
      bridge: pair.bridge,
      getMainWindow: () => mockWindow,
      isHeadlessTest: false,
      deps: {
        platform: 'darwin',
        pid: 43210,
        getMediaAccessStatus: (type) => (type === 'screen' ? screenStatus : micStatus),
        askForMediaAccess: async () => {
          micAsked++;
          micStatus = 'granted';
          return true;
        },
        probeDesktopCapturer: async () => {
          desktopCapturerProbed++;
          // Simulate macOS registering app in System Settings while requiring relaunch.
        },
        openExternalUrl: async (url) => {
          openedUrls.push(url);
        },
        getWindowScaleFactor: () => 2,
      },
    });
    ctrl.registerHandlers();

    const initial = await pair.callElectron('recorder.checkPermissions');
    assert.deepEqual(initial, {
      screen: 'denied',
      microphone: 'not_determined',
      platform: 'darwin',
    });

    const requested = await pair.callElectron('recorder.requestPermissions', {
      screen: true,
      microphone: true,
    });
    assert.equal(desktopCapturerProbed, 1);
    assert.equal(micAsked, 1);
    assert.equal(requested.screen, 'denied');
    assert.equal(requested.microphone, 'granted');
    assert.equal(requested.needsRelaunch, true);
    assert.match(requested.hint, /relaunch/i);

    const openRes = await pair.callElectron('recorder.openScreenSettings', { pane: 'microphone' });
    assert.deepEqual(openRes, { ok: true });
    assert.deepEqual(openedUrls, [
      'x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone',
    ]);

    const target = await pair.callElectron('recorder.getTargetWindow');
    assert.deepEqual(target, { windowId: 7788, pid: 43210, scaleFactor: 2 });
  } finally {
    await pair.close();
  }
});

test('RecorderTrayController formats titles, manages tray lifecycle, emits trayAction, and no-ops in headless mode', async () => {
  assert.equal(formatRecorderElapsed(0), '00:00');
  assert.equal(formatRecorderElapsed(12_400), '00:12');
  assert.equal(formatRecorderElapsed(3_665_000), '1:01:05');
  assert.equal(buildRecorderTrayTitle('recording', 12_000), '● 00:12');
  assert.equal(buildRecorderTrayTitle('paused', 12_000), '❚❚ 00:12');

  const pair = await startMockBridgePair();
  try {
    let trayCreates = 0;
    let trayDestroys = 0;
    let lastTitle = '';
    let lastTooltip = '';
    let lastMenuTemplate = [];
    let windowFocused = false;

    const fakeTray = () => {
      let destroyed = false;
      return {
        setTitle(t) {
          lastTitle = t;
        },
        setToolTip(tip) {
          lastTooltip = tip;
        },
        setContextMenu(menu) {
          lastMenuTemplate = menu;
        },
        destroy() {
          if (!destroyed) {
            destroyed = true;
            trayDestroys++;
          }
        },
        isDestroyed() {
          return destroyed;
        },
      };
    };

    const mockWin = {
      isDestroyed: () => false,
      isMinimized: () => false,
      restore: () => {},
      show: () => {},
      focus: () => {
        windowFocused = true;
      },
    };

    const trayCtrl = new RecorderTrayController({
      bridge: pair.bridge,
      getMainWindow: () => mockWin,
      isHeadlessTest: false,
      deps: {
        createTray: () => {
          trayCreates++;
          return fakeTray();
        },
        createTemplateIcon: () => ({}),
        buildMenu: (template) => template,
        now: () => 1_000_000,
      },
    });
    trayCtrl.registerHandlers();

    // Start recording -> creates tray with ● 00:12
    await pair.callElectron('recorder.trayUpdate', {
      status: 'recording',
      elapsedMs: 12_000,
      markerCount: 2,
    });
    assert.equal(trayCreates, 1);
    assert.equal(lastTitle, '● 00:12');
    assert.match(lastTooltip, /2 markers/);

    // Click Pause, Drop Marker, Stop & Open Studio in context menu
    const pauseItem = lastMenuTemplate.find((item) => item.label === 'Pause Recording');
    assert.ok(pauseItem);
    pauseItem.click();

    // Transition to paused -> updates existing tray without leaking a second one
    await pair.callElectron('recorder.trayUpdate', {
      status: 'paused',
      elapsedMs: 15_000,
      markerCount: 2,
    });
    assert.equal(trayCreates, 1);
    assert.equal(lastTitle, '❚❚ 00:15');
    const resumeItem = lastMenuTemplate.find((item) => item.label === 'Resume Recording');
    assert.ok(resumeItem);
    resumeItem.click();

    const markerItem = lastMenuTemplate.find((item) => item.label === 'Drop Marker');
    markerItem.click();

    const stopItem = lastMenuTemplate.find((item) => item.label === 'Stop & Open Studio');
    stopItem.click();
    assert.equal(windowFocused, true);
    assert.equal(lastTitle, '■ Stopping…');
    // Duplicate clicks on Stop while stopping must be ignored, while Cancel remains enabled.
    stopItem.click();
    const stoppingMenuStop = lastMenuTemplate.find((item) => item.label === 'Stopping…');
    assert.ok(stoppingMenuStop);
    assert.equal(stoppingMenuStop.enabled, false);
    const cancelItem = lastMenuTemplate.find((item) => item.label === 'Cancel Recording');
    assert.notEqual(cancelItem.enabled, false);
    cancelItem.click();

    // Allow WebSocket notifications to flush
    await new Promise((r) => setTimeout(r, 30));
    const actions = pair.receivedFromElectron
      .filter((m) => m.method === 'recorder.trayAction')
      .map((m) => m.params.action);
    assert.deepEqual(actions, ['pause', 'resume', 'marker', 'stop', 'cancel']);

    // Idle / processing destroys tray cleanly
    await pair.callElectron('recorder.trayUpdate', { status: 'processing', elapsedMs: 0, markerCount: 0 });
    assert.equal(trayDestroys, 1);
    assert.equal(trayCtrl.getStatus(), 'idle');

    trayCtrl.dispose();

    // Headless test mode must never instantiate native Tray
    let headlessCreates = 0;
    const headlessTray = new RecorderTrayController({
      bridge: pair.bridge,
      getMainWindow: () => null,
      isHeadlessTest: true,
      deps: {
        createTray: () => {
          headlessCreates++;
          return fakeTray();
        },
        createTemplateIcon: () => ({}),
        buildMenu: (template) => template,
        now: () => 1_000_000,
      },
    });
    headlessTray.update({ status: 'recording', elapsedMs: 5000, markerCount: 1 });
    assert.equal(headlessCreates, 0);
    assert.equal(headlessTray.getStatus(), 'recording');
    headlessTray.destroy();
    assert.equal(headlessTray.getStatus(), 'idle');

    // Native Tray creation errors must be caught and never crash the Electron main process
    const failingTray = new RecorderTrayController({
      bridge: pair.bridge,
      getMainWindow: () => null,
      isHeadlessTest: false,
      deps: {
        createTray: () => {
          throw new Error('simulated native tray failure');
        },
        createTemplateIcon: () => ({}),
        buildMenu: (template) => template,
        now: () => 1_000_000,
      },
    });
    assert.doesNotThrow(() => {
      failingTray.update({ status: 'recording', elapsedMs: 1000, markerCount: 0 });
    });
    failingTray.destroy();
  } finally {
    await pair.close();
  }
});
