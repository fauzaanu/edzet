import assert from 'node:assert/strict';
import { EventEmitter } from 'node:events';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const {
  BrowserTabManager,
  moveFileWithRetry,
} = require('../dist/browserTabs.js');
const { OriginPolicy } = require('../dist/urlPolicy.js');

class FakeBridge {
  constructor() {
    this.handlers = new Map();
    this.notifications = [];
    this.calls = [];
    this.callHandlers = new Map();
  }

  handle(method, fn) {
    this.handlers.set(method, fn);
  }

  onNotification(_method, _fn) {}

  notify(method, params) {
    this.notifications.push({ method, params });
  }

  onCall(method, fn) {
    this.callHandlers.set(method, fn);
  }

  async call(method, params, _timeoutMs) {
    this.calls.push({ method, params });
    const fn = this.callHandlers.get(method);
    if (!fn) {
      throw new Error(`No call handler registered for ${method}`);
    }
    return await fn(params);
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

function createFakeHostWindow() {
  const winEmitter = new EventEmitter();
  const wcEmitter = new EventEmitter();
  return Object.assign(winEmitter, {
    webContents: Object.assign(wcEmitter, {
      id: 1,
      isDestroyed: () => false,
      isFocused: () => true,
      focus: () => {},
    }),
    contentView: {
      addChildView: () => {},
      removeChildView: () => {},
    },
    isDestroyed: () => false,
    isFocused: () => true,
    getContentSize: () => [1280, 900],
  });
}

function createTabFactory(initialUrl = 'https://faisanet.mib.com.mv/statements') {
  let nextWcId = 400;
  const created = [];

  const createWebContentsView = () => {
    const wcId = nextWcId++;
    const wcEmitter = new EventEmitter();
    const dbgEmitter = new EventEmitter();
    let url = initialUrl;

    const wc = Object.assign(wcEmitter, {
      id: wcId,
      isDestroyed: () => false,
      isFocused: () => false,
      focus: () => {},
      getUserAgent: () => 'Mozilla/5.0 Chrome/140.0.0.0 Safari/537.36',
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
      getTitle: () => 'MIB Faisanet',
      navigationHistory: {
        canGoBack: () => false,
        canGoForward: () => false,
        goBack: () => {},
        goForward: () => {},
      },
      setWindowOpenHandler: () => {},
      capturePage: async () => ({ toDataURL: () => 'data:image/png;base64,' }),
      debugger: Object.assign(dbgEmitter, {
        isAttached: () => false,
        attach: () => {},
        detach: () => {},
        sendCommand: async () => ({}),
      }),
      destroy: () => {},
    });

    const view = {
      webContents: wc,
      setBounds: () => {},
      setVisible: () => {},
    };
    created.push({ wcId, wc, view });
    return view;
  };

  return { createWebContentsView, created };
}

function createFakeDownloadItem({
  url,
  urlChain,
  filename = 'statement.csv',
  mimeType = 'text/csv',
  payload = 'Date,Description,Amount\n2026-01-01,Transfer,100.00\n',
  completeSynchronouslyOnSetSavePath = false,
  completeImmediatelyBeforeResume = false,
  finalState = 'completed',
}) {
  const emitter = new EventEmitter();
  let savePath = '';
  let state = 'progressing';
  let paused = false;
  let cancelled = false;
  let receivedBytes = 0;

  const writeAndFinish = () => {
    if (state !== 'progressing') return;
    if (finalState === 'completed' && savePath) {
      const buf = Buffer.from(payload, 'utf8');
      fs.writeFileSync(savePath, buf);
      receivedBytes = buf.length;
    }
    state = finalState;
    emitter.emit('done', {}, state);
  };

  const item = Object.assign(emitter, {
    getURL: () => url,
    getURLChain: () => urlChain ?? [url],
    getFilename: () => filename,
    getMimeType: () => mimeType,
    getReceivedBytes: () => receivedBytes,
    getState: () => state,
    setSavePath: (p) => {
      savePath = p;
      if (completeSynchronouslyOnSetSavePath) {
        writeAndFinish();
      }
    },
    pause: () => {
      paused = true;
      if (completeImmediatelyBeforeResume) {
        // Simulate fast in-memory blob:/data: download finishing right away
        // even though pause() was requested.
        queueMicrotask(writeAndFinish);
      }
    },
    resume: () => {
      paused = false;
      queueMicrotask(writeAndFinish);
    },
    cancel: () => {
      cancelled = true;
      if (state === 'progressing') {
        state = 'cancelled';
        emitter.emit('done', {}, 'cancelled');
      }
    },
    getSavePath: () => savePath,
    wasCancelled: () => cancelled,
    wasPaused: () => paused,
  });

  return item;
}

async function waitForCondition(predicate, timeoutMs = 2000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (predicate()) return;
    await new Promise((resolve) => setTimeout(resolve, 10));
  }
  throw new Error('Timed out waiting for condition');
}

test('OriginPolicy.isBlockedDownloadRequest allows safe http(s)/blob/data and blocks dangerous/loopback origins', () => {
  const policy = new OriginPolicy();
  policy.blockOriginUrl('http://127.0.0.1:43210');
  policy.setAllowedExtensionIds(['abcdefghijklmnopabcdefghijklmnop']);

  // Allowed downloads
  assert.equal(
    policy.isBlockedDownloadRequest('https://faisanet.mib.com.mv/statements/export.csv'),
    false,
  );
  assert.equal(
    policy.isBlockedDownloadRequest('http://localhost:3000/export.csv'),
    false,
  );
  assert.equal(
    policy.isBlockedDownloadRequest(
      'blob:https://faisanet.mib.com.mv/a1b2c3d4-e5f6-7890-abcd-ef1234567890',
      'https://faisanet.mib.com.mv/statements',
    ),
    false,
  );
  assert.equal(
    policy.isBlockedDownloadRequest(
      'data:text/csv;charset=utf-8,Date,Amount%0A2026-01-01,100',
      'https://faisanet.mib.com.mv/statements',
    ),
    false,
  );
  assert.equal(
    policy.isBlockedDownloadRequest('data:text/csv;base64,RGF0ZSxBbW91bnQ='),
    false,
  );
  assert.equal(
    policy.isBlockedDownloadRequest(
      'chrome-extension://abcdefghijklmnopabcdefghijklmnop/export.json',
    ),
    false,
  );

  // Blocked downloads
  assert.equal(
    policy.isBlockedDownloadRequest('blob:http://127.0.0.1:43210/secret-uuid'),
    true,
  );
  assert.equal(
    policy.isBlockedDownloadRequest('blob:http://localhost:43210/secret-uuid'),
    true,
  );
  assert.equal(policy.isBlockedDownloadRequest('blob:null'), true);
  assert.equal(policy.isBlockedDownloadRequest('blob:null/1234-5678'), true);
  assert.equal(policy.isBlockedDownloadRequest('blob:file:///etc/passwd'), true);
  assert.equal(policy.isBlockedDownloadRequest('blob:javascript:alert(1)'), true);
  assert.equal(policy.isBlockedDownloadRequest('file:///etc/passwd'), true);
  assert.equal(policy.isBlockedDownloadRequest('http://127.0.0.1:43210/mcp'), true);
  assert.equal(policy.isBlockedDownloadRequest('javascript:alert(1)'), true);
  assert.equal(policy.isBlockedDownloadRequest('chrome://settings'), true);
  assert.equal(
    policy.isBlockedDownloadRequest(
      'chrome-extension://pppppppppppppppppppppppppppppppp/file.csv',
    ),
    true,
  );
  assert.equal(policy.isBlockedDownloadRequest('about:blank'), true);
  assert.equal(policy.isBlockedDownloadRequest('data:text/csv'), true);
  assert.equal(
    policy.isBlockedDownloadRequest('data:text/csv,a,b', 'http://127.0.0.1:43210/mcp'),
    true,
  );
  assert.equal(
    policy.isBlockedDownloadRequest('data:text/csv,a,b', 'file:///etc/passwd'),
    true,
  );
});

test('moveFileWithRetry handles EXDEV, Windows EBUSY/EPERM retries, and copy+unlink fallback', async () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-move-test-'));
  try {
    // 1. EXDEV immediately falls back to copyFile + stat + unlink
    const src1 = path.join(tmpDir, 'stage1.tmp');
    const dest1 = path.join(tmpDir, 'out1.csv');
    fs.writeFileSync(src1, 'exdev-csv', 'utf8');
    let renameCalls1 = 0;
    await moveFileWithRetry(src1, dest1, {
      rename: async () => {
        renameCalls1++;
        const err = new Error('cross-device link');
        err.code = 'EXDEV';
        throw err;
      },
      sleep: async () => {},
    });
    assert.equal(renameCalls1, 1);
    assert.equal(fs.readFileSync(dest1, 'utf8'), 'exdev-csv');
    assert.equal(fs.existsSync(src1), false);

    // 2. Transient Windows EBUSY/EPERM succeeds on retry #3 with recorded backoff delays
    const src2 = path.join(tmpDir, 'stage2.tmp');
    const dest2 = path.join(tmpDir, 'out2.csv');
    fs.writeFileSync(src2, 'ebusy-retry-csv', 'utf8');
    const slept = [];
    let attempt2 = 0;
    await moveFileWithRetry(src2, dest2, {
      rename: async (s, d) => {
        attempt2++;
        if (attempt2 === 1) {
          const err = new Error('resource busy');
          err.code = 'EBUSY';
          throw err;
        }
        if (attempt2 === 2) {
          const err = new Error('operation not permitted');
          err.code = 'EPERM';
          throw err;
        }
        await fs.promises.rename(s, d);
      },
      sleep: async (ms) => {
        slept.push(ms);
      },
    });
    assert.equal(attempt2, 3);
    assert.deepEqual(slept, [40, 80]);
    assert.equal(fs.readFileSync(dest2, 'utf8'), 'ebusy-retry-csv');
    assert.equal(fs.existsSync(src2), false);

    // 3. Persistent Windows EBUSY falls back to copyFile + stat + best-effort unlink (ignoring unlink EBUSY)
    const src3 = path.join(tmpDir, 'stage3.tmp');
    const dest3 = path.join(tmpDir, 'out3.csv');
    fs.writeFileSync(src3, 'persistent-lock-csv', 'utf8');
    const slept3 = [];
    await moveFileWithRetry(src3, dest3, {
      rename: async () => {
        const err = new Error('locked by defender');
        err.code = 'EBUSY';
        throw err;
      },
      unlink: async () => {
        const err = new Error('unlink still locked');
        err.code = 'EBUSY';
        throw err;
      },
      sleep: async (ms) => {
        slept3.push(ms);
      },
    });
    assert.deepEqual(slept3, [40, 80, 120, 200, 300, 500]);
    assert.equal(fs.readFileSync(dest3, 'utf8'), 'persistent-lock-csv');

    // 4. Non-retryable error (ENOENT) fails immediately without sleeping
    const slept4 = [];
    await assert.rejects(
      () =>
        moveFileWithRetry(path.join(tmpDir, 'missing.tmp'), path.join(tmpDir, 'never.csv'), {
          sleep: async (ms) => {
            slept4.push(ms);
          },
        }),
      (err) => err && err.code === 'ENOENT',
    );
    assert.deepEqual(slept4, []);
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test('will-download handles normal https, instant blob: CSV, data: CSV, blocked URLs, and Windows EBUSY retries', async () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-dl-mgr-'));
  const profilesRoot = path.join(tmpDir, 'profiles');
  const assetsDir = path.join(tmpDir, 'folder', '.edzet-assets');

  try {
    const bridge = new FakeBridge();
    const sess = createFakeSession();
    const hostWin = createFakeHostWindow();
    const policy = new OriginPolicy();
    policy.blockOriginUrl('http://127.0.0.1:43210');
    const { createWebContentsView, created } = createTabFactory(
      'https://faisanet.mib.com.mv/statements',
    );

    let simulateEBUSYOnce = false;
    const manager = new BrowserTabManager({
      bridge,
      getMainWindow: () => hostWin,
      originPolicy: policy,
      isHeadlessTest: true,
      createWebContentsView,
      getSessionFromPartition: () => sess,
      moveDownloadFile: async (src, dest) => {
        if (!simulateEBUSYOnce) {
          return await moveFileWithRetry(src, dest);
        }
        simulateEBUSYOnce = false;
        let fails = 0;
        return await moveFileWithRetry(src, dest, {
          rename: async (s, d) => {
            if (fails < 2) {
              fails++;
              const err = new Error('Windows Defender lock');
              err.code = 'EBUSY';
              throw err;
            }
            await fs.promises.rename(s, d);
          },
          sleep: async () => {},
        });
      },
    });

    manager.registerHandlers();
    await bridge.invoke('browser.init', { engineId: 'chromium', profilesRoot });
    await bridge.invoke('browser.openTab', {
      tabId: 'tab-mib',
      profileDir: 'default',
      url: 'https://faisanet.mib.com.mv/statements',
      visible: true,
    });
    const wc = created[0].wc;

    bridge.onCall('browser.beforeDownload', async (params) => {
      // Simulate async Go IPC latency so fast blob: downloads finish while this is pending!
      await new Promise((resolve) => setTimeout(resolve, 25));
      const base = params.suggestedName || 'download.csv';
      return {
        allow: true,
        destPath: path.join(assetsDir, base),
      };
    });

    // 1. Normal https:// download
    const httpsItem = createFakeDownloadItem({
      url: 'https://faisanet.mib.com.mv/files/report.pdf',
      filename: 'report.pdf',
      mimeType: 'application/pdf',
      payload: '%PDF-1.7\nMIB\n',
    });
    sess.emit('will-download', {}, httpsItem, wc);
    await waitForCondition(() =>
      bridge.notifications.some(
        (n) => n.method === 'browser.downloadUpdated' && n.params.filename === 'report.pdf',
      ),
    );
    const httpsDest = path.join(assetsDir, 'report.pdf');
    assert.equal(fs.readFileSync(httpsDest, 'utf8'), '%PDF-1.7\nMIB\n');
    const httpsNotif = bridge.notifications.find(
      (n) => n.method === 'browser.downloadUpdated' && n.params.filename === 'report.pdf',
    );
    assert.equal(httpsNotif.params.state, 'complete');
    assert.equal(httpsNotif.params.fullPath, httpsDest);
    assert.equal(httpsNotif.params.mimeType, 'application/pdf');

    // 2. Instant blob: CSV download completing synchronously during setSavePath() (MIB Faisanet export!)
    const blobSyncItem = createFakeDownloadItem({
      url: 'blob:https://faisanet.mib.com.mv/9f8e7d6c-5b4a-3210-fedc-ba9876543210',
      filename: 'mib-statement.csv',
      mimeType: 'text/csv',
      payload: 'Date,Narration,Amount\n2026-01-01,Salary,15000.00\n',
      completeSynchronouslyOnSetSavePath: true,
    });
    sess.emit('will-download', {}, blobSyncItem, wc);
    await waitForCondition(() =>
      bridge.notifications.some(
        (n) => n.method === 'browser.downloadUpdated' && n.params.filename === 'mib-statement.csv',
      ),
    );
    const blobDest = path.join(assetsDir, 'mib-statement.csv');
    assert.equal(
      fs.readFileSync(blobDest, 'utf8'),
      'Date,Narration,Amount\n2026-01-01,Salary,15000.00\n',
    );
    const blobCall = bridge.calls.find(
      (c) => c.method === 'browser.beforeDownload' && c.params.suggestedName === 'mib-statement.csv',
    );
    assert.equal(blobCall.params.pageUrl, 'https://faisanet.mib.com.mv/statements');
    assert.equal(blobCall.params.mimeType, 'text/csv');

    // 3. data: CSV download completing before beforeDownload returns + Windows EBUSY retry
    simulateEBUSYOnce = true;
    const dataItem = createFakeDownloadItem({
      url: 'data:text/csv;charset=utf-8,Date,Amount%0A2026-01-02,250.00',
      filename: 'export-data.csv',
      mimeType: 'text/csv',
      payload: 'Date,Amount\n2026-01-02,250.00\n',
      completeImmediatelyBeforeResume: true,
    });
    sess.emit('will-download', {}, dataItem, wc);
    await waitForCondition(() =>
      bridge.notifications.some(
        (n) => n.method === 'browser.downloadUpdated' && n.params.filename === 'export-data.csv',
      ),
    );
    assert.equal(
      fs.readFileSync(path.join(assetsDir, 'export-data.csv'), 'utf8'),
      'Date,Amount\n2026-01-02,250.00\n',
    );

    // 4. Blocked blob:http://127.0.0.1:43210/... cancels & emits downloadUpdated with state=blocked + error
    const beforeCallCount = bridge.calls.length;
    const blockedItem = createFakeDownloadItem({
      url: 'blob:http://127.0.0.1:43210/secret-uuid',
      filename: 'secret.csv',
      mimeType: 'text/csv',
    });
    sess.emit('will-download', {}, blockedItem, wc);
    assert.equal(blockedItem.wasCancelled(), true);
    assert.equal(bridge.calls.length, beforeCallCount);
    const blockedNotif = bridge.notifications.find(
      (n) => n.method === 'browser.downloadUpdated' && n.params.filename === 'secret.csv',
    );
    assert.ok(blockedNotif);
    assert.equal(blockedNotif.params.state, 'blocked');
    assert.match(blockedNotif.params.error, /blocked by policy/i);

    await bridge.invoke('browser.shutdown', {});
    void manager;
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test('will-download preserves staging file and reports error when move fails', async () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-dl-fail-'));
  const profilesRoot = path.join(tmpDir, 'profiles');
  const assetsDir = path.join(tmpDir, 'folder', '.edzet-assets');

  try {
    const bridge = new FakeBridge();
    const sess = createFakeSession();
    const hostWin = createFakeHostWindow();
    const policy = new OriginPolicy();
    const { createWebContentsView, created } = createTabFactory('https://example.com');

    const manager = new BrowserTabManager({
      bridge,
      getMainWindow: () => hostWin,
      originPolicy: policy,
      isHeadlessTest: true,
      createWebContentsView,
      getSessionFromPartition: () => sess,
      moveDownloadFile: async () => {
        throw new Error('disk full ENOSPC');
      },
    });
    manager.registerHandlers();

    manager.registerHandlers();
    await bridge.invoke('browser.init', { engineId: 'chromium', profilesRoot });
    await bridge.invoke('browser.openTab', {
      tabId: 'tab-fail',
      profileDir: 'default',
      url: 'https://example.com',
      visible: true,
    });
    const wc = created[0].wc;

    bridge.onCall('browser.beforeDownload', async () => ({
      allow: true,
      destPath: path.join(assetsDir, 'important.csv'),
    }));

    const item = createFakeDownloadItem({
      url: 'blob:https://example.com/1111-2222',
      filename: 'important.csv',
      mimeType: 'text/csv',
      payload: 'keep-me-safe',
    });
    sess.emit('will-download', {}, item, wc);

    await waitForCondition(() =>
      bridge.notifications.some(
        (n) => n.method === 'browser.downloadUpdated' && n.params.filename === 'important.csv',
      ),
    );
    const failNotif = bridge.notifications.find(
      (n) => n.method === 'browser.downloadUpdated' && n.params.filename === 'important.csv',
    );
    assert.equal(failNotif.params.state, 'interrupted');
    assert.match(failNotif.params.error, /disk full ENOSPC/);
    // Staging file MUST NOT be deleted when destination was not verified!
    assert.equal(fs.existsSync(item.getSavePath()), true);
    assert.equal(fs.readFileSync(item.getSavePath(), 'utf8'), 'keep-me-safe');

    await bridge.invoke('browser.shutdown', {});
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});
