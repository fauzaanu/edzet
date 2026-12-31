import assert from 'node:assert/strict';
import test from 'node:test';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const {
  DEFAULT_CHROMIUM_MAJOR,
  buildAcceptLanguages,
  buildCleanBrowserUserAgent,
  buildLowEntropyClientHints,
  buildMobileBrowserUserAgent,
  buildNativeElectronUserAgentFallback,
  extractChromiumMajorVersion,
  isGoogleAccountsUrl,
  isPotentiallyTrustworthyUrl,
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

test('isGoogleAccountsUrl strictly matches https://accounts.google.com/* only', () => {
  assert.equal(isGoogleAccountsUrl('https://accounts.google.com/'), true);
  assert.equal(isGoogleAccountsUrl('https://accounts.google.com/v3/signin/identifier'), true);
  assert.equal(isGoogleAccountsUrl('https://accounts.google.com:443/o/oauth2/v2/auth'), true);
  assert.equal(isGoogleAccountsUrl('HTTPS://ACCOUNTS.GOOGLE.COM/ServiceLogin'), true);

  assert.equal(isGoogleAccountsUrl('http://accounts.google.com/v3/signin'), false);
  assert.equal(isGoogleAccountsUrl('https://accounts.google.com:8443/v3/signin'), false);
  assert.equal(isGoogleAccountsUrl('https://sub.accounts.google.com/v3/signin'), false);
  assert.equal(isGoogleAccountsUrl('https://accounts.google.com.evil.com/v3/signin'), false);
  assert.equal(isGoogleAccountsUrl('https://www.google.com/'), false);
  assert.equal(isGoogleAccountsUrl('about:blank'), false);
  assert.equal(isGoogleAccountsUrl(''), false);
});

test('isPotentiallyTrustworthyUrl matches https and loopback http origins only', () => {
  assert.equal(isPotentiallyTrustworthyUrl('https://example.com/login'), true);
  assert.equal(isPotentiallyTrustworthyUrl('http://localhost:3000/'), true);
  assert.equal(isPotentiallyTrustworthyUrl('http://app.localhost:8080/'), true);
  assert.equal(isPotentiallyTrustworthyUrl('http://127.0.0.1:5173/'), true);
  assert.equal(isPotentiallyTrustworthyUrl('http://[::1]:3000/'), true);

  assert.equal(isPotentiallyTrustworthyUrl('http://example.com/'), false);
  assert.equal(isPotentiallyTrustworthyUrl('http://192.168.1.10/'), false);
  assert.equal(isPotentiallyTrustworthyUrl('file:///tmp/test.html'), false);
  assert.equal(isPotentiallyTrustworthyUrl('about:blank'), false);
  assert.equal(isPotentiallyTrustworthyUrl(''), false);
});

test('buildLowEntropyClientHints matches Chromium GREASE brand ordering, mobile flag, and platform', () => {
  // 156 is even: GREASE first; 156 % 11 = 2 (':'), 157 % 11 = 3 ('-'), 156 % 3 = 0 ('8')
  assert.deepEqual(buildLowEntropyClientHints('156.0.8078.159', 'darwin'), {
    'sec-ch-ua': '"Not:A-Brand";v="8", "Chromium";v="156"',
    'sec-ch-ua-mobile': '?0',
    'sec-ch-ua-platform': '"macOS"',
  });

  // 152 is even: 152 % 11 = 9 ('?'), 153 % 11 = 10 ('_'), 152 % 3 = 2 ('24')
  assert.deepEqual(buildLowEntropyClientHints('152.0.7977.169', 'win32'), {
    'sec-ch-ua': '"Not?A_Brand";v="24", "Chromium";v="152"',
    'sec-ch-ua-mobile': '?0',
    'sec-ch-ua-platform': '"Windows"',
  });

  // 155 is odd: Chromium first; 155 % 11 = 1 ('('), 156 % 11 = 2 (':'), 155 % 3 = 2 ('24')
  assert.deepEqual(buildLowEntropyClientHints('155.0.0.0', 'linux'), {
    'sec-ch-ua': '"Chromium";v="155", "Not(A:Brand";v="24"',
    'sec-ch-ua-mobile': '?0',
    'sec-ch-ua-platform': '"Linux"',
  });

  // Mobile flag emits ?1
  assert.deepEqual(buildLowEntropyClientHints('156.0.8078.159', 'android', true), {
    'sec-ch-ua': '"Not:A-Brand";v="8", "Chromium";v="156"',
    'sec-ch-ua-mobile': '?1',
    'sec-ch-ua-platform': '"Android"',
  });
});

test('sanitizeRequestHeadersForBrowserTab routes native Electron UA to accounts.google.com and injects navigation Client Hints', () => {
  const cleanUa = buildCleanBrowserUserAgent('156.0.8078.159', 'darwin', 'arm64');
  const nativeUa =
    'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Edzet/0.6.1 Chrome/156.0.8078.159 Electron/45.8.2 Safari/537.36';
  const expectedHints = buildLowEntropyClientHints('156.0.8078.159', 'darwin');

  // Google Accounts mainFrame gets native Electron UA + navigation low-entropy Client Hints
  const googleNavHeaders = { 'User-Agent': cleanUa, Accept: 'text/html' };
  assert.equal(
    sanitizeRequestHeadersForBrowserTab(googleNavHeaders, cleanUa, '156.0.8078.159', {
      url: 'https://accounts.google.com/v3/signin/identifier',
      resourceType: 'mainFrame',
      nativeElectronUserAgent: nativeUa,
      platform: 'darwin',
    }),
    true,
  );
  assert.equal(googleNavHeaders['User-Agent'], nativeUa);
  assert.equal(googleNavHeaders['sec-ch-ua'], expectedHints['sec-ch-ua']);
  assert.equal(googleNavHeaders['sec-ch-ua-mobile'], '?0');
  assert.equal(googleNavHeaders['sec-ch-ua-platform'], '"macOS"');

  // Google Accounts XHR gets native Electron UA (preserving lowercase key) without injecting extra sec-ch-ua
  const googleXhrHeaders = { 'user-agent': cleanUa };
  assert.equal(
    sanitizeRequestHeadersForBrowserTab(googleXhrHeaders, cleanUa, '156.0.8078.159', {
      url: 'https://accounts.google.com/_/signin/sl/lookup',
      resourceType: 'xhr',
      nativeElectronUserAgent: nativeUa,
      platform: 'darwin',
    }),
    true,
  );
  assert.equal(googleXhrHeaders['user-agent'], nativeUa);
  assert.equal(googleXhrHeaders['sec-ch-ua'], undefined);

  // Non-Google trustworthy mainFrame/subFrame gets Client Hints and keeps clean Chrome UA
  for (const [url, resourceType] of [
    ['https://teams.microsoft.com/v2/', 'mainFrame'],
    ['http://localhost:3000/app', 'subFrame'],
    ['http://127.0.0.1:8080/', 'mainFrame'],
  ]) {
    const headers = { 'User-Agent': nativeUa, Accept: 'text/html' };
    assert.equal(
      sanitizeRequestHeadersForBrowserTab(headers, cleanUa, '156.0.8078.159', {
        url,
        resourceType,
        nativeElectronUserAgent: nativeUa,
        platform: 'darwin',
      }),
      true,
    );
    assert.equal(headers['User-Agent'], cleanUa);
    assert.equal(headers['sec-ch-ua'], expectedHints['sec-ch-ua']);
    assert.equal(headers['sec-ch-ua-mobile'], '?0');
    assert.equal(headers['sec-ch-ua-platform'], '"macOS"');
  }

  // Insecure non-loopback HTTP mainFrame and HTTPS XHR do NOT get injected sec-ch-ua
  const insecureHeaders = { 'User-Agent': cleanUa };
  assert.equal(
    sanitizeRequestHeadersForBrowserTab(insecureHeaders, cleanUa, '156.0.8078.159', {
      url: 'http://example.com/',
      resourceType: 'mainFrame',
      nativeElectronUserAgent: nativeUa,
      platform: 'darwin',
    }),
    false,
  );
  assert.equal(insecureHeaders['sec-ch-ua'], undefined);

  const xhrHeaders = { 'User-Agent': cleanUa };
  assert.equal(
    sanitizeRequestHeadersForBrowserTab(xhrHeaders, cleanUa, '156.0.8078.159', {
      url: 'https://example.com/api',
      resourceType: 'xhr',
      nativeElectronUserAgent: nativeUa,
      platform: 'darwin',
    }),
    false,
  );
  assert.equal(xhrHeaders['sec-ch-ua'], undefined);

  // Existing Sec-CH-UA header on trustworthy mainFrame is not overwritten (only leaked brands stripped)
  const existingHintHeaders = {
    'User-Agent': cleanUa,
    'Sec-CH-UA': '"Chromium";v="156", "Electron";v="45"',
  };
  assert.equal(
    sanitizeRequestHeadersForBrowserTab(existingHintHeaders, cleanUa, '156.0.8078.159', {
      url: 'https://example.com/',
      resourceType: 'mainFrame',
      nativeElectronUserAgent: nativeUa,
      platform: 'darwin',
    }),
    true,
  );
  assert.equal(existingHintHeaders['Sec-CH-UA'], '"Chromium";v="156"');
  assert.equal(existingHintHeaders['sec-ch-ua'], undefined);

  // Fallback native Electron UA builder includes both Chrome full version and Electron version
  const fallbackNative = buildNativeElectronUserAgentFallback('156.0.8078.159', '45.8.2', 'darwin');
  assert.match(fallbackNative, /Chrome\/156\.0\.8078\.159 Electron\/45\.8\.2 Safari\/537\.36$/);
});
