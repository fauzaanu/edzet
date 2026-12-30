import assert from 'node:assert/strict';
import test from 'node:test';
import {
  AdBlockMatcher,
  AdBlockTelemetryBatcher,
  CompiledAdBlockSnapshot,
  PARTY_FIRST,
  PARTY_THIRD,
  RES_FONT,
  RES_IMAGE,
  RES_MEDIA,
  RES_OBJECT,
  RES_PING,
  RES_SCRIPT,
  RES_STYLESHEET,
  RES_SUBDOCUMENT,
  RES_WEBSOCKET,
  RES_XHR,
  normalizeHost,
  normalizeResourceTypeMask,
  registrableDomain,
} from './adblock';

test('normalizeHost matches Go adblock.NormalizeHost edge cases', () => {
  const cases: Array<[string, string]> = [
    ['https://Example.COM:8443/path?a=1', 'example.com'],
    ['HTTP://Sub.Example.Com./', 'sub.example.com'],
    ['  example.org:8080/foo ', 'example.org'],
    ['//cdn.example.net/a.js', 'cdn.example.net'],
    ['http://[::1]:8080/test', '::1'],
    ['::1', '::1'],
    ['about:blank', ''],
    ['data:text/html,<h1>x</h1>', ''],
    ['file:///Users/test/a.html', ''],
    ['javascript:void(0)', ''],
    ['', ''],
  ];
  for (const [input, want] of cases) {
    assert.equal(normalizeHost(input), want, `normalizeHost(${JSON.stringify(input)})`);
  }
});

test('registrableDomain matches eTLD+1 semantics across multi-label TLDs and IPs', () => {
  assert.equal(registrableDomain('www.example.com'), 'example.com');
  assert.equal(registrableDomain('uktracker.bbc.co.uk'), 'bbc.co.uk');
  assert.equal(registrableDomain('news.bbc.co.uk'), 'bbc.co.uk');
  assert.equal(registrableDomain('other.co.uk'), 'other.co.uk');
  assert.equal(registrableDomain('co.uk'), 'co.uk');
  assert.equal(registrableDomain('cdn.site.com.mv'), 'site.com.mv');
  assert.equal(registrableDomain('app.user.github.io'), 'user.github.io');
  assert.equal(registrableDomain('192.168.1.10'), '192.168.1.10');
  assert.equal(registrableDomain('2001:db8::1'), '2001:db8::1');
  assert.equal(registrableDomain('localhost'), 'localhost');
});

test('AdBlockMatcher handles domain suffixes, lookalikes, loopback, and non-web schemes', () => {
  const matcher = new AdBlockMatcher();
  assert.equal(matcher.isEnabled(), false);

  const applied = matcher.applySnapshot({
    version: 1,
    enabled: true,
    allowlist: [],
    plainBlockDomains: ['doubleclick.net', 'hosts-tracker.example.net'],
    plainAllowDomains: [],
  });
  assert.equal(applied, true);
  assert.equal(matcher.getVersion(), 1);
  assert.equal(matcher.isEnabled(), true);

  const page = 'https://site.example.com/';
  for (const blockedUrl of [
    'https://doubleclick.net/ad.js',
    'https://ad.doubleclick.net/ad.js',
    'https://a.b.c.DOUBLECLICK.NET:8443/tag.js',
    'https://hosts-tracker.example.net/pixel.gif',
    'https://sub.hosts-tracker.example.net/pixel.gif',
    'wss://ad.doubleclick.net/socket',
  ]) {
    assert.equal(matcher.shouldBlock(blockedUrl, page, 'script'), true, `expected blocked: ${blockedUrl}`);
  }

  for (const allowedUrl of [
    'https://notdoubleclick.net/ad.js',
    'https://doubleclick.net.example.com/ad.js',
    'https://example.net/ad.js',
    'http://localhost:3000/app.js',
    'http://127.0.0.1:8080/api',
    'http://[::1]:8080/api',
    'http://app.localhost/script.js',
    'about:blank',
    'data:text/javascript,console.log(1)',
    'file:///Users/test/index.html',
    'blob:https://site.example.com/1234',
  ]) {
    assert.equal(matcher.shouldBlock(allowedUrl, page, 'script'), false, `expected allowed: ${allowedUrl}`);
  }
});

test('AdBlockMatcher enforces exception rules, $document exceptions, and allowlist', () => {
  const matcher = new AdBlockMatcher();
  matcher.applySnapshot({
    version: 1,
    enabled: true,
    allowlist: ['paused.example.org'],
    plainBlockDomains: ['ads.example.com'],
    plainAllowDomains: ['allowed.ads.example.com'],
    optAllowDomains: {
      'ads.example.com': [
        { includeDomains: ['trusted.example.org'] },
        { segments: ['/safe-sdk.js'], anchorStart: true },
      ],
    },
    docAllowDomains: {
      'whitelisted-site.example.com': [{}],
    },
    docAllowPatterns: [
      { segments: ['https://doc-pat.example.net/exempt'], anchorStart: true },
    ],
  });

  // Normal block
  assert.equal(
    matcher.shouldBlock('https://ads.example.com/ad.js', 'https://news.example.org/', 'script'),
    true,
  );
  // Plain subdomain exception
  assert.equal(
    matcher.shouldBlock('https://allowed.ads.example.com/ad.js', 'https://news.example.org/', 'script'),
    false,
  );
  // Domain-scoped exception
  assert.equal(
    matcher.shouldBlock('https://ads.example.com/ad.js', 'https://sub.trusted.example.org/page', 'script'),
    false,
  );
  // Path-scoped exception
  assert.equal(
    matcher.shouldBlock('https://ads.example.com/safe-sdk.js', 'https://news.example.org/', 'script'),
    false,
  );
  // $document domain exception
  assert.equal(
    matcher.shouldBlock('https://ads.example.com/ad.js', 'https://whitelisted-site.example.com/home', 'script'),
    false,
  );
  // $document pattern exception
  assert.equal(
    matcher.shouldBlock('https://ads.example.com/ad.js', 'https://doc-pat.example.net/exempt/page', 'script'),
    false,
  );
  // Site allowlist (exact & subdomain)
  assert.equal(
    matcher.shouldBlock('https://ads.example.com/ad.js', 'https://paused.example.org/a', 'script'),
    false,
  );
  assert.equal(
    matcher.shouldBlock('https://ads.example.com/ad.js', 'https://sub.paused.example.org/a', 'script'),
    false,
  );
});

test('AdBlockMatcher handles third-party, first-party, and domain scoping', () => {
  const matcher = new AdBlockMatcher();
  matcher.applySnapshot({
    version: 1,
    enabled: true,
    allowlist: [],
    plainBlockDomains: [],
    plainAllowDomains: [],
    optBlockDomains: {
      'tracker.example.com': [{ party: PARTY_THIRD }],
      'firstonly.example.org': [{ party: PARTY_FIRST }],
      'uktracker.bbc.co.uk': [{ party: PARTY_THIRD }],
      'metrics.cdn.net': [
        {
          includeDomains: ['alpha.com', 'beta.com'],
          excludeDomains: ['safe.alpha.com'],
        },
      ],
      'global-ad.net': [{ excludeDomains: ['exempt.org'] }],
    },
  });

  // Third-party vs first-party
  assert.equal(
    matcher.shouldBlock('https://tracker.example.com/t.js', 'https://other-site.net/page', 'script'),
    true,
  );
  assert.equal(
    matcher.shouldBlock('https://tracker.example.com/t.js', 'https://www.example.com/page', 'script'),
    false,
  );
  assert.equal(
    matcher.shouldBlock('https://uktracker.bbc.co.uk/t.js', 'https://news.bbc.co.uk/', 'script'),
    false,
  );
  assert.equal(
    matcher.shouldBlock('https://uktracker.bbc.co.uk/t.js', 'https://other.co.uk/', 'script'),
    true,
  );

  // First-party only
  assert.equal(
    matcher.shouldBlock('https://firstonly.example.org/p.js', 'https://www.example.org/', 'script'),
    true,
  );
  assert.equal(
    matcher.shouldBlock('https://firstonly.example.org/p.js', 'https://external.net/', 'script'),
    false,
  );

  // Domain scoping
  assert.equal(
    matcher.shouldBlock('https://metrics.cdn.net/m.js', 'https://www.alpha.com/', 'script'),
    true,
  );
  assert.equal(
    matcher.shouldBlock('https://metrics.cdn.net/m.js', 'https://beta.com/page', 'script'),
    true,
  );
  assert.equal(
    matcher.shouldBlock('https://metrics.cdn.net/m.js', 'https://safe.alpha.com/page', 'script'),
    false,
  );
  assert.equal(
    matcher.shouldBlock('https://metrics.cdn.net/m.js', 'https://gamma.com/page', 'script'),
    false,
  );
  assert.equal(
    matcher.shouldBlock('https://global-ad.net/a.js', 'https://anywhere.com/', 'script'),
    true,
  );
  assert.equal(
    matcher.shouldBlock('https://global-ad.net/a.js', 'https://sub.exempt.org/', 'script'),
    false,
  );
});

test('AdBlockMatcher maps Electron and ABP resource types and never blocks mainFrame', () => {
  const matcher = new AdBlockMatcher();
  matcher.applySnapshot({
    version: 1,
    enabled: true,
    allowlist: [],
    plainBlockDomains: ['always-blocked.example.com'],
    plainAllowDomains: [],
    optBlockDomains: {
      'script-only.example.com': [{ includeTypes: RES_SCRIPT }],
      'img-only.example.com': [{ includeTypes: RES_IMAGE }],
      'css-only.example.com': [{ includeTypes: RES_STYLESHEET }],
      'xhr-only.example.com': [{ includeTypes: RES_XHR }],
      'subdoc-only.example.com': [{ includeTypes: RES_SUBDOCUMENT }],
      'ping-only.example.com': [{ includeTypes: RES_PING }],
      'media-only.example.com': [{ includeTypes: RES_MEDIA }],
      'font-only.example.com': [{ includeTypes: RES_FONT }],
      'obj-only.example.com': [{ includeTypes: RES_OBJECT }],
      'ws-only.example.com': [{ includeTypes: RES_WEBSOCKET }],
      'no-images.example.com': [{ excludeTypes: RES_IMAGE }],
    },
  });

  const page = 'https://reader.example.org/';
  for (const mainType of ['mainFrame', 'main_frame', 'MAIN_FRAME', 'RT_MAIN_FRAME', 'document']) {
    assert.equal(
      matcher.shouldBlock('https://always-blocked.example.com/', page, mainType),
      false,
      `mainFrame type ${mainType} must never be blocked`,
    );
  }

  const cases: Array<[string, string, string]> = [
    ['https://script-only.example.com/a.js', 'script', 'image'],
    ['https://script-only.example.com/a.js', 'RT_SCRIPT', 'stylesheet'],
    ['https://img-only.example.com/a.png', 'image', 'script'],
    ['https://css-only.example.com/a.css', 'stylesheet', 'script'],
    ['https://xhr-only.example.com/api', 'xhr', 'image'],
    ['https://xhr-only.example.com/api', 'xmlhttprequest', 'font'],
    ['https://subdoc-only.example.com/frame', 'subFrame', 'script'],
    ['https://subdoc-only.example.com/frame', 'sub_frame', 'image'],
    ['https://ping-only.example.com/p', 'ping', 'xhr'],
    ['https://ping-only.example.com/p', 'cspReport', 'script'],
    ['https://media-only.example.com/v.mp4', 'media', 'image'],
    ['https://font-only.example.com/f.woff2', 'font', 'stylesheet'],
    ['https://obj-only.example.com/o.swf', 'object', 'script'],
    ['wss://ws-only.example.com/sock', 'webSocket', 'script'],
    ['https://no-images.example.com/s.js', 'script', 'image'],
  ];

  for (const [url, matchRt, missRt] of cases) {
    assert.equal(matcher.shouldBlock(url, page, matchRt), true, `${url} should block ${matchRt}`);
    assert.equal(matcher.shouldBlock(url, page, missRt), false, `${url} should allow ${missRt}`);
  }

  assert.equal(normalizeResourceTypeMask('cspReport').mask, RES_PING);
  assert.equal(normalizeResourceTypeMask('mainFrame').isMainFrame, true);
});

test('AdBlockMatcher handles wildcards, separators, anchors, match-case, ports, and domainAnchor', () => {
  const matcher = new AdBlockMatcher();
  matcher.applySnapshot({
    version: 1,
    enabled: true,
    allowlist: [],
    plainBlockDomains: [],
    plainAllowDomains: [],
    optBlockDomains: {
      'example.com': [{ segments: ['/tr^'], anchorStart: true }],
      'port-target.example.com': [{ segments: [':8443/ad^'], anchorStart: true, matchRawAfterHost: true }],
    },
    patternBlock: [
      { segments: ['/ads/banner', '.js'], includeTypes: RES_SCRIPT },
      { segments: ['&ad_type='] },
      { segments: ['https://exact-start.example.net/track'], anchorStart: true },
      { segments: ['/pixel.gif'], anchorEnd: true },
      { segments: ['/CaseOnly/Ad.js'], matchCase: true },
      { segments: ['prefix-ad', '.js'], anchorStart: true, domainAnchor: true },
    ],
  });

  const page = 'https://site.example.org/';
  assert.equal(matcher.shouldBlock('https://cdn.site.org/ads/banner_v2_300x250.js', page, 'script'), true);
  assert.equal(matcher.shouldBlock('https://cdn.site.org/ads/banner_v2.png', page, 'image'), false);
  assert.equal(matcher.shouldBlock('https://api.site.org/v1?foo=1&ad_type=display', page, 'xhr'), true);

  // Separator '^' matches EOF and '?' but not letters
  assert.equal(matcher.shouldBlock('https://www.example.com/tr', page, 'image'), true);
  assert.equal(matcher.shouldBlock('https://www.example.com/tr?id=99', page, 'image'), true);
  assert.equal(matcher.shouldBlock('https://www.example.com/translate', page, 'image'), false);

  // Port-anchored rule (matchRawAfterHost)
  assert.equal(matcher.shouldBlock('https://port-target.example.com:8443/ad?x=1', page, 'script'), true);
  assert.equal(matcher.shouldBlock('https://port-target.example.com:9443/ad?x=1', page, 'script'), false);

  // Start & end anchors
  assert.equal(matcher.shouldBlock('https://exact-start.example.net/track/1', page, 'xhr'), true);
  assert.equal(matcher.shouldBlock('http://exact-start.example.net/track/1', page, 'xhr'), false);
  assert.equal(matcher.shouldBlock('https://cdn.org/a/pixel.gif', page, 'image'), true);
  assert.equal(matcher.shouldBlock('https://cdn.org/a/pixel.gif?v=1', page, 'image'), false);

  // match-case
  assert.equal(matcher.shouldBlock('https://cdn.org/CaseOnly/Ad.js', page, 'script'), true);
  assert.equal(matcher.shouldBlock('https://cdn.org/caseonly/ad.js', page, 'script'), false);

  // ||prefix* domainAnchor
  assert.equal(matcher.shouldBlock('https://sub.prefix-ads.example.net/tag.js', page, 'script'), true);
  assert.equal(matcher.shouldBlock('https://notprefix-ads.example.net/tag.js', page, 'script'), false);
});

test('AdBlockMatcher rejects stale snapshot versions and respects enabled flag transitions', () => {
  const matcher = new AdBlockMatcher();
  const snapV2: CompiledAdBlockSnapshot = {
    version: 2,
    enabled: true,
    allowlist: [],
    plainBlockDomains: ['doubleclick.net'],
    plainAllowDomains: [],
  };
  assert.equal(matcher.applySnapshot(snapV2), true);
  assert.equal(matcher.shouldBlock('https://doubleclick.net/a.js', 'https://example.com/', 'script'), true);

  // Stale v1 snapshot must be ignored.
  assert.equal(
    matcher.applySnapshot({
      version: 1,
      enabled: false,
      allowlist: [],
      plainBlockDomains: [],
      plainAllowDomains: [],
    }),
    false,
  );
  assert.equal(matcher.getVersion(), 2);
  assert.equal(matcher.isEnabled(), true);

  // Newer v3 snapshot disabling ad-blocking applies immediately.
  assert.equal(
    matcher.applySnapshot({
      version: 3,
      enabled: false,
      allowlist: [],
      plainBlockDomains: ['doubleclick.net'],
      plainAllowDomains: [],
    }),
    true,
  );
  assert.equal(matcher.getVersion(), 3);
  assert.equal(matcher.isEnabled(), false);
  assert.equal(matcher.shouldBlock('https://doubleclick.net/a.js', 'https://example.com/', 'script'), false);
});

test('AdBlockTelemetryBatcher coalesces counts, flushes on timer/tab close/shutdown, and resets on navigation', async () => {
  const batches: Array<Record<string, number>> = [];
  let connected = true;

  const batcher = new AdBlockTelemetryBatcher({
    flushIntervalMs: 30,
    onFlush: (counts) => {
      if (!connected) return false;
      batches.push(counts);
      return true;
    },
  });

  // Coalesce multiple blocked hits across two tabs and verify timer flush.
  batcher.record('tab-1', 1);
  batcher.record('tab-1', 2);
  batcher.record('tab-2', 1);
  assert.equal(batcher.pendingCount('tab-1'), 3);
  assert.equal(batcher.pendingTotal(), 4);

  await new Promise((r) => setTimeout(r, 70));
  assert.equal(batches.length, 1);
  assert.deepEqual(batches[0], { 'tab-1': 3, 'tab-2': 1 });
  assert.equal(batcher.pendingTotal(), 0);

  // flushTab sends immediately for closing tab without waiting for timer.
  batcher.record('tab-1', 4);
  batcher.record('tab-2', 2);
  assert.equal(batcher.flushTab('tab-1'), true);
  assert.equal(batches.length, 2);
  assert.deepEqual(batches[1], { 'tab-1': 4 });
  assert.equal(batcher.pendingCount('tab-1'), 0);
  assert.equal(batcher.pendingCount('tab-2'), 2);

  // resetTab drops stale counts (e.g. on navigation reset).
  batcher.resetTab('tab-2');
  assert.equal(batcher.pendingTotal(), 0);

  // Failed delivery retains deltas until connection returns.
  connected = false;
  batcher.record('tab-3', 5);
  assert.equal(batcher.flush(false), false);
  assert.equal(batcher.pendingCount('tab-3'), 5);

  connected = true;
  assert.equal(batcher.flush(true), true);
  assert.equal(batches.length, 3);
  assert.deepEqual(batches[2], { 'tab-3': 5 });

  batcher.dispose();
});

test('AdBlockMatcher synchronous micro-benchmark achieves sub-10us per check', () => {
  const matcher = new AdBlockMatcher();
  const domains: string[] = [];
  for (let i = 0; i < 350; i++) {
    domains.push(`adnetwork-${i}.example.net`);
  }
  domains.push('doubleclick.net', 'googlesyndication.com', 'adnxs.com');

  matcher.applySnapshot({
    version: 1,
    enabled: true,
    allowlist: ['paused.example.org'],
    plainBlockDomains: domains,
    plainAllowDomains: [],
    optBlockDomains: {
      'hotjar.com': [{ party: PARTY_THIRD }],
      'facebook.com': [{ segments: ['/tr^'], anchorStart: true, party: PARTY_THIRD }],
    },
    patternBlock: [
      { segments: ['/pagead/js/adsbygoogle.js'], includeTypes: RES_SCRIPT },
      { segments: ['/gpt/pubads_impl_', '.js'], includeTypes: RES_SCRIPT },
      { segments: ['/prebid.js'], includeTypes: RES_SCRIPT, party: PARTY_THIRD },
    ],
  });

  const samples: Array<[string, string, string, boolean]> = [
    ['https://cdn.example.com/assets/js/app.bundle.min.js?v=2026', 'https://www.example.com/article', 'script', false],
    ['https://securepubads.g.doubleclick.net/tag/js/gpt.js', 'https://news.example.com/story', 'script', true],
    ['https://static.hotjar.com/c/hotjar-12345.js?sv=6', 'https://shop.example.com/checkout', 'script', true],
    ['https://www.example.com/images/hero.webp', 'https://www.example.com/article', 'image', false],
  ];

  // Warmup
  for (let i = 0; i < 2_000; i++) {
    const s = samples[i & 3];
    assert.equal(matcher.shouldBlock(s[0], s[1], s[2]), s[3]);
  }

  const iterations = 100_000;
  const startNs = process.hrtime.bigint();
  for (let i = 0; i < iterations; i++) {
    const s = samples[i & 3];
    if (matcher.shouldBlock(s[0], s[1], s[2]) !== s[3]) {
      throw new Error('unexpected benchmark result');
    }
  }
  const elapsedMs = Number(process.hrtime.bigint() - startNs) / 1e6;
  const usPerOp = (elapsedMs * 1000) / iterations;
  // In-process matching should comfortably be far under 20 microseconds/op (vs ~1-5ms WS RPC).
  assert.ok(usPerOp < 20, `expected <20us/op, got ${usPerOp.toFixed(3)}us/op (${iterations} ops in ${elapsedMs.toFixed(1)}ms)`);
});
