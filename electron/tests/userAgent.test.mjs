import assert from 'node:assert/strict';
import test from 'node:test';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const {
  DEFAULT_CHROMIUM_MAJOR,
  buildAcceptLanguages,
  buildCleanBrowserUserAgent,
  buildMobileBrowserUserAgent,
  extractChromiumMajorVersion,
  sanitizeRequestHeadersForBrowserTab,
  sanitizeSecChUaHeader,
} = require('../dist/userAgent.js');

test('extractChromiumMajorVersion parses major version and falls back cleanly', () => {
  assert.equal(extractChromiumMajorVersion('156.0.8078.159'), '156');
  assert.equal(extractChromiumMajorVersion('144.0.7559.97'), '144');
  assert.equal(extractChromiumMajorVersion('  148  '), '148');
  assert.equal(extractChromiumMajorVersion(''), DEFAULT_CHROMIUM_MAJOR);
  assert.equal(extractChromiumMajorVersion(undefined), DEFAULT_CHROMIUM_MAJOR);
  assert.equal(extractChromiumMajorVersion('not-a-version'), DEFAULT_CHROMIUM_MAJOR);
  assert.equal(extractChromiumMajorVersion('0.0.0.0'), DEFAULT_CHROMIUM_MAJOR);
});

test('buildCleanBrowserUserAgent builds standard Chromium UAs across macOS, Windows, and Linux with zero Electron/Edzet tokens', () => {
  const macUa = buildCleanBrowserUserAgent('156.0.8078.159', 'darwin', 'arm64');
  assert.equal(
    macUa,
    'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/156.0.0.0 Safari/537.36',
  );

  const winUa = buildCleanBrowserUserAgent('156.0.8078.159', 'win32', 'x64');
  assert.equal(
    winUa,
    'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/156.0.0.0 Safari/537.36',
  );

  const linuxArmUa = buildCleanBrowserUserAgent('156.0.8078.159', 'linux', 'arm64');
  assert.equal(
    linuxArmUa,
    'Mozilla/5.0 (X11; Linux aarch64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/156.0.0.0 Safari/537.36',
  );

  const linuxAarch64Ua = buildCleanBrowserUserAgent('144.0.7559.97', 'linux', 'aarch64');
  assert.equal(
    linuxAarch64Ua,
    'Mozilla/5.0 (X11; Linux aarch64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/144.0.0.0 Safari/537.36',
  );

  const linuxX64Ua = buildCleanBrowserUserAgent('156.0.8078.159', 'linux', 'x64');
  assert.equal(
    linuxX64Ua,
    'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/156.0.0.0 Safari/537.36',
  );

  const mobileUa = buildMobileBrowserUserAgent('156.0.8078.159');
  assert.equal(
    mobileUa,
    'Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/156.0.0.0 Mobile Safari/537.36',
  );

  for (const ua of [macUa, winUa, linuxArmUa, linuxAarch64Ua, linuxX64Ua, mobileUa]) {
    assert.doesNotMatch(ua, /electron/i);
    assert.doesNotMatch(ua, /edzet/i);
    assert.match(ua, /Chrome\/\d+\.0\.0\.0 /);
  }
});

test('buildAcceptLanguages normalizes locales cleanly', () => {
  assert.equal(buildAcceptLanguages('en-US'), 'en-US,en');
  assert.equal(buildAcceptLanguages('en_US'), 'en-US,en');
  assert.equal(buildAcceptLanguages('en'), 'en-US,en');
  assert.equal(buildAcceptLanguages('dv-MV'), 'dv-MV,dv');
  assert.equal(buildAcceptLanguages('fr'), 'fr');
  assert.equal(buildAcceptLanguages(''), 'en-US,en');
  assert.equal(buildAcceptLanguages(undefined), 'en-US,en');
});

test('sanitizeSecChUaHeader and sanitizeRequestHeadersForBrowserTab strip Electron/Edzet brands without clobbering clean headers', () => {
  assert.equal(
    sanitizeSecChUaHeader('"Chromium";v="156", "Not;A=Brand";v="24", "Electron";v="45"', '156.0.8078.159'),
    '"Chromium";v="156", "Not;A=Brand";v="24"',
  );

  assert.equal(
    sanitizeSecChUaHeader('"Edzet Electron";v="0.6.1", "Electron";v="45"', '156.0.8078.159'),
    '"Chromium";v="156", "Not:A-Brand";v="24"',
  );

  assert.equal(
    sanitizeSecChUaHeader('"Electron";v="45.8.2"', '156.0.8078.159', true),
    '"Chromium";v="156.0.8078.159", "Not:A-Brand";v="24.0.0.0"',
  );

  const cleanUa = buildCleanBrowserUserAgent('156.0.8078.159', 'darwin', 'arm64');
  const mobileUa = buildMobileBrowserUserAgent('156.0.8078.159');

  // Clean headers (including custom mobile UA) remain untouched
  const cleanHeaders = {
    'User-Agent': mobileUa,
    'sec-ch-ua': '"Chromium";v="156", "Not;A=Brand";v="24"',
  };
  assert.equal(sanitizeRequestHeadersForBrowserTab(cleanHeaders, cleanUa, '156.0.8078.159'), false);
  assert.equal(cleanHeaders['User-Agent'], mobileUa);
  assert.equal(cleanHeaders['sec-ch-ua'], '"Chromium";v="156", "Not;A=Brand";v="24"');

  // Leaked headers get sanitized
  const leakedHeaders = {
    'User-Agent': 'Mozilla/5.0 ... Edzet Electron/0.6.1 Chrome/156.0.8078.159 Electron/45.8.2 Safari/537.36',
    'Sec-CH-UA': '"Not:A-Brand";v="99", "Chromium";v="156", "Electron";v="45"',
    'Sec-CH-UA-Full-Version-List': '"Chromium";v="156.0.8078.159", "Edzet Electron";v="0.6.1"',
  };
  assert.equal(sanitizeRequestHeadersForBrowserTab(leakedHeaders, cleanUa, '156.0.8078.159'), true);
  assert.equal(leakedHeaders['User-Agent'], cleanUa);
  assert.equal(leakedHeaders['Sec-CH-UA'], '"Not:A-Brand";v="99", "Chromium";v="156"');
  assert.equal(leakedHeaders['Sec-CH-UA-Full-Version-List'], '"Chromium";v="156.0.8078.159"');
});
