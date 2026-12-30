import net from 'net';

// Resource type bitmask constants — must match internal/browser/adblock/parser.go.
export const RES_OTHER = 1 << 0;
export const RES_SCRIPT = 1 << 1;
export const RES_IMAGE = 1 << 2;
export const RES_STYLESHEET = 1 << 3;
export const RES_XHR = 1 << 4;
export const RES_SUBDOCUMENT = 1 << 5;
export const RES_PING = 1 << 6;
export const RES_MEDIA = 1 << 7;
export const RES_FONT = 1 << 8;
export const RES_OBJECT = 1 << 9;
export const RES_WEBSOCKET = 1 << 10;
export const RES_DOCUMENT = 1 << 11;

export const PARTY_ANY = 0;
export const PARTY_THIRD = 1;
export const PARTY_FIRST = 2;

export interface CompiledAdBlockRule {
  segments?: string[];
  anchorStart?: boolean;
  anchorEnd?: boolean;
  domainAnchor?: boolean;
  matchRawAfterHost?: boolean;
  matchCase?: boolean;
  party?: number;
  includeTypes?: number;
  excludeTypes?: number;
  includeDomains?: string[];
  excludeDomains?: string[];
}

export interface CompiledAdBlockSnapshot {
  version: number;
  enabled: boolean;
  allowlist?: string[];
  plainBlockDomains?: string[];
  plainAllowDomains?: string[];
  optBlockDomains?: Record<string, CompiledAdBlockRule[]>;
  optAllowDomains?: Record<string, CompiledAdBlockRule[]>;
  docAllowDomains?: Record<string, CompiledAdBlockRule[]>;
  docAllowPatterns?: CompiledAdBlockRule[];
  patternBlock?: CompiledAdBlockRule[];
  patternAllow?: CompiledAdBlockRule[];
}

interface InternalRule {
  segments: string[] | null;
  anchorStart: boolean;
  anchorEnd: boolean;
  domainAnchor: boolean;
  matchRawAfterHost: boolean;
  matchCase: boolean;
  party: number;
  includeTypes: number;
  excludeTypes: number;
  includeDomains: string[] | null;
  excludeDomains: string[] | null;
}

interface ParsedRequestURL {
  host: string;
  hostAndRest: string;
  afterHostRaw: string;
  pathAndQuery: string;
}

interface MatchContext {
  reqHost: string;
  pageHost: string;
  computed: boolean;
  third: boolean;
}

const COMMON_URL_TOKENS = new Set([
  'http',
  'https',
  'www',
  'com',
  'net',
  'org',
  'html',
  'htm',
  'php',
  'cdn',
  'api',
  'static',
  'assets',
]);

// Multi-label public suffixes (ICANN ccTLD registries + major PSL hosting suffixes)
// used for eTLD+1 / registrable domain parity with Go's golang.org/x/net/publicsuffix.
const MULTI_LABEL_PUBLIC_SUFFIXES = new Set([
  // UK
  'co.uk', 'org.uk', 'ac.uk', 'gov.uk', 'me.uk', 'net.uk', 'ltd.uk', 'plc.uk', 'sch.uk', 'nhs.uk', 'police.uk', 'mod.uk',
  // Australia
  'com.au', 'net.au', 'org.au', 'edu.au', 'gov.au', 'asn.au', 'id.au', 'csiro.au',
  // Japan
  'co.jp', 'ne.jp', 'or.jp', 'go.jp', 'ac.jp', 'ad.jp', 'ed.jp', 'gr.jp', 'lg.jp',
  // New Zealand
  'co.nz', 'net.nz', 'org.nz', 'govt.nz', 'ac.nz', 'geek.nz', 'gen.nz', 'kiwi.nz', 'maori.nz', 'mil.nz', 'school.nz', 'iwi.nz', 'parliament.nz',
  // India
  'co.in', 'net.in', 'org.in', 'gen.in', 'firm.in', 'ind.in', 'nic.in', 'ac.in', 'edu.in', 'res.in', 'gov.in', 'mil.in', '5g.in', '6g.in', 'ai.in', 'am.in', 'bihar.in', 'biz.in', 'business.in', 'ca.in', 'cn.in', 'com.in', 'coop.in', 'cs.in', 'delhi.in', 'dr.in', 'er.in', 'gujarat.in', 'info.in', 'int.in', 'internet.in', 'io.in', 'me.in', 'pg.in', 'post.in', 'pro.in', 'travel.in', 'tv.in', 'uk.in', 'up.in', 'us.in',
  // Maldives (Edzet primary locale)
  'com.mv', 'org.mv', 'net.mv', 'gov.mv', 'edu.mv', 'info.mv', 'biz.mv', 'name.mv', 'pro.mv', 'int.mv', 'mil.mv', 'aero.mv', 'coop.mv', 'museum.mv',
  // Brazil
  'com.br', 'net.br', 'org.br', 'gov.br', 'edu.br', 'mil.br', 'art.br', 'blog.br', 'dev.br', 'eco.br', 'emp.br', 'ind.br', 'inf.br', 'jus.br', 'leg.br', 'psi.br', 'rec.br', 'srv.br', 'tmp.br', 'tur.br', 'tv.br', 'etc.br', 'adm.br', 'adv.br', 'agr.br', 'app.br', 'arq.br', 'ato.br', 'b.br', 'bio.br', 'bmd.br', 'cim.br', 'cng.br', 'cnt.br', 'coop.br', 'ecn.br', 'eng.br', 'esp.br', 'far.br', 'flog.br', 'fm.br', 'fnd.br', 'fot.br', 'fst.br', 'g12.br', 'ggf.br', 'imb.br', 'jor.br', 'lel.br', 'mat.br', 'med.br', 'mus.br', 'not.br', 'ntr.br', 'odo.br', 'ong.br', 'ppg.br', 'pro.br', 'qsl.br', 'radio.br', 'slg.br', 'taxi.br', 'teo.br', 'trd.br', 'vet.br', 'vlog.br', 'wiki.br', 'zlg.br',
  // China / HK / Taiwan / Singapore / Malaysia / Korea
  'com.cn', 'net.cn', 'org.cn', 'gov.cn', 'edu.cn', 'ac.cn', 'mil.cn',
  'com.hk', 'edu.hk', 'gov.hk', 'idv.hk', 'net.hk', 'org.hk',
  'com.tw', 'edu.tw', 'gov.tw', 'idv.tw', 'net.tw', 'org.tw', 'ebiz.tw', 'club.tw', 'game.tw', 'mil.tw',
  'com.sg', 'net.sg', 'org.sg', 'gov.sg', 'edu.sg', 'per.sg',
  'com.my', 'net.my', 'org.my', 'gov.my', 'edu.my', 'mil.my', 'name.my',
  'co.kr', 'ne.kr', 'or.kr', 're.kr', 'pe.kr', 'go.kr', 'mil.kr', 'ac.kr', 'hs.kr', 'ms.kr', 'es.kr', 'sc.kr', 'kg.kr',
  // South Africa / Indonesia / Thailand / Vietnam / Philippines / Pakistan / Bangladesh / Nepal / Sri Lanka
  'co.za', 'org.za', 'net.za', 'gov.za', 'edu.za', 'ac.za', 'web.za', 'law.za', 'mil.za', 'nom.za',
  'co.id', 'or.id', 'ac.id', 'go.id', 'net.id', 'web.id', 'sch.id', 'mil.id', 'my.id', 'biz.id', 'ponpes.id',
  'co.th', 'in.th', 'ac.th', 'go.th', 'mi.th', 'or.th', 'net.th',
  'com.vn', 'net.vn', 'org.vn', 'edu.vn', 'gov.vn', 'int.vn', 'ac.vn', 'biz.vn', 'info.vn', 'name.vn', 'pro.vn', 'health.vn',
  'com.ph', 'net.ph', 'org.ph', 'gov.ph', 'edu.ph', 'mil.ph', 'ngo.ph', 'i.ph',
  'com.pk', 'net.pk', 'edu.pk', 'org.pk', 'fam.pk', 'biz.pk', 'web.pk', 'gov.pk', 'gob.pk', 'gok.pk', 'gon.pk', 'gop.pk', 'gos.pk',
  'com.bd', 'net.bd', 'org.bd', 'edu.bd', 'ac.bd', 'gov.bd', 'mil.bd', 'info.bd',
  'com.np', 'org.np', 'edu.np', 'net.np', 'gov.np', 'mil.np',
  'com.lk', 'org.lk', 'edu.lk', 'ngo.lk', 'soc.lk', 'web.lk', 'ltd.lk', 'assn.lk', 'grp.lk', 'hotel.lk', 'gov.lk', 'ac.lk', 'sch.lk', 'net.lk', 'int.lk',
  // Americas
  'com.mx', 'org.mx', 'gob.mx', 'edu.mx', 'net.mx',
  'com.ar', 'net.ar', 'org.ar', 'gov.ar', 'gob.ar', 'edu.ar', 'int.ar', 'mil.ar', 'tur.ar',
  'com.co', 'org.co', 'edu.co', 'gov.co', 'net.co', 'mil.co', 'nom.co',
  'com.pe', 'org.pe', 'net.pe', 'edu.pe', 'gob.pe', 'mil.pe', 'nom.pe',
  'com.ve', 'net.ve', 'org.ve', 'info.ve', 'co.ve', 'web.ve', 'gob.ve', 'edu.ve',
  'com.cl', 'gob.cl', 'gov.cl', 'co.cl',
  'co.cr', 'or.cr', 'ac.cr', 'ed.cr', 'fi.cr', 'go.cr', 'sa.cr',
  'com.ec', 'info.ec', 'net.ec', 'fin.ec', 'k12.ec', 'med.ec', 'pro.ec', 'org.ec', 'edu.ec', 'gov.ec', 'gob.ec', 'mil.ec',
  'com.uy', 'edu.uy', 'gub.uy', 'mil.uy', 'net.uy', 'org.uy',
  'com.py', 'coop.py', 'edu.py', 'gov.py', 'mil.py', 'net.py', 'org.py',
  'com.bo', 'edu.bo', 'gob.bo', 'gov.bo', 'int.bo', 'mil.bo', 'net.bo', 'org.bo', 'tv.bo',
  'com.pa', 'ac.pa', 'sld.pa', 'gob.pa', 'edu.pa', 'org.pa', 'net.pa', 'abo.pa', 'ing.pa', 'med.pa', 'nom.pa',
  'com.do', 'edu.do', 'gob.do', 'gov.do', 'mil.do', 'net.do', 'org.do', 'sld.do', 'web.do',
  'com.gt', 'edu.gt', 'gob.gt', 'ind.gt', 'mil.gt', 'net.gt', 'org.gt',
  'com.hn', 'edu.hn', 'gob.hn', 'mil.hn', 'net.hn', 'org.hn',
  'com.sv', 'edu.sv', 'gob.sv', 'org.sv', 'red.sv',
  'com.ni', 'edu.ni', 'gob.ni', 'mil.ni', 'net.ni', 'nom.ni', 'org.ni',
  'com.pr', 'net.pr', 'org.pr', 'gov.pr', 'edu.pr', 'isla.pr', 'pro.pr', 'biz.pr', 'info.pr', 'name.pr', 'est.pr', 'prof.pr', 'ac.pr',
  'fed.us', 'isa.us', 'kids.us', 'nsn.us',
  // Europe
  'com.tr', 'net.tr', 'org.tr', 'gov.tr', 'edu.tr', 'gen.tr', 'biz.tr', 'info.tr', 'av.tr', 'dr.tr', 'pol.tr', 'bel.tr', 'tsk.tr', 'bbs.tr', 'k12.tr', 'name.tr', 'tel.tr', 'web.tr',
  'com.pl', 'net.pl', 'org.pl', 'gov.pl', 'edu.pl', 'info.pl', 'biz.pl', 'waw.pl', 'krakow.pl', 'poznan.pl', 'wroc.pl', 'gda.pl', 'gdansk.pl',
  'com.ua', 'net.ua', 'org.ua', 'gov.ua', 'edu.ua', 'in.ua', 'kiev.ua', 'kyiv.ua',
  'com.ru', 'net.ru', 'org.ru', 'pp.ru', 'spb.ru', 'msk.ru',
  'com.es', 'nom.es', 'org.es', 'gob.es', 'edu.es',
  'com.pt', 'edu.pt', 'gov.pt', 'int.pt', 'net.pt', 'nome.pt', 'org.pt', 'publ.pt',
  'co.at', 'or.at', 'gv.at', 'ac.at', 'priv.at',
  'com.fr', 'asso.fr', 'nom.fr', 'prd.fr', 'tm.fr', 'gouv.fr',
  'com.gr', 'edu.gr', 'net.gr', 'org.gr', 'gov.gr',
  'com.ro', 'org.ro', 'tm.ro', 'nt.ro', 'nom.ro', 'info.ro', 'rec.ro', 'arts.ro', 'firm.ro', 'store.ro', 'www.ro',
  'co.hu', 'org.hu', 'info.hu', 'priv.hu', 'sport.hu', 'tm.hu', 'news.hu', 'shop.hu',
  'co.rs', 'org.rs', 'edu.rs', 'ac.rs', 'gov.rs', 'in.rs',
  'com.hr', 'from.hr', 'iz.hr', 'name.hr',
  'com.cy', 'ac.cy', 'biz.cy', 'ekloges.cy', 'gov.cy', 'ltd.cy', 'name.cy', 'net.cy', 'org.cy', 'parliament.cy', 'press.cy', 'pro.cy', 'tm.cy',
  'com.mt', 'org.mt', 'net.mt', 'edu.mt', 'gov.mt',
  'com.lv', 'edu.lv', 'gov.lv', 'org.lv', 'mil.lv', 'id.lv', 'net.lv', 'asn.lv', 'conf.lv',
  'com.ee', 'pri.ee', 'fie.ee', 'med.ee', 'edu.ee', 'lib.ee', 'org.ee', 'riik.ee',
  'gv.it', 'edu.it', 'gov.it',
  'co.nl', 'bv.nl',
  // Middle East & Africa
  'co.il', 'org.il', 'net.il', 'ac.il', 'gov.il', 'muni.il', 'idf.il', 'k12.il',
  'com.sa', 'net.sa', 'org.sa', 'gov.sa', 'med.sa', 'pub.sa', 'edu.sa', 'sch.sa',
  'co.ae', 'net.ae', 'gov.ae', 'ac.ae', 'sch.ae', 'org.ae', 'mil.ae', 'pro.ae', 'name.ae',
  'com.eg', 'edu.eg', 'eun.eg', 'gov.eg', 'mil.eg', 'name.eg', 'net.eg', 'org.eg', 'sci.eg',
  'com.ng', 'org.ng', 'gov.ng', 'edu.ng', 'net.ng', 'sch.ng', 'name.ng', 'mobi.ng', 'mil.ng', 'i.ng',
  'co.ke', 'or.ke', 'ne.ke', 'go.ke', 'ac.ke', 'sc.ke', 'me.ke', 'mobi.ke', 'info.ke',
  'co.ir', 'ac.ir', 'gov.ir', 'id.ir', 'net.ir', 'org.ir', 'sch.ir',
  'com.kw', 'edu.kw', 'emb.kw', 'gov.kw', 'ind.kw', 'net.kw', 'org.kw',
  'com.qa', 'edu.qa', 'gov.qa', 'mil.qa', 'name.qa', 'net.qa', 'org.qa', 'sch.qa',
  'com.om', 'co.om', 'edu.om', 'ac.om', 'sch.om', 'gov.om', 'net.om', 'org.om', 'mil.om', 'museum.om', 'biz.om', 'pro.om', 'med.om',
  'com.bh', 'edu.bh', 'net.bh', 'org.bh', 'gov.bh',
  'com.jo', 'org.jo', 'net.jo', 'edu.jo', 'sch.jo', 'gov.jo', 'mil.jo', 'name.jo',
  'com.lb', 'edu.lb', 'gov.lb', 'net.lb', 'org.lb',
  'com.tn', 'ens.tn', 'fin.tn', 'gov.tn', 'ind.tn', 'intl.tn', 'nat.tn', 'net.tn', 'org.tn', 'info.tn',
  'co.ma', 'net.ma', 'gov.ma', 'org.ma', 'ac.ma', 'press.ma',
  'com.gh', 'edu.gh', 'gov.gh', 'org.gh', 'mil.gh',
  'co.tz', 'ac.tz', 'go.tz', 'or.tz', 'mil.tz', 'sc.tz', 'ne.tz', 'hotel.tz', 'mobi.tz', 'tv.tz', 'info.tz', 'me.tz',
  'co.ug', 'or.ug', 'ac.ug', 'sc.ug', 'go.ug', 'ne.ug', 'com.ug', 'org.ug',
  'co.zw', 'org.zw', 'gov.zw', 'ac.zw',
  'co.bw', 'org.bw',
  'com.et', 'gov.et', 'org.et', 'edu.et', 'biz.et', 'name.et', 'info.et', 'net.et',
  // Major PSL private/cloud suffixes (present in golang.org/x/net/publicsuffix)
  'github.io', 'gitlab.io', 'pages.dev', 'workers.dev', 'r2.dev',
  'web.app', 'firebaseapp.com', 'appspot.com', 'blogspot.com',
  'herokuapp.com', 'herokudns.com', 'netlify.app', 'vercel.app', 'now.sh',
  'cloudfront.net', 's3.amazonaws.com', 'compute.amazonaws.com',
  'azurewebsites.net', 'azureedge.net', 'cloudapp.net', 'windows.net',
  'storage.googleapis.com', 'wordpress.com', 'tumblr.com', 'wixsite.com',
  'myshopify.com', 'fastly.net', 'akamaized.net', 'fly.dev', 'onrender.com',
  'railway.app', 'deno.dev', 'surge.sh', 'glitch.me', 'eu.org',
  'uk.com', 'us.com', 'de.com', 'co.com', 'gb.net', 'uk.net',
  'blogspot.co.uk', 'blogspot.com.au', 'blogspot.jp', 'blogspot.de', 'blogspot.fr', 'blogspot.ca', 'blogspot.in',
]);

// Wildcard PSL TLDs (e.g., *.ck, *.fk, *.jm, *.kh, *.mm, *.pg, *.ye) where every second-level label is a public suffix.
const WILDCARD_PUBLIC_SUFFIX_TLDS = new Set([
  'bd', 'bn', 'ck', 'er', 'fk', 'gu', 'jm', 'kh', 'kw', 'mm', 'np', 'pg', 'ye',
]);

const WILDCARD_PUBLIC_SUFFIX_EXCEPTIONS = new Set(['www.ck']);

const REGISTRABLE_DOMAIN_CACHE_MAX = 2048;
const registrableDomainCache = new Map<string, string>();

function isAlphaNumCode(c: number): boolean {
  return (c >= 97 && c <= 122) || (c >= 65 && c <= 90) || (c >= 48 && c <= 57);
}

function isSeparatorCode(c: number): boolean {
  if (isAlphaNumCode(c)) {
    return false;
  }
  // '_', '-', '.', '%'
  return c !== 95 && c !== 45 && c !== 46 && c !== 37;
}

function isValidScheme(s: string): boolean {
  if (!s) return false;
  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i);
    if (i === 0) {
      if (!((c >= 97 && c <= 122) || (c >= 65 && c <= 90))) {
        return false;
      }
      continue;
    }
    if (!isAlphaNumCode(c) && c !== 43 && c !== 45 && c !== 46) {
      return false;
    }
  }
  return true;
}

function isAllDigits(s: string): boolean {
  if (!s) return false;
  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i);
    if (c < 48 || c > 57) return false;
  }
  return true;
}

function isWebScheme(s: string): boolean {
  const len = s.length;
  if (len === 2) {
    const c0 = s.charCodeAt(0) | 32;
    const c1 = s.charCodeAt(1) | 32;
    return c0 === 119 && c1 === 115; // ws
  }
  if (len === 3) {
    const c0 = s.charCodeAt(0) | 32;
    const c1 = s.charCodeAt(1) | 32;
    const c2 = s.charCodeAt(2) | 32;
    return c0 === 119 && c1 === 115 && c2 === 115; // wss
  }
  if (len === 4) {
    return (
      (s.charCodeAt(0) | 32) === 104 &&
      (s.charCodeAt(1) | 32) === 116 &&
      (s.charCodeAt(2) | 32) === 116 &&
      (s.charCodeAt(3) | 32) === 112
    ); // http
  }
  if (len === 5) {
    return (
      (s.charCodeAt(0) | 32) === 104 &&
      (s.charCodeAt(1) | 32) === 116 &&
      (s.charCodeAt(2) | 32) === 116 &&
      (s.charCodeAt(3) | 32) === 112 &&
      (s.charCodeAt(4) | 32) === 115
    ); // https
  }
  return false;
}

function cutAuthority(s: string): string {
  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i);
    if (c === 47 || c === 63 || c === 35) {
      return s.slice(0, i);
    }
  }
  return s;
}

function isLoopbackHost(host: string): boolean {
  if (!host) return false;
  if (host === 'localhost' || host === '::1' || host === '0.0.0.0' || host === '::') {
    return true;
  }
  if (host.endsWith('.localhost')) {
    return true;
  }
  if (host.startsWith('127.') && net.isIPv4(host)) {
    return true;
  }
  if (host.includes(':') && net.isIPv6(host)) {
    const normalized = host.toLowerCase();
    if (
      normalized === '0:0:0:0:0:0:0:1' ||
      normalized === '0:0:0:0:0:0:0:0' ||
      normalized === '::ffff:0.0.0.0' ||
      normalized === '::ffff:0:0' ||
      normalized.startsWith('::ffff:127.') ||
      normalized.startsWith('0:0:0:0:0:ffff:127.')
    ) {
      return true;
    }
  }
  return false;
}

/**
 * Extracts and normalizes a hostname from a full URL or bare host string to
 * lowercase ASCII without port or trailing dot (matching Go adblock.NormalizeHost).
 */
export function normalizeHost(rawURLOrHost: string): string {
  const s = (rawURLOrHost ?? '').trim();
  if (!s) return '';

  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i);
    if (c <= 0x20 || c === 0x7f || c === 92) {
      return '';
    }
  }

  let authority = '';
  const schemeSep = s.indexOf('://');
  if (schemeSep >= 0) {
    const scheme = s.slice(0, schemeSep);
    if (!scheme || !isValidScheme(scheme)) return '';
    const lowerScheme = scheme.toLowerCase();
    if (
      lowerScheme === 'file' ||
      lowerScheme === 'data' ||
      lowerScheme === 'about' ||
      lowerScheme === 'javascript' ||
      lowerScheme === 'blob'
    ) {
      return '';
    }
    authority = cutAuthority(s.slice(schemeSep + 3));
  } else if (s.startsWith('//')) {
    authority = cutAuthority(s.slice(2));
  } else if (s.charCodeAt(0) === 91) {
    authority = cutAuthority(s);
  } else {
    const colon = s.indexOf(':');
    if (colon >= 0) {
      if (s.indexOf(':', colon + 1) >= 0) {
        if (net.isIPv6(s)) {
          return s.toLowerCase();
        }
        return '';
      }
      const afterColon = s.slice(colon + 1);
      let portEnd = afterColon.length;
      for (let i = 0; i < afterColon.length; i++) {
        const c = afterColon.charCodeAt(i);
        if (c === 47 || c === 63 || c === 35) {
          portEnd = i;
          break;
        }
      }
      const portPart = afterColon.slice(0, portEnd);
      if (!isAllDigits(portPart)) {
        return '';
      }
      authority = cutAuthority(s);
    } else {
      authority = cutAuthority(s);
    }
  }

  if (!authority) return '';
  const at = authority.lastIndexOf('@');
  if (at >= 0) {
    authority = authority.slice(at + 1);
  }
  if (!authority) return '';

  let host = '';
  if (authority.charCodeAt(0) === 91) {
    const closeIdx = authority.indexOf(']');
    if (closeIdx <= 1) return '';
    host = authority.slice(1, closeIdx);
    if (net.isIPv6(host)) {
      return host.toLowerCase();
    }
    return '';
  }

  const colon = authority.lastIndexOf(':');
  if (colon >= 0) {
    const port = authority.slice(colon + 1);
    if (!isAllDigits(port)) return '';
    host = authority.slice(0, colon);
  } else {
    host = authority;
  }

  let end = host.length;
  while (end > 0 && host.charCodeAt(end - 1) === 46) {
    end--;
  }
  if (end === 0) return '';
  if (end !== host.length) {
    host = host.slice(0, end);
  }
  host = host.toLowerCase();

  for (let i = 0; i < host.length; i++) {
    const c = host.charCodeAt(i);
    if (!isAlphaNumCode(c) && c !== 45 && c !== 46 && c !== 95) {
      return '';
    }
  }
  if (host.charCodeAt(0) === 46 || host.includes('..')) {
    return '';
  }
  return host;
}

/**
 * Fast URL parser matching Go's parseRequestURLFast. Returns null for non-web
 * schemes and loopback destinations.
 */
export function parseRequestURLFast(raw: string): ParsedRequestURL | null {
  if (!raw || raw.length < 7) {
    return null;
  }
  let schemeEnd = -1;
  const limit = Math.min(raw.length - 2, 8);
  for (let i = 0; i < limit; i++) {
    if (raw.charCodeAt(i) === 58 && raw.charCodeAt(i + 1) === 47 && raw.charCodeAt(i + 2) === 47) {
      schemeEnd = i;
      break;
    }
  }
  if (schemeEnd < 2 || !isWebScheme(raw.slice(0, schemeEnd))) {
    return null;
  }

  let hostAndRest = raw.slice(schemeEnd + 3);
  let authEnd = hostAndRest.length;
  for (let i = 0; i < hostAndRest.length; i++) {
    const c = hostAndRest.charCodeAt(i);
    if (c === 47 || c === 63 || c === 35) {
      authEnd = i;
      break;
    }
  }
  if (authEnd === 0) return null;

  let auth = hostAndRest.slice(0, authEnd);
  const at = auth.lastIndexOf('@');
  if (at >= 0) {
    const hostStart = at + 1;
    auth = auth.slice(hostStart);
    hostAndRest = hostAndRest.slice(hostStart);
    authEnd -= hostStart;
  }
  if (authEnd === 0) return null;

  let rawHost = '';
  let rawHostEnd = authEnd;
  if (auth.charCodeAt(0) === 91) {
    const closeIdx = auth.indexOf(']');
    if (closeIdx <= 1) return null;
    rawHost = auth.slice(1, closeIdx);
    rawHostEnd = closeIdx + 1;
  } else {
    const colon = auth.lastIndexOf(':');
    if (colon >= 0) {
      rawHost = auth.slice(0, colon);
      rawHostEnd = colon;
    } else {
      rawHost = auth;
      rawHostEnd = authEnd;
    }
  }

  let end = rawHost.length;
  while (end > 0 && rawHost.charCodeAt(end - 1) === 46) {
    end--;
  }
  if (end === 0) return null;
  if (end !== rawHost.length) {
    rawHost = rawHost.slice(0, end);
  }

  const host = rawHost.toLowerCase();
  if (isLoopbackHost(host)) {
    return null;
  }

  return {
    host,
    hostAndRest,
    afterHostRaw: hostAndRest.slice(rawHostEnd),
    pathAndQuery: hostAndRest.slice(authEnd),
  };
}

/**
 * Fast page host extractor matching Go's extractHostFast.
 */
export function extractHostFast(raw: string): string {
  if (!raw) return '';
  let schemeEnd = -1;
  const limit = Math.min(raw.length - 2, 16);
  for (let i = 0; i < limit; i++) {
    if (raw.charCodeAt(i) === 58 && raw.charCodeAt(i + 1) === 47 && raw.charCodeAt(i + 2) === 47) {
      schemeEnd = i;
      break;
    }
  }
  if (schemeEnd > 0) {
    if (!isWebScheme(raw.slice(0, schemeEnd))) {
      return '';
    }
    const rest = raw.slice(schemeEnd + 3);
    let authEnd = rest.length;
    for (let i = 0; i < rest.length; i++) {
      const c = rest.charCodeAt(i);
      if (c === 47 || c === 63 || c === 35) {
        authEnd = i;
        break;
      }
    }
    if (authEnd === 0) return '';
    let auth = rest.slice(0, authEnd);
    const at = auth.lastIndexOf('@');
    if (at >= 0) {
      auth = auth.slice(at + 1);
    }
    if (!auth) return '';
    let host = '';
    if (auth.charCodeAt(0) === 91) {
      const closeIdx = auth.indexOf(']');
      if (closeIdx <= 1) return '';
      host = auth.slice(1, closeIdx);
    } else {
      const colon = auth.lastIndexOf(':');
      host = colon >= 0 ? auth.slice(0, colon) : auth;
    }
    let end = host.length;
    while (end > 0 && host.charCodeAt(end - 1) === 46) {
      end--;
    }
    if (end === 0) return '';
    if (end !== host.length) {
      host = host.slice(0, end);
    }
    return host.toLowerCase();
  }
  return normalizeHost(raw);
}

/**
 * Computes eTLD+1 / registrable domain matching Go's registrableDomain.
 */
export function registrableDomain(host: string): string {
  if (!host) return '';
  const cached = registrableDomainCache.get(host);
  if (cached !== undefined) {
    return cached;
  }

  let result = host;
  const firstCode = host.charCodeAt(0);
  if (((firstCode >= 48 && firstCode <= 57) || host.includes(':')) && net.isIP(host) !== 0) {
    result = host;
  } else {
    const firstDot = host.indexOf('.');
    if (firstDot >= 0) {
      const labels = host.split('.');
      const n = labels.length;
      if (n >= 2) {
        // Check 3-label public suffixes (e.g. blogspot.co.uk, s3.amazonaws.com)
        if (n >= 3) {
          const suffix3 = `${labels[n - 3]}.${labels[n - 2]}.${labels[n - 1]}`;
          if (MULTI_LABEL_PUBLIC_SUFFIXES.has(suffix3)) {
            result = n > 3 ? `${labels[n - 4]}.${suffix3}` : host;
            cacheRegistrableDomain(host, result);
            return result;
          }
        }
        // Check 2-label public suffixes (e.g. co.uk, com.au, com.mv, github.io)
        const suffix2 = `${labels[n - 2]}.${labels[n - 1]}`;
        if (MULTI_LABEL_PUBLIC_SUFFIXES.has(suffix2)) {
          result = n > 2 ? `${labels[n - 3]}.${suffix2}` : host;
          cacheRegistrableDomain(host, result);
          return result;
        }
        // Check wildcard PSL TLDs (e.g. *.ck except www.ck)
        const tld = labels[n - 1];
        if (WILDCARD_PUBLIC_SUFFIX_TLDS.has(tld) && !WILDCARD_PUBLIC_SUFFIX_EXCEPTIONS.has(suffix2)) {
          result = n > 2 ? `${labels[n - 3]}.${suffix2}` : host;
          cacheRegistrableDomain(host, result);
          return result;
        }
        // Standard single-label TLD => last 2 labels.
        result = suffix2;
      }
    }
  }

  cacheRegistrableDomain(host, result);
  return result;
}

function cacheRegistrableDomain(host: string, value: string): void {
  if (registrableDomainCache.size >= REGISTRABLE_DOMAIN_CACHE_MAX) {
    registrableDomainCache.clear();
  }
  registrableDomainCache.set(host, value);
}

function isThirdParty(ctx: MatchContext): boolean {
  if (ctx.computed) {
    return ctx.third;
  }
  ctx.computed = true;
  if (!ctx.pageHost || !ctx.reqHost || ctx.reqHost === ctx.pageHost) {
    ctx.third = false;
    return false;
  }
  ctx.third = registrableDomain(ctx.reqHost) !== registrableDomain(ctx.pageHost);
  return ctx.third;
}

/**
 * Normalizes Electron webRequest resourceType strings AND ABP/Go/CEF resource
 * type strings into a bitmask + isMainFrame flag matching Go's normalizeResourceType.
 */
export function normalizeResourceTypeMask(rt: string | undefined): { mask: number; isMainFrame: boolean } {
  if (!rt) {
    return { mask: RES_OTHER, isMainFrame: false };
  }
  // Handle Electron camelCase hot-path values directly before string manipulation.
  switch (rt) {
    case 'mainFrame':
      return { mask: RES_DOCUMENT, isMainFrame: true };
    case 'subFrame':
      return { mask: RES_SUBDOCUMENT, isMainFrame: false };
    case 'script':
      return { mask: RES_SCRIPT, isMainFrame: false };
    case 'image':
      return { mask: RES_IMAGE, isMainFrame: false };
    case 'stylesheet':
      return { mask: RES_STYLESHEET, isMainFrame: false };
    case 'xhr':
      return { mask: RES_XHR, isMainFrame: false };
    case 'ping':
    case 'cspReport':
      return { mask: RES_PING, isMainFrame: false };
    case 'media':
      return { mask: RES_MEDIA, isMainFrame: false };
    case 'font':
      return { mask: RES_FONT, isMainFrame: false };
    case 'object':
      return { mask: RES_OBJECT, isMainFrame: false };
    case 'webSocket':
      return { mask: RES_WEBSOCKET, isMainFrame: false };
    case 'other':
      return { mask: RES_OTHER, isMainFrame: false };
  }

  let s = rt.replace(/[ \t]+/g, '').toLowerCase();
  if (s.startsWith('rt_')) {
    s = s.slice(3);
  }
  switch (s) {
    case 'main_frame':
    case 'mainframe':
    case 'document':
    case 'navigation_preload_main_frame':
      return { mask: RES_DOCUMENT, isMainFrame: true };
    case 'sub_frame':
    case 'subframe':
    case 'subdocument':
    case 'frame':
    case 'iframe':
    case 'navigation_preload_sub_frame':
      return { mask: RES_SUBDOCUMENT, isMainFrame: false };
    case 'script':
    case 'worker':
    case 'shared_worker':
    case 'service_worker':
      return { mask: RES_SCRIPT, isMainFrame: false };
    case 'image':
    case 'img':
    case 'favicon':
      return { mask: RES_IMAGE, isMainFrame: false };
    case 'stylesheet':
    case 'css':
      return { mask: RES_STYLESHEET, isMainFrame: false };
    case 'xmlhttprequest':
    case 'xhr':
    case 'fetch':
      return { mask: RES_XHR, isMainFrame: false };
    case 'ping':
    case 'beacon':
    case 'csp_report':
    case 'cspreport':
      return { mask: RES_PING, isMainFrame: false };
    case 'media':
      return { mask: RES_MEDIA, isMainFrame: false };
    case 'font':
    case 'font_resource':
      return { mask: RES_FONT, isMainFrame: false };
    case 'object':
    case 'plugin_resource':
    case 'object_subrequest':
      return { mask: RES_OBJECT, isMainFrame: false };
    case 'websocket':
    case 'ws':
    case 'wss':
      return { mask: RES_WEBSOCKET, isMainFrame: false };
    default:
      return { mask: RES_OTHER, isMainFrame: false };
  }
}

function hostMatchesDomain(host: string, domain: string): boolean {
  if (host === domain) {
    return true;
  }
  if (
    host.length > domain.length &&
    host.charCodeAt(host.length - domain.length - 1) === 46 &&
    host.endsWith(domain)
  ) {
    return true;
  }
  return false;
}

function matchesDomainOptions(
  include: string[] | null,
  exclude: string[] | null,
  pageHost: string,
): boolean {
  const incLen = include ? include.length : 0;
  const excLen = exclude ? exclude.length : 0;
  if (incLen === 0 && excLen === 0) {
    return true;
  }
  if (!pageHost) {
    return incLen === 0;
  }
  let bestInc = 0;
  if (include) {
    for (let i = 0; i < incLen; i++) {
      const inc = include[i];
      if (inc.length > bestInc && hostMatchesDomain(pageHost, inc)) {
        bestInc = inc.length;
      }
    }
  }
  let bestExc = 0;
  if (exclude) {
    for (let i = 0; i < excLen; i++) {
      const exc = exclude[i];
      if (exc.length > bestExc && hostMatchesDomain(pageHost, exc)) {
        bestExc = exc.length;
      }
    }
  }
  if (incLen > 0) {
    return bestInc > 0 && bestInc > bestExc;
  }
  return bestExc === 0;
}

function matchesRuleOptions(
  rule: InternalRule,
  rtMask: number,
  pageHost: string,
  ctx: MatchContext,
): boolean {
  if (rule.includeTypes !== 0 && (rule.includeTypes & rtMask) === 0) {
    return false;
  }
  if (rule.excludeTypes !== 0 && (rule.excludeTypes & rtMask) !== 0) {
    return false;
  }
  if (rule.party !== PARTY_ANY) {
    const third = isThirdParty(ctx);
    if (rule.party === PARTY_THIRD && !third) {
      return false;
    }
    if (rule.party === PARTY_FIRST && third) {
      return false;
    }
  }
  if (rule.includeDomains !== null || rule.excludeDomains !== null) {
    if (!matchesDomainOptions(rule.includeDomains, rule.excludeDomains, pageHost)) {
      return false;
    }
  }
  return true;
}

function matchSegmentAt(text: string, pos: number, seg: string, matchCase: boolean): number {
  const tLen = text.length;
  const sLen = seg.length;
  for (let i = 0; i < sLen; i++) {
    const p = seg.charCodeAt(i);
    if (p === 94) {
      // '^' separator
      if (pos === tLen) {
        return i === sLen - 1 ? pos : -1;
      }
      if (!isSeparatorCode(text.charCodeAt(pos))) {
        return -1;
      }
      pos++;
      continue;
    }
    if (pos >= tLen) {
      return -1;
    }
    let c = text.charCodeAt(pos);
    if (!matchCase && c >= 65 && c <= 90) {
      c += 32;
    }
    if (c !== p) {
      return -1;
    }
    pos++;
  }
  return pos;
}

function matchSegmentAtEnd(text: string, minStart: number, seg: string, matchCase: boolean): boolean {
  const start = text.length - seg.length;
  if (start >= minStart) {
    if (matchSegmentAt(text, start, seg, matchCase) === text.length) {
      return true;
    }
  }
  if (seg.length > 0 && seg.charCodeAt(seg.length - 1) === 94) {
    const startEOF = text.length - (seg.length - 1);
    if (startEOF >= minStart) {
      if (matchSegmentAt(text, startEOF, seg, matchCase) === text.length) {
        return true;
      }
    }
  }
  return false;
}

function findSegment(text: string, from: number, seg: string, matchCase: boolean): number {
  const sLen = seg.length;
  if (sLen === 0) return from;
  let minLen = sLen;
  if (seg.charCodeAt(sLen - 1) === 94) {
    minLen--;
  }
  const limit = text.length - minLen;
  if (limit < from) return -1;

  const first = seg.charCodeAt(0);
  if (first === 94) {
    for (let pos = from; pos <= limit; pos++) {
      const endPos = matchSegmentAt(text, pos, seg, matchCase);
      if (endPos >= 0) return endPos;
    }
    return -1;
  }

  if (matchCase) {
    const firstChar = seg[0];
    for (let pos = from; pos <= limit; ) {
      const idx = text.indexOf(firstChar, pos);
      if (idx < 0 || idx > limit) return -1;
      const endPos = matchSegmentAt(text, idx, seg, true);
      if (endPos >= 0) return endPos;
      pos = idx + 1;
    }
    return -1;
  }

  const upperFirst = first >= 97 && first <= 122 ? first - 32 : first;
  for (let pos = from; pos <= limit; pos++) {
    const c = text.charCodeAt(pos);
    if (c !== first && c !== upperFirst) {
      continue;
    }
    const endPos = matchSegmentAt(text, pos, seg, false);
    if (endPos >= 0) return endPos;
  }
  return -1;
}

function matchSegments(
  text: string,
  segments: string[] | null,
  anchorStart: boolean,
  anchorEnd: boolean,
  matchCase: boolean,
): boolean {
  if (!segments || segments.length === 0) {
    return true;
  }
  if (segments.length === 1) {
    const seg = segments[0];
    if (anchorStart && anchorEnd) {
      return matchSegmentAt(text, 0, seg, matchCase) === text.length;
    }
    if (anchorStart) {
      return matchSegmentAt(text, 0, seg, matchCase) >= 0;
    }
    if (anchorEnd) {
      return matchSegmentAtEnd(text, 0, seg, matchCase);
    }
    return findSegment(text, 0, seg, matchCase) >= 0;
  }

  let pos: number;
  if (anchorStart) {
    pos = matchSegmentAt(text, 0, segments[0], matchCase);
    if (pos < 0) return false;
  } else {
    pos = findSegment(text, 0, segments[0], matchCase);
    if (pos < 0) return false;
  }

  const lastIdx = segments.length - 1;
  for (let i = 1; i < lastIdx; i++) {
    pos = findSegment(text, pos, segments[i], matchCase);
    if (pos < 0) return false;
  }

  const lastSeg = segments[lastIdx];
  if (anchorEnd) {
    return matchSegmentAtEnd(text, pos, lastSeg, matchCase);
  }
  return findSegment(text, pos, lastSeg, matchCase) >= 0;
}

function matchDomainAnchorPrefix(
  hostAndRest: string,
  segments: string[] | null,
  anchorEnd: boolean,
  matchCase: boolean,
): boolean {
  if (!hostAndRest || !segments || segments.length === 0) {
    return false;
  }
  let hostEnd = hostAndRest.length;
  for (let i = 0; i < hostAndRest.length; i++) {
    const c = hostAndRest.charCodeAt(i);
    if (c === 47 || c === 63 || c === 35 || c === 58) {
      hostEnd = i;
      break;
    }
  }
  for (let pos = 0; pos < hostEnd; ) {
    const slice = pos === 0 ? hostAndRest : hostAndRest.slice(pos);
    if (matchSegments(slice, segments, true, anchorEnd, matchCase)) {
      return true;
    }
    const dot = hostAndRest.indexOf('.', pos);
    if (dot < 0 || dot >= hostEnd) {
      break;
    }
    pos = dot + 1;
  }
  return false;
}

function matchesDomainAnchored(
  rule: InternalRule,
  afterHostRaw: string,
  pathAndQuery: string,
  rtMask: number,
  pageHost: string,
  ctx: MatchContext,
): boolean {
  if (!matchesRuleOptions(rule, rtMask, pageHost, ctx)) {
    return false;
  }
  if (!rule.segments || rule.segments.length === 0) {
    return true;
  }
  const target = rule.matchRawAfterHost ? afterHostRaw : pathAndQuery;
  return matchSegments(target, rule.segments, rule.anchorStart, rule.anchorEnd, rule.matchCase);
}

function matchesURLRule(
  rule: InternalRule,
  fullURL: string,
  hostAndRest: string,
  rtMask: number,
  pageHost: string,
  ctx: MatchContext,
): boolean {
  if (!matchesRuleOptions(rule, rtMask, pageHost, ctx)) {
    return false;
  }
  if (rule.domainAnchor) {
    return matchDomainAnchorPrefix(hostAndRest, rule.segments, rule.anchorEnd, rule.matchCase);
  }
  return matchSegments(fullURL, rule.segments, rule.anchorStart, rule.anchorEnd, rule.matchCase);
}

function extractIndexToken(
  segments: string[] | null,
  anchorStart: boolean,
  anchorEnd: boolean,
): string {
  if (!segments || segments.length === 0) return '';
  let best = '';
  let bestCommon = true;
  for (let si = 0; si < segments.length; si++) {
    const seg = segments[si];
    const n = seg.length;
    for (let i = 0; i < n; ) {
      if (!isAlphaNumCode(seg.charCodeAt(i))) {
        i++;
        continue;
      }
      const start = i;
      while (i < n && isAlphaNumCode(seg.charCodeAt(i))) {
        i++;
      }
      const end = i;
      if (end - start < 3) continue;
      const leftBounded = start > 0 || (si === 0 && anchorStart);
      const rightBounded = end < n || (si === segments.length - 1 && anchorEnd);
      if (!leftBounded || !rightBounded) continue;

      const tok = seg.slice(start, end).toLowerCase();
      const common = COMMON_URL_TOKENS.has(tok);
      if (!best || (bestCommon && !common) || (bestCommon === common && tok.length > best.length)) {
        best = tok;
        bestCommon = common;
      }
    }
  }
  return best;
}

class CompiledMatcherSet {
  readonly size: number;
  private readonly tokenIndex = new Map<string, InternalRule[]>();
  private readonly fallback: InternalRule[] = [];

  constructor(rules: InternalRule[]) {
    this.size = rules.length;
    for (let i = 0; i < rules.length; i++) {
      const r = rules[i];
      if (!r.domainAnchor) {
        const tok = extractIndexToken(r.segments, r.anchorStart, r.anchorEnd);
        if (tok) {
          let bucket = this.tokenIndex.get(tok);
          if (!bucket) {
            bucket = [];
            this.tokenIndex.set(tok, bucket);
          }
          bucket.push(r);
          continue;
        }
      }
      this.fallback.push(r);
    }
  }

  matches(
    fullURL: string,
    hostAndRest: string,
    rtMask: number,
    pageHost: string,
    ctx: MatchContext,
  ): boolean {
    if (this.size === 0) return false;

    if (this.tokenIndex.size > 0) {
      const n = fullURL.length;
      for (let i = 0; i < n; ) {
        if (!isAlphaNumCode(fullURL.charCodeAt(i))) {
          i++;
          continue;
        }
        const start = i;
        let hasUpper = false;
        while (i < n && isAlphaNumCode(fullURL.charCodeAt(i))) {
          const c = fullURL.charCodeAt(i);
          if (c >= 65 && c <= 90) {
            hasUpper = true;
          }
          i++;
        }
        if (i - start < 3) continue;
        const rawTok = fullURL.slice(start, i);
        const tok = hasUpper ? rawTok.toLowerCase() : rawTok;
        const bucket = this.tokenIndex.get(tok);
        if (bucket) {
          for (let j = 0; j < bucket.length; j++) {
            if (matchesURLRule(bucket[j], fullURL, hostAndRest, rtMask, pageHost, ctx)) {
              return true;
            }
          }
        }
      }
    }

    for (let i = 0; i < this.fallback.length; i++) {
      if (matchesURLRule(this.fallback[i], fullURL, hostAndRest, rtMask, pageHost, ctx)) {
        return true;
      }
    }
    return false;
  }
}

function toInternalRule(raw: CompiledAdBlockRule): InternalRule {
  const matchCase = Boolean(raw.matchCase);
  let segments: string[] | null = null;
  if (Array.isArray(raw.segments) && raw.segments.length > 0) {
    segments = matchCase
      ? raw.segments.slice()
      : raw.segments.map((s) => s.toLowerCase());
  }
  const includeDomains =
    Array.isArray(raw.includeDomains) && raw.includeDomains.length > 0
      ? raw.includeDomains.map((d) => d.toLowerCase())
      : null;
  const excludeDomains =
    Array.isArray(raw.excludeDomains) && raw.excludeDomains.length > 0
      ? raw.excludeDomains.map((d) => d.toLowerCase())
      : null;

  return {
    segments,
    anchorStart: Boolean(raw.anchorStart),
    anchorEnd: Boolean(raw.anchorEnd),
    domainAnchor: Boolean(raw.domainAnchor),
    matchRawAfterHost: Boolean(raw.matchRawAfterHost),
    matchCase,
    party: typeof raw.party === 'number' ? raw.party : PARTY_ANY,
    includeTypes: typeof raw.includeTypes === 'number' ? raw.includeTypes : 0,
    excludeTypes: typeof raw.excludeTypes === 'number' ? raw.excludeTypes : 0,
    includeDomains,
    excludeDomains,
  };
}

function compileDomainRuleMap(
  raw: Record<string, CompiledAdBlockRule[]> | undefined,
): Map<string, InternalRule[]> {
  const out = new Map<string, InternalRule[]>();
  if (!raw || typeof raw !== 'object') {
    return out;
  }
  for (const [domain, rules] of Object.entries(raw)) {
    if (!domain || !Array.isArray(rules) || rules.length === 0) continue;
    const key = domain.toLowerCase();
    const compiled = new Array<InternalRule>(rules.length);
    for (let i = 0; i < rules.length; i++) {
      compiled[i] = toInternalRule(rules[i]);
    }
    out.set(key, compiled);
  }
  return out;
}

function compileRuleList(raw: CompiledAdBlockRule[] | undefined): CompiledMatcherSet {
  if (!Array.isArray(raw) || raw.length === 0) {
    return new CompiledMatcherSet([]);
  }
  const compiled = new Array<InternalRule>(raw.length);
  for (let i = 0; i < raw.length; i++) {
    compiled[i] = toInternalRule(raw[i]);
  }
  return new CompiledMatcherSet(compiled);
}

/**
 * High-speed synchronous in-process ad-block matcher driven by compiled
 * snapshots pushed from Go's internal/browser/adblock.Engine.
 */
export class AdBlockMatcher {
  private version = 0;
  private hasSnapshot = false;
  private enabled = false;
  private allowlist = new Set<string>();
  private plainBlockDomains = new Set<string>();
  private plainAllowDomains = new Set<string>();
  private optBlockDomains = new Map<string, InternalRule[]>();
  private optAllowDomains = new Map<string, InternalRule[]>();
  private docAllowDomains = new Map<string, InternalRule[]>();
  private docAllowPatterns = new CompiledMatcherSet([]);
  private patternBlock = new CompiledMatcherSet([]);
  private patternAllow = new CompiledMatcherSet([]);

  getVersion(): number {
    return this.version;
  }

  isEnabled(): boolean {
    return this.enabled;
  }

  /**
   * Atomically replaces the active compiled rule table from a Go snapshot.
   * Ignores stale snapshots whose positive version is lower than the currently
   * applied version. Returns true if the snapshot was applied (or already active).
   */
  applySnapshot(snap: CompiledAdBlockSnapshot | null | undefined): boolean {
    if (!snap || typeof snap !== 'object') {
      return false;
    }
    const nextVersion = typeof snap.version === 'number' && Number.isFinite(snap.version) ? snap.version : 0;
    if (nextVersion > 0 && this.hasSnapshot && nextVersion < this.version) {
      return false;
    }
    if (nextVersion > 0 && this.hasSnapshot && nextVersion === this.version) {
      return true;
    }

    const allowlist = new Set<string>();
    if (Array.isArray(snap.allowlist)) {
      for (let i = 0; i < snap.allowlist.length; i++) {
        const h = normalizeHost(snap.allowlist[i]);
        if (h) allowlist.add(h);
      }
    }

    const plainBlock = new Set<string>();
    if (Array.isArray(snap.plainBlockDomains)) {
      for (let i = 0; i < snap.plainBlockDomains.length; i++) {
        const d = snap.plainBlockDomains[i];
        if (d) plainBlock.add(d.toLowerCase());
      }
    }

    const plainAllow = new Set<string>();
    if (Array.isArray(snap.plainAllowDomains)) {
      for (let i = 0; i < snap.plainAllowDomains.length; i++) {
        const d = snap.plainAllowDomains[i];
        if (d) plainAllow.add(d.toLowerCase());
      }
    }

    this.enabled = Boolean(snap.enabled);
    this.allowlist = allowlist;
    this.plainBlockDomains = plainBlock;
    this.plainAllowDomains = plainAllow;
    this.optBlockDomains = compileDomainRuleMap(snap.optBlockDomains);
    this.optAllowDomains = compileDomainRuleMap(snap.optAllowDomains);
    this.docAllowDomains = compileDomainRuleMap(snap.docAllowDomains);
    this.docAllowPatterns = compileRuleList(snap.docAllowPatterns);
    this.patternBlock = compileRuleList(snap.patternBlock);
    this.patternAllow = compileRuleList(snap.patternAllow);
    this.version = nextVersion;
    this.hasSnapshot = true;
    return true;
  }

  /**
   * Synchronously evaluates whether requestURL (loaded by pageURL with the
   * given Electron or ABP resourceType) should be blocked.
   */
  shouldBlock(requestURL: string, pageURL: string, resourceType: string | undefined): boolean {
    if (!this.enabled) {
      return false;
    }

    const { mask: rtMask, isMainFrame } = normalizeResourceTypeMask(resourceType);
    if (isMainFrame) {
      return false;
    }

    const parsed = parseRequestURLFast(requestURL);
    if (!parsed) {
      return false;
    }

    const pageHost = extractHostFast(pageURL);
    if (pageHost && this.isHostAllowlisted(pageHost)) {
      return false;
    }

    const { host: reqHost, hostAndRest, afterHostRaw, pathAndQuery } = parsed;
    const ctx: MatchContext = {
      reqHost,
      pageHost,
      computed: false,
      third: false,
    };

    // Step 1: Check block rules first so benign requests skip exception scans.
    let blocked = false;
    for (let suffix = reqHost; ; ) {
      if (this.plainBlockDomains.has(suffix)) {
        blocked = true;
        break;
      }
      const rules = this.optBlockDomains.get(suffix);
      if (rules) {
        for (let i = 0; i < rules.length; i++) {
          if (matchesDomainAnchored(rules[i], afterHostRaw, pathAndQuery, rtMask, pageHost, ctx)) {
            blocked = true;
            break;
          }
        }
        if (blocked) break;
      }
      const dot = suffix.indexOf('.');
      if (dot < 0) break;
      suffix = suffix.slice(dot + 1);
      if (!suffix) break;
    }

    if (!blocked) {
      blocked = this.patternBlock.matches(requestURL, hostAndRest, rtMask, pageHost, ctx);
    }
    if (!blocked) {
      return false;
    }

    // Step 2: Check exception rules (always take precedence over block rules).
    if (this.isDocumentExcepted(pageURL, pageHost)) {
      return false;
    }

    for (let suffix = reqHost; ; ) {
      if (this.plainAllowDomains.has(suffix)) {
        return false;
      }
      const rules = this.optAllowDomains.get(suffix);
      if (rules) {
        for (let i = 0; i < rules.length; i++) {
          if (matchesDomainAnchored(rules[i], afterHostRaw, pathAndQuery, rtMask, pageHost, ctx)) {
            return false;
          }
        }
      }
      const dot = suffix.indexOf('.');
      if (dot < 0) break;
      suffix = suffix.slice(dot + 1);
      if (!suffix) break;
    }

    if (this.patternAllow.matches(requestURL, hostAndRest, rtMask, pageHost, ctx)) {
      return false;
    }

    return true;
  }

  private isHostAllowlisted(host: string): boolean {
    if (this.allowlist.size === 0 || !host) {
      return false;
    }
    for (let suffix = host; ; ) {
      if (this.allowlist.has(suffix)) {
        return true;
      }
      const dot = suffix.indexOf('.');
      if (dot < 0) break;
      suffix = suffix.slice(dot + 1);
      if (!suffix) break;
    }
    return false;
  }

  private isDocumentExcepted(pageURL: string, pageHost: string): boolean {
    if (!pageHost || (this.docAllowDomains.size === 0 && this.docAllowPatterns.size === 0)) {
      return false;
    }
    const parsedPage = parseRequestURLFast(pageURL);
    const hostAndRest = parsedPage ? parsedPage.hostAndRest : '';
    const afterHostRaw = parsedPage ? parsedPage.afterHostRaw : '';
    const pathAndQuery = parsedPage ? parsedPage.pathAndQuery : '';
    const ctx: MatchContext = {
      reqHost: pageHost,
      pageHost,
      computed: true,
      third: false,
    };

    if (this.docAllowDomains.size > 0) {
      for (let suffix = pageHost; ; ) {
        const rules = this.docAllowDomains.get(suffix);
        if (rules) {
          for (let i = 0; i < rules.length; i++) {
            if (matchesDomainAnchored(rules[i], afterHostRaw, pathAndQuery, RES_DOCUMENT, pageHost, ctx)) {
              return true;
            }
          }
        }
        const dot = suffix.indexOf('.');
        if (dot < 0) break;
        suffix = suffix.slice(dot + 1);
        if (!suffix) break;
      }
    }

    if (this.docAllowPatterns.size > 0 && pageURL) {
      return this.docAllowPatterns.matches(pageURL, hostAndRest, RES_DOCUMENT, pageHost, ctx);
    }
    return false;
  }
}

export interface AdBlockTelemetryBatcherOptions {
  /** Flush cadence in milliseconds when pending deltas are non-empty. Defaults to 300ms. */
  flushIntervalMs?: number;
  /** Callback invoked with a non-empty map of tabId -> blocked delta. Return false if delivery could not be sent. */
  onFlush: (counts: Record<string, number>) => boolean | void;
}

/**
 * Coalesces per-tab blocked-request counts locally in Electron and flushes
 * deltas back to Go on a timer (and explicitly on tab close/shutdown) to keep
 * UI badge counts accurate without per-request RPC chatter.
 */
export class AdBlockTelemetryBatcher {
  private readonly flushIntervalMs: number;
  private readonly onFlush: (counts: Record<string, number>) => boolean | void;
  private readonly pending = new Map<string, number>();
  private timer: NodeJS.Timeout | null = null;
  private disposed = false;

  constructor(options: AdBlockTelemetryBatcherOptions) {
    this.flushIntervalMs = Math.max(10, options.flushIntervalMs ?? 300);
    this.onFlush = options.onFlush;
  }

  record(tabId: string, count = 1): void {
    if (this.disposed || !tabId || count <= 0) {
      return;
    }
    this.pending.set(tabId, (this.pending.get(tabId) ?? 0) + count);
    this.scheduleTimer();
  }

  pendingCount(tabId: string): number {
    return this.pending.get(tabId) ?? 0;
  }

  pendingTotal(): number {
    let total = 0;
    for (const v of this.pending.values()) {
      total += v;
    }
    return total;
  }

  /**
   * Drops pending un-flushed counts for a tab (e.g., on main-frame navigation
   * when Go resets the tab's blocked counter so stale pre-navigation deltas do
   * not race ResetTab).
   */
  resetTab(tabId: string): void {
    if (!tabId) return;
    this.pending.delete(tabId);
    if (this.pending.size === 0) {
      this.clearTimer();
    }
  }

  /** Flushes pending counts for a single tab immediately (e.g., before tab close). */
  flushTab(tabId: string): boolean {
    if (!tabId) return false;
    const count = this.pending.get(tabId);
    if (!count || count <= 0) {
      return false;
    }
    this.pending.delete(tabId);
    if (this.pending.size === 0) {
      this.clearTimer();
    }
    const result = this.onFlush({ [tabId]: count });
    return result !== false;
  }

  /**
   * Flushes all pending tab deltas. If onFlush returns false and forceDrop is
   * false, unsent deltas are retained for the next flush cycle.
   */
  flush(forceDrop = false): boolean {
    this.clearTimer();
    if (this.pending.size === 0) {
      return false;
    }
    const snapshot: Record<string, number> = {};
    for (const [tabId, count] of this.pending.entries()) {
      if (count > 0) {
        snapshot[tabId] = count;
      }
    }
    this.pending.clear();
    if (Object.keys(snapshot).length === 0) {
      return false;
    }
    const delivered = this.onFlush(snapshot);
    if (delivered === false && !forceDrop && !this.disposed) {
      for (const [tabId, count] of Object.entries(snapshot)) {
        this.pending.set(tabId, (this.pending.get(tabId) ?? 0) + count);
      }
      this.scheduleTimer();
      return false;
    }
    return true;
  }

  dispose(): void {
    this.disposed = true;
    this.clearTimer();
    this.pending.clear();
  }

  private scheduleTimer(): void {
    if (this.timer !== null || this.disposed) {
      return;
    }
    this.timer = setTimeout(() => {
      this.timer = null;
      this.flush(false);
    }, this.flushIntervalMs);
    if (typeof this.timer.unref === 'function') {
      this.timer.unref();
    }
  }

  private clearTimer(): void {
    if (this.timer !== null) {
      clearTimeout(this.timer);
      this.timer = null;
    }
  }
}
