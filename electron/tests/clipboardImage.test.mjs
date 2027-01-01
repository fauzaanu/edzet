import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const require = createRequire(import.meta.url);
const {
  MAX_CLIPBOARD_IMAGE_DATA_URL_BYTES,
  writeImageToClipboard,
} = require('../dist/main.js');

const ELECTRON_DIR = path.resolve(path.dirname(fileURLToPath(new URL(import.meta.url))), '..');

// Minimal 1x1 transparent PNG and valid JPEG prefix payloads for pure helper testing.
const VALID_PNG_DATA_URL =
  'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=';
const VALID_JPEG_DATA_URL = 'data:image/jpeg;base64,/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAA==';

test('writeImageToClipboard accepts valid PNG and JPEG data URLs and writes to clipboard', async () => {
  const createdUrls = [];
  const writtenImages = [];
  const deps = {
    createFromDataURL: (url) => {
      createdUrls.push(url);
      return {
        url,
        isEmpty: () => false,
      };
    },
    writeImage: async (img) => {
      writtenImages.push(img);
    },
  };

  assert.deepEqual(await writeImageToClipboard(VALID_PNG_DATA_URL, deps), { ok: true });
  assert.deepEqual(await writeImageToClipboard(VALID_JPEG_DATA_URL, deps), { ok: true });
  assert.deepEqual(
    await writeImageToClipboard('DATA:IMAGE/PNG;BASE64,iVBORw0KGgo=', deps),
    { ok: true },
  );

  assert.equal(createdUrls.length, 3);
  assert.equal(writtenImages.length, 3);
  assert.equal(writtenImages[0].url, VALID_PNG_DATA_URL);
  assert.equal(writtenImages[1].url, VALID_JPEG_DATA_URL);
});

test('writeImageToClipboard cleanly rejects invalid inputs without throwing', async () => {
  let createCalls = 0;
  let writeCalls = 0;
  const deps = {
    createFromDataURL: () => {
      createCalls += 1;
      return { isEmpty: () => false };
    },
    writeImage: () => {
      writeCalls += 1;
    },
  };

  const invalidCases = [
    null,
    undefined,
    42,
    {},
    '',
    'not-a-data-url',
    'https://edzet.com/image.png',
    'data:image/svg+xml;base64,PHN2Zz48L3N2Zz4=',
    'data:image/webp;base64,UklGRh4AAABXRUJQVlA4',
    'data:text/plain;base64,SGVsbG8=',
    'data:image/png;base64,',
    'data:image/jpeg;base64,',
  ];

  for (const input of invalidCases) {
    const res = await writeImageToClipboard(input, deps);
    assert.equal(res.ok, false, `expected ok=false for ${String(input)}`);
    assert.equal(typeof res.error, 'string');
    assert.ok(res.error.length > 0);
  }
  assert.equal(createCalls, 0);
  assert.equal(writeCalls, 0);
});

test('writeImageToClipboard enforces the 32 MiB data URL size bound', async () => {
  assert.equal(MAX_CLIPBOARD_IMAGE_DATA_URL_BYTES, 32 * 1024 * 1024);

  let createCalls = 0;
  const deps = {
    createFromDataURL: () => {
      createCalls += 1;
      return { isEmpty: () => false };
    },
    writeImage: () => {},
  };

  const prefix = 'data:image/png;base64,';
  const oversized = prefix + 'A'.repeat(MAX_CLIPBOARD_IMAGE_DATA_URL_BYTES - prefix.length + 1);
  const res = await writeImageToClipboard(oversized, deps);
  assert.equal(res.ok, false);
  assert.match(res.error, /32 MiB/i);
  assert.equal(createCalls, 0);
});

test('writeImageToClipboard rejects empty nativeImage and catches sync/async native errors', async () => {
  let writeCalls = 0;
  const emptyRes = await writeImageToClipboard(VALID_PNG_DATA_URL, {
    createFromDataURL: () => ({ isEmpty: () => true }),
    writeImage: () => {
      writeCalls += 1;
    },
  });
  assert.equal(emptyRes.ok, false);
  assert.match(emptyRes.error, /empty|invalid/i);
  assert.equal(writeCalls, 0);

  const throwRes = await writeImageToClipboard(VALID_PNG_DATA_URL, {
    createFromDataURL: () => {
      throw new Error('native decode failed');
    },
    writeImage: () => {
      writeCalls += 1;
    },
  });
  assert.deepEqual(throwRes, { ok: false, error: 'native decode failed' });
  assert.equal(writeCalls, 0);

  const asyncErrRes = await writeImageToClipboard(VALID_PNG_DATA_URL, {
    createFromDataURL: () => ({ isEmpty: () => false }),
    writeImage: async () => {
      throw new Error('clipboard write denied');
    },
  });
  assert.deepEqual(asyncErrRes, { ok: false, error: 'clipboard write denied' });
});

test('main.ts registers edzet:clipboard-write-image behind sender guard and preload.ts exposes writeClipboardImage', () => {
  const mainSource = fs.readFileSync(path.join(ELECTRON_DIR, 'src', 'main.ts'), 'utf8');
  const preloadSource = fs.readFileSync(path.join(ELECTRON_DIR, 'src', 'preload.ts'), 'utf8');

  assert.match(
    mainSource,
    /ipcMain\.handle\('edzet:clipboard-write-image',\s*async\s*\(event,\s*dataUrl:\s*unknown\)\s*=>\s*\{\s*assertAuthorizedWindowSender\(event\);/,
  );
  assert.match(mainSource, /nativeImage\.createFromDataURL/);
  assert.match(mainSource, /clipboard\.write\(/);
  assert.match(preloadSource, /writeClipboardImage:\s*\(dataUrl:\s*string\):\s*Promise<ClipboardWriteImageResult>\s*=>\s*\n?\s*ipcRenderer\.invoke\('edzet:clipboard-write-image',\s*dataUrl\)/);
});
