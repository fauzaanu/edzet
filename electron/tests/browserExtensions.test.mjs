import assert from 'node:assert/strict';
import crypto from 'node:crypto';
import { EventEmitter } from 'node:events';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import vm from 'node:vm';
import zlib from 'node:zlib';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const {
  BrowserExtensionManager,
  buildChromeWebStoreBridgeScript,
  bytesToChromeExtensionId,
  deriveExtensionIdFromBytes,
  extractWebStoreExtensionId,
  extractZipSafely,
  isAllowedBrowserPartition,
  isChromeWebStoreUrl,
  parseCrxBuffer,
} = require('../dist/browserExtensions.js');
const { BrowserTabManager } = require('../dist/browserTabs.js');
const {
  ChromeExtensionApiBridge,
  compileHostPermissions,
  cookieMatchesCompiledHostPermissions,
  matchesChromeUrlPattern,
  urlMatchesCompiledHostPermissions,
} = require('../dist/extensionApiBridge.js');
const cjsFs = require('fs');
const {
  installChromeExtensionApiBridgeInMainWorld,
} = require('../dist/extensionApiPreload.js');
const { OriginPolicy } = require('../dist/urlPolicy.js');

// ---------------------------------------------------------------------------
// Real ZIP + CRX3 / CRX2 binary builders for deterministic offline tests
// ---------------------------------------------------------------------------

function crc32(buf) {
  let c = 0xffffffff;
  for (let i = 0; i < buf.length; i++) {
    c ^= buf[i];
    for (let k = 0; k < 8; k++) {
      c = (c >>> 1) ^ (0xedb88320 & -(c & 1));
    }
  }
  return (c ^ 0xffffffff) >>> 0;
}

/**
 * Builds a standards-compliant ZIP buffer supporting STORE (0), DEFLATE (8),
 * custom raw paths (for zip-slip tests), and Unix external attributes (for symlink tests).
 */
function buildZip(entries) {
  const localParts = [];
  const centralParts = [];
  let offset = 0;

  for (const entry of entries) {
    const nameBuf = Buffer.from(entry.name, 'utf8');
    const rawData = Buffer.isBuffer(entry.data)
      ? entry.data
      : Buffer.from(String(entry.data ?? ''), 'utf8');
    const method = entry.method ?? (rawData.length > 0 ? 8 : 0);
    const compData = method === 8 ? zlib.deflateRawSync(rawData) : rawData;
    const checksum = crc32(rawData);
    const externalAttrs = (entry.externalAttrs ?? (entry.name.endsWith('/') ? 0o040755 << 16 : 0o100644 << 16)) >>> 0;
    const versionMadeBy = (3 << 8) | 20; // Unix

    const local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0);
    local.writeUInt16LE(20, 4);
    local.writeUInt16LE(0, 6);
    local.writeUInt16LE(method, 8);
    local.writeUInt16LE(0, 10);
    local.writeUInt16LE(0, 12);
    local.writeUInt32LE(checksum, 14);
    local.writeUInt32LE(compData.length, 18);
    local.writeUInt32LE(rawData.length, 22);
    local.writeUInt16LE(nameBuf.length, 26);
    local.writeUInt16LE(0, 28);

    localParts.push(local, nameBuf, compData);

    const central = Buffer.alloc(46);
    central.writeUInt32LE(0x02014b50, 0);
    central.writeUInt16LE(versionMadeBy, 4);
    central.writeUInt16LE(20, 6);
    central.writeUInt16LE(0, 8);
    central.writeUInt16LE(method, 10);
    central.writeUInt16LE(0, 12);
    central.writeUInt16LE(0, 14);
    central.writeUInt32LE(checksum, 16);
    central.writeUInt32LE(compData.length, 20);
    central.writeUInt32LE(rawData.length, 24);
    central.writeUInt16LE(nameBuf.length, 28);
    central.writeUInt16LE(0, 30);
    central.writeUInt16LE(0, 32);
    central.writeUInt16LE(0, 34);
    central.writeUInt16LE(0, 36);
    central.writeUInt32LE(externalAttrs, 38);
    central.writeUInt32LE(offset, 42);

    centralParts.push(central, nameBuf);
    offset += local.length + nameBuf.length + compData.length;
  }

  const centralDir = Buffer.concat(centralParts);
  const eocd = Buffer.alloc(22);
  eocd.writeUInt32LE(0x06054b50, 0);
  eocd.writeUInt16LE(0, 4);
  eocd.writeUInt16LE(0, 6);
  eocd.writeUInt16LE(entries.length, 8);
  eocd.writeUInt16LE(entries.length, 10);
  eocd.writeUInt32LE(centralDir.length, 12);
  eocd.writeUInt32LE(offset, 16);
  eocd.writeUInt16LE(0, 20);

  return Buffer.concat([...localParts, centralDir, eocd]);
}

function encodeVarint(num) {
  const out = [];
  let n = num >>> 0;
  while (n >= 0x80) {
    out.push((n & 0x7f) | 0x80);
    n >>>= 7;
  }
  out.push(n);
  return Buffer.from(out);
}

function buildCrx3(zipBuf, crxIdBytes16, publicKeyDer) {
  // SignedData { bytes crx_id = 1; }
  const signedData = Buffer.concat([
    encodeVarint((1 << 3) | 2),
    encodeVarint(crxIdBytes16.length),
    crxIdBytes16,
  ]);
  const headerParts = [];
  if (publicKeyDer) {
    // AsymmetricKeyProof { bytes public_key = 1; bytes signature = 2; }
    const sig = Buffer.from('test-sig');
    const proof = Buffer.concat([
      encodeVarint((1 << 3) | 2),
      encodeVarint(publicKeyDer.length),
      publicKeyDer,
      encodeVarint((2 << 3) | 2),
      encodeVarint(sig.length),
      sig,
    ]);
    // CrxFileHeader.sha256_with_rsa = 2
    headerParts.push(encodeVarint((2 << 3) | 2), encodeVarint(proof.length), proof);
  }
  // CrxFileHeader { bytes signed_header_data = 10000; }
  headerParts.push(
    encodeVarint((10000 << 3) | 2),
    encodeVarint(signedData.length),
    signedData,
  );
  const headerBuf = Buffer.concat(headerParts);
  const prefix = Buffer.alloc(12);
  prefix.write('Cr24', 0, 'ascii');
  prefix.writeUInt32LE(3, 4);
  prefix.writeUInt32LE(headerBuf.length, 8);
  return Buffer.concat([prefix, headerBuf, zipBuf]);
}

function buildCrx2(zipBuf, pubKeyBuf, sigBuf = Buffer.from('sig')) {
  const prefix = Buffer.alloc(16);
  prefix.write('Cr24', 0, 'ascii');
  prefix.writeUInt32LE(2, 4);
  prefix.writeUInt32LE(pubKeyBuf.length, 8);
  prefix.writeUInt32LE(sigBuf.length, 12);
  return Buffer.concat([prefix, pubKeyBuf, sigBuf, zipBuf]);
}

// Valid minimal 1x1 transparent PNG
const TINY_PNG = Buffer.from(
  '89504e470d0a1a0a0000000d49484452000000010000000108060000001f15c4890000000a49444154789c63000100000500010d0a2db40000000049454e44ae426082',
  'hex',
);

function createFakeExtensionSession(runtimePrefix = 'rt') {
  const emitter = new EventEmitter();
  const loaded = new Map();
  const loadCalls = [];
  const removeCalls = [];

  return Object.assign(emitter, {
    loadCalls,
    removeCalls,
    loaded,
    setUserAgent: () => {},
    webRequest: {
      onBeforeSendHeaders: () => {},
      onBeforeRequest: () => {},
    },
    clearStorageData: async () => {},
    clearCache: async () => {},
    extensions: {
      loadExtension: async (extPath, opts) => {
        loadCalls.push({ extPath, opts });
        const digest = crypto.createHash('sha256').update(`${runtimePrefix}:${extPath}`).digest();
        const runtimeId = bytesToChromeExtensionId(digest.subarray(0, 16));
        loaded.set(runtimeId, extPath);
        return { id: runtimeId, name: path.basename(extPath), version: '1.0.0' };
      },
      removeExtension: (runtimeId) => {
        removeCalls.push(runtimeId);
        loaded.delete(runtimeId);
      },
      getAllExtensions: () => Array.from(loaded.keys()).map((id) => ({ id })),
    },
  });
}

// ---------------------------------------------------------------------------
// 1. Chrome Web Store URL & Extension ID Extraction
// ---------------------------------------------------------------------------

test('extractWebStoreExtensionId accepts valid 32-char IDs and Chrome Web Store URLs and rejects invalid inputs', () => {
  const validId = 'cjpalhdlnbpafiamejdnhcphjbkeiagm';

  assert.equal(extractWebStoreExtensionId(validId), validId);
  assert.equal(extractWebStoreExtensionId(validId.toUpperCase()), validId);
  assert.equal(
    extractWebStoreExtensionId(`https://chromewebstore.google.com/detail/ublock-origin/${validId}`),
    validId,
  );
  assert.equal(
    extractWebStoreExtensionId(`https://chromewebstore.google.com/detail/ublock-origin/${validId}?hl=en`),
    validId,
  );
  assert.equal(
    extractWebStoreExtensionId(`https://chromewebstore.google.com/detail/${validId}`),
    validId,
  );
  assert.equal(
    extractWebStoreExtensionId(`https://chrome.google.com/webstore/detail/ublock-origin/${validId}`),
    validId,
  );

  // Invalid inputs
  assert.equal(extractWebStoreExtensionId(''), null);
  assert.equal(extractWebStoreExtensionId('not-a-valid-id'), null);
  assert.equal(extractWebStoreExtensionId('zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz'), null); // outside [a-p]
  assert.equal(extractWebStoreExtensionId(`https://evil.example/detail/foo/${validId}`), null);
  assert.equal(extractWebStoreExtensionId(`https://chrome.google.com/other/detail/foo/${validId}`), null);
  assert.equal(extractWebStoreExtensionId(`javascript:alert('${validId}')`), null);
});

test('isChromeWebStoreUrl strictly matches Chrome Web Store HTTPS origins', () => {
  assert.equal(isChromeWebStoreUrl('https://chromewebstore.google.com/'), true);
  assert.equal(
    isChromeWebStoreUrl('https://chromewebstore.google.com/detail/test/cjpalhdlnbpafiamejdnhcphjbkeiagm'),
    true,
  );
  assert.equal(
    isChromeWebStoreUrl('https://chrome.google.com/webstore/detail/test/cjpalhdlnbpafiamejdnhcphjbkeiagm'),
    true,
  );

  assert.equal(isChromeWebStoreUrl('http://chromewebstore.google.com/'), false);
  assert.equal(isChromeWebStoreUrl('https://chrome.google.com/'), false);
  assert.equal(isChromeWebStoreUrl('https://chromewebstore.google.com.evil.example/'), false);
  assert.equal(isChromeWebStoreUrl('https://example.com/detail/a/cjpalhdlnbpafiamejdnhcphjbkeiagm'), false);
});

// ---------------------------------------------------------------------------
// 2. Real CRX3/CRX2 Construction, Extraction, and Zip-Slip / Security Rejection
// ---------------------------------------------------------------------------

test('CRX3 + CRX2 parsing and safe ZIP extraction handle valid archives and reject zip-slip, symlinks, and zip bombs', () => {
  const idBytes = Buffer.from('0123456789abcdef0123456789abcdef', 'hex');
  const expectedId = bytesToChromeExtensionId(idBytes);

  const validZip = buildZip([
    {
      name: 'manifest.json',
      data: JSON.stringify({
        manifest_version: 3,
        name: '__MSG_extName__',
        version: '1.2.3',
        description: '__MSG_extDesc__',
        default_locale: 'en',
        icons: { 48: 'icons/icon48.png' },
        action: { default_popup: 'popup.html' },
        options_ui: { page: 'options.html' },
      }),
    },
    {
      name: '_locales/en/messages.json',
      data: JSON.stringify({
        extName: { message: 'Edzet Test Helper' },
        extDesc: { message: 'Helps test CRX3 extraction' },
      }),
    },
    { name: 'icons/icon48.png', data: TINY_PNG, method: 0 },
    { name: 'popup.html', data: '<h1>Popup</h1>' },
    { name: 'options.html', data: '<h1>Options</h1>' },
  ]);

  const crx3 = buildCrx3(validZip, idBytes);
  const parsed3 = parseCrxBuffer(crx3);
  assert.equal(parsed3.version, 3);
  assert.equal(parsed3.crxId, expectedId);

  const outDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-ext-zip-'));
  try {
    extractZipSafely(parsed3.zipBuffer, outDir);
    assert.equal(fs.existsSync(path.join(outDir, 'manifest.json')), true);
    assert.equal(fs.readFileSync(path.join(outDir, 'popup.html'), 'utf8'), '<h1>Popup</h1>');
    assert.deepEqual(fs.readFileSync(path.join(outDir, 'icons/icon48.png')), TINY_PNG);
  } finally {
    fs.rmSync(outDir, { recursive: true, force: true });
  }

  // CRX2 support
  const crx2 = buildCrx2(validZip, Buffer.from('fake-rsa-public-key'));
  const parsed2 = parseCrxBuffer(crx2);
  assert.equal(parsed2.version, 2);
  assert.match(parsed2.crxId, /^[a-p]{32}$/);

  // Zip-slip path traversal rejection (../, absolute /, backslash \)
  for (const maliciousName of ['../escape.txt', '/etc/passwd', 'sub/../../escape.txt', 'a\\..\\b.txt']) {
    const badZip = buildZip([{ name: maliciousName, data: 'pwned' }]);
    const badOut = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-ext-bad-'));
    try {
      assert.throws(() => extractZipSafely(badZip, badOut), /traversal|escape|invalid/i);
    } finally {
      fs.rmSync(badOut, { recursive: true, force: true });
    }
  }

  // Symlink rejection
  const symlinkZip = buildZip([
    { name: 'link', data: '/etc/passwd', externalAttrs: (0o120777 << 16) >>> 0 },
  ]);
  const symOut = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-ext-sym-'));
  try {
    assert.throws(() => extractZipSafely(symlinkZip, symOut), /symlink/i);
  } finally {
    fs.rmSync(symOut, { recursive: true, force: true });
  }

  // Uncompressed size cap rejection (zip bomb defense)
  const bigZip = buildZip([{ name: 'huge.bin', data: Buffer.alloc(4096, 0x41), method: 8 }]);
  const bombOut = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-ext-bomb-'));
  try {
    assert.throws(() => extractZipSafely(bigZip, bombOut, 1024), /maximum uncompressed size/i);
  } finally {
    fs.rmSync(bombOut, { recursive: true, force: true });
  }
});

// ---------------------------------------------------------------------------
// 3. Registry Persistence, Enable/Disable, allowAiChat Gating & Cleanup
// ---------------------------------------------------------------------------

test('BrowserExtensionManager persists registry, gates AI Chat strictly, and cleans up safely', async () => {
  const userDataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-ext-mgr-'));
  const externalUnpackedDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-ext-unpacked-'));

  try {
    const extId = 'abcdefghijklmnopabcdefghijklmnop';
    const idBytes = Buffer.alloc(16, 0x00);
    const zipBuf = buildZip([
      {
        name: 'manifest.json',
        data: JSON.stringify({
          manifest_version: 3,
          name: 'Reading Helper',
          version: '2.0.1',
          description: 'Summarizes pages cleanly',
          icons: { 64: 'icon.png' },
          action: { default_popup: 'popup.html' },
          options_ui: { page: 'options.html' },
        }),
      },
      { name: 'icon.png', data: TINY_PNG, method: 0 },
      { name: 'popup.html', data: '<div>Hello Popup</div>' },
      { name: 'options.html', data: '<div>Hello Options</div>' },
    ]);
    const crxBuf = buildCrx3(zipBuf, idBytes);

    const browserSession = createFakeExtensionSession('browser');
    const originPolicy = new OriginPolicy();
    const changeEvents = [];

    const mgr = new BrowserExtensionManager({
      userDataDir,
      chromiumVersion: '140.0.0.0',
      downloadCrx: async (requestedId) => {
        assert.equal(requestedId, extId);
        return crxBuf;
      },
      onChanged: (items) => changeEvents.push(items),
      onAllowedRuntimeIdsChanged: (ids) => originPolicy.setAllowedExtensionIds(ids),
    });

    await mgr.attachSession('persist:edzet-default', browserSession);

    // Install from Chrome Web Store URL
    const installed = await mgr.installFromWebStore(
      `https://chromewebstore.google.com/detail/reading-helper/${extId}`,
    );
    assert.equal(installed.id, extId);
    assert.equal(installed.name, 'Reading Helper');
    assert.equal(installed.version, '2.0.1');
    assert.equal(installed.source, 'webstore');
    assert.equal(installed.enabled, true);
    assert.equal(installed.allowAiChat, false); // Default MUST be false!
    assert.equal(installed.defaultPopup, 'popup.html');
    assert.equal(installed.optionsPage, 'options.html');
    assert.match(installed.iconDataUrl, /^data:image\/png;base64,/);
    assert.equal(browserSession.loadCalls.length, 1);
    assert.deepEqual(browserSession.loadCalls[0].opts, { allowFileAccess: false });

    // OriginPolicy allows ONLY the installed+enabled extension's chrome-extension:// URL
    assert.equal(
      originPolicy.isBlockedRequest(`chrome-extension://${installed.runtimeId}/popup.html`, true),
      false,
    );
    assert.equal(
      originPolicy.isBlockedRequest('chrome-extension://pppppppppppppppppppppppppppppppp/popup.html', true),
      true,
    );

    // AI Chat trigger MUST be rejected when allowAiChat === false
    await assert.rejects(
      () => mgr.triggerExtension(extId, { fromAi: true }),
      /not enabled for AI Chat.*Allow AI Chat/i,
    );

    // Human UI trigger (fromAi: false) works immediately and opens popup
    const openedUrls = [];
    const humanTrigger = await mgr.triggerExtension(extId, {
      fromAi: false,
      openTabUrl: async (u) => {
        openedUrls.push(u);
        return 'tab-popup-1';
      },
    });
    assert.equal(humanTrigger.ok, true);
    assert.equal(humanTrigger.action, 'opened_popup');
    assert.equal(humanTrigger.tabId, 'tab-popup-1');
    assert.equal(humanTrigger.url, `chrome-extension://${installed.runtimeId}/popup.html`);

    // Opt-in allowAiChat -> AI trigger now succeeds!
    const optedIn = mgr.setAllowAiChat(extId, true);
    assert.equal(optedIn.allowAiChat, true);
    const aiTrigger = await mgr.triggerExtension(extId, {
      fromAi: true,
      openTabUrl: async (u) => {
        openedUrls.push(u);
        return 'tab-popup-ai';
      },
    });
    assert.equal(aiTrigger.ok, true);
    assert.equal(aiTrigger.tabId, 'tab-popup-ai');

    // Open options page
    const optRes = await mgr.openOptions(extId, async (u) => {
      openedUrls.push(u);
      return 'tab-options-1';
    });
    assert.equal(optRes.ok, true);
    assert.equal(optRes.url, `chrome-extension://${installed.runtimeId}/options.html`);

    // Disable extension -> unloads from session, blocks URL, and rejects triggers
    await mgr.setEnabled(extId, false);
    assert.equal(browserSession.removeCalls.includes(installed.runtimeId), true);
    assert.equal(
      originPolicy.isBlockedRequest(`chrome-extension://${installed.runtimeId}/popup.html`, true),
      true,
    );
    await assert.rejects(() => mgr.triggerExtension(extId, { fromAi: true }), /disabled/i);

    // Re-enable -> reloads into attached browser session
    await mgr.setEnabled(extId, true);
    assert.equal(browserSession.loadCalls.length, 2);

    // Verify persistence by creating a fresh manager against the same userDataDir
    const mgr2 = new BrowserExtensionManager({ userDataDir });
    const persisted = mgr2.listExtensions();
    assert.equal(persisted.length, 1);
    assert.equal(persisted[0].id, extId);
    assert.equal(persisted[0].allowAiChat, true);
    assert.equal(persisted[0].enabled, true);

    // Load unpacked external folder & verify uninstall NEVER deletes user's external folder
    fs.writeFileSync(
      path.join(externalUnpackedDir, 'manifest.json'),
      JSON.stringify({
        manifest_version: 3,
        name: 'Local Dev Ext',
        version: '0.1.0',
      }),
    );
    const unpacked = await mgr.installUnpacked(externalUnpackedDir);
    assert.equal(unpacked.source, 'unpacked');
    assert.equal(unpacked.allowAiChat, false);

    // Remove unpacked -> external directory MUST remain intact
    await mgr.removeExtension(unpacked.id);
    assert.equal(fs.existsSync(path.join(externalUnpackedDir, 'manifest.json')), true);

    // Remove managed webstore extension -> managed directory MUST be cleaned up
    const managedPath = installed.path;
    assert.equal(fs.existsSync(managedPath), true);
    await mgr.removeExtension(extId);
    assert.equal(fs.existsSync(managedPath), false);
    assert.equal(mgr.listExtensions().length, 0);
    assert.ok(changeEvents.length >= 4);
  } finally {
    fs.rmSync(userDataDir, { recursive: true, force: true });
    fs.rmSync(externalUnpackedDir, { recursive: true, force: true });
  }
});

// ---------------------------------------------------------------------------
// 4. Session Isolation Invariant
// ---------------------------------------------------------------------------

test('BrowserExtensionManager strictly isolates extensions to persist:edzet-* partitions', async () => {
  const userDataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-ext-iso-'));
  try {
    assert.equal(isAllowedBrowserPartition('persist:edzet-default'), true);
    assert.equal(isAllowedBrowserPartition('persist:edzet-work'), true);
    assert.equal(isAllowedBrowserPartition(''), false);
    assert.equal(isAllowedBrowserPartition('default'), false);
    assert.equal(isAllowedBrowserPartition('persist:edzet-'), false);
    assert.equal(isAllowedBrowserPartition('persist:other'), false);

    const mgr = new BrowserExtensionManager({ userDataDir });
    const mainSession = createFakeExtensionSession('main');

    await assert.rejects(
      () => mgr.attachSession('', mainSession),
      /non-browser partition/i,
    );
    await assert.rejects(
      () => mgr.attachSession('default', mainSession),
      /non-browser partition/i,
    );
    assert.equal(mainSession.loadCalls.length, 0);
    assert.deepEqual(mgr.getAttachedPartitions(), []);

    // Attaching the same browser partition twice is idempotent
    const browserSession = createFakeExtensionSession('browser');
    const extDir = path.join(userDataDir, 'sample-ext');
    fs.mkdirSync(extDir, { recursive: true });
    fs.writeFileSync(
      path.join(extDir, 'manifest.json'),
      JSON.stringify({ manifest_version: 3, name: 'Iso Test', version: '1.0.0' }),
    );
    await mgr.installUnpacked(extDir);

    await mgr.attachSession('persist:edzet-default', browserSession);
    await mgr.attachSession('persist:edzet-default', browserSession);
    assert.equal(browserSession.loadCalls.length, 1);
    assert.equal(mainSession.loadCalls.length, 0);
  } finally {
    fs.rmSync(userDataDir, { recursive: true, force: true });
  }
});

// ---------------------------------------------------------------------------
// 5. Chrome Web Store "Add to Edzet" Bridge Script + BrowserTabManager RPCs
// ---------------------------------------------------------------------------

test('Chrome Web Store bridge script rewrites button labels and emits install/remove actions', () => {
  const extId = 'cjpalhdlnbpafiamejdnhcphjbkeiagm';
  const channelPrefix = '__EDZET_CWS_TEST__:';

  // Minimal DOM mock sufficient to run the injected bridge script in vm
  const span = {
    tagName: 'SPAN',
    nodeType: 1,
    children: [],
    textContent: 'Add to Chrome',
  };
  const button = {
    tagName: 'BUTTON',
    nodeType: 1,
    dataset: {},
    attrs: new Map(),
    disabled: false,
    children: [span],
    get textContent() {
      return span.textContent;
    },
    set textContent(v) {
      span.textContent = v;
    },
    querySelectorAll: (sel) => (sel.includes('span') ? [span] : []),
    getAttribute: (k) => button.attrs.get(k) ?? null,
    setAttribute: (k, v) => button.attrs.set(k, v),
    closest: (sel) => (sel.includes('button') ? button : null),
  };

  const docListeners = new Map();
  const consoleMessages = [];
  const sandbox = {
    window: {
      location: { pathname: `/detail/ublock-origin/${extId}` },
      addEventListener: () => {},
      requestAnimationFrame: (fn) => fn(),
    },
    document: {
      documentElement: {},
      querySelectorAll: () => [button],
      addEventListener: (ev, fn) => docListeners.set(ev, fn),
    },
    console: {
      debug: (msg) => consoleMessages.push(msg),
    },
    setTimeout,
  };
  sandbox.globalThis = sandbox;

  const script = buildChromeWebStoreBridgeScript({
    installedIds: [],
    busyIds: [],
    channelPrefix,
  });
  vm.runInNewContext(script, sandbox);

  // Initial state: rewritten to "Add to Edzet"
  assert.equal(span.textContent, 'Add to Edzet');
  assert.equal(button.disabled, false);
  assert.equal(button.dataset.edzetCwsAction, 'install');

  // Click intercepts and emits install message + switches to "Adding to Edzet…"
  let prevented = false;
  let stopped = false;
  const clickHandler = docListeners.get('click');
  assert.equal(typeof clickHandler, 'function');
  clickHandler({
    target: button,
    preventDefault: () => { prevented = true; },
    stopPropagation: () => { stopped = true; },
    stopImmediatePropagation: () => {},
  });
  assert.equal(prevented, true);
  assert.equal(stopped, true);
  assert.equal(span.textContent, 'Adding to Edzet…');
  assert.equal(button.disabled, true);
  assert.equal(consoleMessages.length, 1);
  assert.equal(
    consoleMessages[0],
    `${channelPrefix}${JSON.stringify({ action: 'install', id: extId })}`,
  );

  // Sync installed state -> becomes "Remove from Edzet"
  sandbox.window.__edzetCwsSyncState({ installedIds: [extId], busyIds: [] });
  assert.equal(span.textContent, 'Remove from Edzet');
  assert.equal(button.disabled, false);
  assert.equal(button.dataset.edzetCwsAction, 'remove');

  // Click again -> emits remove action
  clickHandler({
    target: button,
    preventDefault: () => {},
    stopPropagation: () => {},
    stopImmediatePropagation: () => {},
  });
  assert.equal(span.textContent, 'Removing from Edzet…');
  assert.equal(
    consoleMessages[1],
    `${channelPrefix}${JSON.stringify({ action: 'remove', id: extId })}`,
  );
});

test('BrowserTabManager wires CWS install/remove validation and Go RPC browser.listExtensions / browser.triggerExtension', async () => {
  const userDataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-ext-tabmgr-'));
  try {
    const extId = 'cjpalhdlnbpafiamejdnhcphjbkeiagm';
    const idBytes = Buffer.alloc(16, 0x22);
    const crxBuf = buildCrx3(
      buildZip([
        {
          name: 'manifest.json',
          data: JSON.stringify({
            manifest_version: 3,
            name: 'CWS Live Ext',
            version: '1.0.0',
            action: { default_popup: 'popup.html' },
          }),
        },
        { name: 'popup.html', data: '<div>Popup</div>' },
      ]),
      idBytes,
    );

    const originPolicy = new OriginPolicy();
    const browserSession = createFakeExtensionSession('tabmgr');
    const extMgr = new BrowserExtensionManager({
      userDataDir,
      downloadCrx: async () => crxBuf,
      onAllowedRuntimeIdsChanged: (ids) => originPolicy.setAllowedExtensionIds(ids),
    });

    const handlers = new Map();
    const openedExtTabs = [];
    const fakeBridge = {
      handle: (method, fn) => handlers.set(method, fn),
      onNotification: () => {},
      notify: () => {},
      isConnected: () => true,
      call: async (method, params) => {
        if (method === 'browser.openExtensionTab') {
          openedExtTabs.push(params.url);
          return { tabId: `tab-ext-${openedExtTabs.length}` };
        }
        return {};
      },
    };

    const hostWin = Object.assign(new EventEmitter(), {
      webContents: Object.assign(new EventEmitter(), {
        id: 1,
        isDestroyed: () => false,
        isFocused: () => true,
        focus: () => {},
      }),
      contentView: { addChildView: () => {}, removeChildView: () => {} },
      isDestroyed: () => false,
      isFocused: () => true,
      getContentSize: () => [1280, 800],
    });

    let tabWc = null;
    const executedScripts = [];
    const createWebContentsView = () => {
      const wcEmitter = new EventEmitter();
      let currentUrl = 'about:blank';
      tabWc = Object.assign(wcEmitter, {
        id: 50,
        isDestroyed: () => false,
        isFocused: () => false,
        focus: () => {},
        getUserAgent: () => 'Chrome/140.0.0.0',
        setUserAgent: () => {},
        setZoomFactor: () => {},
        setAudioMuted: () => {},
        loadURL: async (u) => {
          currentUrl = u;
        },
        getURL: () => currentUrl,
        getTitle: () => 'Chrome Web Store',
        navigationHistory: { canGoBack: () => false, canGoForward: () => false },
        setWindowOpenHandler: () => {},
        executeJavaScript: async (code) => {
          executedScripts.push(code);
          return undefined;
        },
        close: () => {},
        debugger: Object.assign(new EventEmitter(), {
          isAttached: () => false,
          attach: () => {},
          detach: () => {},
        }),
      });
      return {
        webContents: tabWc,
        setVisible: () => {},
        setBounds: () => {},
      };
    };

    const tabMgr = new BrowserTabManager({
      bridge: fakeBridge,
      getMainWindow: () => hostWin,
      originPolicy,
      isHeadlessTest: true,
      extensionManager: extMgr,
      createWebContentsView,
      getSessionFromPartition: () => browserSession,
    });
    tabMgr.registerHandlers();

    // Open a Chrome Web Store tab
    await handlers.get('browser.openTab')({
      tabId: 'tab-cws',
      url: `https://chromewebstore.google.com/detail/cws-live/${extId}`,
      visible: true,
    });
    tabWc.emit('did-finish-load');
    assert.equal(executedScripts.length, 1);

    // Extract per-tab random channel prefix from injected script
    const prefixMatch = executedScripts[0].match(/const CHANNEL_PREFIX = ("[^"]+");/);
    assert.ok(prefixMatch, 'expected CHANNEL_PREFIX in injected CWS bridge script');
    const channelPrefix = JSON.parse(prefixMatch[1]);

    // Mismatched extension ID in console-message MUST be ignored
    tabWc.emit('console-message', {
      message: `${channelPrefix}${JSON.stringify({ action: 'install', id: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa' })}`,
    });
    await new Promise((r) => setTimeout(r, 20));
    assert.equal(extMgr.listExtensions().length, 0);

    // Matching extension ID on genuine CWS tab installs the extension!
    tabWc.emit('console-message', {
      message: `${channelPrefix}${JSON.stringify({ action: 'install', id: extId })}`,
    });
    await new Promise((r) => setTimeout(r, 40));
    assert.equal(extMgr.listExtensions().length, 1);
    assert.equal(extMgr.listExtensions()[0].id, extId);

    // Go RPC browser.listExtensions returns safe summary with allowAiChat: false
    const listed = await handlers.get('browser.listExtensions')();
    assert.equal(listed.extensions.length, 1);
    assert.equal(listed.extensions[0].id, extId);
    assert.equal(listed.extensions[0].allowAiChat, false);
    assert.equal(listed.extensions[0].hasPopup, true);

    // Go RPC browser.triggerExtension MUST refuse while allowAiChat is false
    await assert.rejects(
      () => handlers.get('browser.triggerExtension')({ id: extId }),
      /not enabled for AI Chat/i,
    );
    assert.equal(openedExtTabs.length, 0);

    // Enable Allow AI Chat -> browser.triggerExtension opens dedicated extensionPopupView
    // WITHOUT disturbing the active webpage tab (tab-cws stays alive & visible!)
    extMgr.setAllowAiChat(extId, true);
    const trig = await handlers.get('browser.triggerExtension')({ id: extId });
    assert.equal(trig.ok, true);
    assert.equal(trig.action, 'opened_popup');
    assert.equal(trig.popup?.open, true);
    assert.equal(trig.popup?.extensionId, extId);
    assert.match(trig.url, /^chrome-extension:\/\/[a-p]{32}\/popup\.html$/);
    assert.equal(openedExtTabs.length, 0);

    // Explicit openInTab: true pops the extension full-width via browser.openExtensionTab
    // and closes the docked extensionPopupView cleanly.
    const trigTab = await handlers.get('browser.triggerExtension')({ id: extId, openInTab: true });
    assert.equal(trigTab.ok, true);
    assert.equal(trigTab.action, 'opened_popup');
    assert.equal(trigTab.tabId, 'tab-ext-1');
    assert.equal(openedExtTabs.length, 1);
    assert.match(openedExtTabs[0], /^chrome-extension:\/\/[a-p]{32}\/popup\.html$/);
    assert.equal(tabMgr.getExtensionPopupState().open, false);
  } finally {
    fs.rmSync(userDataDir, { recursive: true, force: true });
  }
});

// ---------------------------------------------------------------------------
// 6. CRX3 Public Key -> manifest.json "key" Preservation
// ---------------------------------------------------------------------------

test('CRX3 installation extracts DER public key and injects manifest.json "key" to preserve stable Chrome Web Store ID', async () => {
  const userDataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-ext-crxkey-'));
  try {
    const pubKey = Buffer.from('mock-rsa-subject-public-key-info-bytes-for-bitwarden-id-test');
    const expectedId = deriveExtensionIdFromBytes(pubKey);
    const idBytes16 = crypto.createHash('sha256').update(pubKey).digest().subarray(0, 16);

    const zipBuf = buildZip([
      {
        name: 'manifest.json',
        data: JSON.stringify({
          manifest_version: 3,
          name: 'Key Preserved Ext',
          version: '1.0.0',
          action: { default_popup: 'popup.html' },
        }),
      },
      { name: 'popup.html', data: '<div>Hello</div>' },
    ]);
    const crx3 = buildCrx3(zipBuf, idBytes16, pubKey);
    const parsed = parseCrxBuffer(crx3);
    assert.equal(parsed.version, 3);
    assert.equal(parsed.crxId, expectedId);
    assert.equal(parsed.publicKeyBase64, pubKey.toString('base64'));

    const mgr = new BrowserExtensionManager({
      userDataDir,
      downloadCrx: async () => crx3,
    });
    const rec = await mgr.installFromWebStore(expectedId);
    assert.equal(rec.id, expectedId);

    const writtenManifest = JSON.parse(
      fs.readFileSync(path.join(rec.path, 'manifest.json'), 'utf8'),
    );
    assert.equal(writtenManifest.key, pubKey.toString('base64'));
  } finally {
    fs.rmSync(userDataDir, { recursive: true, force: true });
  }
});

// ---------------------------------------------------------------------------
// 7. Dedicated extensionPopupView Lifecycle (Never Replaces Active Webpage Tab!)
// ---------------------------------------------------------------------------

test('BrowserTabManager manages dedicated extensionPopupView side panel without disturbing the active webpage tab', async () => {
  const userDataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-ext-popupview-'));
  try {
    const extId = 'nngceckbapebfimnlniiiahkandclblb';
    const extDir = path.join(userDataDir, 'bitwarden-unpacked');
    fs.mkdirSync(extDir, { recursive: true });
    fs.writeFileSync(
      path.join(extDir, 'manifest.json'),
      JSON.stringify({
        manifest_version: 3,
        name: 'Bitwarden Test',
        version: '2026.11.3',
        action: { default_popup: 'popup/index.html' },
        commands: {
          autofill_login: {
            suggested_key: { default: 'Ctrl+Shift+L' },
            description: 'Auto-fill login',
          },
        },
      }),
    );
    fs.mkdirSync(path.join(extDir, 'popup'), { recursive: true });
    fs.writeFileSync(path.join(extDir, 'popup/index.html'), '<div>Bitwarden</div>');

    const originPolicy = new OriginPolicy();
    const browserSession = createFakeExtensionSession('popupview');
    const extMgr = new BrowserExtensionManager({
      userDataDir,
      onAllowedRuntimeIdsChanged: (ids) => originPolicy.setAllowedExtensionIds(ids),
    });
    const rec = await extMgr.installUnpacked(extDir);

    const handlers = new Map();
    const fakeBridge = {
      handle: (method, fn) => handlers.set(method, fn),
      onNotification: () => {},
      notify: () => {},
      isConnected: () => true,
      call: async () => ({}),
    };

    const makeHostWin = (id, width = 1280, height = 800) => {
      const children = [];
      return Object.assign(new EventEmitter(), {
        id,
        children,
        webContents: Object.assign(new EventEmitter(), {
          id: id * 100,
          isDestroyed: () => false,
          isFocused: () => true,
          focus: () => {},
        }),
        contentView: {
          addChildView: (v) => {
            if (!children.includes(v)) children.push(v);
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
    };

    const mainWin = makeHostWin(1, 1280, 800);
    const detachedWin = makeHostWin(2, 1000, 720);

    let nextWcId = 10;
    const createdViews = [];
    const createWebContentsView = (opts) => {
      const wcId = nextWcId++;
      const wcEmitter = new EventEmitter();
      let currentUrl = 'about:blank';
      let destroyed = false;
      let closedCount = 0;
      const wc = Object.assign(wcEmitter, {
        id: wcId,
        partition: opts?.webPreferences?.partition,
        isDestroyed: () => destroyed,
        isFocused: () => false,
        focus: () => {},
        getUserAgent: () => 'Chrome/140.0.0.0',
        setUserAgent: () => {},
        setZoomFactor: () => {},
        setAudioMuted: () => {},
        loadURL: async (u) => {
          currentUrl = u;
        },
        getURL: () => currentUrl,
        getTitle: () => (currentUrl.includes('example.com') ? 'Example Domain' : 'Bitwarden'),
        navigationHistory: { canGoBack: () => false, canGoForward: () => false },
        setWindowOpenHandler: () => {},
        executeJavaScript: async () => undefined,
        close: () => {
          closedCount += 1;
          destroyed = true;
          wcEmitter.emit('destroyed');
        },
        getClosedCount: () => closedCount,
        debugger: Object.assign(new EventEmitter(), {
          isAttached: () => false,
          attach: () => {},
          detach: () => {},
        }),
      });
      const view = {
        webContents: wc,
        visible: false,
        bounds: { x: 0, y: 0, width: 0, height: 0 },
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

    const popupStateEvents = [];
    const tabMgr = new BrowserTabManager({
      bridge: fakeBridge,
      getMainWindow: () => mainWin,
      originPolicy,
      isHeadlessTest: true,
      extensionManager: extMgr,
      onExtensionPopupChanged: (s) => popupStateEvents.push(s),
      createWebContentsView,
      getSessionFromPartition: () => browserSession,
    });
    tabMgr.registerHandlers();
    tabMgr.attachMainWindow(mainWin);

    // 1. Open active webpage tab
    await handlers.get('browser.openTab')({
      tabId: 'tab-web-1',
      url: 'https://example.com/login',
      bounds: { x: 0, y: 40, width: 900, height: 760 },
      visible: true,
    });
    const webView = createdViews[0];
    assert.equal(webView.visible, true);
    assert.equal(webView.webContents.getURL(), 'https://example.com/login');

    // 2. Open extension popup in dedicated secondary WebContentsView
    const state = await tabMgr.openExtensionPopup(rec.id, undefined, {
      x: 900,
      y: 40,
      width: 380,
      height: 760,
    });
    assert.equal(state.open, true);
    assert.equal(state.extensionId, rec.id);
    assert.equal(state.name, 'Bitwarden Test');
    assert.match(state.url, /^chrome-extension:\/\/[a-p]{32}\/popup\/index\.html$/);

    const popupView = createdViews[1];
    assert.ok(popupView, 'expected dedicated secondary WebContentsView for extension popup');
    assert.equal(popupView.webContents.partition, webView.webContents.partition);
    assert.equal(popupView.visible, true);
    assert.deepEqual(popupView.bounds, { x: 900, y: 40, width: 380, height: 760 });

    // Active webpage tab MUST stay alive, visible, and at its original URL!
    assert.equal(webView.visible, true);
    assert.equal(webView.webContents.getURL(), 'https://example.com/login');
    assert.equal(webView.webContents.isDestroyed(), false);

    // 3. chrome.tabs.query({ active: true, currentWindow: true }) returns ONLY the active webpage tab!
    const apiBridge = tabMgr.getExtensionApiBridge();
    const activeTabs = await apiBridge.handleCall(
      'tabs.query',
      { active: true, currentWindow: true },
      { extensionId: rec.runtimeId || rec.id },
    );
    assert.equal(activeTabs.length, 1);
    assert.equal(activeTabs[0].id, webView.webContents.id);
    assert.equal(activeTabs[0].url, 'https://example.com/login');
    assert.equal(activeTabs[0].active, true);

    // 4. Bounds clamping and zero-size hiding
    tabMgr.setExtensionPopupBounds({ x: 1100, y: 40, width: 380, height: 900 });
    assert.deepEqual(popupView.bounds, { x: 1100, y: 40, width: 180, height: 760 });
    assert.equal(popupView.visible, true);

    tabMgr.setExtensionPopupBounds({ x: 900, y: 40, width: 0, height: 760 });
    assert.equal(popupView.visible, false);

    tabMgr.setExtensionPopupBounds({ x: 900, y: 40, width: 380, height: 760 });
    assert.equal(popupView.visible, true);

    // 5. Reparenting moves both webpage tab and extensionPopupView to detached browser window
    tabMgr.reparentToWindow(detachedWin);
    assert.equal(mainWin.children.includes(popupView), false);
    assert.equal(detachedWin.children.includes(popupView), true);
    assert.equal(detachedWin.children.includes(webView), true);

    // 6. Disabling the extension auto-closes its open extensionPopupView
    await extMgr.setEnabled(rec.id, false);
    assert.equal(tabMgr.getExtensionPopupState().open, false);
    assert.equal(popupView.webContents.isDestroyed(), true);
    assert.equal(popupStateEvents.at(-1)?.open, false);
    // Active webpage tab is STILL untouched!
    assert.equal(webView.webContents.isDestroyed(), false);
    assert.equal(webView.webContents.getURL(), 'https://example.com/login');

    // Keep extId referenced to verify valid format
    assert.match(extId, /^[a-p]{32}$/);
  } finally {
    fs.rmSync(userDataDir, { recursive: true, force: true });
  }
});

// ---------------------------------------------------------------------------
// 8. Chrome Extension API Bridge (tabs, windows, contextMenus, webNavigation, etc.)
// ---------------------------------------------------------------------------

test('ChromeExtensionApiBridge + main-world installer provide tabs, windows, contextMenus, webNavigation, sidePanel, commands, notifications, and privacy APIs', async () => {
  const sampleTabs = [
    {
      id: 101,
      index: 0,
      windowId: 7,
      active: true,
      highlighted: true,
      selected: true,
      pinned: false,
      audible: false,
      discarded: false,
      autoDiscardable: true,
      incognito: false,
      url: 'https://vault.bitwarden.com/#/login',
      title: 'Bitwarden Web Vault',
      status: 'complete',
      mutedInfo: { muted: false, reason: 'user' },
    },
    {
      id: 102,
      index: 1,
      windowId: 7,
      active: false,
      highlighted: false,
      selected: false,
      pinned: false,
      audible: false,
      discarded: false,
      autoDiscardable: true,
      incognito: false,
      url: 'https://github.com/login',
      title: 'Sign in to GitHub',
      status: 'complete',
      mutedInfo: { muted: false, reason: 'user' },
    },
  ];

  const bridge = new ChromeExtensionApiBridge({
    listManagedTabs: () => sampleTabs,
    getHostWindowDescriptor: () => ({
      id: 7,
      focused: true,
      top: 50,
      left: 100,
      width: 1280,
      height: 800,
      incognito: false,
      type: 'normal',
      state: 'normal',
      alwaysOnTop: false,
    }),
    getExtensionCommands: () => [
      { name: 'autofill_login', description: 'Auto-fill login', shortcut: 'Ctrl+Shift+L' },
    ],
    isAllowedExtensionUrl: () => true,
    isManagedBrowserSession: () => true,
    isHeadlessTest: true,
  });

  // Run the exact serialized installer function in an isolated VM context mimicking an extension worker!
  const eventDispatchers = [];
  const fakeChrome = {
    runtime: { id: 'nngceckbapebfimnlniiiahkandclblb' },
    tabs: {},
    extension: {},
  };
  const sandbox = {
    chrome: fakeChrome,
    queueMicrotask,
    Promise,
    Map,
    Set,
    Array,
    Object,
    String,
    Number,
    Boolean,
  };
  sandbox.globalThis = sandbox;

  const installerFn = vm.runInNewContext(
    `(${installChromeExtensionApiBridgeInMainWorld.toString()})`,
    sandbox,
  );
  const installed = installerFn({
    invoke: (method, params) =>
      bridge.handleCall(method, params, {
        extensionId: 'nngceckbapebfimnlniiiahkandclblb',
      }),
    onEvent: (fn) => eventDispatchers.push(fn),
  });
  assert.equal(installed, true);

  // chrome.tabs.query (Promise & callback styles + URL pattern filtering)
  const active = await fakeChrome.tabs.query({ active: true, currentWindow: true });
  assert.equal(active.length, 1);
  assert.equal(active[0].id, 101);
  assert.equal(active[0].url, 'https://vault.bitwarden.com/#/login');

  const githubTabs = await new Promise((resolve) =>
    fakeChrome.tabs.query({ url: 'https://github.com/*' }, resolve),
  );
  assert.equal(githubTabs.length, 1);
  assert.equal(githubTabs[0].id, 102);
  assert.equal(fakeChrome.tabs.TAB_ID_NONE, -1);

  // chrome.windows
  assert.equal(fakeChrome.windows.WINDOW_ID_CURRENT, -2);
  const curWin = await fakeChrome.windows.getCurrent({ populate: true });
  assert.equal(curWin.id, 7);
  assert.equal(curWin.tabs.length, 2);

  // chrome.contextMenus
  const cmId = fakeChrome.contextMenus.create({
    id: 'bw-autofill',
    title: 'Bitwarden Autofill',
    contexts: ['editable'],
  });
  assert.equal(cmId, 'bw-autofill');
  await new Promise((r) => setTimeout(r, 10));
  assert.equal(bridge.getContextMenuItems('nngceckbapebfimnlniiiahkandclblb').length, 1);
  await fakeChrome.contextMenus.remove('bw-autofill');
  assert.equal(bridge.getContextMenuItems('nngceckbapebfimnlniiiahkandclblb').length, 0);

  // chrome.webNavigation listener dispatch + getAllFrames
  const committed = [];
  fakeChrome.webNavigation.onCommitted.addListener((details) => committed.push(details));
  for (const d of eventDispatchers) {
    d('webNavigation.onCommitted', [{ tabId: 101, frameId: 0, url: 'https://vault.bitwarden.com/' }]);
  }
  assert.equal(committed.length, 1);
  assert.equal(committed[0].tabId, 101);
  const frames = await fakeChrome.webNavigation.getAllFrames({ tabId: 101 });
  assert.equal(frames.length, 1);
  assert.equal(frames[0].url, 'https://vault.bitwarden.com/#/login');

  // chrome.commands, chrome.sidePanel, chrome.notifications, chrome.privacy
  const cmds = await fakeChrome.commands.getAll();
  assert.equal(cmds.length, 1);
  assert.equal(cmds[0].name, 'autofill_login');

  await fakeChrome.sidePanel.setOptions({ enabled: true, path: 'popup/index.html' });
  const spOpts = await fakeChrome.sidePanel.getOptions({});
  assert.equal(spOpts.enabled, true);

  const notifId = await fakeChrome.notifications.create('bw-n1', {
    title: 'Bitwarden',
    message: 'Locked',
  });
  assert.equal(notifId, 'bw-n1');
  const cleared = await fakeChrome.notifications.clear('bw-n1');
  assert.equal(cleared, true);

  const priv = await fakeChrome.privacy.services.autofillEnabled.get({});
  assert.equal(priv.value, true);

  // URL match pattern helper
  assert.equal(matchesChromeUrlPattern('https://*.bitwarden.com/*', 'https://vault.bitwarden.com/login'), true);
  assert.equal(matchesChromeUrlPattern('<all_urls>', 'https://example.com/'), true);
  assert.equal(matchesChromeUrlPattern('https://github.com/*', 'https://gitlab.com/login'), false);
});

// ---------------------------------------------------------------------------
// 9. AI-Authorized Extension Popup Target ID, Live Gating & CDP Routing
// ---------------------------------------------------------------------------

test('BrowserTabManager exposes allowAiChat-gated ext-popup-* target ID, CDP routing, fallback bounds, and live revocation', async () => {
  const userDataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-ext-aipopup-'));
  try {
    const canonicalExtId = 'nngceckbapebfimnlniiiahkandclblb';
    const runtimeExtId = 'dakpaodbbgabcdefghijklmnopabcdef';
    const extDir = path.join(userDataDir, 'bitwarden-preexisting');
    fs.mkdirSync(path.join(extDir, 'popup'), { recursive: true });
    fs.writeFileSync(
      path.join(extDir, 'manifest.json'),
      JSON.stringify({
        manifest_version: 3,
        name: 'Bitwarden Password Manager',
        version: '2026.11.3',
        action: { default_popup: 'popup/index.html' },
      }),
    );
    fs.writeFileSync(path.join(extDir, 'popup/index.html'), '<title>Bitwarden Vault</title>');

    // Simulate a pre-existing install where Electron assigns runtimeId !== canonical record.id
    const browserSession = Object.assign(new EventEmitter(), {
      setUserAgent: () => {},
      webRequest: {
        onBeforeSendHeaders: () => {},
        onBeforeRequest: () => {},
      },
      clearStorageData: async () => {},
      clearCache: async () => {},
      extensions: {
        loadExtension: async () => ({ id: runtimeExtId }),
        removeExtension: () => {},
        getAllExtensions: () => [],
      },
    });

    const originPolicy = new OriginPolicy();
    const extMgr = new BrowserExtensionManager({
      userDataDir,
      onAllowedRuntimeIdsChanged: (ids) => originPolicy.setAllowedExtensionIds(ids),
    });

    // Install with canonical ID via CRX3 helper so record.id !== record.runtimeId after load
    const zipBuf = buildZip([
      {
        name: 'manifest.json',
        data: JSON.stringify({
          manifest_version: 3,
          name: 'Bitwarden Password Manager',
          version: '2026.11.3',
          action: { default_popup: 'popup/index.html' },
        }),
      },
      { name: 'popup/index.html', data: '<title>Bitwarden Vault</title>' },
    ]);
    const idBytes16 = Buffer.alloc(16, 0x01);
    const crx3 = buildCrx3(zipBuf, idBytes16);
    const extMgrCrx = new BrowserExtensionManager({
      userDataDir: fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-ext-aipopup-crx-')),
      downloadCrx: async () => crx3,
      onAllowedRuntimeIdsChanged: (ids) => originPolicy.setAllowedExtensionIds(ids),
    });
    const rec = await extMgrCrx.installFromWebStore(canonicalExtId);
    assert.equal(rec.id, canonicalExtId);
    assert.equal(rec.allowAiChat, false);

    const handlers = new Map();
    const notifications = [];
    const fakeBridge = {
      handle: (method, fn) => handlers.set(method, fn),
      onNotification: () => {},
      notify: (method, params) => notifications.push({ method, params }),
      isConnected: () => true,
      call: async () => ({}),
    };

    const mainWin = Object.assign(new EventEmitter(), {
      id: 1,
      webContents: Object.assign(new EventEmitter(), {
        id: 100,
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
      getContentSize: () => [1280, 800],
      getBounds: () => ({ x: 0, y: 0, width: 1280, height: 800 }),
    });

    let nextWcId = 500;
    const createdViews = [];
    const createWebContentsView = (opts) => {
      const wcId = nextWcId++;
      const wcEmitter = new EventEmitter();
      const dbgEmitter = new EventEmitter();
      let currentUrl = 'about:blank';
      let currentTitle = '';
      let destroyed = false;
      let attached = false;
      let attachCount = 0;
      let detachCount = 0;
      const sentCommands = [];

      const wc = Object.assign(wcEmitter, {
        id: wcId,
        partition: opts?.webPreferences?.partition,
        isDestroyed: () => destroyed,
        isFocused: () => false,
        focus: () => {},
        getUserAgent: () => 'Chrome/140.0.0.0',
        setUserAgent: () => {},
        setZoomFactor: () => {},
        setAudioMuted: () => {},
        loadURL: async (u) => {
          currentUrl = u;
          currentTitle = u.startsWith('chrome-extension://') ? 'Bitwarden Vault' : 'Example Page';
        },
        getURL: () => currentUrl,
        getTitle: () => currentTitle,
        capturePage: async () => ({
          isEmpty: () => false,
          toJPEG: () => Buffer.from('popup-jpeg'),
        }),
        navigationHistory: { canGoBack: () => false, canGoForward: () => false },
        setWindowOpenHandler: () => {},
        executeJavaScript: async () => undefined,
        close: () => {
          destroyed = true;
          wcEmitter.emit('destroyed');
        },
        debugger: Object.assign(dbgEmitter, {
          isAttached: () => attached,
          attach: () => {
            attached = true;
            attachCount += 1;
          },
          detach: () => {
            attached = false;
            detachCount += 1;
          },
          sendCommand: async (method, params) => {
            sentCommands.push({ method, params });
            if (method === 'Runtime.evaluate') {
              return { result: { type: 'string', value: 'popup-dom-ok' } };
            }
            return {};
          },
        }),
        stats: () => ({ attached, attachCount, detachCount, sentCommands: [...sentCommands] }),
      });

      const view = {
        webContents: wc,
        visible: false,
        bounds: { x: 0, y: 0, width: 0, height: 0 },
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

    const tabMgr = new BrowserTabManager({
      bridge: fakeBridge,
      getMainWindow: () => mainWin,
      originPolicy,
      isHeadlessTest: true,
      extensionManager: extMgrCrx,
      createWebContentsView,
      getSessionFromPartition: () => browserSession,
    });
    tabMgr.registerHandlers();
    tabMgr.attachMainWindow(mainWin);

    // Open a regular webpage tab first
    await handlers.get('browser.openTab')({
      tabId: 'tab-web-keep',
      url: 'https://example.com/',
      bounds: { x: 0, y: 40, width: 900, height: 760 },
      visible: true,
    });
    const webView = createdViews[0];

    // 1. Human opens popup while allowAiChat === false:
    //    - NEVER attaches wc.debugger
    //    - Fallback bounds (380x600) are applied while hidden
    //    - browser.getAiExtensionPopup returns { open: false }
    //    - CDP attach/send/close reject with extension_ai_disabled
    const humanOpen = await tabMgr.openExtensionPopup(canonicalExtId);
    assert.equal(humanOpen.open, true);
    const expectedPopupTabId = `ext-popup-${canonicalExtId}`;
    assert.equal(humanOpen.tabId, expectedPopupTabId);

    const popupView = createdViews[1];
    assert.ok(popupView);
    assert.equal(popupView.webContents.stats().attachCount, 0);
    assert.equal(popupView.webContents.debugger.isAttached(), false);
    assert.equal(popupView.visible, false);
    assert.deepEqual(popupView.bounds, { x: 0, y: 0, width: 380, height: 600 });

    const hiddenStatus = await handlers.get('browser.getAiExtensionPopup')();
    assert.deepEqual(hiddenStatus, { open: false });

    await assert.rejects(
      () => handlers.get('browser.cdpAttach')({ tabId: expectedPopupTabId }),
      /extension_ai_disabled/i,
    );
    await assert.rejects(
      () =>
        handlers.get('browser.cdpSendCommand')({
          tabId: expectedPopupTabId,
          method: 'Runtime.evaluate',
          params: { expression: '1+1' },
        }),
      /extension_ai_disabled/i,
    );
    assert.throws(
      () => handlers.get('browser.closeTab')({ tabId: expectedPopupTabId }),
      /extension_ai_disabled/i,
    );
    assert.equal(popupView.webContents.stats().attachCount, 0);

    // 2. Enable allowAiChat === true (even with runtimeId !== id!):
    //    - browser.getAiExtensionPopup immediately surfaces the already-open popup
    //    - browser.triggerExtension returns tabId, popupOpen: true, url, title
    extMgrCrx.setAllowAiChat(canonicalExtId, true);
    const aiPopupInfo = await handlers.get('browser.getAiExtensionPopup')();
    assert.equal(aiPopupInfo.open, true);
    assert.equal(aiPopupInfo.tabId, expectedPopupTabId);
    assert.equal(aiPopupInfo.extensionId, canonicalExtId);
    assert.equal(aiPopupInfo.allowAiChat, true);
    assert.equal(aiPopupInfo.url, `chrome-extension://${runtimeExtId}/popup/index.html`);

    const trig = await handlers.get('browser.triggerExtension')({ id: canonicalExtId });
    assert.equal(trig.ok, true);
    assert.equal(trig.tabId, expectedPopupTabId);
    assert.equal(trig.popupOpen, true);
    assert.equal(trig.title, 'Bitwarden Vault');
    assert.equal(trig.url, `chrome-extension://${runtimeExtId}/popup/index.html`);
    // Triggering alone still does NOT eagerly attach wc.debugger
    assert.equal(popupView.webContents.stats().attachCount, 0);

    // 3. On-demand CDP attach + sendCommand + event forwarding on ext-popup-<id>
    const attachRes = await handlers.get('browser.cdpAttach')({ tabId: expectedPopupTabId });
    assert.deepEqual(attachRes, { ok: true, tabId: expectedPopupTabId });
    assert.equal(popupView.webContents.debugger.isAttached(), true);

    const evalRes = await handlers.get('browser.cdpSendCommand')({
      tabId: expectedPopupTabId,
      method: 'Runtime.evaluate',
      params: { expression: '"popup-dom-ok"' },
    });
    assert.equal(evalRes.result.value, 'popup-dom-ok');

    // Debugger message events forward with the popup's tabId
    popupView.webContents.debugger.emit('message', {}, 'Runtime.consoleAPICalled', { type: 'log' }, '');
    const cdpEv = notifications.find(
      (n) => n.method === 'browser.cdpEvent' && n.params?.tabId === expectedPopupTabId,
    );
    assert.ok(cdpEv, 'expected browser.cdpEvent forwarded with popup tabId');
    assert.equal(cdpEv.params.method, 'Runtime.consoleAPICalled');

    // 4. Toggling allowAiChat OFF while popup is open immediately detaches debugger,
    //    notifies Go with browser.cdpDetached (extension_ai_disabled), hides from getAiExtensionPopup,
    //    and rejects subsequent CDP commands!
    extMgrCrx.setAllowAiChat(canonicalExtId, false);
    assert.equal(popupView.webContents.debugger.isAttached(), false);
    assert.equal(popupView.webContents.stats().detachCount, 1);
    const detachNotif = notifications.find(
      (n) =>
        n.method === 'browser.cdpDetached' &&
        n.params?.tabId === expectedPopupTabId &&
        n.params?.reason === 'extension_ai_disabled',
    );
    assert.ok(detachNotif, 'expected browser.cdpDetached on allowAiChat revocation');
    assert.deepEqual(await handlers.get('browser.getAiExtensionPopup')(), { open: false });

    await assert.rejects(
      () =>
        handlers.get('browser.cdpSendCommand')({
          tabId: expectedPopupTabId,
          method: 'Runtime.evaluate',
          params: { expression: '1+1' },
        }),
      /extension_ai_disabled/i,
    );

    // 5. Re-enable allowAiChat -> browser.closeTab({ tabId: ext-popup-... }) closes ONLY popup,
    //    leaving the active webpage tab untouched!
    extMgrCrx.setAllowAiChat(canonicalExtId, true);
    await handlers.get('browser.cdpAttach')({ tabId: expectedPopupTabId });
    assert.equal(popupView.webContents.debugger.isAttached(), true);

    const closeRes = await handlers.get('browser.closeTab')({ tabId: expectedPopupTabId });
    assert.deepEqual(closeRes, { ok: true });
    assert.equal(popupView.webContents.isDestroyed(), true);
    assert.equal(tabMgr.getExtensionPopupState().open, false);
    assert.equal(webView.webContents.isDestroyed(), false);
    assert.equal(webView.visible, true);

    // 6. Unauthorized chrome-extension:// URLs remain strictly blocked by OriginPolicy
    assert.equal(
      originPolicy.isBlockedRequest(
        'chrome-extension://zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz/popup.html',
        true,
      ),
      true,
    );

    tabMgr.shutdownAll();
    void extMgr;
  } finally {
    fs.rmSync(userDataDir, { recursive: true, force: true });
  }
});

test('MV3 side_panel.default_path parsing, action.onClicked dispatch, and extensionPopupView opening', async () => {
  const userDataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-ext-sidepanel-'));
  const extDir = path.join(userDataDir, 'ingest-like-ext');
  fs.mkdirSync(path.join(extDir, 'src'), { recursive: true });
  fs.writeFileSync(
    path.join(extDir, 'manifest.json'),
    JSON.stringify({
      manifest_version: 3,
      name: 'Ingest SidePanel Fixture',
      version: '0.8.40',
      description: 'Side panel collection tool',
      permissions: ['sidePanel', 'tabs', 'tabGroups', 'cookies', 'storage'],
      host_permissions: ['https://*.facebook.com/*'],
      side_panel: { default_path: 'src/sidepanel.html' },
      action: { default_title: 'Ingest SidePanel Fixture' },
      background: { service_worker: 'src/background.js', type: 'module' },
    }),
  );
  fs.writeFileSync(path.join(extDir, 'src', 'sidepanel.html'), '<html><body>SidePanel</body></html>');
  fs.writeFileSync(path.join(extDir, 'src', 'background.js'), '// sw');

  try {
    const runtimeExtId = 'b'.repeat(32);
    const originPolicy = new OriginPolicy();
    const extMgr = new BrowserExtensionManager({
      userDataDir,
      onAllowedRuntimeIdsChanged: (ids) => originPolicy.setAllowedExtensionIds(ids),
    });

    const loadedSession = Object.assign(new EventEmitter(), {
      extensions: {
        loadExtension: async () => ({ id: runtimeExtId }),
        removeExtension: () => {},
      },
      webRequest: {
        onBeforeRequest: () => {},
        onBeforeSendHeaders: () => {},
        onHeadersReceived: () => {},
      },
      setPermissionRequestHandler: () => {},
      setPermissionCheckHandler: () => {},
    });

    const handlers = new Map();
    const fakeBridge = {
      handle: (m, fn) => handlers.set(m, fn),
      notify: () => {},
      isConnected: () => false,
    };
    const mainWin = new EventEmitter();
    mainWin.id = 7;
    mainWin.isDestroyed = () => false;
    mainWin.isFocused = () => true;
    mainWin.getBounds = () => ({ x: 0, y: 0, width: 1200, height: 800 });
    mainWin.getContentSize = () => [1200, 800];
    mainWin.contentView = {
      addChildView: () => {},
      removeChildView: () => {},
    };
    mainWin.webContents = { id: 1, isDestroyed: () => false, isFocused: () => true };

    let nextWcId = 200;
    const createdViews = [];
    const createWebContentsView = () => {
      const wcId = nextWcId++;
      const wcEmitter = new EventEmitter();
      let currentUrl = 'about:blank';
      let currentTitle = '';
      let loadCount = 0;
      let destroyed = false;
      const wc = Object.assign(wcEmitter, {
        id: wcId,
        session: loadedSession,
        isDestroyed: () => destroyed,
        isFocused: () => false,
        isLoading: () => false,
        focus: () => {},
        reload: () => {},
        reloadIgnoringCache: () => {},
        getUserAgent: () => 'Chrome/140.0.0.0',
        setUserAgent: () => {},
        setZoomFactor: () => {},
        setAudioMuted: () => {},
        loadURL: async (u) => {
          loadCount += 1;
          currentUrl = u;
          currentTitle = u.includes('sidepanel.html') ? 'Ingest SidePanel' : 'Web Page';
        },
        getURL: () => currentUrl,
        getTitle: () => currentTitle,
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
          sendCommand: async () => ({}),
        }),
        getLoadCount: () => loadCount,
      });
      const view = {
        webContents: wc,
        visible: false,
        bounds: { x: 0, y: 0, width: 0, height: 0 },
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

    const tabMgr = new BrowserTabManager({
      bridge: fakeBridge,
      getMainWindow: () => mainWin,
      originPolicy,
      isHeadlessTest: true,
      extensionManager: extMgr,
      createWebContentsView,
      getSessionFromPartition: () => loadedSession,
    });
    tabMgr.registerHandlers();
    tabMgr.attachMainWindow(mainWin);

    await tabMgr.ensureDefaultExtensionSession();
    const rec = await extMgr.installUnpacked(extDir);
    assert.equal(rec.defaultPopup, undefined);
    assert.equal(rec.sidePanelPath, 'src/sidepanel.html');

    const summary = extMgr.listExtensionSummaries().find((s) => s.id === rec.id);
    assert.equal(summary.hasPopup, false);
    assert.equal(summary.hasSidePanel, true);
    assert.equal(summary.hasOptions, false);

    // Permissions helper reads manifest permissions + host_permissions cleanly
    const perms = extMgr.getExtensionPermissions(runtimeExtId);
    assert.ok(perms.permissions.includes('cookies'));
    assert.ok(perms.permissions.includes('sidePanel'));
    assert.ok(perms.hostPermissions.includes('https://*.facebook.com/*'));

    // Open a webpage tab so action.onClicked receives its real descriptor
    await handlers.get('browser.openTab')({
      tabId: 'tab-web-sp',
      url: 'https://www.facebook.com/',
      bounds: { x: 0, y: 40, width: 900, height: 760 },
      visible: true,
    });
    const webWcId = createdViews[0].webContents.id;

    // Track events broadcast to the extension's service worker
    const apiBridge = tabMgr.getExtensionApiBridge();
    const sentSwEvents = [];
    const origBroadcast = apiBridge.broadcastEvent.bind(apiBridge);
    apiBridge.broadcastEvent = (eventName, args, targetExtId) => {
      sentSwEvents.push({ eventName, args, targetExtId });
      origBroadcast(eventName, args, targetExtId);
    };

    // Triggering opens src/sidepanel.html inside extensionPopupView AND dispatches action.onClicked
    const trig = await tabMgr.triggerExtension(rec.id, { fromAi: false });
    assert.equal(trig.ok, true);
    assert.equal(trig.action, 'opened_popup');
    assert.equal(trig.popupOpen, true);
    assert.equal(trig.tabId, `ext-popup-${rec.id}`);
    assert.equal(trig.url, `chrome-extension://${runtimeExtId}/src/sidepanel.html`);

    const clickedEv = sentSwEvents.find((e) => e.eventName === 'action.onClicked');
    assert.ok(clickedEv, 'expected chrome.action.onClicked broadcast');
    assert.equal(clickedEv.targetExtId, runtimeExtId);
    assert.equal(clickedEv.args[0].id, webWcId);

    // Re-calling chrome.sidePanel.open for the same path does NOT reload the already-open sidepanel
    const panelView = createdViews[1];
    assert.equal(panelView.webContents.getLoadCount(), 1);
    await apiBridge.handleCall(
      'sidePanel.open',
      { tabId: webWcId },
      { extensionId: runtimeExtId },
    );
    assert.equal(panelView.webContents.getLoadCount(), 1);

    // Per-tab sidePanel.setOptions + getOptions + setPanelBehavior + getPanelBehavior
    await apiBridge.handleCall(
      'sidePanel.setOptions',
      { tabId: webWcId, path: 'src/alt.html', enabled: true },
      { extensionId: runtimeExtId },
    );
    const tabOpts = await apiBridge.handleCall(
      'sidePanel.getOptions',
      { tabId: webWcId },
      { extensionId: runtimeExtId },
    );
    assert.deepEqual(tabOpts, { tabId: webWcId, path: 'src/alt.html', enabled: true });

    const defaultOpts = await apiBridge.handleCall(
      'sidePanel.getOptions',
      {},
      { extensionId: runtimeExtId },
    );
    assert.deepEqual(defaultOpts, { path: 'src/sidepanel.html', enabled: true });

    await apiBridge.handleCall(
      'sidePanel.setPanelBehavior',
      { openPanelOnActionClick: true },
      { extensionId: runtimeExtId },
    );
    const behavior = await apiBridge.handleCall(
      'sidePanel.getPanelBehavior',
      {},
      { extensionId: runtimeExtId },
    );
    assert.deepEqual(behavior, { openPanelOnActionClick: true });

    // AI gating inherits Part A cleanly on the open side panel!
    assert.deepEqual(await handlers.get('browser.getAiExtensionPopup')(), { open: false });
    extMgr.setAllowAiChat(rec.id, true);
    const aiPopup = await handlers.get('browser.getAiExtensionPopup')();
    assert.equal(aiPopup.open, true);
    assert.equal(aiPopup.tabId, `ext-popup-${rec.id}`);

    // Persisted registry hydrates sidePanelPath even if stripped from an older registry.json
    const regRaw = JSON.parse(fs.readFileSync(extMgr.getRegistryPath(), 'utf8'));
    delete regRaw.extensions[0].sidePanelPath;
    fs.writeFileSync(extMgr.getRegistryPath(), JSON.stringify(regRaw));
    const extMgrReloaded = new BrowserExtensionManager({ userDataDir });
    assert.equal(extMgrReloaded.getExtension(rec.id)?.sidePanelPath, 'src/sidepanel.html');

    tabMgr.shutdownAll();
  } finally {
    fs.rmSync(userDataDir, { recursive: true, force: true });
  }
});

test('ChromeExtensionApiBridge provides chrome.cookies, chrome.tabGroups, tabs.group/ungroup/reload, windows.create, storage.session, and events', async () => {
  const cookieStore = [];
  const cookieEmitter = new EventEmitter();
  const mockBrowserSession = {
    cookies: Object.assign(cookieEmitter, {
      get: async (filter = {}) => {
        return cookieStore.filter((c) => {
          if (filter.name && c.name !== filter.name) return false;
          if (filter.url) {
            const u = new URL(filter.url);
            const h = u.hostname.toLowerCase();
            const d = c.domain.replace(/^\./, '').toLowerCase();
            if (h !== d && !h.endsWith(`.${d}`)) return false;
          }
          return true;
        });
      },
      set: async (details) => {
        const u = new URL(details.url);
        const entry = {
          name: details.name || '',
          value: details.value || '',
          domain: details.domain || u.hostname,
          hostOnly: !details.domain || !details.domain.startsWith('.'),
          path: details.path || '/',
          secure: Boolean(details.secure),
          httpOnly: Boolean(details.httpOnly),
          sameSite: details.sameSite || 'unspecified',
          session: details.expirationDate === undefined,
          ...(details.expirationDate !== undefined ? { expirationDate: details.expirationDate } : {}),
        };
        const idx = cookieStore.findIndex(
          (c) => c.name === entry.name && c.domain === entry.domain && c.path === entry.path,
        );
        if (idx >= 0) cookieStore[idx] = entry;
        else cookieStore.push(entry);
        cookieEmitter.emit('changed', {}, entry, 'explicit', false);
      },
      remove: async (url, name) => {
        const u = new URL(url);
        const h = u.hostname.toLowerCase();
        const idx = cookieStore.findIndex((c) => {
          const d = c.domain.replace(/^\./, '').toLowerCase();
          return c.name === name && (h === d || h.endsWith(`.${d}`));
        });
        if (idx >= 0) {
          const [removed] = cookieStore.splice(idx, 1);
          cookieEmitter.emit('changed', {}, removed, 'explicit', true);
        }
      },
    }),
  };

  const allowedExtId = 'c'.repeat(32);
  const noCookieExtId = 'd'.repeat(32);
  const tabs = [
    {
      id: 301,
      index: 0,
      windowId: 11,
      active: true,
      highlighted: true,
      selected: true,
      pinned: false,
      audible: false,
      discarded: false,
      autoDiscardable: true,
      incognito: false,
      url: 'https://www.facebook.com/feed',
      title: 'Feed',
      status: 'complete',
      mutedInfo: { muted: false, reason: 'user' },
    },
    {
      id: 302,
      index: 1,
      windowId: 11,
      active: false,
      highlighted: false,
      selected: false,
      pinned: false,
      audible: false,
      discarded: false,
      autoDiscardable: true,
      incognito: false,
      url: 'https://m.facebook.com/post/1',
      title: 'Post',
      status: 'complete',
      mutedInfo: { muted: false, reason: 'user' },
    },
  ];
  const reloadedCalls = [];
  const createdTabUrls = [];

  const bridge = new ChromeExtensionApiBridge({
    listManagedTabs: () => tabs.map((t) => ({ ...t })),
    getHostWindowDescriptor: () => ({
      id: 11,
      focused: true,
      top: 0,
      left: 0,
      width: 1280,
      height: 800,
      incognito: false,
      type: 'normal',
      state: 'normal',
      alwaysOnTop: false,
    }),
    createTab: async (url, active) => {
      createdTabUrls.push({ url, active });
      const created = {
        id: 300 + tabs.length + 1,
        index: tabs.length,
        windowId: 11,
        active,
        highlighted: active,
        selected: active,
        pinned: false,
        audible: false,
        discarded: false,
        autoDiscardable: true,
        incognito: false,
        url,
        title: '',
        status: 'loading',
        mutedInfo: { muted: false, reason: 'user' },
      };
      tabs.push(created);
      return created;
    },
    reloadTab: async (tabId, bypassCache) => {
      reloadedCalls.push({ tabId, bypassCache });
    },
    getExtensionPermissions: (extId) => {
      if (extId === allowedExtId) {
        return {
          permissions: ['cookies', 'tabGroups', 'tabs', 'storage', 'sidePanel'],
          hostPermissions: ['https://*.facebook.com/*'],
        };
      }
      return { permissions: ['tabs'], hostPermissions: [] };
    },
    getSessionForExtension: () => mockBrowserSession,
    isAllowedExtensionUrl: (u) => u.startsWith(`chrome-extension://${allowedExtId}/`),
    isManagedBrowserSession: (s) => s === mockBrowserSession,
    isHeadlessTest: true,
  });

  // Wire main-world installer into a clean sandboxed chrome global (with storage.session absent)
  const eventListeners = new Set();
  const fakeChrome = {
    runtime: { id: allowedExtId },
    storage: {
      local: {
        get: async () => ({ alpha: 1, beta: 2 }),
      },
    },
  };
  const origBroadcast = bridge.broadcastEvent.bind(bridge);
  const broadcastLog = [];
  bridge.broadcastEvent = (eventName, args, targetExtId) => {
    broadcastLog.push({ eventName, args, targetExtId });
    if (!targetExtId || targetExtId === allowedExtId) {
      for (const fn of eventListeners) fn(eventName, args);
    }
    origBroadcast(eventName, args, targetExtId);
  };

  const prevChrome = globalThis.chrome;
  try {
    globalThis.chrome = fakeChrome;
    const ok = installChromeExtensionApiBridgeInMainWorld({
      invoke: (method, params) =>
        bridge.handleCall(method, params, {
          extensionId: allowedExtId,
          session: mockBrowserSession,
        }),
      onEvent: (fn) => eventListeners.add(fn),
    });
    assert.equal(ok, true);

    // 1. chrome.cookies: set -> get -> getAll (subdomain match) -> remove + permission isolation
    await fakeChrome.cookies.set({
      url: 'https://www.facebook.com/',
      name: 'c_user',
      value: '998877',
      domain: '.facebook.com',
      path: '/',
      secure: true,
    });
    // Also inject an unrelated domain cookie directly in session -> MUST be filtered out!
    cookieStore.push({
      name: 'secret_other',
      value: 'do-not-leak',
      domain: 'other-site.org',
      hostOnly: true,
      path: '/',
      secure: true,
      httpOnly: true,
      sameSite: 'lax',
      session: true,
    });

    const single = await fakeChrome.cookies.get({
      url: 'https://www.facebook.com/',
      name: 'c_user',
    });
    assert.equal(single.value, '998877');
    assert.equal(single.storeId, '0');

    const fbCookies = await fakeChrome.cookies.getAll({ domain: 'facebook.com' });
    assert.equal(fbCookies.length, 1);
    assert.equal(fbCookies[0].name, 'c_user');

    // Host permission check blocks cookies for unauthorized domains
    await assert.rejects(
      () => fakeChrome.cookies.get({ url: 'https://other-site.org/', name: 'secret_other' }),
      /No host permissions/i,
    );
    // Extension without "cookies" permission is rejected
    await assert.rejects(
      () =>
        bridge.handleCall(
          'cookies.getAll',
          { domain: 'facebook.com' },
          { extensionId: noCookieExtId, session: mockBrowserSession },
        ),
      /cookies/i,
    );
    // Non-managed session is rejected
    await assert.rejects(
      () =>
        bridge.handleCall(
          'cookies.getAll',
          { domain: 'facebook.com' },
          { extensionId: allowedExtId, session: {} },
        ),
      /isolated Edzet browser sessions/i,
    );

    const removed = await fakeChrome.cookies.remove({
      url: 'https://facebook.com/',
      name: 'c_user',
    });
    assert.equal(removed.name, 'c_user');
    assert.deepEqual(await fakeChrome.cookies.getAll({ domain: 'facebook.com' }), []);

    // 2. chrome.tabGroups + chrome.tabs.group / ungroup + groupId on tabs.query/get
    assert.equal(fakeChrome.tabGroups.TAB_GROUP_ID_NONE, -1);
    const createdGroups = [];
    const removedGroups = [];
    fakeChrome.tabGroups.onCreated.addListener((g) => createdGroups.push(g));
    fakeChrome.tabGroups.onRemoved.addListener((g) => removedGroups.push(g));

    const initialTab = await fakeChrome.tabs.get(301);
    assert.equal(initialTab.groupId, -1);

    const groupId = await fakeChrome.tabs.group({ tabIds: [301] });
    assert.equal(typeof groupId, 'number');
    assert.equal(createdGroups.length, 1);
    await fakeChrome.tabGroups.update(groupId, { title: 'Ingest Dev', color: 'blue', collapsed: true });
    const grp = await fakeChrome.tabGroups.get(groupId);
    assert.equal(grp.title, 'Ingest Dev');
    assert.equal(grp.color, 'blue');
    assert.equal(grp.collapsed, true);

    const queried = await fakeChrome.tabGroups.query({ windowId: 11, title: 'Ingest Dev' });
    assert.equal(queried.length, 1);
    assert.equal(queried[0].id, groupId);

    const tabInGroup = await fakeChrome.tabs.get(301);
    assert.equal(tabInGroup.groupId, groupId);
    const groupedTabs = await fakeChrome.tabs.query({ groupId });
    assert.equal(groupedTabs.length, 1);
    assert.equal(groupedTabs[0].id, 301);

    // Add second tab to existing group, ungroup first, then close second -> auto-prunes group!
    await fakeChrome.tabs.group({ tabIds: [302], groupId });
    await fakeChrome.tabs.ungroup([301]);
    assert.equal((await fakeChrome.tabs.get(301)).groupId, -1);
    assert.equal((await fakeChrome.tabGroups.query({})).length, 1);

    const removedTabIds = [];
    fakeChrome.tabs.onRemoved.addListener((id) => removedTabIds.push(id));
    bridge.handleTabRemoved(302);
    assert.deepEqual(removedTabIds, [302]);
    assert.equal(removedGroups.length, 1);
    assert.equal(removedGroups[0].id, groupId);
    await assert.rejects(() => fakeChrome.tabGroups.get(groupId), /No group with id/i);

    // 3. chrome.tabs.reload (normal + bypassCache)
    await fakeChrome.tabs.reload(301);
    await fakeChrome.tabs.reload(301, { bypassCache: true });
    assert.deepEqual(reloadedCalls, [
      { tabId: 301, bypassCache: false },
      { tabId: 301, bypassCache: true },
    ]);

    // 4. chrome.windows.create (multiple URLs -> creates managed tabs and returns Window)
    const createdWin = await fakeChrome.windows.create({
      url: ['https://example.com/a', 'https://example.com/b'],
      focused: false,
    });
    assert.equal(createdWin.id, 11);
    assert.equal(createdWin.tabs.length, 2);
    assert.equal(createdTabUrls.length, 2);
    assert.equal(createdTabUrls[0].url, 'https://example.com/a');
    assert.equal(createdTabUrls[1].url, 'https://example.com/b');

    // 5. chrome.storage.session fallback + storage.local.getKeys polyfill + storage.onChanged
    const storageChanges = [];
    fakeChrome.storage.onChanged.addListener((changes, area) => {
      storageChanges.push({ changes, area });
    });
    await fakeChrome.storage.session.set({ owner: 'sess-1', count: 3 });
    assert.deepEqual(await fakeChrome.storage.session.get('owner'), { owner: 'sess-1' });
    assert.deepEqual(await fakeChrome.storage.session.get({ owner: 'x', missing: 'fallback' }), {
      owner: 'sess-1',
      missing: 'fallback',
    });
    assert.deepEqual(await fakeChrome.storage.session.getKeys(), ['owner', 'count']);
    assert.ok((await fakeChrome.storage.session.getBytesInUse(null)) > 0);
    await fakeChrome.storage.session.remove('count');
    assert.deepEqual(await fakeChrome.storage.session.get(null), { owner: 'sess-1' });
    await fakeChrome.storage.session.clear();
    assert.deepEqual(await fakeChrome.storage.session.get(null), {});
    assert.equal(storageChanges.length, 3);
    assert.equal(storageChanges[0].area, 'session');

    // storage.local.getKeys polyfill
    assert.deepEqual(await fakeChrome.storage.local.getKeys(), ['alpha', 'beta']);

    // 6. tabs.onAttached via handleTabsReparented
    const attachedEvents = [];
    fakeChrome.tabs.onAttached.addListener((tabId, info) => attachedEvents.push({ tabId, info }));
    bridge.handleTabsReparented(99, [301]);
    assert.deepEqual(attachedEvents, [{ tabId: 301, info: { newWindowId: 99, newPosition: 0 } }]);

    bridge.shutdown();
  } finally {
    if (prevChrome === undefined) {
      delete globalThis.chrome;
    } else {
      globalThis.chrome = prevChrome;
    }
  }
});

// ---------------------------------------------------------------------------
// 7. Browser Session Clipboard Permissions & CDP Focus Handling
// ---------------------------------------------------------------------------

test('persist:edzet-* session grants clipboard permissions to enabled chrome-extension origins, denies disabled/untrusted origins, and scopes webpage clipboard access', async () => {
  const userDataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-ext-clipboard-perm-'));
  const extDir = path.join(userDataDir, 'copy-ext');
  fs.mkdirSync(extDir, { recursive: true });
  fs.writeFileSync(
    path.join(extDir, 'manifest.json'),
    JSON.stringify({
      manifest_version: 3,
      name: 'Copy Helper',
      version: '1.0.0',
      action: { default_popup: 'popup.html' },
      permissions: ['clipboardWrite', 'clipboardRead'],
    }),
  );
  fs.writeFileSync(path.join(extDir, 'popup.html'), '<html><body>Copy</body></html>');

  try {
    const runtimeExtId = 'c'.repeat(32);
    const originPolicy = new OriginPolicy();
    originPolicy.blockOriginUrl('http://127.0.0.1:43210');

    const extMgr = new BrowserExtensionManager({
      userDataDir,
      onAllowedRuntimeIdsChanged: (ids) => originPolicy.setAllowedExtensionIds(ids),
    });

    let permRequestHandler = null;
    let permCheckHandler = null;
    const fakeSession = Object.assign(new EventEmitter(), {
      extensions: {
        loadExtension: async () => ({ id: runtimeExtId }),
        removeExtension: () => {},
      },
      webRequest: {
        onBeforeRequest: () => {},
        onBeforeSendHeaders: () => {},
      },
      setPermissionRequestHandler: (fn) => {
        permRequestHandler = fn;
      },
      setPermissionCheckHandler: (fn) => {
        permCheckHandler = fn;
      },
    });

    const handlers = new Map();
    const fakeBridge = {
      handle: (m, fn) => handlers.set(m, fn),
      notify: () => {},
      isConnected: () => false,
    };

    const mainWin = Object.assign(new EventEmitter(), {
      id: 1,
      isDestroyed: () => false,
      isFocused: () => true,
      getContentSize: () => [1280, 800],
      contentView: { addChildView: () => {}, removeChildView: () => {} },
      webContents: Object.assign(new EventEmitter(), {
        id: 1,
        isDestroyed: () => false,
        isFocused: () => true,
        focus: () => {},
      }),
    });

    const tabMgr = new BrowserTabManager({
      bridge: fakeBridge,
      getMainWindow: () => mainWin,
      originPolicy,
      isHeadlessTest: true,
      extensionManager: extMgr,
      getSessionFromPartition: () => fakeSession,
    });
    tabMgr.registerHandlers();

    const installed = await extMgr.installUnpacked(extDir);
    await tabMgr.ensureDefaultExtensionSession();

    assert.equal(typeof permRequestHandler, 'function', 'setPermissionRequestHandler must be installed');
    assert.equal(typeof permCheckHandler, 'function', 'setPermissionCheckHandler must be installed');

    const askPerm = (permission, requestingUrl) => {
      let decision = null;
      const fakeWc = { isDestroyed: () => false, getURL: () => requestingUrl };
      permRequestHandler(fakeWc, permission, (allowed) => {
        decision = allowed;
      }, { requestingUrl });
      return decision;
    };
    const checkPerm = (permission, origin) => {
      const fakeWc = { isDestroyed: () => false, getURL: () => origin };
      return permCheckHandler(fakeWc, permission, origin, { securityOrigin: origin });
    };

    const enabledExtOrigin = `chrome-extension://${runtimeExtId}`;
    const enabledExtUrl = `${enabledExtOrigin}/popup.html`;
    assert.equal(askPerm('clipboard-sanitized-write', enabledExtUrl), true);
    assert.equal(askPerm('clipboard-read', enabledExtUrl), true);
    assert.equal(checkPerm('clipboard-sanitized-write', enabledExtOrigin), true);
    assert.equal(checkPerm('clipboard-read', enabledExtOrigin), true);
    assert.equal(askPerm('notifications', enabledExtUrl), false);

    // Unknown/uninstalled extension origin is denied
    const unknownExtUrl = `chrome-extension://${'d'.repeat(32)}/popup.html`;
    assert.equal(askPerm('clipboard-sanitized-write', unknownExtUrl), false);
    assert.equal(askPerm('clipboard-read', unknownExtUrl), false);
    assert.equal(checkPerm('clipboard-sanitized-write', `chrome-extension://${'d'.repeat(32)}`), false);

    // Standard https:// webpage can write to clipboard (on user gesture) but cannot silently read clipboard
    assert.equal(askPerm('clipboard-sanitized-write', 'https://www.facebook.com/login'), true);
    assert.equal(checkPerm('clipboard-sanitized-write', 'https://www.facebook.com'), true);
    assert.equal(askPerm('clipboard-read', 'https://www.facebook.com/login'), false);
    assert.equal(checkPerm('clipboard-read', 'https://www.facebook.com'), false);
    assert.equal(askPerm('notifications', 'https://www.facebook.com/login'), false);

    // Blocked internal loopback origin and file:// origin are denied
    assert.equal(askPerm('clipboard-sanitized-write', 'http://127.0.0.1:43210/'), false);
    assert.equal(askPerm('clipboard-sanitized-write', 'file:///etc/passwd'), false);

    // Disabling the extension immediately revokes clipboard permissions for its chrome-extension:// origin
    await extMgr.setEnabled(installed.id, false);
    assert.equal(askPerm('clipboard-sanitized-write', enabledExtUrl), false);
    assert.equal(askPerm('clipboard-read', enabledExtUrl), false);
    assert.equal(checkPerm('clipboard-sanitized-write', enabledExtOrigin), false);
    assert.equal(checkPerm('clipboard-read', enabledExtOrigin), false);

    tabMgr.shutdownAll();
  } finally {
    fs.rmSync(userDataDir, { recursive: true, force: true });
  }
});

test('handleCdpSendCommand enables focus emulation and focuses visible extensionPopupView and webpage tab cleanly during Input.dispatchMouseEvent and Input.dispatchKeyEvent', async () => {
  const userDataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-ext-cdp-focus-'));
  const extDir = path.join(userDataDir, 'side-ext');
  fs.mkdirSync(extDir, { recursive: true });
  fs.writeFileSync(
    path.join(extDir, 'manifest.json'),
    JSON.stringify({
      manifest_version: 3,
      name: 'Focus Ext',
      version: '1.0.0',
      action: { default_popup: 'popup.html' },
    }),
  );
  fs.writeFileSync(path.join(extDir, 'popup.html'), '<html><body>Panel</body></html>');

  try {
    const runtimeExtId = 'e'.repeat(32);
    const originPolicy = new OriginPolicy();
    const extMgr = new BrowserExtensionManager({
      userDataDir,
      onAllowedRuntimeIdsChanged: (ids) => originPolicy.setAllowedExtensionIds(ids),
    });

    const fakeSession = Object.assign(new EventEmitter(), {
      extensions: {
        loadExtension: async () => ({ id: runtimeExtId }),
        removeExtension: () => {},
      },
      webRequest: {
        onBeforeRequest: () => {},
        onBeforeSendHeaders: () => {},
      },
      setPermissionRequestHandler: () => {},
      setPermissionCheckHandler: () => {},
    });

    let activeOwner = null;
    const setActiveOwner = (owner) => {
      const prev = activeOwner;
      activeOwner = owner;
      if (prev && prev !== owner && prev._onBlur) prev._onBlur();
      if (owner && prev !== owner && owner._onFocus) owner._onFocus();
    };

    const hostWc = Object.assign(new EventEmitter(), {
      id: 1,
      isDestroyed: () => false,
      isFocused: () => activeOwner === hostWc,
      focus: () => setActiveOwner(hostWc),
      _onFocus: () => hostWc.emit('focus'),
      _onBlur: () => hostWc.emit('blur'),
    });
    setActiveOwner(hostWc);

    let winFocused = true;
    const mainWin = Object.assign(new EventEmitter(), {
      id: 1,
      isDestroyed: () => false,
      isFocused: () => winFocused,
      getContentSize: () => [1280, 800],
      contentView: { addChildView: () => {}, removeChildView: () => {} },
      webContents: hostWc,
    });

    let nextId = 50;
    const createdViews = [];
    const createWebContentsView = () => {
      const id = nextId++;
      const wcEmitter = new EventEmitter();
      const dbgEmitter = new EventEmitter();
      let destroyed = false;
      let attached = false;
      let url = 'about:blank';
      let focusCalls = 0;
      const cdpLog = [];
      let focusedDuringDispatch = false;

      const wc = Object.assign(wcEmitter, {
        id,
        isDestroyed: () => destroyed,
        isFocused: () => !destroyed && activeOwner === wc,
        focus: () => {
          focusCalls += 1;
          if (!destroyed) setActiveOwner(wc);
        },
        _onFocus: () => wcEmitter.emit('focus'),
        _onBlur: () => wcEmitter.emit('blur'),
        setUserAgent: () => {},
        setZoomFactor: () => {},
        setAudioMuted: () => {},
        loadURL: async (u) => {
          url = u;
        },
        getURL: () => url,
        getTitle: () => 'View',
        isLoading: () => false,
        navigationHistory: {
          canGoBack: () => false,
          canGoForward: () => false,
          goBack: () => {},
          goForward: () => {},
        },
        setWindowOpenHandler: () => {},
        enableDeviceEmulation: () => {},
        disableDeviceEmulation: () => {},
        close: () => {
          destroyed = true;
          wcEmitter.emit('destroyed');
        },
        debugger: Object.assign(dbgEmitter, {
          isAttached: () => attached,
          attach: () => {
            attached = true;
          },
          detach: () => {
            attached = false;
          },
          sendCommand: async (method, params) => {
            if (method === 'Input.dispatchKeyEvent' || method === 'Input.dispatchMouseEvent') {
              focusedDuringDispatch = wc.isFocused();
            }
            cdpLog.push({ method, params, focused: wc.isFocused() });
            return {};
          },
        }),
        stats: () => ({ focusCalls, cdpLog: [...cdpLog], focusedDuringDispatch }),
      });

      const view = {
        webContents: wc,
        setVisible: () => {},
        setBounds: () => {},
      };
      createdViews.push(view);
      return view;
    };

    const handlers = new Map();
    const fakeBridge = {
      handle: (m, fn) => handlers.set(m, fn),
      notify: () => {},
      isConnected: () => false,
    };

    const tabMgr = new BrowserTabManager({
      bridge: fakeBridge,
      getMainWindow: () => mainWin,
      originPolicy,
      isHeadlessTest: false,
      extensionManager: extMgr,
      createWebContentsView,
      getSessionFromPartition: () => fakeSession,
    });
    tabMgr.registerHandlers();

    const installed = await extMgr.installUnpacked(extDir);
    await tabMgr.ensureDefaultExtensionSession();
    extMgr.setAllowAiChat(installed.id, true);

    // Open webpage tab + docked extension popup
    await handlers.get('browser.openTab')({
      tabId: 'tab-login',
      url: 'https://www.facebook.com/login',
      visible: true,
      bounds: { x: 0, y: 40, width: 800, height: 700 },
    });
    const pageWc = createdViews[0].webContents;

    const popupState = await tabMgr.openExtensionPopup(installed.id, undefined, {
      x: 800,
      y: 40,
      width: 380,
      height: 700,
    });
    const popupWc = createdViews[1].webContents;
    assert.equal(popupState.open, true);

    // Return focus to mainWindow (Chat composer) before AI acts
    hostWc.focus();
    assert.equal(hostWc.isFocused(), true);
    assert.equal(popupWc.isFocused(), false);
    const popupFocusBefore = popupWc.stats().focusCalls;

    // 1. Clicking Copy inside extensionPopupView via CDP enables focus emulation + focuses popupWc
    await handlers.get('browser.cdpSendCommand')({
      tabId: popupState.tabId,
      method: 'Input.dispatchMouseEvent',
      params: { type: 'mousePressed', x: 100, y: 300, button: 'left', buttons: 1, clickCount: 1 },
    });
    assert.equal(popupWc.stats().focusCalls, popupFocusBefore + 1);
    assert.equal(popupWc.stats().focusedDuringDispatch, true);
    assert.ok(
      popupWc.stats().cdpLog.some(
        (entry) =>
          entry.method === 'Emulation.setFocusEmulationEnabled' && entry.params?.enabled === true,
      ),
      'expected Emulation.setFocusEmulationEnabled(true) on extensionPopupView',
    );

    // 2. Sending Meta+v paste to webpage tab transiently focuses pageWc during dispatch
    //    and immediately restores Chat focus afterwards without authorizing focus theft!
    hostWc.focus();
    assert.equal(hostWc.isFocused(), true);
    const pageFocusBefore = pageWc.stats().focusCalls;

    await handlers.get('browser.cdpSendCommand')({
      tabId: 'tab-login',
      method: 'Input.dispatchKeyEvent',
      params: { type: 'rawKeyDown', key: 'v', code: 'KeyV', modifiers: 4, commands: ['paste'] },
    });
    assert.equal(pageWc.stats().focusCalls, pageFocusBefore + 1);
    assert.equal(pageWc.stats().focusedDuringDispatch, true, 'pageWc must be focused during paste dispatch');
    assert.equal(hostWc.isFocused(), true, 'Chat host focus must be restored right after CDP paste');
    assert.equal(pageWc.isFocused(), false, 'webpage tab must not remain focused after CDP paste');
    assert.ok(
      pageWc.stats().cdpLog.some(
        (entry) =>
          entry.method === 'Emulation.setFocusEmulationEnabled' && entry.params?.enabled === true,
      ),
      'expected Emulation.setFocusEmulationEnabled(true) on webpage tab',
    );

    // 3. When hostWindow is NOT focused (another OS app active), CDP must NOT call native .focus()
    winFocused = false;
    const popupFocusWhenBlurred = popupWc.stats().focusCalls;
    const pageFocusWhenBlurred = pageWc.stats().focusCalls;
    await handlers.get('browser.cdpSendCommand')({
      tabId: popupState.tabId,
      method: 'Input.dispatchMouseEvent',
      params: { type: 'mousePressed', x: 100, y: 300, button: 'left', buttons: 1, clickCount: 1 },
    });
    await handlers.get('browser.cdpSendCommand')({
      tabId: 'tab-login',
      method: 'Input.dispatchKeyEvent',
      params: { type: 'rawKeyDown', key: 'v', code: 'KeyV', modifiers: 4, commands: ['paste'] },
    });
    assert.equal(popupWc.stats().focusCalls, popupFocusWhenBlurred, 'must not steal OS focus when window is unfocused');
    assert.equal(pageWc.stats().focusCalls, pageFocusWhenBlurred, 'must not steal OS focus when window is unfocused');

    // 4. Detaching CDP cleans up Emulation.setFocusEmulationEnabled(false)
    await handlers.get('browser.cdpDetach')({ tabId: 'tab-login' });
    assert.ok(
      pageWc.stats().cdpLog.some(
        (entry) =>
          entry.method === 'Emulation.setFocusEmulationEnabled' && entry.params?.enabled === false,
      ),
      'expected Emulation.setFocusEmulationEnabled(false) on cdpDetach',
    );

    tabMgr.shutdownAll();
  } finally {
    fs.rmSync(userDataDir, { recursive: true, force: true });
  }
});

// ---------------------------------------------------------------------------
// 8. Issue #173 Optimizations (#1 Permission/Command Cache, #3 Startup Hydration,
//    #4 Pre-Compiled Host Matchers)
// ---------------------------------------------------------------------------

function spyFsCalls() {
  const origReadFileSync = cjsFs.readFileSync;
  const origExistsSync = cjsFs.existsSync;
  const origLstatSync = cjsFs.lstatSync;
  const reads = [];
  const exists = [];
  const lstats = [];

  cjsFs.readFileSync = function (...args) {
    reads.push(String(args[0] ?? ''));
    return origReadFileSync.apply(this, args);
  };
  cjsFs.existsSync = function (...args) {
    exists.push(String(args[0] ?? ''));
    return origExistsSync.apply(this, args);
  };
  cjsFs.lstatSync = function (...args) {
    lstats.push(String(args[0] ?? ''));
    return origLstatSync.apply(this, args);
  };

  return {
    reads,
    exists,
    lstats,
    reset() {
      reads.length = 0;
      exists.length = 0;
      lstats.length = 0;
    },
    restore() {
      cjsFs.readFileSync = origReadFileSync;
      cjsFs.existsSync = origExistsSync;
      cjsFs.lstatSync = origLstatSync;
    },
  };
}

test('Issue #173 #1: extension permissions & commands cache performs 0 fs reads across 100 cookies.onChanged + 100 cookies.getAll checks and invalidates cleanly on reload/toggle/remove', async () => {
  const userDataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-ext-cache-'));
  const extDir = path.join(userDataDir, 'cookie-cache-ext');
  fs.mkdirSync(path.join(extDir, '_locales', 'en'), { recursive: true });

  const writeManifest = (manifestObj) => {
    fs.writeFileSync(path.join(extDir, 'manifest.json'), JSON.stringify(manifestObj, null, 2));
  };

  writeManifest({
    manifest_version: 3,
    name: 'Cookie Cache Ext',
    version: '1.0.0',
    default_locale: 'en',
    permissions: ['cookies'],
    host_permissions: ['https://*.facebook.com/*'],
    commands: {
      toggle_panel: {
        suggested_key: { default: 'Ctrl+Shift+Y', mac: 'Command+Shift+Y' },
        description: '__MSG_toggleDesc__',
      },
    },
  });
  fs.writeFileSync(
    path.join(extDir, '_locales', 'en', 'messages.json'),
    JSON.stringify({ toggleDesc: { message: 'Toggle Cookie Panel' } }),
  );

  try {
    const cookieEmitter = new EventEmitter();
    const sessionCookies = [
      {
        name: 'c_user',
        value: '42',
        domain: '.facebook.com',
        hostOnly: false,
        path: '/',
        secure: true,
        httpOnly: true,
        sameSite: 'lax',
        session: false,
      },
      {
        name: 'other_secret',
        value: 'nope',
        domain: 'unrelated.org',
        hostOnly: true,
        path: '/',
        secure: true,
        httpOnly: true,
        sameSite: 'lax',
        session: true,
      },
    ];
    const baseSession = createFakeExtensionSession('cache-test');
    const mockSession = Object.assign(baseSession, {
      cookies: Object.assign(cookieEmitter, {
        get: async () => sessionCookies,
        set: async () => {},
        remove: async () => {},
      }),
    });

    const mgr = new BrowserExtensionManager({ userDataDir });
    await mgr.attachSession('persist:edzet-default', mockSession);
    const installed = await mgr.installUnpacked(extDir);

    const bridge = new ChromeExtensionApiBridge({
      listManagedTabs: () => [],
      getHostWindowDescriptor: () => ({
        id: 1,
        focused: true,
        top: 0,
        left: 0,
        width: 1280,
        height: 800,
        incognito: false,
        type: 'normal',
        state: 'normal',
        alwaysOnTop: false,
      }),
      getExtensionCommands: (runtimeId) => mgr.getExtensionCommands(runtimeId),
      getExtensionPermissions: (runtimeId) => mgr.getExtensionPermissions(runtimeId),
      getSessionForExtension: () => mockSession,
      isAllowedExtensionUrl: (u) => u.startsWith(`chrome-extension://${installed.runtimeId}/`),
      isManagedBrowserSession: (s) => s === mockSession,
      isHeadlessTest: true,
    });
    bridge.attachSession(mockSession);

    const deliveredEvents = [];
    const fakeExtWc = Object.assign(new EventEmitter(), {
      id: 777,
      isDestroyed: () => false,
      getURL: () => `chrome-extension://${installed.runtimeId}/popup.html`,
      send: (_channel, eventName, args) => {
        deliveredEvents.push({ eventName, args });
      },
    });
    bridge.trackExtensionWebContents(fakeExtWc);

    // Hot path: 100 cookies.onChanged + 100 cookies.getAll + 20 commands.getAll -> ZERO fs syscalls!
    const fsSpy = spyFsCalls();
    try {
      for (let i = 0; i < 100; i++) {
        cookieEmitter.emit(
          'changed',
          {},
          {
            name: `fb_${i}`,
            value: String(i),
            domain: i % 2 === 0 ? '.facebook.com' : 'blocked.example.org',
            hostOnly: false,
            path: '/',
            secure: true,
            httpOnly: false,
            sameSite: 'lax',
            session: true,
          },
          'explicit',
          false,
        );
      }

      for (let i = 0; i < 100; i++) {
        const cookies = await bridge.handleCall(
          'cookies.getAll',
          {},
          { extensionId: installed.runtimeId, session: mockSession },
        );
        assert.equal(cookies.length, 1);
        assert.equal(cookies[0].name, 'c_user');
      }

      for (let i = 0; i < 20; i++) {
        const cmds = await bridge.handleCall(
          'commands.getAll',
          {},
          { extensionId: installed.runtimeId, session: mockSession },
        );
        assert.equal(cmds.length, 1);
        assert.equal(cmds[0].description, 'Toggle Cookie Panel');
      }

      assert.equal(fsSpy.reads.length, 0, `expected 0 fs.readFileSync calls on hot path, got: ${fsSpy.reads.join(', ')}`);
      assert.equal(fsSpy.exists.length, 0, `expected 0 fs.existsSync calls on hot path, got: ${fsSpy.exists.join(', ')}`);
      assert.equal(deliveredEvents.length, 50, 'only the 50 matching facebook.com cookie events must be delivered');
    } finally {
      fsSpy.restore();
    }

    // Fresh startup + attachSession warms cache once; subsequent 100 checks still do 0 fs reads!
    const mgrRestart = new BrowserExtensionManager({ userDataDir });
    const mockSession2 = Object.assign(createFakeExtensionSession('cache-test'), {
      cookies: Object.assign(new EventEmitter(), {
        get: async () => sessionCookies,
      }),
    });
    await mgrRestart.attachSession('persist:edzet-default', mockSession2);
    const restartedRec = mgrRestart.getExtension(installed.id);
    const restartSpy = spyFsCalls();
    try {
      for (let i = 0; i < 100; i++) {
        const perms = mgrRestart.getExtensionPermissions(restartedRec.runtimeId);
        assert.equal(perms.permissionSet.has('cookies'), true);
        assert.equal(perms.compiledHostMatcher.matchers.length, 1);
        const cmds = mgrRestart.getExtensionCommands(restartedRec.runtimeId);
        assert.equal(cmds[0].description, 'Toggle Cookie Panel');
      }
      assert.equal(restartSpy.reads.length, 0, 'expected 0 fs.readFileSync calls after startup attachSession');
      assert.equal(restartSpy.exists.length, 0, 'expected 0 fs.existsSync calls after startup attachSession');
    } finally {
      restartSpy.restore();
    }

    // Cache invalidation on reinstall/reload (installUnpacked with modified manifest)
    writeManifest({
      manifest_version: 3,
      name: 'Cookie Cache Ext',
      version: '1.1.0',
      default_locale: 'en',
      permissions: ['cookies'],
      host_permissions: ['https://example.com/*'],
      commands: {
        quick_sync: {
          suggested_key: { default: 'Ctrl+Shift+S' },
          description: 'Quick Sync',
        },
      },
    });
    const reloaded = await mgr.installUnpacked(extDir);
    const reloadedPerms = mgr.getExtensionPermissions(reloaded.runtimeId);
    assert.deepEqual(Array.from(reloadedPerms.hostPermissions), ['https://example.com/*']);
    const reloadedCmds = mgr.getExtensionCommands(reloaded.runtimeId);
    assert.equal(reloadedCmds.length, 1);
    assert.equal(reloadedCmds[0].name, 'quick_sync');
    assert.equal(reloadedCmds[0].description, 'Quick Sync');

    // Cache invalidation on disable -> edit manifest -> re-enable
    await mgr.setEnabled(installed.id, false);
    writeManifest({
      manifest_version: 3,
      name: 'Cookie Cache Ext',
      version: '1.1.0',
      permissions: [],
      host_permissions: ['https://example.com/*'],
    });
    await mgr.setEnabled(installed.id, true);
    const reEnabledPerms = mgr.getExtensionPermissions(installed.runtimeId);
    assert.equal(reEnabledPerms.permissionSet.has('cookies'), false);
    await assert.rejects(
      () =>
        bridge.handleCall(
          'cookies.getAll',
          {},
          { extensionId: installed.runtimeId, session: mockSession },
        ),
      /cookies/i,
    );

    // Cache invalidation on removeExtension -> 0 fs reads and empty permissions
    await mgr.removeExtension(installed.id);
    const removeSpy = spyFsCalls();
    try {
      const afterRemove = mgr.getExtensionPermissions(installed.runtimeId);
      assert.equal(afterRemove.permissions.length, 0);
      assert.equal(afterRemove.hostPermissions.length, 0);
      assert.equal(removeSpy.reads.length, 0);
      assert.equal(removeSpy.exists.length, 0);
    } finally {
      removeSpy.restore();
    }

    bridge.shutdown();
  } finally {
    fs.rmSync(userDataDir, { recursive: true, force: true });
  }
});

test('Issue #173 #3: startup loading of already-hydrated extension without side_panel performs 0 manifest/locale/icon reads and migrates legacy registry once', async () => {
  const userDataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-ext-hydrate-'));
  const extDir = path.join(userDataDir, 'no-sidepanel-ext');
  fs.mkdirSync(path.join(extDir, '_locales', 'en'), { recursive: true });
  fs.writeFileSync(path.join(extDir, 'icon48.png'), TINY_PNG);
  fs.writeFileSync(
    path.join(extDir, '_locales', 'en', 'messages.json'),
    JSON.stringify({ extName: { message: 'No SidePanel Ext' } }),
  );
  fs.writeFileSync(
    path.join(extDir, 'manifest.json'),
    JSON.stringify({
      manifest_version: 3,
      name: '__MSG_extName__',
      version: '1.0.0',
      default_locale: 'en',
      icons: { 48: 'icon48.png' },
      action: { default_popup: 'popup.html' },
    }),
  );
  fs.writeFileSync(path.join(extDir, 'popup.html'), '<h1>Popup</h1>');

  try {
    const mgr1 = new BrowserExtensionManager({ userDataDir });
    const installed = await mgr1.installUnpacked(extDir);
    assert.equal(installed.sidePanelPath, undefined);
    assert.equal(installed.sidePanelHydrated, true);

    // 1. Fresh startup on already-hydrated extension -> 0 manifest.json, locale, or icon reads!
    const startupSpy = spyFsCalls();
    try {
      const mgr2 = new BrowserExtensionManager({ userDataDir });
      const loaded = mgr2.getExtension(installed.id);
      assert.ok(loaded);
      assert.equal(loaded.sidePanelPath, undefined);
      assert.equal(loaded.sidePanelHydrated, true);

      const nonRegistryReads = startupSpy.reads.filter((p) => !p.endsWith('registry.json'));
      const nonRegistryExists = startupSpy.exists.filter((p) => !p.endsWith('registry.json'));
      assert.equal(
        startupSpy.reads.filter((p) => p.endsWith('registry.json')).length,
        1,
        'positive control: spy must observe the single registry.json read',
      );
      assert.deepEqual(nonRegistryReads, [], `unexpected startup reads: ${nonRegistryReads.join(', ')}`);
      assert.deepEqual(nonRegistryExists, [], `unexpected startup exists checks: ${nonRegistryExists.join(', ')}`);
      assert.deepEqual(startupSpy.lstats, [], `unexpected startup icon lstat calls: ${startupSpy.lstats.join(', ')}`);
    } finally {
      startupSpy.restore();
    }

    // 2. Legacy registry.json (without sidePanelHydrated) migrates once without reading icons/locales,
    //    and subsequent startup performs 0 manifest/icon reads!
    const regRaw = JSON.parse(fs.readFileSync(mgr1.getRegistryPath(), 'utf8'));
    delete regRaw.extensions[0].sidePanelHydrated;
    delete regRaw.extensions[0].sidePanelPath;
    fs.writeFileSync(mgr1.getRegistryPath(), JSON.stringify(regRaw));

    const legacyLaunch1Spy = spyFsCalls();
    try {
      const mgrLegacy1 = new BrowserExtensionManager({ userDataDir });
      assert.equal(mgrLegacy1.getExtension(installed.id)?.sidePanelHydrated, true);
      assert.equal(
        legacyLaunch1Spy.reads.filter((p) => p.endsWith('manifest.json')).length,
        1,
        'positive control: legacy migration reads manifest.json once',
      );
      assert.equal(
        legacyLaunch1Spy.reads.filter((p) => p.endsWith('icon48.png')).length,
        0,
        'legacy hydration must NOT base64-read icons',
      );
      assert.equal(
        legacyLaunch1Spy.reads.filter((p) => p.endsWith('messages.json')).length,
        0,
        'legacy hydration must NOT read locale messages',
      );
      assert.equal(
        legacyLaunch1Spy.lstats.length,
        0,
        'legacy hydration must NOT lstat icons',
      );
    } finally {
      legacyLaunch1Spy.restore();
    }

    const legacyLaunch2Spy = spyFsCalls();
    try {
      const mgrLegacy2 = new BrowserExtensionManager({ userDataDir });
      assert.equal(mgrLegacy2.getExtension(installed.id)?.sidePanelHydrated, true);
      const nonRegistryReads = legacyLaunch2Spy.reads.filter((p) => !p.endsWith('registry.json'));
      assert.deepEqual(nonRegistryReads, [], 'second launch after legacy migration must do 0 manifest reads');
    } finally {
      legacyLaunch2Spy.restore();
    }

    // 3. Reinstalling/upgrading to a version that adds side_panel refreshes sidePanelPath cleanly
    fs.writeFileSync(path.join(extDir, 'panel.html'), '<h1>Panel</h1>');
    fs.writeFileSync(
      path.join(extDir, 'manifest.json'),
      JSON.stringify({
        manifest_version: 3,
        name: '__MSG_extName__',
        version: '2.0.0',
        default_locale: 'en',
        icons: { 48: 'icon48.png' },
        side_panel: { default_path: 'panel.html' },
      }),
    );
    const upgraded = await mgr1.installUnpacked(extDir);
    assert.equal(upgraded.version, '2.0.0');
    assert.equal(upgraded.sidePanelPath, 'panel.html');

    const postUpgradeSpy = spyFsCalls();
    try {
      const mgr3 = new BrowserExtensionManager({ userDataDir });
      assert.equal(mgr3.getExtension(installed.id)?.sidePanelPath, 'panel.html');
      const nonRegistryReads = postUpgradeSpy.reads.filter((p) => !p.endsWith('registry.json'));
      assert.deepEqual(nonRegistryReads, [], 'upgraded extension with sidePanelPath must do 0 manifest reads at startup');
    } finally {
      postUpgradeSpy.restore();
    }
  } finally {
    fs.rmSync(userDataDir, { recursive: true, force: true });
  }
});

test('Issue #173 #4: pre-compiled host matchers preserve exact Chrome MV3 cookie security semantics with 0 per-cookie URL/RegExp allocations', async () => {
  // 1. <all_urls> and *://*/* O(1) fast path
  const allUrls = compileHostPermissions(['<all_urls>']);
  assert.equal(allUrls.hasAllUrls, true);
  assert.equal(allUrls.hasLiteralAllUrls, true);
  assert.equal(cookieMatchesCompiledHostPermissions('.facebook.com', '/', true, allUrls), true);
  assert.equal(cookieMatchesCompiledHostPermissions('example.com', '/a', false, allUrls), true);
  assert.equal(cookieMatchesCompiledHostPermissions('', '/', false, allUrls), false);
  assert.equal(urlMatchesCompiledHostPermissions('https://example.com/a', allUrls), true);
  assert.equal(urlMatchesCompiledHostPermissions('file:///tmp/test.html', allUrls), true);

  const starAll = compileHostPermissions(['*://*/*']);
  assert.equal(starAll.hasAllUrls, true);
  assert.equal(starAll.hasLiteralAllUrls, false);
  assert.equal(cookieMatchesCompiledHostPermissions('.facebook.com', '/', true, starAll), true);
  assert.equal(cookieMatchesCompiledHostPermissions('example.com', '/', false, starAll), true);
  assert.equal(urlMatchesCompiledHostPermissions('http://example.com/', starAll), true);
  assert.equal(urlMatchesCompiledHostPermissions('https://example.com/', starAll), true);
  assert.equal(urlMatchesCompiledHostPermissions('file:///tmp/test.html', starAll), false);

  // 2. Subdomain wildcard https://*.facebook.com/*
  const fbWildcard = compileHostPermissions(['https://*.facebook.com/*']);
  assert.equal(fbWildcard.hasAllUrls, false);
  assert.equal(cookieMatchesCompiledHostPermissions('facebook.com', '/', true, fbWildcard), true);
  assert.equal(cookieMatchesCompiledHostPermissions('.facebook.com', '/', true, fbWildcard), true);
  assert.equal(cookieMatchesCompiledHostPermissions('www.facebook.com', '/login', true, fbWildcard), true);
  assert.equal(cookieMatchesCompiledHostPermissions('.m.facebook.com', '/a/b', false, fbWildcard), true);
  assert.equal(cookieMatchesCompiledHostPermissions('evilfacebook.com', '/', true, fbWildcard), false);
  assert.equal(cookieMatchesCompiledHostPermissions('facebook.com.evil.org', '/', true, fbWildcard), false);
  assert.equal(urlMatchesCompiledHostPermissions('https://www.facebook.com/login', fbWildcard), true);
  assert.equal(urlMatchesCompiledHostPermissions('http://www.facebook.com/login', fbWildcard), false);

  // 3. Exact host https://example.com/* (must NOT match subdomains)
  const exactHttps = compileHostPermissions(['https://example.com/*']);
  assert.equal(cookieMatchesCompiledHostPermissions('example.com', '/', true, exactHttps), true);
  assert.equal(cookieMatchesCompiledHostPermissions('.example.com', '/', false, exactHttps), true);
  assert.equal(cookieMatchesCompiledHostPermissions('sub.example.com', '/', true, exactHttps), false);
  assert.equal(cookieMatchesCompiledHostPermissions('.sub.example.com', '/', false, exactHttps), false);

  // 4. HTTP-only host permission http://example.com/* MUST deny secure: true cookies!
  const httpOnly = compileHostPermissions(['http://example.com/*']);
  assert.equal(cookieMatchesCompiledHostPermissions('example.com', '/', false, httpOnly), true);
  assert.equal(cookieMatchesCompiledHostPermissions('.example.com', '/path', false, httpOnly), true);
  assert.equal(cookieMatchesCompiledHostPermissions('example.com', '/', true, httpOnly), false);
  assert.equal(cookieMatchesCompiledHostPermissions('.example.com', '/', true, httpOnly), false);
  assert.equal(cookieMatchesCompiledHostPermissions('sub.example.com', '/', false, httpOnly), false);

  // 5. Path prefix, exact path, and mid-wildcard compiled regex
  const pathScoped = compileHostPermissions([
    'https://app.example.com/v1/*',
    'https://exact.example.com/only',
    'https://mid.example.com/u/*/prefs',
  ]);
  assert.equal(cookieMatchesCompiledHostPermissions('app.example.com', '/v1/token', true, pathScoped), true);
  assert.equal(cookieMatchesCompiledHostPermissions('app.example.com', '/v2/token', true, pathScoped), false);
  assert.equal(cookieMatchesCompiledHostPermissions('exact.example.com', '/only', true, pathScoped), true);
  assert.equal(cookieMatchesCompiledHostPermissions('exact.example.com', '/only/more', true, pathScoped), false);
  assert.equal(cookieMatchesCompiledHostPermissions('mid.example.com', '/u/42/prefs', true, pathScoped), true);
  assert.equal(cookieMatchesCompiledHostPermissions('mid.example.com', '/u/42/other', true, pathScoped), false);

  // 6. End-to-end cookies.getAll + cookies.onChanged: 0 new URL() & 0 new RegExp() allocations
  //    plus strict HTTP-vs-HTTPS secure gating and missing "cookies" permission gating.
  const fbExtId = 'a'.repeat(32);
  const httpOnlyExtId = 'b'.repeat(32);
  const noCookieExtId = 'c'.repeat(32);

  const permsByExt = new Map([
    [
      fbExtId,
      {
        permissions: ['cookies'],
        hostPermissions: ['https://*.facebook.com/*'],
        permissionSet: new Set(['cookies']),
        compiledHostMatcher: compileHostPermissions(['https://*.facebook.com/*']),
      },
    ],
    [
      httpOnlyExtId,
      {
        permissions: ['cookies'],
        hostPermissions: ['http://example.com/*'],
        permissionSet: new Set(['cookies']),
        compiledHostMatcher: compileHostPermissions(['http://example.com/*']),
      },
    ],
    [
      noCookieExtId,
      {
        permissions: [],
        hostPermissions: ['<all_urls>'],
        permissionSet: new Set(),
        compiledHostMatcher: compileHostPermissions(['<all_urls>']),
      },
    ],
  ]);

  const bulkCookies = [];
  for (let i = 0; i < 1000; i++) {
    const mod = i % 5;
    bulkCookies.push({
      name: `k_${i}`,
      value: `v_${i}`,
      domain:
        mod === 0
          ? '.facebook.com'
          : mod === 1
            ? 'www.facebook.com'
            : mod === 2
              ? 'example.com'
              : mod === 3
                ? 'example.com'
                : 'other.org',
      hostOnly: mod >= 2,
      path: '/',
      secure: mod !== 2, // mod 2 is http non-secure on example.com; mod 3 is https secure on example.com
      httpOnly: false,
      sameSite: 'lax',
      session: true,
    });
  }

  const cookieEmitter = new EventEmitter();
  const mockSession = {
    cookies: Object.assign(cookieEmitter, {
      get: async () => bulkCookies,
      set: async () => {},
      remove: async () => {},
    }),
  };

  const bridge = new ChromeExtensionApiBridge({
    listManagedTabs: () => [],
    getHostWindowDescriptor: () => ({
      id: 1,
      focused: true,
      top: 0,
      left: 0,
      width: 1280,
      height: 800,
      incognito: false,
      type: 'normal',
      state: 'normal',
      alwaysOnTop: false,
    }),
    getExtensionPermissions: (id) =>
      permsByExt.get(id) ?? { permissions: [], hostPermissions: [] },
    getSessionForExtension: () => mockSession,
    isAllowedExtensionUrl: () => true,
    isManagedBrowserSession: (s) => s === mockSession,
    isHeadlessTest: true,
  });
  bridge.attachSession(mockSession);

  const receivedByExt = new Map([
    [fbExtId, []],
    [httpOnlyExtId, []],
    [noCookieExtId, []],
  ]);
  for (const extId of [fbExtId, httpOnlyExtId, noCookieExtId]) {
    bridge.trackExtensionWebContents(
      Object.assign(new EventEmitter(), {
        id: extId.charCodeAt(0),
        isDestroyed: () => false,
        getURL: () => `chrome-extension://${extId}/popup.html`,
        send: (_ch, ev, args) => {
          if (ev === 'cookies.onChanged') receivedByExt.get(extId).push(args[0]);
        },
      }),
    );
  }

  // Missing "cookies" permission MUST fail even with <all_urls>
  await assert.rejects(
    () =>
      bridge.handleCall(
        'cookies.getAll',
        {},
        { extensionId: noCookieExtId, session: mockSession },
      ),
    /cookies/i,
  );

  // Spy on URL and RegExp constructors across 1,000-cookie getAll + 100 onChanged events
  const OrigURL = globalThis.URL;
  const OrigRegExp = globalThis.RegExp;
  let urlAllocations = 0;
  let regExpAllocations = 0;

  globalThis.URL = new Proxy(OrigURL, {
    construct(target, args, newTarget) {
      urlAllocations += 1;
      return Reflect.construct(target, args, newTarget);
    },
  });
  globalThis.RegExp = new Proxy(OrigRegExp, {
    construct(target, args, newTarget) {
      regExpAllocations += 1;
      return Reflect.construct(target, args, newTarget);
    },
    apply(target, thisArg, args) {
      regExpAllocations += 1;
      return Reflect.apply(target, thisArg, args);
    },
  });

  try {
    const fbResult = await bridge.handleCall(
      'cookies.getAll',
      {},
      { extensionId: fbExtId, session: mockSession },
    );
    assert.equal(fbResult.length, 400, 'facebook wildcard must match all 400 .facebook.com & www.facebook.com cookies');

    const httpResult = await bridge.handleCall(
      'cookies.getAll',
      {},
      { extensionId: httpOnlyExtId, session: mockSession },
    );
    assert.equal(httpResult.length, 200, 'http://example.com/* must match ONLY the 200 non-secure example.com cookies (denying the 200 secure cookies)');
    assert.ok(httpResult.every((c) => c.secure === false));

    for (let i = 0; i < 100; i++) {
      cookieEmitter.emit(
        'changed',
        {},
        {
          name: `ev_${i}`,
          value: 'x',
          domain: 'example.com',
          hostOnly: true,
          path: '/',
          secure: i % 2 === 0, // 50 secure, 50 non-secure
          httpOnly: false,
          sameSite: 'lax',
          session: true,
        },
        'explicit',
        false,
      );
    }

    assert.equal(urlAllocations, 0, `expected 0 new URL() allocations during cookies.getAll & cookies.onChanged, got ${urlAllocations}`);
    assert.equal(regExpAllocations, 0, `expected 0 new RegExp() allocations during cookies.getAll & cookies.onChanged, got ${regExpAllocations}`);
  } finally {
    globalThis.URL = OrigURL;
    globalThis.RegExp = OrigRegExp;
    bridge.shutdown();
  }

  assert.equal(receivedByExt.get(httpOnlyExtId).length, 50, 'http-only extension receives only non-secure cookie change events');
  assert.equal(receivedByExt.get(fbExtId).length, 0, 'facebook extension receives 0 example.com events');
  assert.equal(receivedByExt.get(noCookieExtId).length, 0, 'extension without cookies permission receives 0 events even with <all_urls>');

  // 7. Micro-benchmark sanity check: 100,000 pre-compiled checks finish in well under 250ms
  const multiCompiled = compileHostPermissions([
    'https://*.facebook.com/*',
    'https://example.com/api/*',
    'http://localhost/*',
    'https://mid.example.org/u/*/prefs',
  ]);
  const t0 = performance.now();
  let matched = 0;
  for (let i = 0; i < 100_000; i++) {
    if (cookieMatchesCompiledHostPermissions('www.facebook.com', '/feed', true, multiCompiled)) {
      matched += 1;
    }
  }
  const elapsedMs = performance.now() - t0;
  assert.equal(matched, 100_000);
  assert.ok(elapsedMs < 250, `expected 100,000 compiled host checks to complete in <250ms, took ${elapsedMs.toFixed(2)}ms`);
});
