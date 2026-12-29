import assert from 'node:assert/strict';
import test from 'node:test';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const { WebSocketServer } = require('ws');
const { ShellBridge } = require('../dist/shellBridge.js');
const {
  DEFAULT_KEYCHAIN_SERVICE,
  DEFAULT_OAUTH_SCHEME,
  MACOS_DEFAULT_BROWSER_SETTINGS_URL,
  buildCoreSpawnEnv,
  classifyIncomingUrl,
  createMainWindowSenderGuard,
  evaluateMainWindowNavigation,
  evaluateWindowOpen,
  extractIncomingUrlsFromArgv,
  getDefaultBrowserStatus,
  handleDarwinMicrophonePermission,
  isAudienceWindowUrl,
  isEdzetOrigin,
  setAsDefaultBrowser,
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

test('ShellBridge carries shell.cdpReady, app.openHttpUrl, and default browser RPC handlers cleanly', async () => {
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

    bridge.notify('shell.cdpReady', {
      port: 55123,
      cdpBaseUrl: 'http://127.0.0.1:55123',
    });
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

    await new Promise((r) => setTimeout(r, 20));
    const cdpMsg = receivedFromElectron.find((m) => m.method === 'shell.cdpReady');
    assert.deepEqual(cdpMsg?.params, {
      port: 55123,
      cdpBaseUrl: 'http://127.0.0.1:55123',
    });

    const httpMsg = receivedFromElectron.find((m) => m.method === 'app.openHttpUrl');
    assert.deepEqual(httpMsg?.params, { url: 'https://edzet.com/' });
  } finally {
    bridge.close();
    serverSocket?.terminate();
    await new Promise((resolve) => wss.close(() => resolve()));
  }
});
