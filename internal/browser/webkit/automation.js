(() => {
  'use strict';

  if (window.__edzetWKAutomation && window.__edzetWKAutomation.__installed) {
    return;
  }

  const MAX_VISIBLE_TEXT_BYTES = 20000;
  const DEFAULT_MAX_NODES = 4000;
  const REF_PREFIX = 'aria-ref=';
  const OVERLAY_HOST_ID = 'edzet-annotation-overlay-root';

  let refNamespace = 't';
  let refGeneration = 1;
  let refSeq = 0;
  let refMap = new Map(); // ref -> WeakRef(Element)
  let elToRef = new WeakMap(); // Element -> ref

  let pageMuted = false;
  let muteObserver = null;
  let lastFaviconURL = '';

  function postMeta(obj) {
    try {
      if (window.webkit && window.webkit.messageHandlers && window.webkit.messageHandlers.edzetMeta) {
        window.webkit.messageHandlers.edzetMeta.postMessage(JSON.stringify(obj));
      }
    } catch (_) {}
  }

  // --- Muted media enforcement (no private WebKit SPI) ---

  function enforceMutedOnTree(root) {
    if (!pageMuted || !root || !root.querySelectorAll) return;
    try {
      const media = root.querySelectorAll('video, audio');
      for (let i = 0; i < media.length; i++) {
        const m = media[i];
        if (!m.muted) m.muted = true;
      }
    } catch (_) {}
  }

  function setMuted(muted) {
    pageMuted = Boolean(muted);
    try {
      const media = document.querySelectorAll('video, audio');
      for (let i = 0; i < media.length; i++) {
        media[i].muted = pageMuted;
      }
    } catch (_) {}

    if (pageMuted) {
      if (!muteObserver && typeof MutationObserver === 'function') {
        muteObserver = new MutationObserver((records) => {
          if (!pageMuted) return;
          for (let i = 0; i < records.length; i++) {
            const added = records[i].addedNodes;
            for (let j = 0; j < added.length; j++) {
              const node = added[j];
              if (!node || node.nodeType !== 1) continue;
              const tag = node.tagName;
              if (tag === 'VIDEO' || tag === 'AUDIO') {
                node.muted = true;
              } else {
                enforceMutedOnTree(node);
              }
            }
          }
        });
        const target = document.documentElement || document;
        try {
          muteObserver.observe(target, { childList: true, subtree: true });
        } catch (_) {}
      }
    } else if (muteObserver) {
      try { muteObserver.disconnect(); } catch (_) {}
      muteObserver = null;
    }
    return { muted: pageMuted };
  }

  document.addEventListener('play', (evt) => {
    if (!pageMuted) return;
    const t = evt && evt.target;
    if (t && (t.tagName === 'VIDEO' || t.tagName === 'AUDIO')) {
      t.muted = true;
    }
  }, true);

  document.addEventListener('volumechange', (evt) => {
    if (!pageMuted) return;
    const t = evt && evt.target;
    if (t && (t.tagName === 'VIDEO' || t.tagName === 'AUDIO') && !t.muted) {
      t.muted = true;
    }
  }, true);

  // --- Favicon observer ---

  function resolveFaviconURL() {
    try {
      const links = document.querySelectorAll('link[rel]');
      let best = '';
      let bestScore = -1;
      for (let i = 0; i < links.length; i++) {
        const el = links[i];
        const rel = String(el.getAttribute('rel') || '').toLowerCase();
        if (!rel.includes('icon')) continue;
        const href = el.getAttribute('href');
        if (!href) continue;
        let score = 1;
        if (rel === 'icon' || rel === 'shortcut icon') score = 3;
        else if (rel.includes('apple-touch-icon')) score = 2;
        if (score > bestScore) {
          try {
            best = new URL(href, document.baseURI).href;
            bestScore = score;
          } catch (_) {}
        }
      }
      if (best) return best;
      if (location.protocol === 'http:' || location.protocol === 'https:') {
        return new URL('/favicon.ico', location.origin).href;
      }
    } catch (_) {}
    return '';
  }

  function emitFaviconIfChanged() {
    const next = resolveFaviconURL();
    if (next && next !== lastFaviconURL) {
      lastFaviconURL = next;
      postMeta({ type: 'favicon', url: next });
    }
  }

  function startFaviconObserver() {
    emitFaviconIfChanged();
    if (typeof MutationObserver !== 'function') return;
    const head = document.head;
    if (!head) return;
    try {
      const obs = new MutationObserver(() => emitFaviconIfChanged());
      obs.observe(head, { childList: true, subtree: true, attributes: true, attributeFilter: ['href', 'rel'] });
    } catch (_) {}
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', startFaviconObserver, { once: true });
  } else {
    startFaviconObserver();
  }
  window.addEventListener('load', emitFaviconIfChanged, { once: true });

  // --- Ref Store (Map<ref, WeakRef<Element>>) ---

  function initRefStore(ns, gen) {
    if (typeof ns === 'string' && ns.length > 0) {
      refNamespace = ns;
    }
    const parsedGen = Number(gen);
    if (Number.isFinite(parsedGen) && parsedGen > refGeneration) {
      refGeneration = Math.floor(parsedGen);
      refSeq = 0;
      refMap = new Map();
      elToRef = new WeakMap();
    }
  }

  function invalidateRefs(epoch) {
    const e = Number(epoch);
    if (Number.isFinite(e) && e > refGeneration) {
      refGeneration = Math.floor(e);
    } else {
      refGeneration++;
    }
    refSeq = 0;
    refMap = new Map();
    elToRef = new WeakMap();
    return { generation: refGeneration };
  }

  function assignRef(el) {
    const existing = elToRef.get(el);
    if (existing) {
      const wr = refMap.get(existing);
      if (wr && wr.deref() === el) {
        return existing;
      }
    }
    refSeq++;
    const ref = REF_PREFIX + 'wk' + refNamespace + '-' + refGeneration + '-' + refSeq;
    refMap.set(ref, new WeakRef(el));
    elToRef.set(el, ref);
    return ref;
  }

  function parseRefString(raw) {
    if (typeof raw !== 'string') return null;
    let s = raw.trim();
    if (!s) return null;
    if (s.startsWith(REF_PREFIX)) {
      s = s.slice(REF_PREFIX.length);
    }
    const m = /^wk([A-Za-z0-9_]+)-([0-9]+)-([0-9]+)$/.exec(s);
    if (!m) {
      // Also recognize CDP or other foreign refs as stale/invalid.
      const foreign = /^([A-Za-z0-9_]+)-([0-9]+)-([0-9]+)$/.exec(s);
      if (foreign) {
        return { canonical: REF_PREFIX + s, ns: foreign[1], gen: Number(foreign[2]), seq: Number(foreign[3]), foreign: true };
      }
      return null;
    }
    return {
      canonical: REF_PREFIX + s,
      ns: m[1],
      gen: Number(m[2]),
      seq: Number(m[3]),
      foreign: false
    };
  }

  function resolveRefElement(rawRef) {
    const parsed = parseRefString(rawRef);
    if (!parsed) {
      return { errorCode: 'invalid_ref', error: 'invalid element ref: ' + String(rawRef) };
    }
    if (parsed.foreign) {
      return { errorCode: 'stale_ref', error: 'element ref belongs to a previous engine or snapshot; capture a new snapshot' };
    }
    if (parsed.ns === refNamespace && parsed.gen !== refGeneration) {
      return { errorCode: 'stale_ref', error: 'element ref ' + parsed.canonical + ' is stale (generation ' + parsed.gen + ', current ' + refGeneration + '); capture a new snapshot' };
    }
    const wr = refMap.get(parsed.canonical);
    if (!wr) {
      return { errorCode: 'stale_ref', error: 'element ref ' + parsed.canonical + ' is no longer active; capture a new snapshot' };
    }
    const el = wr.deref();
    if (!el || !el.isConnected) {
      return { errorCode: 'stale_ref', error: 'element for ' + parsed.canonical + ' is disconnected; capture a new snapshot' };
    }
    return { element: el };
  }

  // --- DOM / ARIA Snapshot Builder ---

  const SKIP_TAGS = new Set([
    'SCRIPT', 'STYLE', 'NOSCRIPT', 'TEMPLATE', 'META', 'LINK', 'HEAD', 'TITLE', 'BASE', 'BR', 'WBR'
  ]);

  const INTERACTIVE_ROLES = new Set([
    'button', 'link', 'textbox', 'searchbox', 'combobox', 'listbox', 'option',
    'checkbox', 'radio', 'switch', 'slider', 'spinbutton', 'tab', 'menuitem',
    'menuitemcheckbox', 'menuitemradio', 'treeitem'
  ]);

  const LANDMARK_OR_STRUCTURAL_ROLES = new Set([
    'heading', 'navigation', 'main', 'header', 'footer', 'complementary', 'banner',
    'contentinfo', 'form', 'region', 'dialog', 'alertdialog', 'alert', 'status',
    'article', 'list', 'listitem', 'table', 'row', 'cell', 'columnheader',
    'rowheader', 'img', 'figure', 'tabpanel', 'menu', 'toolbar', 'group', 'search'
  ]);

  function isEdzetOverlayNode(el) {
    if (!el || el.nodeType !== 1) return false;
    if (el.id === OVERLAY_HOST_ID) return true;
    if (el.hasAttribute && (el.hasAttribute('data-edzet-overlay') || el.hasAttribute('data-edzet-cosmetic'))) {
      return true;
    }
    return false;
  }

  function isElementVisible(el) {
    if (!el || el.nodeType !== 1) return false;
    if (el.hidden) return false;
    if (el.getAttribute('aria-hidden') === 'true') return false;
    try {
      const win = el.ownerDocument && el.ownerDocument.defaultView ? el.ownerDocument.defaultView : window;
      const style = win.getComputedStyle(el);
      if (!style) return true;
      if (style.display === 'none' || style.visibility === 'hidden') return false;
      if (style.opacity === '0' && el.tagName !== 'INPUT') return false;
    } catch (_) {}
    return true;
  }

  function implicitRole(el) {
    const explicit = (el.getAttribute('role') || '').trim().toLowerCase();
    if (explicit) {
      const first = explicit.split(/\s+/)[0];
      if (first && first !== 'presentation' && first !== 'none') return first;
      return '';
    }
    const tag = el.tagName;
    switch (tag) {
      case 'A': return el.hasAttribute('href') ? 'link' : '';
      case 'BUTTON': return 'button';
      case 'TEXTAREA': return 'textbox';
      case 'SELECT': return el.multiple || (el.size && el.size > 1) ? 'listbox' : 'combobox';
      case 'OPTION': return 'option';
      case 'INPUT': {
        const type = (el.type || 'text').toLowerCase();
        switch (type) {
          case 'hidden': return '';
          case 'button':
          case 'submit':
          case 'reset':
          case 'image': return 'button';
          case 'checkbox': return 'checkbox';
          case 'radio': return 'radio';
          case 'range': return 'slider';
          case 'number': return 'spinbutton';
          case 'search': return 'searchbox';
          default: return 'textbox';
        }
      }
      case 'H1': case 'H2': case 'H3': case 'H4': case 'H5': case 'H6': return 'heading';
      case 'IMG': return el.getAttribute('alt') === '' ? '' : 'img';
      case 'NAV': return 'navigation';
      case 'MAIN': return 'main';
      case 'HEADER': return 'banner';
      case 'FOOTER': return 'contentinfo';
      case 'ASIDE': return 'complementary';
      case 'FORM': return 'form';
      case 'DIALOG': return 'dialog';
      case 'ARTICLE': return 'article';
      case 'UL': case 'OL': return 'list';
      case 'LI': return 'listitem';
      case 'TABLE': return 'table';
      case 'TR': return 'row';
      case 'TD': return 'cell';
      case 'TH': return 'columnheader';
      case 'SUMMARY': return 'button';
      default:
        if (el.isContentEditable) return 'textbox';
        return '';
    }
  }

  function isInteractive(el, role) {
    if (INTERACTIVE_ROLES.has(role)) return true;
    const tag = el.tagName;
    if (tag === 'BUTTON' || tag === 'INPUT' || tag === 'SELECT' || tag === 'TEXTAREA' || tag === 'SUMMARY') {
      return tag !== 'INPUT' || (el.type || '').toLowerCase() !== 'hidden';
    }
    if (tag === 'A' && el.hasAttribute('href')) return true;
    if (el.isContentEditable) return true;
    const ti = el.getAttribute('tabindex');
    if (ti !== null && ti !== '' && Number(ti) >= 0) return true;
    if (typeof el.onclick === 'function' || el.hasAttribute('onclick')) return true;
    return false;
  }

  function cleanText(str, maxLen) {
    if (!str) return '';
    const collapsed = String(str).replace(/\s+/g, ' ').trim();
    if (!maxLen || collapsed.length <= maxLen) return collapsed;
    return collapsed.slice(0, maxLen);
  }

  function accessibleName(el, role) {
    const ariaLabel = el.getAttribute('aria-label');
    if (ariaLabel && ariaLabel.trim()) return cleanText(ariaLabel, 240);

    const labelledBy = el.getAttribute('aria-labelledby');
    if (labelledBy && labelledBy.trim()) {
      const doc = el.ownerDocument || document;
      const parts = [];
      for (const id of labelledBy.trim().split(/\s+/)) {
        const refEl = doc.getElementById(id);
        if (refEl) {
          const t = cleanText(refEl.textContent, 160);
          if (t) parts.push(t);
        }
      }
      if (parts.length) return cleanText(parts.join(' '), 240);
    }

    const tag = el.tagName;
    if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') {
      if (el.labels && el.labels.length > 0) {
        const parts = [];
        for (let i = 0; i < el.labels.length; i++) {
          const t = cleanText(el.labels[i].textContent, 160);
          if (t) parts.push(t);
        }
        if (parts.length) return cleanText(parts.join(' '), 240);
      }
      if (tag === 'INPUT') {
        const type = (el.type || 'text').toLowerCase();
        if (type === 'submit' || type === 'button' || type === 'reset') {
          if (el.value) return cleanText(el.value, 160);
        }
        if (type === 'image' && el.alt) return cleanText(el.alt, 160);
      }
      const ph = el.getAttribute('placeholder');
      if (ph) return cleanText(ph, 160);
      const nameAttr = el.getAttribute('name');
      if (nameAttr) return cleanText(nameAttr, 120);
    }

    if (tag === 'IMG' || tag === 'AREA') {
      const alt = el.getAttribute('alt');
      if (alt) return cleanText(alt, 200);
    }

    if (role === 'button' || role === 'link' || role === 'heading' || role === 'tab' || role === 'menuitem' || role === 'option' || role === 'listitem' || role === 'cell' || role === 'columnheader') {
      const txt = cleanText(el.innerText || el.textContent, 240);
      if (txt) return txt;
    }

    const title = el.getAttribute('title');
    if (title) return cleanText(title, 200);

    return '';
  }

  function accessibleValue(el) {
    const tag = el.tagName;
    if (tag === 'INPUT') {
      const type = (el.type || 'text').toLowerCase();
      if (type === 'password') return el.value ? '[redacted]' : '';
      if (type === 'checkbox' || type === 'radio' || type === 'button' || type === 'submit' || type === 'reset') return '';
      return cleanText(el.value, 240);
    }
    if (tag === 'TEXTAREA') {
      return cleanText(el.value, 240);
    }
    if (tag === 'SELECT') {
      const opt = el.options && el.selectedIndex >= 0 ? el.options[el.selectedIndex] : null;
      return opt ? cleanText(opt.text || opt.value, 200) : cleanText(el.value, 200);
    }
    if (el.isContentEditable) {
      return cleanText(el.textContent, 240);
    }
    const ariaVal = el.getAttribute('aria-valuetext') || el.getAttribute('aria-valuenow');
    return ariaVal ? cleanText(ariaVal, 120) : '';
  }

  function truncateUTF8Bytes(str, maxBytes) {
    if (!str) return '';
    if (typeof TextEncoder !== 'function') {
      return str.slice(0, maxBytes);
    }
    const enc = new TextEncoder();
    const bytes = enc.encode(str);
    if (bytes.length <= maxBytes) return str;
    let end = maxBytes;
    while (end > 0 && (bytes[end] & 0xc0) === 0x80) {
      end--;
    }
    return new TextDecoder().decode(bytes.subarray(0, end));
  }

  function snapshot(opts) {
    opts = opts || {};
    if (opts.namespace) {
      initRefStore(opts.namespace, opts.generation);
    }
    const interactiveOnly = Boolean(opts.interactiveOnly);
    const maxDepth = Number(opts.maxDepth) > 0 ? Number(opts.maxDepth) : 0;
    const maxNodes = Number(opts.maxNodes) > 0 ? Math.min(Number(opts.maxNodes), 10000) : DEFAULT_MAX_NODES;
    const includeText = Boolean(opts.includeText);
    const includeBounds = Boolean(opts.includeBounds);

    let rootEl = document.body || document.documentElement;
    if (opts.selector && typeof opts.selector === 'string' && opts.selector.trim()) {
      rootEl = document.querySelector(opts.selector.trim());
      if (!rootEl) {
        return { errorCode: 'not_found', error: 'selector not found: ' + opts.selector };
      }
    }

    let nodeCount = 0;
    let truncated = false;

    function walkChildren(parentNode, depth) {
      const out = [];
      if (!parentNode || truncated) return out;
      if (maxDepth > 0 && depth > maxDepth) return out;

      const children = parentNode.children || [];
      for (let i = 0; i < children.length; i++) {
        if (truncated) break;
        const child = children[i];
        const built = walkElement(child, depth);
        if (Array.isArray(built)) {
          for (let j = 0; j < built.length; j++) out.push(built[j]);
        } else if (built) {
          out.push(built);
        }
      }
      return out;
    }

    function walkElement(el, depth) {
      if (!el || el.nodeType !== 1 || truncated) return null;
      if (SKIP_TAGS.has(el.tagName) || isEdzetOverlayNode(el)) return null;
      if (!isElementVisible(el)) return null;

      let childNodes = [];
      if (el.shadowRoot) {
        childNodes = childNodes.concat(walkChildren(el.shadowRoot, depth + 1));
      }
      if (el.tagName === 'IFRAME') {
        try {
          if (el.contentDocument && el.contentDocument.body) {
            childNodes = childNodes.concat(walkChildren(el.contentDocument.body, depth + 1));
          }
        } catch (_) {
          // Cross-origin iframe: isolated by WebKit security model.
        }
      }
      childNodes = childNodes.concat(walkChildren(el, depth + 1));

      const role = implicitRole(el);
      const interactive = isInteractive(el, role);
      const focused = (el.ownerDocument && el.ownerDocument.activeElement === el);
      const name = accessibleName(el, role);
      const includeSelf = interactive || focused || (!interactiveOnly && (LANDMARK_OR_STRUCTURAL_ROLES.has(role) || (role && name)));

      if (!includeSelf) {
        return childNodes;
      }

      if (nodeCount >= maxNodes) {
        truncated = true;
        return null;
      }
      nodeCount++;

      const node = {
        role: role || el.tagName.toLowerCase(),
        tag: el.tagName.toLowerCase()
      };
      if (interactive || focused) {
        node.ref = assignRef(el);
      }
      if (name) node.name = name;
      const val = accessibleValue(el);
      if (val) node.value = val;
      const desc = el.getAttribute('aria-description');
      if (desc) node.description = cleanText(desc, 200);
      if (focused) node.focused = true;
      if (el.disabled || el.getAttribute('aria-disabled') === 'true') node.disabled = true;

      if (el.tagName === 'INPUT' && (el.type === 'checkbox' || el.type === 'radio')) {
        node.checked = Boolean(el.checked);
      } else if (el.hasAttribute('aria-checked')) {
        const ac = el.getAttribute('aria-checked');
        if (ac === 'true') node.checked = true;
        else if (ac === 'false') node.checked = false;
      }
      if (el.hasAttribute('aria-expanded')) {
        const ae = el.getAttribute('aria-expanded');
        if (ae === 'true') node.expanded = true;
        else if (ae === 'false') node.expanded = false;
      }
      if (el.tagName === 'OPTION') {
        node.selected = Boolean(el.selected);
      } else if (el.hasAttribute('aria-selected')) {
        const as = el.getAttribute('aria-selected');
        if (as === 'true') node.selected = true;
        else if (as === 'false') node.selected = false;
      }

      if (includeBounds) {
        try {
          const r = el.getBoundingClientRect();
          if (r && (r.width > 0 || r.height > 0)) {
            node.bounds = { x: r.left, y: r.top, width: r.width, height: r.height };
          }
        } catch (_) {}
      }
      if (childNodes.length > 0) {
        node.children = childNodes;
      }
      return node;
    }

    let nodes = [];
    if (rootEl) {
      if (opts.selector) {
        const single = walkElement(rootEl, 1);
        if (Array.isArray(single)) nodes = single;
        else if (single) nodes = [single];
      } else {
        nodes = walkChildren(rootEl, 1);
      }
    }

    let text = '';
    if (includeText && rootEl) {
      try {
        const rawText = (rootEl.innerText || rootEl.textContent || '').trim();
        text = truncateUTF8Bytes(rawText, MAX_VISIBLE_TEXT_BYTES);
      } catch (_) {}
    }

    return {
      url: location.href,
      title: document.title || '',
      nodes: nodes,
      text: text,
      truncated: truncated,
      generation: refGeneration
    };
  }

  // --- Action Runner ---

  function resolveTarget(ref, selector, x, y, requireElement) {
    const hasRef = typeof ref === 'string' && ref.trim().length > 0;
    const hasSel = typeof selector === 'string' && selector.trim().length > 0;
    const hasXY = typeof x === 'number' && typeof y === 'number' && Number.isFinite(x) && Number.isFinite(y);

    if (hasRef) {
      const res = resolveRefElement(ref);
      if (res.error) return res;
      return { element: res.element };
    }
    if (hasSel) {
      let el = null;
      try {
        el = document.querySelector(selector.trim());
      } catch (e) {
        return { errorCode: 'validation', error: 'invalid CSS selector: ' + String(e && e.message || e) };
      }
      if (!el) {
        return { errorCode: 'not_found', error: 'selector not found: ' + selector };
      }
      return { element: el };
    }
    if (hasXY) {
      if (requireElement) {
        return { errorCode: 'validation', error: 'this action requires ref or selector rather than x/y coordinates' };
      }
      const el = document.elementFromPoint(x, y) || document.body || document.documentElement;
      return { element: el, x: x, y: y };
    }
    return { errorCode: 'validation', error: 'action target requires ref, selector, or x/y coordinates' };
  }

  function elementCenter(el, explicitX, explicitY) {
    if (typeof explicitX === 'number' && typeof explicitY === 'number') {
      return { x: explicitX, y: explicitY };
    }
    try {
      if (el && el.scrollIntoView) {
        el.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' });
      }
      const r = el.getBoundingClientRect();
      return { x: r.left + r.width / 2, y: r.top + r.height / 2 };
    } catch (_) {
      return { x: 0, y: 0 };
    }
  }

  function modifierFlags(modifiers) {
    const set = new Set((modifiers || []).map((m) => String(m).toLowerCase()));
    return {
      altKey: set.has('alt') || set.has('option'),
      ctrlKey: set.has('control') || set.has('ctrl'),
      metaKey: set.has('meta') || set.has('cmd') || set.has('command'),
      shiftKey: set.has('shift')
    };
  }

  function setNativeValue(el, value) {
    const tag = el.tagName;
    let proto = null;
    if (tag === 'INPUT') proto = HTMLInputElement.prototype;
    else if (tag === 'TEXTAREA') proto = HTMLTextAreaElement.prototype;
    else if (tag === 'SELECT') proto = HTMLSelectElement.prototype;
    if (proto) {
      const desc = Object.getOwnPropertyDescriptor(proto, 'value');
      if (desc && typeof desc.set === 'function') {
        desc.set.call(el, value);
        return;
      }
    }
    el.value = value;
  }

  function dispatchMousePair(target, x, y, buttonName, mods) {
    let button = 0;
    let buttons = 1;
    if (buttonName === 'middle') { button = 1; buttons = 4; }
    else if (buttonName === 'right') { button = 2; buttons = 2; }

    const base = Object.assign({
      bubbles: true,
      cancelable: true,
      composed: true,
      clientX: x,
      clientY: y,
      button: button,
      buttons: buttons,
      detail: 1
    }, mods);

    try { target.dispatchEvent(new PointerEvent('pointerdown', Object.assign({ pointerId: 1, pointerType: 'mouse', isPrimary: true }, base))); } catch (_) {}
    target.dispatchEvent(new MouseEvent('mousedown', base));
    const up = Object.assign({}, base, { buttons: 0 });
    try { target.dispatchEvent(new PointerEvent('pointerup', Object.assign({ pointerId: 1, pointerType: 'mouse', isPrimary: true }, up))); } catch (_) {}
    target.dispatchEvent(new MouseEvent('mouseup', up));

    if (button === 0) {
      if (typeof target.click === 'function') {
        target.click();
      } else {
        target.dispatchEvent(new MouseEvent('click', up));
      }
    } else if (button === 2) {
      target.dispatchEvent(new MouseEvent('contextmenu', up));
    } else {
      target.dispatchEvent(new MouseEvent('auxclick', up));
    }
  }

  function dispatchKeyPress(target, key, mods) {
    const k = String(key || '');
    const init = Object.assign({
      key: k,
      code: k.length === 1 ? ('Key' + k.toUpperCase()) : k,
      bubbles: true,
      cancelable: true,
      composed: true
    }, mods);
    const notCanceled = target.dispatchEvent(new KeyboardEvent('keydown', init));
    if (notCanceled && (k === 'Enter' || k.length === 1)) {
      target.dispatchEvent(new KeyboardEvent('keypress', init));
    }
    if (notCanceled) {
      if (k === 'Enter') {
        if (target.form && (target.tagName === 'INPUT' || target.tagName === 'BUTTON')) {
          if (typeof target.form.requestSubmit === 'function') {
            try { target.form.requestSubmit(); } catch (_) {}
          } else {
            target.form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
          }
        }
      } else if (k === 'Backspace' && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA')) {
        const cur = String(target.value || '');
        if (cur.length > 0) {
          setNativeValue(target, cur.slice(0, -1));
          target.dispatchEvent(new Event('input', { bubbles: true }));
        }
      }
    }
    target.dispatchEvent(new KeyboardEvent('keyup', init));
  }

  function act(req) {
    req = req || {};
    const action = String(req.action || '').trim().toLowerCase();
    if (action === 'upload') {
      return { ok: false, errorCode: 'unauthorized', error: 'file uploads must be performed directly by the user in the browser' };
    }

    const mods = modifierFlags(req.modifiers);

    switch (action) {
      case 'click': {
        const t = resolveTarget(req.ref, req.selector, req.x, req.y, false);
        if (t.error) return { ok: false, errorCode: t.errorCode, error: t.error };
        const el = t.element;
        const pt = elementCenter(el, t.x, t.y);
        if (el && typeof el.focus === 'function') {
          try { el.focus({ preventScroll: true }); } catch (_) {}
        }
        dispatchMousePair(el, pt.x, pt.y, (req.button || 'left').toLowerCase(), mods);
        return { ok: true, url: location.href, title: document.title || '', message: 'clicked' };
      }

      case 'hover': {
        const t = resolveTarget(req.ref, req.selector, req.x, req.y, false);
        if (t.error) return { ok: false, errorCode: t.errorCode, error: t.error };
        const el = t.element;
        const pt = elementCenter(el, t.x, t.y);
        const ev = Object.assign({ bubbles: true, cancelable: true, composed: true, clientX: pt.x, clientY: pt.y }, mods);
        try { el.dispatchEvent(new PointerEvent('pointerover', ev)); } catch (_) {}
        el.dispatchEvent(new MouseEvent('mouseover', ev));
        try { el.dispatchEvent(new PointerEvent('pointerenter', Object.assign({}, ev, { bubbles: false }))); } catch (_) {}
        el.dispatchEvent(new MouseEvent('mouseenter', Object.assign({}, ev, { bubbles: false })));
        try { el.dispatchEvent(new PointerEvent('pointermove', ev)); } catch (_) {}
        el.dispatchEvent(new MouseEvent('mousemove', ev));
        return { ok: true, url: location.href, title: document.title || '', message: 'hovered' };
      }

      case 'type': {
        let el = document.activeElement;
        if (req.ref || req.selector || (typeof req.x === 'number' && typeof req.y === 'number')) {
          const t = resolveTarget(req.ref, req.selector, req.x, req.y, false);
          if (t.error) return { ok: false, errorCode: t.errorCode, error: t.error };
          el = t.element;
        }
        if (!el || el === document.body || el === document.documentElement) {
          return { ok: false, errorCode: 'validation', error: 'type action requires a focusable input target' };
        }
        elementCenter(el);
        try { el.focus({ preventScroll: true }); } catch (_) {}
        const text = String(req.text || '');
        if (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA') {
          setNativeValue(el, text);
          try {
            el.dispatchEvent(new InputEvent('input', { bubbles: true, cancelable: false, data: text, inputType: 'insertText' }));
          } catch (_) {
            el.dispatchEvent(new Event('input', { bubbles: true }));
          }
          el.dispatchEvent(new Event('change', { bubbles: true }));
        } else if (el.isContentEditable) {
          el.textContent = text;
          el.dispatchEvent(new Event('input', { bubbles: true }));
        } else {
          return { ok: false, errorCode: 'validation', error: 'target element is not editable' };
        }
        if (req.submit) {
          dispatchKeyPress(el, 'Enter', mods);
        }
        return { ok: true, url: location.href, title: document.title || '', message: 'typed' };
      }

      case 'select': {
        const t = resolveTarget(req.ref, req.selector, req.x, req.y, true);
        if (t.error) return { ok: false, errorCode: t.errorCode, error: t.error };
        const el = t.element;
        if (el.tagName !== 'SELECT') {
          return { ok: false, errorCode: 'validation', error: 'select action requires a <select> element' };
        }
        elementCenter(el);
        const wanted = [];
        if (Array.isArray(req.values) && req.values.length > 0) {
          for (let i = 0; i < req.values.length; i++) wanted.push(String(req.values[i]));
        } else if (typeof req.value === 'string' && req.value !== '') {
          wanted.push(req.value);
        } else {
          return { ok: false, errorCode: 'validation', error: 'select action requires value or values' };
        }
        let matched = 0;
        for (let i = 0; i < el.options.length; i++) {
          const opt = el.options[i];
          const hit = wanted.includes(opt.value) || wanted.includes(opt.text.trim());
          if (el.multiple) {
            opt.selected = hit;
            if (hit) matched++;
          } else if (hit && matched === 0) {
            setNativeValue(el, opt.value);
            opt.selected = true;
            matched++;
          }
        }
        if (matched === 0) {
          return { ok: false, errorCode: 'not_found', error: 'no matching option found in <select>' };
        }
        el.dispatchEvent(new Event('input', { bubbles: true }));
        el.dispatchEvent(new Event('change', { bubbles: true }));
        return { ok: true, url: location.href, title: document.title || '', message: 'selected' };
      }

      case 'press': {
        let el = document.activeElement || document.body || document.documentElement;
        if (req.ref || req.selector) {
          const t = resolveTarget(req.ref, req.selector, req.x, req.y, false);
          if (t.error) return { ok: false, errorCode: t.errorCode, error: t.error };
          el = t.element;
          if (el && typeof el.focus === 'function') {
            try { el.focus({ preventScroll: true }); } catch (_) {}
          }
        }
        if (!req.key) {
          return { ok: false, errorCode: 'validation', error: 'press action requires key' };
        }
        dispatchKeyPress(el, req.key, mods);
        return { ok: true, url: location.href, title: document.title || '', message: 'pressed ' + req.key };
      }

      case 'scroll': {
        const dx = Number(req.deltaX) || 0;
        const dy = Number(req.deltaY) || 0;
        let el = null;
        if (req.ref || req.selector || (typeof req.x === 'number' && typeof req.y === 'number')) {
          const t = resolveTarget(req.ref, req.selector, req.x, req.y, false);
          if (t.error) return { ok: false, errorCode: t.errorCode, error: t.error };
          el = t.element;
        }
        if (el && el !== document.body && el !== document.documentElement && (el.scrollHeight > el.clientHeight || el.scrollWidth > el.clientWidth)) {
          el.scrollBy(dx, dy);
          el.dispatchEvent(new WheelEvent('wheel', { bubbles: true, cancelable: true, deltaX: dx, deltaY: dy }));
        } else {
          window.scrollBy(dx, dy);
          (el || document.documentElement).dispatchEvent(new WheelEvent('wheel', { bubbles: true, cancelable: true, deltaX: dx, deltaY: dy }));
        }
        return { ok: true, url: location.href, title: document.title || '', message: 'scrolled' };
      }

      case 'drag': {
        const src = resolveTarget(req.ref, req.selector, req.x, req.y, false);
        if (src.error) return { ok: false, errorCode: src.errorCode, error: src.error };
        const dst = resolveTarget(req.toRef, req.toSelector, req.toX, req.toY, false);
        if (dst.error) return { ok: false, errorCode: dst.errorCode, error: dst.error };
        const p1 = elementCenter(src.element, src.x, src.y);
        const p2 = elementCenter(dst.element, dst.x, dst.y);
        const dt = typeof DataTransfer === 'function' ? new DataTransfer() : undefined;
        src.element.dispatchEvent(new MouseEvent('mousedown', Object.assign({ bubbles: true, cancelable: true, clientX: p1.x, clientY: p1.y, buttons: 1 }, mods)));
        try { src.element.dispatchEvent(new DragEvent('dragstart', { bubbles: true, cancelable: true, clientX: p1.x, clientY: p1.y, dataTransfer: dt })); } catch (_) {}
        const steps = 4;
        for (let i = 1; i <= steps; i++) {
          const cx = p1.x + (p2.x - p1.x) * (i / steps);
          const cy = p1.y + (p2.y - p1.y) * (i / steps);
          document.dispatchEvent(new MouseEvent('mousemove', Object.assign({ bubbles: true, clientX: cx, clientY: cy, buttons: 1 }, mods)));
        }
        try { dst.element.dispatchEvent(new DragEvent('dragover', { bubbles: true, cancelable: true, clientX: p2.x, clientY: p2.y, dataTransfer: dt })); } catch (_) {}
        try { dst.element.dispatchEvent(new DragEvent('drop', { bubbles: true, cancelable: true, clientX: p2.x, clientY: p2.y, dataTransfer: dt })); } catch (_) {}
        dst.element.dispatchEvent(new MouseEvent('mouseup', Object.assign({ bubbles: true, cancelable: true, clientX: p2.x, clientY: p2.y, buttons: 0 }, mods)));
        try { src.element.dispatchEvent(new DragEvent('dragend', { bubbles: true, clientX: p2.x, clientY: p2.y, dataTransfer: dt })); } catch (_) {}
        return { ok: true, url: location.href, title: document.title || '', message: 'dragged' };
      }

      default:
        return { ok: false, errorCode: 'validation', error: 'unsupported action: ' + action };
    }
  }

  // --- Wait condition probe ---

  function waitCheck(req) {
    req = req || {};
    if (req.ref) {
      const res = resolveRefElement(req.ref);
      if (res.error) {
        if (res.errorCode === 'stale_ref' || res.errorCode === 'invalid_ref') {
          return { matched: false, errorCode: res.errorCode, error: res.error };
        }
        return { matched: false };
      }
      if (!isElementVisible(res.element)) return { matched: false };
    }
    if (req.selector) {
      let el = null;
      try {
        el = document.querySelector(req.selector);
      } catch (e) {
        return { matched: false, errorCode: 'validation', error: 'invalid selector: ' + String(e && e.message || e) };
      }
      if (!el || !isElementVisible(el)) return { matched: false };
    }
    if (req.text) {
      const bodyText = (document.body && (document.body.innerText || document.body.textContent)) || '';
      if (!bodyText.includes(req.text)) return { matched: false };
    }
    if (req.urlPattern) {
      const cond = String(req.condition || '').toLowerCase();
      if (cond.includes('regex')) {
        try {
          const re = new RegExp(req.urlPattern);
          if (!re.test(location.href)) return { matched: false };
        } catch (e) {
          return { matched: false, errorCode: 'validation', error: 'invalid URL regex' };
        }
      } else {
        if (!location.href.includes(req.urlPattern)) return { matched: false };
      }
    }
    return { matched: true };
  }

  // --- Find-in-page match counter ---

  function findCount(query, matchCase) {
    const q = String(query || '');
    if (!q || !document.body) return { count: 0 };
    const needle = matchCase ? q : q.toLowerCase();
    let count = 0;
    try {
      const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT, {
        acceptNode(node) {
          const p = node.parentElement;
          if (!p) return NodeFilter.FILTER_REJECT;
          if (SKIP_TAGS.has(p.tagName) || isEdzetOverlayNode(p)) return NodeFilter.FILTER_REJECT;
          if (!isElementVisible(p)) return NodeFilter.FILTER_REJECT;
          return NodeFilter.FILTER_ACCEPT;
        }
      });
      let n;
      while ((n = walker.nextNode())) {
        const text = matchCase ? n.nodeValue : (n.nodeValue || '').toLowerCase();
        if (!text) continue;
        let pos = 0;
        while ((pos = text.indexOf(needle, pos)) !== -1) {
          count++;
          pos += needle.length;
          if (count >= 10000) return { count: count };
        }
      }
    } catch (_) {}
    return { count: count };
  }

  // --- Remote pointer & keyboard helpers ---

  function findScrollableAncestor(el) {
    let cur = el;
    while (cur && cur !== document.body && cur !== document.documentElement) {
      try {
        const s = window.getComputedStyle(cur);
        const oy = s.overflowY;
        const ox = s.overflowX;
        if (((oy === 'auto' || oy === 'scroll') && cur.scrollHeight > cur.clientHeight) ||
            ((ox === 'auto' || ox === 'scroll') && cur.scrollWidth > cur.clientWidth)) {
          return cur;
        }
      } catch (_) {}
      cur = cur.parentElement;
    }
    return null;
  }

  function remotePointer(action, normX, normY, dx, dy) {
    const w = window.innerWidth || document.documentElement.clientWidth || 1;
    const h = window.innerHeight || document.documentElement.clientHeight || 1;
    const x = Math.min(w - 1, Math.max(0, normX * w));
    const y = Math.min(h - 1, Math.max(0, normY * h));
    const target = document.elementFromPoint(x, y) || document.body || document.documentElement;
    if (action === 'click') {
      if (target && typeof target.focus === 'function') {
        try { target.focus({ preventScroll: true }); } catch (_) {}
      }
      dispatchMousePair(target, x, y, 'left', {});
      return { ok: true };
    }
    if (action === 'scroll') {
      const scroller = findScrollableAncestor(target);
      if (scroller) {
        scroller.scrollBy(dx, dy);
      } else {
        window.scrollBy(dx, dy);
      }
      return { ok: true };
    }
    return { ok: false, error: 'unsupported remote pointer action' };
  }

  function remoteKeyboard(text, key) {
    const target = document.activeElement || document.body || document.documentElement;
    if (!text && !key) {
      return { ok: false, error: 'empty remote keyboard input' };
    }
    if (text) {
      if (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA') {
        const start = typeof target.selectionStart === 'number' ? target.selectionStart : target.value.length;
        const end = typeof target.selectionEnd === 'number' ? target.selectionEnd : target.value.length;
        const next = target.value.slice(0, start) + text + target.value.slice(end);
        setNativeValue(target, next);
        try { target.setSelectionRange(start + text.length, start + text.length); } catch (_) {}
        target.dispatchEvent(new Event('input', { bubbles: true }));
      } else if (target.isContentEditable) {
        try { document.execCommand('insertText', false, text); } catch (_) {
          target.textContent = (target.textContent || '') + text;
        }
        target.dispatchEvent(new Event('input', { bubbles: true }));
      }
    }
    if (key) {
      dispatchKeyPress(target, key, {});
    }
    return { ok: true };
  }

  function viewportSize() {
    return {
      width: window.innerWidth || document.documentElement.clientWidth || 0,
      height: window.innerHeight || document.documentElement.clientHeight || 0
    };
  }

  async function locateForScreenshot(opts) {
    opts = opts || {};
    let el = null;
    if (opts.ref) {
      const resolved = resolveRefElement(opts.ref);
      if (resolved.error) {
        return { ok: false, errorCode: resolved.errorCode || 'stale_ref', error: resolved.error };
      }
      el = resolved.element;
    } else if (opts.selector) {
      try {
        el = document.querySelector(opts.selector);
      } catch (e) {
        return { ok: false, errorCode: 'validation', error: 'invalid CSS selector: ' + String((e && e.message) || e) };
      }
      if (!el) {
        return { ok: false, errorCode: 'not_found', error: 'element not found for selector: ' + opts.selector };
      }
    } else {
      return { ok: false, errorCode: 'validation', error: 'selector or ref is required' };
    }

    if (opts.scrollIntoView !== false && typeof el.scrollIntoView === 'function') {
      try { el.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' }); }
      catch (_) { try { el.scrollIntoView(); } catch (_) {} }
      await new Promise((r) => {
        let done = false;
        const fin = () => { if (!done) { done = true; r(); } };
        setTimeout(fin, 200);
        requestAnimationFrame(() => requestAnimationFrame(fin));
      });
    }

    const rect = el.getBoundingClientRect();
    const cs = typeof getComputedStyle === 'function' ? getComputedStyle(el) : null;
    const visible = rect.width > 0 && rect.height > 0 && (!cs || (cs.display !== 'none' && cs.visibility !== 'hidden' && cs.opacity !== '0'));
    if (!visible) {
      return { ok: false, errorCode: 'validation', error: 'target element is hidden or has zero size' };
    }
    const pad = Math.max(0, Math.min(200, Number(opts.padding) || 0));
    const vw = window.innerWidth || document.documentElement.clientWidth || 0;
    const vh = window.innerHeight || document.documentElement.clientHeight || 0;
    let x = Math.max(0, rect.left - pad);
    let y = Math.max(0, rect.top - pad);
    let right = rect.right + pad;
    let bottom = rect.bottom + pad;
    if (vw > 0) right = Math.min(vw, right);
    if (vh > 0) bottom = Math.min(vh, bottom);
    const width = right - x;
    const height = bottom - y;
    if (width <= 0 || height <= 0) {
      return { ok: false, errorCode: 'validation', error: 'target element is outside the visible viewport' };
    }
    const tag = (el.tagName || 'element').toLowerCase();
    const label = (
      (el.getAttribute && (el.getAttribute('aria-label') || el.getAttribute('alt') || el.getAttribute('title'))) ||
      (el.innerText || el.textContent || '').replace(/\s+/g, ' ').trim().slice(0, 64) ||
      (el.id ? tag + '#' + el.id : tag)
    ).slice(0, 80);

    return {
      ok: true,
      x: Math.round(x * 100) / 100,
      y: Math.round(y * 100) / 100,
      width: Math.round(width * 100) / 100,
      height: Math.round(height * 100) / 100,
      label: label
    };
  }

  window.__edzetWKAutomation = {
    __installed: true,
    init: initRefStore,
    invalidateRefs: invalidateRefs,
    snapshot: snapshot,
    act: act,
    waitCheck: waitCheck,
    findCount: findCount,
    setMuted: setMuted,
    remotePointer: remotePointer,
    remoteKeyboard: remoteKeyboard,
    viewportSize: viewportSize,
    locateForScreenshot: locateForScreenshot
  };
})();
