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
  matchesChromeUrlPattern,
} = require('../dist/extensionApiBridge.js');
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
