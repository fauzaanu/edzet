import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const { WebSocketServer } = require('ws');
const { ShellBridge } = require('../dist/shellBridge.js');
const {
  buildBrowserTabWebPreferences,
  clampBoundsToContentSize,
  normalizeCdpCommandError,
  sanitizeBounds,
} = require('../dist/browserTabs.js');
const {
  CORE_CAPABILITY_HEADER,
  CORE_WINDOW_NAME_HEADER,
  DEFAULT_KEYCHAIN_SERVICE,
  DEFAULT_OAUTH_SCHEME,
  DEFAULT_WINDOW_HEIGHT,
  DEFAULT_WINDOW_WIDTH,
  MACOS_DEFAULT_BROWSER_SETTINGS_URL,
  MIN_WINDOW_HEIGHT,
  MIN_WINDOW_WIDTH,
  WINDOW_STATE_FILENAME,
  buildCoreSpawnEnv,
  buildCoreWebRequestUrls,
  classifyIncomingUrl,
  createCoreCapabilityHeaderInjector,
  createMainWindowSenderGuard,
  evaluateMainWindowNavigation,
  evaluateWindowOpen,
  extractIncomingUrlsFromArgv,
  getDefaultBrowserStatus,
  handleDarwinMicrophonePermission,
  isAudienceWindowUrl,
  isCoreCapabilityRequest,
  isEdzetOrigin,
  loadWindowState,
  parseCoreHandshakeLine,
  resolveWindowStatePath,
  saveWindowStateSync,
  setAsDefaultBrowser,
  validateWindowBounds,
} = require('../dist/main.js');

const EDZET_ORIGIN = 'http://127.0.0.1:41234';

test('isEdzetOrigin enforces strict origin matching and rejects opaque/null origins', () => {
  assert.equal(isEdzetOrigin('http://127.0.0.1:41234/', EDZET_ORIGIN), true);
  assert.equal(isEdzetOrigin('http://127.0.0.1:41234/doc/abc#edzet-audience', EDZET_ORIGIN), true);

  assert.equal(isEdzetOrigin('http://127.0.0.1:9999/', EDZET_ORIGIN), false);
  assert.equal(isEdzetOrigin('http://localhost:41234/', EDZET_ORIGIN), false);
  assert.equal(isEdzetOrigin('https://127.0.0.1:41234/', EDZET_ORIGIN), false);
  assert.equal(isEdzetOrigin('https://example.com/', EDZET_ORIGIN), false);
  assert.equal(isEdzetOrigin('about:blank', EDZET_ORIGIN), false);
  assert.equal(isEdzetOrigin('about:blank', 'null'), false);
  assert.equal(isEdzetOrigin('data:text/html,hi', 'null'), false);
  assert.equal(isEdzetOrigin('', EDZET_ORIGIN), false);
  assert.equal(isEdzetOrigin('http://127.0.0.1:41234/', ''), false);
});

test('createMainWindowSenderGuard verifies both sender.id and senderFrame.url origin', () => {
  let destroyed = false;
  let win = {
    isDestroyed: () => destroyed,
    webContents: { id: 7 },
  };
  let allowedOrigin = EDZET_ORIGIN;

  const assertSender = createMainWindowSenderGuard(
    () => win,
    () => allowedOrigin,
  );

  // Valid main window & origin
  assert.doesNotThrow(() =>
    assertSender({
      sender: { id: 7 },
      senderFrame: { url: 'http://127.0.0.1:41234/index.html' },
    }),
  );

  // Wrong sender webContents id
  assert.throws(
    () =>
      assertSender({
        sender: { id: 99 },
        senderFrame: { url: 'http://127.0.0.1:41234/index.html' },
      }),
    /not the Edzet main window/i,
  );

  // Missing senderFrame or off-origin senderFrame.url
  assert.throws(
    () =>
      assertSender({
        sender: { id: 7 },
        senderFrame: null,
      }),
    /not the Edzet main window/i,
  );
  assert.throws(
    () =>
      assertSender({
        sender: { id: 7 },
        senderFrame: { url: 'https://evil.example/phish' },
      }),
    /not the Edzet main window/i,
  );
  assert.throws(
    () =>
      assertSender({
        sender: { id: 7 },
        senderFrame: { url: 'file:///etc/passwd' },
      }),
    /not the Edzet main window/i,
  );

  // Fails closed before handshake sets allowedOrigin
  allowedOrigin = '';
  assert.throws(
    () =>
      assertSender({
        sender: { id: 7 },
        senderFrame: { url: 'http://127.0.0.1:41234/' },
      }),
    /not the Edzet main window/i,
  );

  // Destroyed window
  allowedOrigin = EDZET_ORIGIN;
  destroyed = true;
  assert.throws(
    () =>
      assertSender({
        sender: { id: 7 },
        senderFrame: { url: 'http://127.0.0.1:41234/' },
      }),
    /not the Edzet main window/i,
  );
});

test('evaluateMainWindowNavigation guards will-navigate against off-origin navigations', () => {
  assert.deepEqual(
    evaluateMainWindowNavigation('http://127.0.0.1:41234/settings?tab=general', EDZET_ORIGIN),
    { action: 'allow' },
  );

  assert.deepEqual(
    evaluateMainWindowNavigation('https://edzet.com/docs', EDZET_ORIGIN),
    { action: 'deny', externalUrl: 'https://edzet.com/docs' },
  );

  assert.deepEqual(
    evaluateMainWindowNavigation('mailto:hello@edzet.com', EDZET_ORIGIN),
    { action: 'deny', externalUrl: 'mailto:hello@edzet.com' },
  );

  // Dangerous schemes must be denied WITHOUT opening externally
  assert.deepEqual(
    evaluateMainWindowNavigation('file:///etc/passwd', EDZET_ORIGIN),
    { action: 'deny' },
  );
  assert.deepEqual(
    evaluateMainWindowNavigation('javascript:alert(1)', EDZET_ORIGIN),
    { action: 'deny' },
  );
  assert.deepEqual(
    evaluateMainWindowNavigation('data:text/html,<script>alert(1)</script>', EDZET_ORIGIN),
    { action: 'deny' },
  );
});

test('evaluateWindowOpen allows only sandboxed #edzet-audience without preload and never opens Edzet origin externally', () => {
  const audienceUrl = `${EDZET_ORIGIN}/#edzet-audience`;
  assert.equal(isAudienceWindowUrl(audienceUrl, EDZET_ORIGIN), true);
  assert.equal(isAudienceWindowUrl('https://evil.example/#edzet-audience', EDZET_ORIGIN), false);
  assert.equal(isAudienceWindowUrl(`${EDZET_ORIGIN}/#other`, EDZET_ORIGIN), false);

  const allowDecision = evaluateWindowOpen(audienceUrl, EDZET_ORIGIN);
  assert.equal(allowDecision.action, 'allow');
  assert.equal(allowDecision.overrideBrowserWindowOptions.title, 'Edzet Audience');
  assert.deepEqual(allowDecision.overrideBrowserWindowOptions.webPreferences, {
    contextIsolation: true,
    nodeIntegration: false,
    sandbox: true,
  });
  assert.equal('preload' in (allowDecision.overrideBrowserWindowOptions.webPreferences ?? {}), false);

  // Other Edzet-origin URLs must be denied and NEVER forwarded to shell.openExternal
  const sameOriginOther = evaluateWindowOpen(`${EDZET_ORIGIN}/api/secret`, EDZET_ORIGIN);
  assert.deepEqual(sameOriginOther, { action: 'deny' });

  // External HTTP(S) URLs denied as Electron windows and forwarded to external browser
  const extDecision = evaluateWindowOpen('https://example.com/page', EDZET_ORIGIN);
  assert.deepEqual(extDecision, {
    action: 'deny',
    externalUrl: 'https://example.com/page',
  });

  // Disallowed external schemes denied silently
  assert.deepEqual(evaluateWindowOpen('file:///tmp/x.html', EDZET_ORIGIN), { action: 'deny' });
});

test('buildCoreSpawnEnv sets Electron-isolated keychain service and OAuth scheme defaults', () => {
  const envDefault = buildCoreSpawnEnv({ PATH: '/usr/bin' }, '/tmp/edzet-electron-data');
  assert.equal(envDefault.EDZET_DATA_DIR, '/tmp/edzet-electron-data');
  assert.equal(envDefault.EDZET_KEYCHAIN_SERVICE, DEFAULT_KEYCHAIN_SERVICE);
  assert.equal(envDefault.EDZET_KEYCHAIN_SERVICE, 'com.edzet.electron.plugins');
  assert.equal(envDefault.EDZET_OAUTH_SCHEME, DEFAULT_OAUTH_SCHEME);
  assert.equal(envDefault.EDZET_OAUTH_SCHEME, 'edzet-electron');

  const envOverride = buildCoreSpawnEnv(
    {
      EDZET_KEYCHAIN_SERVICE: 'custom.service',
      EDZET_OAUTH_SCHEME: 'custom-scheme',
    },
    '/tmp/custom-data',
  );
  assert.equal(envOverride.EDZET_KEYCHAIN_SERVICE, 'custom.service');
  assert.equal(envOverride.EDZET_OAUTH_SCHEME, 'custom-scheme');
});

test('handleDarwinMicrophonePermission handles granted, not-determined, denied, and restricted states', async () => {
  // granted -> immediate true without prompting
  let askCount = 0;
  let result = null;
  handleDarwinMicrophonePermission(
    () => 'granted',
    async () => {
      askCount++;
      return true;
    },
    (granted) => {
      result = granted;
    },
  );
  assert.equal(result, true);
  assert.equal(askCount, 0);

  // not-determined -> asks user and forwards grant
  const grantedViaPrompt = await new Promise((resolve) => {
    handleDarwinMicrophonePermission(
      () => 'not-determined',
      async () => {
        askCount++;
        return true;
      },
      resolve,
    );
  });
  assert.equal(grantedViaPrompt, true);
  assert.equal(askCount, 1);

  // not-determined -> rejected promise maps safely to false
  const rejectedPrompt = await new Promise((resolve) => {
    handleDarwinMicrophonePermission(
      () => 'not-determined',
      async () => {
        throw new Error('tcc unavailable');
      },
      resolve,
    );
  });
  assert.equal(rejectedPrompt, false);

  // denied / restricted / unknown -> immediate false without prompting
  for (const status of ['denied', 'restricted', 'unknown', '']) {
    let deniedResult = null;
    handleDarwinMicrophonePermission(
      () => status,
      async () => {
        throw new Error('should not prompt');
      },
      (granted) => {
        deniedResult = granted;
      },
    );
    assert.equal(deniedResult, false);
  }
});

test('classifyIncomingUrl and extractIncomingUrlsFromArgv handle edzet://, edzet-electron://, and http(s)://', () => {
  assert.deepEqual(classifyIncomingUrl('edzet://oauth/callback?code=abc'), {
    kind: 'deep-link',
    method: 'app.openUrl',
    url: 'edzet://oauth/callback?code=abc',
  });

  assert.deepEqual(classifyIncomingUrl('edzet-electron://oauth/callback?code=xyz'), {
    kind: 'deep-link',
    method: 'app.openUrl',
    url: 'edzet-electron://oauth/callback?code=xyz',
  });

  assert.deepEqual(classifyIncomingUrl('EDZET-ELECTRON://Open/Doc'), {
    kind: 'deep-link',
    method: 'app.openUrl',
    url: 'EDZET-ELECTRON://Open/Doc',
  });

  assert.deepEqual(classifyIncomingUrl('https://edzet.com/docs?q=1'), {
    kind: 'http',
    method: 'app.openHttpUrl',
    url: 'https://edzet.com/docs?q=1',
  });

  assert.deepEqual(classifyIncomingUrl('http://example.com'), {
    kind: 'http',
    method: 'app.openHttpUrl',
    url: 'http://example.com/',
  });

  // Flags, file paths, and disallowed schemes are ignored
  assert.equal(classifyIncomingUrl('--safe-mode'), null);
  assert.equal(classifyIncomingUrl('--url=https://example.com'), null);
  assert.equal(classifyIncomingUrl('/Users/me/notes.edzet'), null);
  assert.equal(classifyIncomingUrl('file:///tmp/test.html'), null);
  assert.equal(classifyIncomingUrl('javascript:alert(1)'), null);
  assert.equal(classifyIncomingUrl('http://'), null);

  const argv = [
    '/Applications/Edzet Electron.app/Contents/MacOS/Edzet Electron',
    '--safe-mode',
    '/Users/me/Documents/demo.edzet',
    'edzet-electron://oauth/cb?state=1',
    'https://example.org/article',
    'edzet://open/123',
    '--remote-debugging-port=0',
  ];
  assert.deepEqual(extractIncomingUrlsFromArgv(argv), [
    { kind: 'deep-link', method: 'app.openUrl', url: 'edzet-electron://oauth/cb?state=1' },
    { kind: 'http', method: 'app.openHttpUrl', url: 'https://example.org/article' },
    { kind: 'deep-link', method: 'app.openUrl', url: 'edzet://open/123' },
  ]);
});

test('getDefaultBrowserStatus and setAsDefaultBrowser check both http and https and open macOS settings when needed', async () => {
  // Only http is default -> isDefault must be false
  assert.deepEqual(
    getDefaultBrowserStatus({
      platform: 'darwin',
      isDefaultProtocolClient: (proto) => proto === 'http',
    }),
    { isDefault: false, supported: true, platform: 'darwin' },
  );

  // Both http and https are default -> isDefault is true
  assert.deepEqual(
    getDefaultBrowserStatus({
      platform: 'darwin',
      isDefaultProtocolClient: (proto) => proto === 'http' || proto === 'https',
    }),
    { isDefault: true, supported: true, platform: 'darwin' },
  );

  // setAsDefaultBrowser when OS requires macOS confirmation -> opens System Settings
  const registered = [];
  const opened = [];
  const darwinPending = await setAsDefaultBrowser({
    platform: 'darwin',
    isHeadlessTest: false,
    isDefaultProtocolClient: () => false,
    setAsDefaultProtocolClient: (proto) => {
      registered.push(proto);
      return true;
    },
    openExternal: async (url) => {
      opened.push(url);
    },
  });
  assert.deepEqual(registered, ['http', 'https']);
  assert.deepEqual(opened, [MACOS_DEFAULT_BROWSER_SETTINGS_URL]);
  assert.deepEqual(darwinPending, { isDefault: false, openedSettings: true });

  // setAsDefaultBrowser in headless test mode -> does NOT open System Settings
  const headlessOpened = [];
  const darwinHeadless = await setAsDefaultBrowser({
    platform: 'darwin',
    isHeadlessTest: true,
    isDefaultProtocolClient: () => false,
    setAsDefaultProtocolClient: () => false,
    openExternal: async (url) => {
      headlessOpened.push(url);
    },
  });
  assert.deepEqual(headlessOpened, []);
  assert.deepEqual(darwinHeadless, { isDefault: false, openedSettings: false });

  // setAsDefaultBrowser when immediately default -> does NOT open settings
  const immediateOpened = [];
  const alreadyDefault = await setAsDefaultBrowser({
    platform: 'darwin',
    isHeadlessTest: false,
    isDefaultProtocolClient: () => true,
    setAsDefaultProtocolClient: () => true,
    openExternal: async (url) => {
      immediateOpened.push(url);
    },
  });
  assert.deepEqual(immediateOpened, []);
  assert.deepEqual(alreadyDefault, { isDefault: true, openedSettings: false });

  // Non-darwin when not default -> does NOT open macOS settings URL
  const linuxOpened = [];
  const linuxPending = await setAsDefaultBrowser({
    platform: 'linux',
    isHeadlessTest: false,
    isDefaultProtocolClient: () => false,
    setAsDefaultProtocolClient: () => false,
    openExternal: async (url) => {
      linuxOpened.push(url);
    },
  });
  assert.deepEqual(linuxOpened, []);
  assert.deepEqual(linuxPending, { isDefault: false, openedSettings: false });
});

test('ShellBridge carries app.openHttpUrl and default browser RPC handlers cleanly', async () => {
  const token = 's'.repeat(64);
  const receivedFromElectron = [];
  let serverSocket = null;

  const wss = new WebSocketServer({
    host: '127.0.0.1',
    port: 0,
    verifyClient: (info, done) => done(info.req.headers['x-edzet-shell-token'] === token),
  });
  await new Promise((resolve) => wss.once('listening', resolve));
  const address = wss.address();
  const wsUrl = `ws://127.0.0.1:${address.port}/edzet-shell/ws`;

  const connected = new Promise((resolve) => {
    wss.on('connection', (ws) => {
      serverSocket = ws;
      ws.on('message', (raw) => {
        receivedFromElectron.push(JSON.parse(raw.toString('utf8')));
      });
      resolve();
    });
  });

  const bridge = new ShellBridge({ url: wsUrl, token });
  bridge.handle('shell.getDefaultBrowserStatus', () =>
    getDefaultBrowserStatus({
      platform: 'darwin',
      isDefaultProtocolClient: () => true,
    }),
  );
  bridge.handle('shell.setAsDefaultBrowser', () =>
    setAsDefaultBrowser({
      platform: 'darwin',
      isHeadlessTest: false,
      isDefaultProtocolClient: () => false,
      setAsDefaultProtocolClient: () => true,
      openExternal: async () => {},
    }),
  );

  try {
    await bridge.connect(2000);
    await connected;

    bridge.notify('app.openHttpUrl', { url: 'https://edzet.com/' });

    const callElectron = (id, method) =>
      new Promise((resolve) => {
        const listener = (raw) => {
          const msg = JSON.parse(raw.toString('utf8'));
          if (msg.id === id) {
            serverSocket.off('message', listener);
            resolve(msg);
          }
        };
        serverSocket.on('message', listener);
        serverSocket.send(JSON.stringify({ id, method, params: {} }));
      });

    const statusResp = await callElectron('req-1', 'shell.getDefaultBrowserStatus');
    assert.deepEqual(statusResp.result, {
      isDefault: true,
      supported: true,
      platform: 'darwin',
    });

    const setResp = await callElectron('req-2', 'shell.setAsDefaultBrowser');
    assert.deepEqual(setResp.result, {
      isDefault: false,
      openedSettings: true,
    });

    const httpMsg = receivedFromElectron.find((m) => m.method === 'app.openHttpUrl');
    assert.deepEqual(httpMsg?.params, { url: 'https://edzet.com/' });
  } finally {
    bridge.close();
    serverSocket?.terminate();
    await new Promise((resolve) => wss.close(() => resolve()));
  }
});

test('window state defaults to 1280x840, validates against screen.getDisplayMatching, persists cleanly, and disables under headless test', () => {
  assert.equal(DEFAULT_WINDOW_WIDTH, 1280);
  assert.equal(DEFAULT_WINDOW_HEIGHT, 840);
  assert.equal(MIN_WINDOW_WIDTH, 640);
  assert.equal(MIN_WINDOW_HEIGHT, 480);
  assert.equal(WINDOW_STATE_FILENAME, 'window-state.json');

  const primaryScreen = {
    getPrimaryDisplay: () => ({ workArea: { x: 0, y: 25, width: 1728, height: 1080 } }),
    getDisplayMatching: () => ({ workArea: { x: 0, y: 25, width: 1728, height: 1080 } }),
  };

  // Missing / corrupt state falls back to 1280x840 non-maximized.
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-winstate-'));
  const statePath = resolveWindowStatePath(tmpDir);
  try {
    assert.deepEqual(loadWindowState(statePath, primaryScreen, false), {
      width: 1280,
      height: 840,
      maximized: false,
    });

    // Save & restore valid on-screen bounds + maximized flag.
    const saved = saveWindowStateSync(
      statePath,
      { x: 120, y: 80, width: 1440, height: 900, maximized: true },
      false,
    );
    assert.equal(saved, true);
    assert.deepEqual(loadWindowState(statePath, primaryScreen, false), {
      x: 120,
      y: 80,
      width: 1440,
      height: 900,
      maximized: true,
    });

    // Headless test mode ignores disk state and refuses to write.
    assert.deepEqual(loadWindowState(statePath, primaryScreen, true), {
      width: 1280,
      height: 840,
      maximized: false,
    });
    const headlessPath = path.join(tmpDir, 'headless-state.json');
    assert.equal(
      saveWindowStateSync(headlessPath, { x: 10, y: 30, width: 1200, height: 800, maximized: false }, true),
      false,
    );
    assert.equal(fs.existsSync(headlessPath), false);

    // Off-screen saved bounds (e.g. disconnected external monitor) are centered inside workArea.
    const recovered = validateWindowBounds(
      { x: 3200, y: 120, width: 1200, height: 800, maximized: false },
      primaryScreen,
    );
    assert.equal(recovered.x, Math.round((1728 - 1200) / 2));
    assert.equal(recovered.y, 25 + Math.round((1080 - 800) / 2));
    assert.equal(recovered.width, 1200);
    assert.equal(recovered.height, 800);

    // Titlebar buried above menu bar is pulled back into workArea.
    const pulledBack = validateWindowBounds(
      { x: 100, y: -50, width: 1000, height: 700, maximized: false },
      primaryScreen,
    );
    assert.equal(pulledBack.y, 25);
    assert.equal(pulledBack.x, 100);

    // Undersized bounds clamp up to min 640x480; oversized clamp down to display workArea.
    const clampedMin = validateWindowBounds(
      { x: 50, y: 50, width: 200, height: 100, maximized: false },
      primaryScreen,
    );
    assert.equal(clampedMin.width, 640);
    assert.equal(clampedMin.height, 480);

    const smallScreen = {
      getPrimaryDisplay: () => ({ workArea: { x: 0, y: 25, width: 1024, height: 740 } }),
      getDisplayMatching: () => ({ workArea: { x: 0, y: 25, width: 1024, height: 740 } }),
    };
    const clampedMax = validateWindowBounds(
      { x: 0, y: 25, width: 1920, height: 1200, maximized: false },
      smallScreen,
    );
    assert.equal(clampedMax.width, 1024);
    assert.equal(clampedMax.height, 740);

    // Corrupt JSON recovers cleanly to default.
    fs.writeFileSync(statePath, '{not-valid-json', 'utf8');
    assert.deepEqual(loadWindowState(statePath, primaryScreen, false), {
      width: 1280,
      height: 840,
      maximized: false,
    });
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test('browserTabs sanitizeBounds snaps sub-pixel edges inward and clampBoundsToContentSize prevents overflow', () => {
  // Exact integers pass through cleanly.
  assert.deepEqual(
    sanitizeBounds({ x: 240, y: 44, width: 800, height: 600, deviceScaleFactor: 2 }),
    { x: 240, y: 44, width: 800, height: 600, deviceScaleFactor: 2 },
  );

  // Fractional DOMRect edges snap inward so the native view never bleeds 1px over sidebars/borders.
  // left=240.6, right=1040.2 (width=799.6) -> x=241, right=1040 -> width=799
  assert.deepEqual(
    sanitizeBounds({ x: 240.6, y: 44.4, width: 799.6, height: 600.2 }),
    { x: 241, y: 45, width: 799, height: 599 },
  );

  // Tiny floating-point noise snaps cleanly to the integer edge without shrinking 1px.
  assert.deepEqual(
    sanitizeBounds({ x: 240.01, y: 43.99, width: 800.01, height: 600.01 }),
    { x: 240, y: 44, width: 800, height: 600 },
  );

  // Negative origin (e.g. scrolled overflow container) clips to 0.
  assert.deepEqual(
    sanitizeBounds({ x: -50, y: -10, width: 500, height: 400 }),
    { x: 0, y: 0, width: 450, height: 390 },
  );

  // Clamping to shrunk BrowserWindow content size prevents native view from bleeding outside the window.
  assert.deepEqual(
    clampBoundsToContentSize({ x: 240, y: 44, width: 1200, height: 900 }, 1000, 700),
    { x: 240, y: 44, width: 760, height: 656 },
  );
  assert.deepEqual(
    clampBoundsToContentSize({ x: 1100, y: 44, width: 400, height: 600 }, 1000, 700),
    { x: 1000, y: 44, width: 0, height: 600 },
  );
});

test('onBeforeSendHeaders capability injector enforces strict webContentsId + exact core origin scoping', () => {
  const capToken = 'c'.repeat(64);
  let destroyed = false;
  const win = {
    isDestroyed: () => destroyed,
    webContents: { id: 17 },
  };
  let allowedOrigin = EDZET_ORIGIN;
  let token = capToken;

  assert.deepEqual(buildCoreWebRequestUrls(EDZET_ORIGIN), [
    'http://127.0.0.1:41234/*',
    'ws://127.0.0.1:41234/*',
  ]);

  // Exact core HTTP and WS URLs match.
  assert.equal(isCoreCapabilityRequest('http://127.0.0.1:41234/edzet-rpc/call', EDZET_ORIGIN), true);
  assert.equal(isCoreCapabilityRequest('ws://127.0.0.1:41234/edzet-rpc/events', EDZET_ORIGIN), true);

  // Off-origin, loopback aliases, different port, wrong scheme, and credentialed URLs must NOT match.
  for (const url of [
    'http://127.0.0.1:9999/edzet-rpc/call',
    'ws://127.0.0.1:9999/edzet-rpc/events',
    'http://localhost:41234/edzet-rpc/call',
    'ws://localhost:41234/edzet-rpc/events',
    'http://[::1]:41234/edzet-rpc/call',
    'https://127.0.0.1:41234/edzet-rpc/call',
    'wss://127.0.0.1:41234/edzet-rpc/events',
    'https://example.com/api',
    'wss://evil.example/ws',
    'http://user:pass@127.0.0.1:41234/edzet-rpc/call',
    'file:///etc/passwd',
    'about:blank',
    '',
  ]) {
    assert.equal(isCoreCapabilityRequest(url, EDZET_ORIGIN), false, `expected reject for ${url}`);
  }

  const inject = createCoreCapabilityHeaderInjector(
    () => win,
    () => allowedOrigin,
    () => token,
  );

  const runInject = (details) => {
    let out = null;
    inject(details, (resp) => {
      out = resp;
    });
    return out;
  };

  // 1. Matching mainWindow HTTP RPC request injects X-Edzet-Core-Cap and strips any spoofed casing.
  const httpRes = runInject({
    url: 'http://127.0.0.1:41234/edzet-rpc/call',
    webContentsId: 17,
    requestHeaders: {
      'Content-Type': 'application/json',
      'x-edzet-core-cap': 'spoofed',
    },
  });
  assert.equal(httpRes.requestHeaders[CORE_CAPABILITY_HEADER], capToken);
  assert.equal(httpRes.requestHeaders['x-edzet-core-cap'], undefined);
  assert.equal(httpRes.requestHeaders[CORE_WINDOW_NAME_HEADER], 'main');
  assert.equal(httpRes.requestHeaders['Content-Type'], 'application/json');

  // 2. Matching mainWindow WebSocket upgrade injects X-Edzet-Core-Cap.
  const wsRes = runInject({
    url: 'ws://127.0.0.1:41234/edzet-rpc/events',
    webContentsId: 17,
    requestHeaders: { Upgrade: 'websocket' },
  });
  assert.equal(wsRes.requestHeaders[CORE_CAPABILITY_HEADER], capToken);
  assert.equal(wsRes.requestHeaders[CORE_WINDOW_NAME_HEADER], 'main');

  // 3. Browser tab WebContentsView or child audience window (different webContentsId) NEVER gets header.
  assert.deepEqual(
    runInject({
      url: 'http://127.0.0.1:41234/edzet-rpc/call',
      webContentsId: 99,
      requestHeaders: { Accept: '*/*' },
    }),
    {},
  );
  assert.deepEqual(
    runInject({
      url: 'http://127.0.0.1:41234/edzet-rpc/call',
      webContentsId: undefined,
      requestHeaders: { Accept: '*/*' },
    }),
    {},
  );

  // 4. External site or other loopback origin from mainWindow NEVER gets header.
  assert.deepEqual(
    runInject({
      url: 'https://example.com/hook',
      webContentsId: 17,
      requestHeaders: { Accept: '*/*' },
    }),
    {},
  );
  assert.deepEqual(
    runInject({
      url: 'http://localhost:41234/edzet-rpc/call',
      webContentsId: 17,
      requestHeaders: { Accept: '*/*' },
    }),
    {},
  );

  // 5. Destroyed window or cleared token fails closed.
  destroyed = true;
  assert.deepEqual(
    runInject({
      url: 'http://127.0.0.1:41234/edzet-rpc/call',
      webContentsId: 17,
      requestHeaders: {},
    }),
    {},
  );
  destroyed = false;
  token = '';
  assert.deepEqual(
    runInject({
      url: 'http://127.0.0.1:41234/edzet-rpc/call',
      webContentsId: 17,
      requestHeaders: {},
    }),
    {},
  );
});

test('parseCoreHandshakeLine and normalizeCdpCommandError handle valid and error cases', () => {
  const cap = 'e'.repeat(64);
  const hs = parseCoreHandshakeLine(
    JSON.stringify({
      url: 'http://127.0.0.1:41234',
      shellWs: 'ws://127.0.0.1:41234/edzet-shell/ws',
      shellToken: 'f'.repeat(64),
      coreCapability: cap,
    }),
  );
  assert.equal(hs.url, 'http://127.0.0.1:41234');
  assert.equal(hs.coreCapability, cap);

  assert.throws(() => parseCoreHandshakeLine(JSON.stringify({ url: 'http://127.0.0.1:1' })));

  assert.deepEqual(
    normalizeCdpCommandError(new Error('{"code":-32000,"message":"Node not found","data":"id=5"}')),
    { code: -32000, message: 'Node not found', data: 'id=5' },
  );
  assert.deepEqual(
    normalizeCdpCommandError(new Error('Debugger is not attached')),
    { code: -32000, message: 'Debugger is not attached' },
  );
});

test('Electron removes --remote-debugging-port and cdp.ts completely and overlaps core spawn with app.whenReady', () => {
  const electronDir = path.resolve(path.dirname(new URL(import.meta.url).pathname), '..');
  assert.equal(fs.existsSync(path.join(electronDir, 'src/cdp.ts')), false, 'electron/src/cdp.ts must be deleted');
  assert.equal(fs.existsSync(path.join(electronDir, 'dist/cdp.js')), false, 'electron/dist/cdp.js must be deleted');

  const mainSrc = fs.readFileSync(path.join(electronDir, 'src/main.ts'), 'utf8');
  assert.doesNotMatch(mainSrc, /appendSwitch\s*\(\s*['"]remote-debugging-port['"]/);
  assert.doesNotMatch(mainSrc, /appendSwitch\s*\(\s*['"]remote-debugging-address['"]/);
  assert.doesNotMatch(mainSrc, /DevToolsActivePort/);
  assert.doesNotMatch(mainSrc, /shell\.cdpReady/);
  assert.doesNotMatch(mainSrc, /from\s+['"]\.\/cdp['"]/);

  // Verify spawnEdzetCore starts before app.whenReady() and awaits both in parallel.
  const spawnIdx = mainSrc.indexOf('const coreBootPromise = spawnEdzetCore(');
  const readyIdx = mainSrc.indexOf('Promise.all([app.whenReady(), coreBootPromise])');
  assert.ok(spawnIdx > 0 && readyIdx > spawnIdx, 'spawnEdzetCore must launch in parallel with app.whenReady()');

  // Verify browserTabs uses in-process webContents.debugger exclusively for browser tabs (never mainWindow).
  const tabsSrc = fs.readFileSync(path.join(electronDir, 'src/browserTabs.ts'), 'utf8');
  assert.doesNotMatch(tabsSrc, /from\s+['"]\.\/cdp['"]/);
  assert.match(tabsSrc, /browser\.cdpAttach/);
  assert.match(tabsSrc, /browser\.cdpDetach/);
  assert.match(tabsSrc, /browser\.cdpSendCommand/);
  assert.match(tabsSrc, /Refusing to attach CDP debugger to mainWindow/);
});

test('browser tab WebContentsView enables built-in PDF viewer plugins while keeping sandbox isolation and mainWindow keeps plugins disabled', () => {
  const prefs = buildBrowserTabWebPreferences('persist:edzet-default');
  assert.deepEqual(prefs, {
    partition: 'persist:edzet-default',
    contextIsolation: true,
    nodeIntegration: false,
    sandbox: true,
    plugins: true,
  });

  const electronDir = path.resolve(path.dirname(new URL(import.meta.url).pathname), '..');
  const mainSrc = fs.readFileSync(path.join(electronDir, 'src/main.ts'), 'utf8');
  assert.doesNotMatch(mainSrc, /\bplugins\s*:\s*true\b/, 'main Edzet app window must not enable plugins');

  const tabsSrc = fs.readFileSync(path.join(electronDir, 'src/browserTabs.ts'), 'utf8');
  assert.match(tabsSrc, /webPreferences:\s*buildBrowserTabWebPreferences\(partition\)/);
});
