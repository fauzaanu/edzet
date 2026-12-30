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
  OriginPolicy,
  validateExternalUrl,
  normalizeElectronResourceType,
  sanitizeProfilePartition,
} = require('../dist/urlPolicy.js');
const {
  resolveRequestedCdpPort,
  readDevToolsActivePortSync,
  clearStaleDevToolsPortFile,
} = require('../dist/cdp.js');

async function startMockShellServer(expectedToken) {
  const receivedHeaders = [];
  const receivedMessages = [];
  const sockets = new Set();

  const wss = new WebSocketServer({
    host: '127.0.0.1',
    port: 0,
    verifyClient: (info, done) => {
      receivedHeaders.push(info.req.headers);
      const token = info.req.headers['x-edzet-shell-token'];
      if (token !== expectedToken) {
        done(false, 401, 'Unauthorized');
        return;
      }
      done(true);
    },
  });

  await new Promise((resolve) => wss.once('listening', resolve));
  const address = wss.address();
  const url = `ws://127.0.0.1:${address.port}/edzet-shell/ws`;

  let onMessage = null;
  let onConnection = null;

  wss.on('connection', (ws) => {
    sockets.add(ws);
    ws.on('close', () => sockets.delete(ws));
    ws.on('message', (raw) => {
      const msg = JSON.parse(raw.toString('utf8'));
      receivedMessages.push(msg);
      if (onMessage) {
        onMessage(ws, msg);
      }
    });
    if (onConnection) {
      onConnection(ws);
    }
  });

  return {
    url,
    wss,
    receivedHeaders,
    receivedMessages,
    sockets,
    setMessageHandler(fn) {
      onMessage = fn;
    },
    setConnectionHandler(fn) {
      onConnection = fn;
    },
    async close() {
      for (const s of sockets) {
        try {
          s.terminate();
        } catch {
          // ignore
        }
      }
      await new Promise((resolve) => wss.close(() => resolve()));
    },
  };
}

test('ShellBridge authenticates with X-Edzet-Shell-Token and rejects invalid tokens', async () => {
  const token = 'a'.repeat(64);
  const server = await startMockShellServer(token);
  try {
    const badBridge = new ShellBridge({ url: server.url, token: 'wrong-token' });
    await assert.rejects(() => badBridge.connect(2000));

    const goodBridge = new ShellBridge({ url: server.url, token });
    await goodBridge.connect(2000);
    assert.equal(goodBridge.isConnected(), true);
    assert.equal(server.receivedHeaders.at(-1)['x-edzet-shell-token'], token);

    goodBridge.close();
    assert.equal(goodBridge.isConnected(), false);
  } finally {
    await server.close();
  }
});

test('ShellBridge handles outbound RPC calls, errors, timeouts, and out-of-order responses', async () => {
  const token = 'b'.repeat(64);
  const server = await startMockShellServer(token);
  try {
    server.setMessageHandler((ws, msg) => {
      if (msg.method === 'slow.ok') {
        setTimeout(() => {
          ws.send(JSON.stringify({ id: msg.id, result: { value: msg.params.n * 2 } }));
        }, 12);
      } else if (msg.method === 'fast.ok') {
        ws.send(JSON.stringify({ id: msg.id, result: { value: msg.params.n + 1 } }));
      } else if (msg.method === 'fail.me') {
        ws.send(JSON.stringify({ id: msg.id, error: { code: 'internal', message: 'boom from go' } }));
      } else if (msg.method === 'fail.string') {
        ws.send(JSON.stringify({ id: msg.id, error: 'legacy string error' }));
      }
      // 'never.replies' intentionally sends no response
    });

    const bridge = new ShellBridge({ url: server.url, token });
    await bridge.connect(2000);

    // Out-of-order concurrent calls
    const [slowRes, fastRes] = await Promise.all([
      bridge.call('slow.ok', { n: 21 }),
      bridge.call('fast.ok', { n: 9 }),
    ]);
    assert.deepEqual(slowRes, { value: 42 });
    assert.deepEqual(fastRes, { value: 10 });

    // Server error response (structured ShellRPCError and string fallback)
    await assert.rejects(() => bridge.call('fail.me', {}), /boom from go/);
    await assert.rejects(() => bridge.call('fail.string', {}), /legacy string error/);

    // Timeout
    await assert.rejects(() => bridge.call('never.replies', {}, 25), /timeout/i);

    bridge.close();
  } finally {
    await server.close();
  }
});

test('ShellBridge handles outbound notifications and inbound requests/notifications', async () => {
  const token = 'c'.repeat(64);
  const server = await startMockShellServer(token);
  try {
    let serverSocket = null;
    const connected = new Promise((resolve) => {
      server.setConnectionHandler((ws) => {
        serverSocket = ws;
        resolve();
      });
    });

    const bridge = new ShellBridge({ url: server.url, token });

    bridge.handle('dialog.openFile', async (params) => {
      return { paths: [`/tmp/${params.title}.edzet`] };
    });
    bridge.handle('browser.broken', async () => {
      throw new Error('tab crashed');
    });

    const inboundNotifs = [];
    let notifyWaiter = null;
    const unsubscribe = bridge.onNotification('app.themeChanged', (params) => {
      inboundNotifs.push(params);
      notifyWaiter?.();
      notifyWaiter = null;
    });

    await bridge.connect(2000);
    await connected;

    // Outbound notification has no id
    assert.equal(bridge.notify('app.openUrl', { url: 'edzet://open/doc-1' }), true);

    // Helper to wait for a response matching an inbound request id
    const sendInboundRequest = (id, method, params) =>
      new Promise((resolve) => {
        const listener = (raw) => {
          const parsed = JSON.parse(raw.toString('utf8'));
          if (parsed.id === id) {
            serverSocket.off('message', listener);
            resolve(parsed);
          }
        };
        serverSocket.on('message', listener);
        serverSocket.send(JSON.stringify({ id, method, params }));
      });

    const okResp = await sendInboundRequest('go-1', 'dialog.openFile', { title: 'notes' });
    assert.deepEqual(okResp, { id: 'go-1', result: { paths: ['/tmp/notes.edzet'] } });

    const errResp = await sendInboundRequest('go-2', 'browser.broken', {});
    assert.equal(errResp.id, 'go-2');
    assert.equal(errResp.error.code, 'internal');
    assert.match(errResp.error.message, /tab crashed/);

    const unknownResp = await sendInboundRequest('go-3', 'does.not.exist', {});
    assert.equal(unknownResp.id, 'go-3');
    assert.equal(unknownResp.error.code, 'method_not_found');
    assert.match(unknownResp.error.message, /unknown shell method/);

    // Inbound notification
    const gotFirstNotif = new Promise((resolve) => { notifyWaiter = resolve; });
    serverSocket.send(JSON.stringify({ method: 'app.themeChanged', params: { theme: 'dark' } }));
    await gotFirstNotif;
    assert.deepEqual(inboundNotifs, [{ theme: 'dark' }]);

    unsubscribe();
    serverSocket.send(JSON.stringify({ method: 'app.themeChanged', params: { theme: 'light' } }));
    // Round-trip a request over the same WebSocket to ensure the preceding notification frame was processed.
    await sendInboundRequest('go-4', 'dialog.openFile', { title: 'sync' });
    assert.equal(inboundNotifs.length, 1);

    // Verify outbound notification arrived without id
    const openUrlMsg = server.receivedMessages.find((m) => m.method === 'app.openUrl');
    assert.ok(openUrlMsg);
    assert.equal(openUrlMsg.id, undefined);
    assert.deepEqual(openUrlMsg.params, { url: 'edzet://open/doc-1' });

    bridge.close();
  } finally {
    await server.close();
  }
});

test('ShellBridge rejects pending calls when connection drops', async () => {
  const token = 'd'.repeat(64);
  const server = await startMockShellServer(token);
  try {
    let serverSocket = null;
    server.setConnectionHandler((ws) => {
      serverSocket = ws;
    });

    const bridge = new ShellBridge({ url: server.url, token });
    await bridge.connect(2000);

    const pending = bridge.call('hanging.call', {}, 5000);
    setTimeout(() => {
      serverSocket?.close(1011, 'going away');
    }, 5);

    await assert.rejects(() => pending, /disconnected/i);
    bridge.close();
  } finally {
    await server.close();
  }
});

test('OriginPolicy, external URL validation, resource types, and CDP port helpers', () => {
  const policy = new OriginPolicy();
  policy.blockOriginUrl('http://127.0.0.1:43210');

  // Loopback origin aliases on blocked port must be blocked
  assert.equal(policy.isBlockedRequest('http://127.0.0.1:43210/api', true), true);
  assert.equal(policy.isBlockedRequest('http://localhost:43210/api', false), true);
  assert.equal(policy.isBlockedRequest('http://sub.localhost:43210/ws', false), true);
  assert.equal(policy.isBlockedRequest('http://[::1]:43210/mcp', true), true);

  // Different loopback port and normal web URLs allowed
  assert.equal(policy.isBlockedRequest('http://127.0.0.1:8080/', true), false);
  assert.equal(policy.isBlockedRequest('https://example.com/page', true), false);
  assert.equal(policy.isBlockedRequest('about:blank', true), false);

  // Disallowed schemes blocked
  assert.equal(policy.isBlockedRequest('file:///etc/passwd', true), true);
  assert.equal(policy.isBlockedRequest('chrome://settings', true), true);
  assert.equal(policy.isBlockedRequest('javascript:alert(1)', true), true);

  // External URL validation
  assert.equal(validateExternalUrl('https://edzet.com'), 'https://edzet.com/');
  assert.equal(validateExternalUrl('mailto:hi@edzet.com'), 'mailto:hi@edzet.com');
  assert.throws(() => validateExternalUrl('file:///etc/passwd'));
  assert.throws(() => validateExternalUrl('javascript:void(0)'));

  // Resource type mapping
  assert.equal(normalizeElectronResourceType('mainFrame'), 'main_frame');
  assert.equal(normalizeElectronResourceType('subFrame'), 'sub_frame');
  assert.equal(normalizeElectronResourceType('xhr'), 'xmlhttprequest');
  assert.equal(normalizeElectronResourceType('webSocket'), 'websocket');

  // Partition sanitization
  assert.equal(sanitizeProfilePartition(''), 'default');
  assert.equal(sanitizeProfilePartition('default'), 'default');
  assert.equal(sanitizeProfilePartition('work-1'), 'work-1');
  assert.match(sanitizeProfilePartition('/Users/me/Library/Application Support/Edzet/profiles/a'), /^p-[a-f0-9]{16}$/);

  // CDP port helpers
  assert.equal(resolveRequestedCdpPort({}), 0);
  assert.equal(resolveRequestedCdpPort({ EDZET_CDP_PORT: '9222' }), 9222);
  assert.equal(resolveRequestedCdpPort({ EDZET_CDP_PORT: 'invalid' }), 0);

  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-cdp-test-'));
  try {
    const portFile = path.join(tmpDir, 'DevToolsActivePort');
    fs.writeFileSync(portFile, '54321\n/devtools/browser/abc\n', 'utf8');
    assert.equal(readDevToolsActivePortSync(portFile), 54321);
    clearStaleDevToolsPortFile(tmpDir);
    assert.equal(fs.existsSync(portFile), false);
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});
