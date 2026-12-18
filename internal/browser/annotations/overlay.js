(function () {
  'use strict';

  if (window.__edzetOverlay && window.__edzetOverlay.__initialized) {
    return;
  }

  const BINDING_NAME = '__edzetAnnotationEvent';
  const COSMETIC_STYLE_ATTR = 'data-edzet-cosmetic';
  const VALID_COLORS = ['amber', 'blue', 'green', 'rose', 'violet'];
  const DEFAULT_COLOR = 'amber';
  const SPA_SETTLE_MS = 6000;
  const SPA_DEBOUNCE_MS = 150;
  const SELECTION_DEBOUNCE_MS = 80;
  const CONTEXT_WINDOW_CHARS = 32;

  const COLOR_THEME = {
    amber:  { accent: '#d97706', soft: '#fef3c7', tint: 'rgba(217, 119, 6, 0.08)',  text: '#92400e', ring: 'rgba(217, 119, 6, 0.34)' },
    blue:   { accent: '#2563eb', soft: '#dbeafe', tint: 'rgba(37, 99, 235, 0.08)',  text: '#1e40af', ring: 'rgba(37, 99, 235, 0.34)' },
    green:  { accent: '#059669', soft: '#d1fae5', tint: 'rgba(5, 150, 105, 0.08)',  text: '#065f46', ring: 'rgba(5, 150, 105, 0.34)' },
    rose:   { accent: '#e11d48', soft: '#ffe4e6', tint: 'rgba(225, 29, 72, 0.08)',  text: '#9f1239', ring: 'rgba(225, 29, 72, 0.34)' },
    violet: { accent: '#7c3aed', soft: '#ede9fe', tint: 'rgba(124, 58, 237, 0.08)', text: '#5b21b6', ring: 'rgba(124, 58, 237, 0.34)' }
  };

  // --- Event Bridge (buffers gracefully if CDP binding attaches slightly later) ---

  const pendingEvents = [];
  let flushTimer = null;

  function flushEventQueue() {
    if (flushTimer) {
      clearTimeout(flushTimer);
      flushTimer = null;
    }
    const fn = window[BINDING_NAME];
    if (typeof fn !== 'function') {
      if (pendingEvents.length > 0) {
        flushTimer = setTimeout(flushEventQueue, 120);
      }
      return;
    }
    while (pendingEvents.length > 0) {
      const payload = pendingEvents.shift();
      try {
        fn(payload);
      } catch (_) {
        // Ignore binding errors so the page is never disrupted.
      }
    }
  }

  function emit(evt) {
    let payload;
    try {
      payload = JSON.stringify(evt);
    } catch (_) {
      return;
    }
    const fn = window[BINDING_NAME];
    if (typeof fn === 'function') {
      if (pendingEvents.length > 0) {
        flushEventQueue();
      }
      try {
        fn(payload);
      } catch (_) {
        // Ignore binding errors.
      }
      return;
    }
    if (pendingEvents.length < 128) {
      pendingEvents.push(payload);
    }
    if (!flushTimer) {
      flushTimer = setTimeout(flushEventQueue, 120);
    }
  }

  // --- Pure Helpers ---

  function normalizeColor(c) {
    return VALID_COLORS.indexOf(c) !== -1 ? c : DEFAULT_COLOR;
  }

  function clamp(v, min, max) {
    if (typeof v !== 'number' || !isFinite(v)) return min;
    return Math.min(max, Math.max(min, v));
  }

  function round4(v) {
    return Math.round(v * 10000) / 10000;
  }

  function normalizeText(s) {
    if (!s || typeof s !== 'string') return '';
    return s.replace(/\s+/g, ' ').trim();
  }

  function escapeCSSIdent(ident) {
    if (typeof CSS !== 'undefined' && typeof CSS.escape === 'function') {
      return CSS.escape(ident);
    }
    return String(ident).replace(/([^\w-])/g, '\\$1');
  }

  function isStableId(id) {
    if (!id || typeof id !== 'string') return false;
    if (id.length > 80) return false;
    // Skip React useId (:r0:), leading digits, or long random hex/UUID chunks.
    if (/^:r[0-9a-z]+:$/i.test(id)) return false;
    if (/^[0-9]/.test(id)) return false;
    if (/[0-9a-f]{8}-[0-9a-f]{4}/i.test(id)) return false;
    if (/[0-9a-f]{12,}/i.test(id)) return false;
    return true;
  }

  function safeQueryAll(selector) {
    if (!selector || typeof selector !== 'string') return [];
    try {
      return document.querySelectorAll(selector);
    } catch (_) {
      return [];
    }
  }

  function safeQueryOne(selector) {
    if (!selector || typeof selector !== 'string') return null;
    try {
      return document.querySelector(selector);
    } catch (_) {
      return null;
    }
  }

  function isElementVisible(el) {
    if (!el || !el.isConnected) return false;
    if (el.nodeType !== 1) return false;
    try {
      const style = window.getComputedStyle(el);
      if (style.display === 'none' || style.visibility === 'hidden' || style.opacity === '0') {
        return false;
      }
    } catch (_) {
      // Fall through to rect check.
    }
    const r = el.getBoundingClientRect();
    return r.width > 0 || r.height > 0;
  }

  function isEditableNode(node) {
    let el = node && node.nodeType === 1 ? node : (node ? node.parentElement : null);
    while (el) {
      const tag = el.tagName ? el.tagName.toUpperCase() : '';
      if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true;
      if (el.isContentEditable) return true;
      el = el.parentElement;
    }
    return false;
  }

  const INLINE_TAGS = new Set([
    'A', 'ABBR', 'B', 'BDI', 'BDO', 'BR', 'CITE', 'CODE', 'DATA', 'DFN',
    'EM', 'I', 'KBD', 'MARK', 'Q', 'S', 'SAMP', 'SMALL', 'SPAN', 'STRONG',
    'SUB', 'SUP', 'TIME', 'U', 'VAR', 'WBR'
  ]);

  const IGNORED_TEXT_PARENTS = new Set([
    'SCRIPT', 'STYLE', 'NOSCRIPT', 'TEMPLATE', 'IFRAME', 'OBJECT', 'SVG'
  ]);

  function resolveMeaningfulElement(node) {
    let el = node && node.nodeType === 1 ? node : (node ? node.parentElement : null);
    if (!el) return document.body || document.documentElement;
    // Walk out of inline formatting spans to the nearest block/content element,
    // stopping before body/html so we don't jump too high.
    let current = el;
    while (
      current &&
      current.parentElement &&
      INLINE_TAGS.has(current.tagName) &&
      current.parentElement !== document.body &&
      current.parentElement !== document.documentElement
    ) {
      current = current.parentElement;
    }
    return current || el;
  }

  function computeSelector(el) {
    if (!el || el.nodeType !== 1) return '';
    if (el === document.body) return 'body';
    if (el === document.documentElement) return 'html';

    // 1. Direct stable unique ID.
    if (isStableId(el.id)) {
      const idSel = '#' + escapeCSSIdent(el.id);
      const matches = safeQueryAll(idSel);
      if (matches.length === 1 && matches[0] === el) {
        return idSel;
      }
    }

    // 2. Stable testing/data attribute if unique.
    const stableAttrs = ['data-testid', 'data-test-id', 'data-id', 'name'];
    for (let i = 0; i < stableAttrs.length; i++) {
      const attr = stableAttrs[i];
      const val = el.getAttribute(attr);
      if (val && val.length > 0 && val.length <= 80) {
        const tag = el.tagName.toLowerCase();
        const attrSel = tag + '[' + attr + '="' + val.replace(/\\/g, '\\\\').replace(/"/g, '\\"') + '"]';
        const matches = safeQueryAll(attrSel);
        if (matches.length === 1 && matches[0] === el) {
          return attrSel;
        }
      }
    }

    // 3. Build structural path upward using tag + :nth-of-type, stopping at a unique anchor.
    const parts = [];
    let cur = el;
    let depth = 0;
    while (cur && cur.nodeType === 1 && cur !== document.documentElement && depth < 12) {
      depth++;
      if (cur !== el && isStableId(cur.id)) {
        const anchor = '#' + escapeCSSIdent(cur.id);
        const candidate = anchor + ' > ' + parts.join(' > ');
        const matches = safeQueryAll(candidate);
        if (matches.length === 1 && matches[0] === el) {
          return candidate;
        }
        parts.unshift(anchor);
        break;
      }

      const tag = cur.tagName.toLowerCase();
      if (tag === 'body') {
        parts.unshift('body');
        break;
      }

      let segment = tag;
      const parent = cur.parentElement;
      if (parent) {
        let sameTagCount = 0;
        let sameTagIndex = 0;
        const children = parent.children;
        for (let i = 0; i < children.length; i++) {
          if (children[i].tagName === cur.tagName) {
            sameTagCount++;
            if (children[i] === cur) {
              sameTagIndex = sameTagCount;
            }
          }
        }
        if (sameTagCount > 1 && sameTagIndex > 0) {
          segment = tag + ':nth-of-type(' + sameTagIndex + ')';
        }
      }
      parts.unshift(segment);

      // Prefer stopping at semantic landmarks once unique.
      if (tag === 'main' || tag === 'article' || tag === 'section' || tag === 'header' || tag === 'footer' || tag === 'nav') {
        const candidate = parts.join(' > ');
        const matches = safeQueryAll(candidate);
        if (matches.length === 1 && matches[0] === el) {
          return candidate;
        }
      }

      cur = parent;
    }

    const fullPath = parts.join(' > ');
    const fullMatches = safeQueryAll(fullPath);
    if (fullMatches.length === 1 && fullMatches[0] === el) {
      return fullPath;
    }

    // Fallback: full nth-child chain from body to guarantee uniqueness.
    const fallbackParts = [];
    let node = el;
    while (node && node.nodeType === 1 && node !== document.body && node !== document.documentElement) {
      const parent = node.parentElement;
      if (!parent) break;
      const idx = Array.prototype.indexOf.call(parent.children, node) + 1;
      fallbackParts.unshift(node.tagName.toLowerCase() + ':nth-child(' + idx + ')');
      node = parent;
    }
    if (fallbackParts.length > 0) {
      return 'body > ' + fallbackParts.join(' > ');
    }
    return fullPath || el.tagName.toLowerCase();
  }

  function truncateLabel(text, maxLen) {
    const clean = normalizeText(text);
    if (!clean) return '';
    if (clean.length <= maxLen) return clean;
    return clean.slice(0, maxLen - 1).trimEnd() + '…';
  }

  function computeElementLabel(el) {
    if (!el || el.nodeType !== 1) return 'Element';
    const tag = el.tagName.toUpperCase();

    const aria = normalizeText(el.getAttribute('aria-label'));
    if (aria) return truncateLabel(aria, 60);

    if (tag === 'IMG') {
      const alt = normalizeText(el.getAttribute('alt') || el.getAttribute('title'));
      return alt ? 'Image — ' + truncateLabel(alt, 48) : 'Image';
    }
    if (tag === 'TABLE') {
      const cap = el.querySelector('caption');
      const capText = cap ? normalizeText(cap.textContent) : '';
      return capText ? 'Table — ' + truncateLabel(capText, 48) : 'Table';
    }
    if (tag === 'FIGURE') {
      const cap = el.querySelector('figcaption');
      const capText = cap ? normalizeText(cap.textContent) : '';
      return capText ? 'Figure — ' + truncateLabel(capText, 48) : 'Figure';
    }
    if (/^H[1-6]$/.test(tag)) {
      const t = truncateLabel(el.textContent, 56);
      return t || 'Heading';
    }
    if (tag === 'PRE' || tag === 'CODE') {
      const t = truncateLabel(el.textContent, 42);
      return t ? 'Code — ' + t : 'Code block';
    }
    if (tag === 'BLOCKQUOTE') {
      const t = truncateLabel(el.textContent, 48);
      return t ? 'Quote — ' + t : 'Quote';
    }
    if (tag === 'CANVAS' || tag === 'SVG') {
      const titleEl = el.querySelector && el.querySelector('title');
      const t = titleEl ? normalizeText(titleEl.textContent) : normalizeText(el.getAttribute('title'));
      return t ? 'Graphic — ' + truncateLabel(t, 48) : 'Graphic';
    }

    const txt = truncateLabel(el.textContent, 56);
    if (txt) return txt;

    const title = normalizeText(el.getAttribute('title'));
    if (title) return truncateLabel(title, 56);

    const tagNames = {
      P: 'Paragraph',
      LI: 'List item',
      TD: 'Table cell',
      TH: 'Table header',
      SECTION: 'Section',
      ARTICLE: 'Article',
      ASIDE: 'Aside',
      DIV: 'Block',
      BUTTON: 'Button',
      A: 'Link',
      VIDEO: 'Video'
    };
    return tagNames[tag] || tag.toLowerCase();
  }

  function computeRelativeRect(el, clientX, clientY) {
    if (!el || el.nodeType !== 1) return { x: 0.5, y: 0.5 };
    const r = el.getBoundingClientRect();
    if (r.width <= 0 || r.height <= 0) {
      return { x: 0.5, y: 0.5 };
    }
    return {
      x: round4(clamp((clientX - r.left) / r.width, 0, 1)),
      y: round4(clamp((clientY - r.top) / r.height, 0, 1))
    };
  }

  function extractElementSnippet(el) {
    if (!el || el.nodeType !== 1) {
      return { exact: '', prefix: '', suffix: '' };
    }
    const tag = el.tagName.toUpperCase();
    if (tag === 'IMG' || tag === 'SVG' || tag === 'CANVAS' || tag === 'VIDEO' || tag === 'AUDIO') {
      return { exact: '', prefix: '', suffix: '' };
    }
    const full = normalizeText(el.textContent);
    if (!full) {
      return { exact: '', prefix: '', suffix: '' };
    }
    // Keep exact concise so anchoring & display stay crisp.
    let exact = full;
    let suffix = '';
    if (full.length > 140) {
      let cut = full.lastIndexOf(' ', 140);
      if (cut < 60) cut = 140;
      exact = full.slice(0, cut).trim();
      suffix = full.slice(cut, cut + CONTEXT_WINDOW_CHARS).trim();
    }
    return { exact: exact, prefix: '', suffix: suffix };
  }

  function computeSelectionContext(range) {
    const exact = normalizeText(range.toString());
    if (!exact) return null;

    const common = range.commonAncestorContainer;
    const anchorEl = resolveMeaningfulElement(common);
    if (!anchorEl || anchorEl === host) return null;

    // Extract prefix & suffix from the containing block or document text stream.
    let prefix = '';
    let suffix = '';
    try {
      const container = anchorEl.textContent && anchorEl.textContent.length >= exact.length
        ? anchorEl
        : (document.body || anchorEl);

      const preRange = document.createRange();
      preRange.selectNodeContents(container);
      preRange.setEnd(range.startContainer, range.startOffset);
      const beforeNorm = normalizeText(preRange.toString());
      prefix = beforeNorm.slice(-CONTEXT_WINDOW_CHARS);

      const postRange = document.createRange();
      postRange.selectNodeContents(container);
      postRange.setStart(range.endContainer, range.endOffset);
      const afterNorm = normalizeText(postRange.toString());
      suffix = afterNorm.slice(0, CONTEXT_WINDOW_CHARS);
    } catch (_) {
      // Fallback: leave prefix/suffix empty if range boundary fails.
    }

    const selRect = range.getBoundingClientRect();
    const cx = selRect.left + selRect.width / 2;
    const cy = selRect.top + selRect.height / 2;

    return {
      anchorEl: anchorEl,
      selector: computeSelector(anchorEl),
      elementLabel: computeElementLabel(anchorEl),
      exact: exact,
      quote: exact,
      prefix: prefix,
      suffix: suffix,
      rect: computeRelativeRect(anchorEl, cx, cy),
      selRect: {
        left: selRect.left,
        top: selRect.top,
        right: selRect.right,
        bottom: selRect.bottom,
        width: selRect.width,
        height: selRect.height
      }
    };
  }

  // --- W3C Web Annotation Style Text-Quote Anchoring ---

  function buildNormalizedTextIndex(root) {
    if (!root) return { text: '', segments: [] };
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT, {
      acceptNode: function (textNode) {
        if (!textNode.nodeValue || !textNode.nodeValue.trim()) {
          return NodeFilter.FILTER_REJECT;
        }
        let parent = textNode.parentElement;
        if (!parent) return NodeFilter.FILTER_REJECT;
        if (host && (parent === host || host.contains(parent))) {
          return NodeFilter.FILTER_REJECT;
        }
        while (parent && parent !== root) {
          if (IGNORED_TEXT_PARENTS.has(parent.tagName)) {
            return NodeFilter.FILTER_REJECT;
          }
          parent = parent.parentElement;
        }
        return NodeFilter.FILTER_ACCEPT;
      }
    });

    const segments = [];
    let combined = '';
    let lastBlockEl = null;
    let node;
    while ((node = walker.nextNode())) {
      const blockEl = resolveMeaningfulElement(node);
      if (lastBlockEl && blockEl !== lastBlockEl && combined.length > 0 && !combined.endsWith(' ')) {
        combined += ' ';
      }
      lastBlockEl = blockEl;

      const raw = node.nodeValue;
      // Normalize runs of whitespace within the text node while preserving raw offsets.
      let segNorm = '';
      const rawOffsets = [];
      let inSpace = combined.length === 0 || combined.endsWith(' ');
      for (let i = 0; i < raw.length; i++) {
        const ch = raw[i];
        if (/\s/.test(ch)) {
          if (!inSpace) {
            segNorm += ' ';
            rawOffsets.push(i);
            inSpace = true;
          }
        } else {
          segNorm += ch;
          rawOffsets.push(i);
          inSpace = false;
        }
      }
      if (segNorm.length > 0) {
        const start = combined.length;
        combined += segNorm;
        segments.push({
          node: node,
          start: start,
          end: combined.length,
          rawOffsets: rawOffsets
        });
      }
    }

    // Trim trailing space if any.
    if (combined.endsWith(' ')) {
      combined = combined.slice(0, -1);
    }
    return { text: combined, segments: segments };
  }

  function findSegmentOffset(segments, textIndex) {
    let lo = 0;
    let hi = segments.length - 1;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      const seg = segments[mid];
      if (textIndex < seg.start) {
        hi = mid - 1;
      } else if (textIndex >= seg.end) {
        lo = mid + 1;
      } else {
        const localIdx = textIndex - seg.start;
        return {
          node: seg.node,
          offset: seg.rawOffsets[localIdx] !== undefined ? seg.rawOffsets[localIdx] : 0
        };
      }
    }
    return null;
  }

  function scoreContextOverlap(haystack, needle, fromEnd) {
    if (!needle) return 0;
    const h = haystack.toLowerCase();
    const n = needle.toLowerCase();
    if (fromEnd) {
      if (h.endsWith(n)) return n.length * 2 + 10;
      let score = 0;
      const maxLen = Math.min(h.length, n.length);
      for (let i = 1; i <= maxLen; i++) {
        if (h[h.length - i] === n[n.length - i]) score++;
        else break;
      }
      return score;
    } else {
      if (h.startsWith(n)) return n.length * 2 + 10;
      let score = 0;
      const maxLen = Math.min(h.length, n.length);
      for (let i = 0; i < maxLen; i++) {
        if (h[i] === n[i]) score++;
        else break;
      }
      return score;
    }
  }

  function findByTextQuote(exact, prefix, suffix, textIndex) {
    const exactNorm = normalizeText(exact);
    if (!exactNorm || !textIndex || !textIndex.text) return null;

    const fullText = textIndex.text;
    const prefixNorm = normalizeText(prefix);
    const suffixNorm = normalizeText(suffix);

    let positions = [];
    let idx = fullText.indexOf(exactNorm, 0);
    while (idx !== -1) {
      positions.push(idx);
      idx = fullText.indexOf(exactNorm, idx + 1);
    }

    // Case-insensitive fallback if exact case didn't match.
    if (positions.length === 0) {
      const lowerFull = fullText.toLowerCase();
      const lowerExact = exactNorm.toLowerCase();
      idx = lowerFull.indexOf(lowerExact, 0);
      while (idx !== -1) {
        positions.push(idx);
        idx = lowerFull.indexOf(lowerExact, idx + 1);
      }
    }

    if (positions.length === 0) return null;

    let best = null;
    let bestScore = -1;

    for (let i = 0; i < positions.length; i++) {
      const startPos = positions[i];
      const endPos = startPos + exactNorm.length;

      const startLoc = findSegmentOffset(textIndex.segments, startPos);
      const endLoc = findSegmentOffset(textIndex.segments, Math.max(startPos, endPos - 1));
      if (!startLoc || !endLoc) continue;

      let targetEl = null;
      let rangeRect = null;
      try {
        const r = document.createRange();
        r.setStart(startLoc.node, startLoc.offset);
        const endRawOffset = Math.min(endLoc.offset + 1, endLoc.node.nodeValue.length);
        r.setEnd(endLoc.node, endRawOffset);
        targetEl = resolveMeaningfulElement(r.commonAncestorContainer);
        const br = r.getBoundingClientRect();
        if (br.width > 0 || br.height > 0) {
          rangeRect = br;
        }
      } catch (_) {
        targetEl = resolveMeaningfulElement(startLoc.node);
      }

      if (!targetEl || !isElementVisible(targetEl)) continue;

      const beforeStart = Math.max(0, startPos - Math.max(prefixNorm.length + 8, CONTEXT_WINDOW_CHARS));
      const beforeSlice = normalizeText(fullText.slice(beforeStart, startPos));
      const afterSlice = normalizeText(fullText.slice(endPos, endPos + Math.max(suffixNorm.length + 8, CONTEXT_WINDOW_CHARS)));

      const score =
        scoreContextOverlap(beforeSlice, prefixNorm, true) +
        scoreContextOverlap(afterSlice, suffixNorm, false);

      if (score > bestScore) {
        bestScore = score;
        best = { el: targetEl, rangeRect: rangeRect };
      }
    }

    return best;
  }

  function verifyElementMatchesExact(el, exact) {
    const exactNorm = normalizeText(exact);
    if (!exactNorm) return true;
    const elNorm = normalizeText(el.textContent);
    if (!elNorm) return false;
    if (elNorm.indexOf(exactNorm) !== -1) return true;
    return elNorm.toLowerCase().indexOf(exactNorm.toLowerCase()) !== -1;
  }

  // --- Shadow DOM Host & Styles ---

  const OVERLAY_CSS = `
    :host {
      all: initial;
      position: fixed;
      inset: 0;
      width: 100vw;
      height: 100vh;
      pointer-events: none;
      z-index: 2147483646;
    }

    .edzet-root {
      position: fixed;
      inset: 0;
      pointer-events: none;
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue", Arial, "MV Boli", "Faruma", sans-serif;
      font-size: 13px;
      line-height: 1.45;
      color: #18181b;
      -webkit-font-smoothing: antialiased;
    }

    *, *::before, *::after {
      box-sizing: border-box;
    }

    [hidden] {
      display: none !important;
    }

    .edzet-layer {
      position: fixed;
      inset: 0;
      pointer-events: none;
    }

    .edzet-layer.is-hidden {
      display: none !important;
    }

    /* Pin-mode full-viewport capture shield */
    .edzet-pin-shield {
      position: fixed;
      inset: 0;
      pointer-events: auto;
      cursor: crosshair;
      background: transparent;
      display: none;
    }
    .edzet-pin-shield.is-active {
      display: block;
    }

    /* Pin-mode top banner */
    .edzet-pin-banner {
      position: fixed;
      top: 14px;
      left: 50%;
      transform: translateX(-50%);
      pointer-events: auto;
      display: none;
      align-items: center;
      gap: 10px;
      padding: 8px 14px;
      border-radius: 999px;
      background: rgba(24, 24, 27, 0.94);
      color: #fafafa;
      font-size: 12.5px;
      font-weight: 500;
      box-shadow: 0 8px 24px rgba(0, 0, 0, 0.24), 0 0 0 1px rgba(255, 255, 255, 0.08);
      backdrop-filter: blur(8px);
      z-index: 5;
      white-space: nowrap;
    }
    .edzet-pin-banner.is-active {
      display: inline-flex;
    }
    .edzet-pin-banner kbd {
      font-family: inherit;
      font-size: 11px;
      padding: 1px 6px;
      border-radius: 4px;
      background: rgba(255, 255, 255, 0.14);
      color: #e4e4e7;
    }
    .edzet-pin-banner-cancel {
      all: unset;
      cursor: pointer;
      padding: 2px 8px;
      border-radius: 999px;
      background: rgba(255, 255, 255, 0.14);
      color: #ffffff;
      font-size: 11.5px;
      font-weight: 500;
      transition: background 120ms ease;
    }
    .edzet-pin-banner-cancel:hover {
      background: rgba(255, 255, 255, 0.24);
    }

    /* Hover highlight box & focus pulse ring */
    .edzet-hover-box {
      position: fixed;
      pointer-events: none;
      display: none;
      border: 2px solid #d97706;
      background: rgba(217, 119, 6, 0.08);
      border-radius: 4px;
      transition: left 40ms ease, top 40ms ease, width 40ms ease, height 40ms ease;
    }
    .edzet-hover-box.is-visible {
      display: block;
    }
    .edzet-hover-tag {
      position: absolute;
      left: -2px;
      top: -24px;
      max-width: 240px;
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
      padding: 2px 8px;
      border-radius: 4px;
      background: #18181b;
      color: #fafafa;
      font-size: 11px;
      font-weight: 500;
      box-shadow: 0 2px 8px rgba(0, 0, 0, 0.2);
    }

    .edzet-focus-ring {
      position: fixed;
      pointer-events: none;
      display: none;
      border: 2.5px solid var(--edzet-focus-accent, #d97706);
      border-radius: 6px;
      background: var(--edzet-focus-tint, rgba(217, 119, 6, 0.08));
      box-shadow: 0 0 0 4px var(--edzet-focus-ring, rgba(217, 119, 6, 0.34));
      animation: edzet-pulse 1.2s ease-out infinite;
    }
    .edzet-focus-ring.is-visible {
      display: block;
    }
    @keyframes edzet-pulse {
      0% { box-shadow: 0 0 0 0 var(--edzet-focus-ring, rgba(217, 119, 6, 0.34)); }
      70% { box-shadow: 0 0 0 10px rgba(0, 0, 0, 0); }
      100% { box-shadow: 0 0 0 0 rgba(0, 0, 0, 0); }
    }

    /* Pin markers */
    .edzet-pin {
      all: unset;
      position: fixed;
      pointer-events: auto;
      cursor: pointer;
      width: 24px;
      height: 24px;
      margin-left: -12px;
      margin-top: -12px;
      border-radius: 999px;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      font-size: 11px;
      font-weight: 700;
      color: #ffffff;
      border: 2px solid #ffffff;
      box-shadow: 0 2px 8px rgba(15, 23, 42, 0.28), 0 0 0 1px rgba(15, 23, 42, 0.08);
      transition: transform 120ms ease, box-shadow 120ms ease;
      user-select: none;
    }
    .edzet-pin:hover {
      transform: scale(1.14);
      z-index: 3;
    }
    .edzet-pin.is-active {
      transform: scale(1.18);
      z-index: 4;
    }
    .edzet-pin.is-temp {
      animation: edzet-pin-pop 160ms ease-out;
    }
    @keyframes edzet-pin-pop {
      from { transform: scale(0.5); opacity: 0.4; }
      to { transform: scale(1); opacity: 1; }
    }

    /* Text-selection floating pill */
    .edzet-selection-pill {
      all: unset;
      position: fixed;
      pointer-events: auto;
      cursor: pointer;
      display: none;
      align-items: center;
      gap: 6px;
      padding: 6px 12px;
      border-radius: 999px;
      background: #18181b;
      color: #ffffff;
      font-size: 12px;
      font-weight: 600;
      box-shadow: 0 6px 20px rgba(0, 0, 0, 0.25), 0 0 0 1px rgba(255, 255, 255, 0.1);
      transition: background 120ms ease, transform 120ms ease;
      user-select: none;
      white-space: nowrap;
      z-index: 6;
    }
    .edzet-selection-pill.is-visible {
      display: inline-flex;
    }
    .edzet-selection-pill:hover {
      background: #27272a;
      transform: translateY(-1px);
    }
    .edzet-selection-pill svg {
      width: 13px;
      height: 13px;
      flex-shrink: 0;
    }

    /* Inline note popover & composer */
    .edzet-popover {
      position: fixed;
      pointer-events: auto;
      display: none;
      width: 304px;
      max-width: calc(100vw - 16px);
      background: #ffffff;
      color: #18181b;
      border-radius: 12px;
      border: 1px solid rgba(15, 23, 42, 0.12);
      box-shadow: 0 16px 40px rgba(15, 23, 42, 0.18), 0 2px 6px rgba(15, 23, 42, 0.08);
      overflow: hidden;
      z-index: 7;
    }
    .edzet-popover.is-visible {
      display: block;
    }
    .edzet-pop-bar {
      height: 3px;
      width: 100%;
    }
    .edzet-pop-header {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 8px;
      padding: 10px 12px 6px 12px;
    }
    .edzet-pop-title {
      font-size: 11.5px;
      font-weight: 600;
      color: #52525b;
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
      flex: 1;
    }
    .edzet-pop-close {
      all: unset;
      cursor: pointer;
      width: 22px;
      height: 22px;
      border-radius: 6px;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      color: #71717a;
      font-size: 16px;
      line-height: 1;
      transition: background 100ms ease, color 100ms ease;
    }
    .edzet-pop-close:hover {
      background: #f4f4f5;
      color: #18181b;
    }
    .edzet-pop-quote {
      margin: 2px 12px 8px 12px;
      padding: 6px 9px;
      border-radius: 6px;
      background: #f8fafc;
      border-inline-start: 3px solid #d97706;
      font-size: 12px;
      color: #475569;
      display: -webkit-box;
      -webkit-line-clamp: 3;
      -webkit-box-orient: vertical;
      overflow: hidden;
      word-break: break-word;
    }
    .edzet-pop-body-view {
      margin: 4px 12px 10px 12px;
      font-size: 13px;
      color: #18181b;
      white-space: pre-wrap;
      word-break: break-word;
      max-height: 180px;
      overflow-y: auto;
    }
    .edzet-pop-textarea-wrap {
      padding: 2px 12px 8px 12px;
    }
    .edzet-pop-textarea {
      width: 100%;
      min-height: 76px;
      max-height: 180px;
      resize: vertical;
      padding: 8px 10px;
      border-radius: 8px;
      border: 1px solid #d4d4d8;
      background: #ffffff;
      color: #18181b;
      font-family: inherit;
      font-size: 13px;
      line-height: 1.45;
      outline: none;
      transition: border-color 120ms ease, box-shadow 120ms ease;
    }
    .edzet-pop-textarea:focus {
      border-color: #3f3f46;
      box-shadow: 0 0 0 3px rgba(63, 63, 70, 0.12);
    }
    .edzet-pop-footer {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 8px;
      padding: 8px 12px 10px 12px;
      border-top: 1px solid #f4f4f5;
      background: #fafafa;
    }
    .edzet-colors {
      display: inline-flex;
      align-items: center;
      gap: 6px;
    }
    .edzet-color-chip {
      all: unset;
      cursor: pointer;
      width: 16px;
      height: 16px;
      border-radius: 999px;
      border: 2px solid transparent;
      transition: transform 100ms ease, box-shadow 100ms ease;
    }
    .edzet-color-chip:hover {
      transform: scale(1.15);
    }
    .edzet-color-chip.is-selected {
      box-shadow: 0 0 0 2px #ffffff, 0 0 0 3.5px #18181b;
    }
    .edzet-actions {
      display: inline-flex;
      align-items: center;
      gap: 6px;
    }
    .edzet-btn {
      all: unset;
      cursor: pointer;
      padding: 5px 10px;
      border-radius: 6px;
      font-size: 12px;
      font-weight: 500;
      color: #3f3f46;
      background: transparent;
      transition: background 100ms ease, color 100ms ease;
    }
    .edzet-btn:hover {
      background: #e4e4e7;
      color: #18181b;
    }
    .edzet-btn-danger {
      color: #dc2626;
    }
    .edzet-btn-danger:hover {
      background: #fee2e2;
      color: #b91c1c;
    }
    .edzet-btn-primary {
      background: #18181b;
      color: #ffffff;
    }
    .edzet-btn-primary:hover {
      background: #27272a;
      color: #ffffff;
    }
  `;

  // --- Overlay State ---

  let host = null;
  let shadow = null;
  let pinsLayer = null;
  let pinShield = null;
  let pinBanner = null;
  let pinBannerText = null;
  let hoverBox = null;
  let hoverTag = null;
  let focusRing = null;
  let selectionPill = null;
  let popoverEl = null;

  let annotations = [];
  let pinsVisible = true;
  let activeNodeId = '';
  let anchoredMap = new Map(); // id -> { ann, el, rect, pinEl, index }
  let lastStatusesJSON = '';
  let healedSignatures = new Map(); // id -> originalSelector so we don't duplicate heal emits

  let pinMode = { active: false, repinId: '' };
  let tempPin = null; // { el, rect, pinEl }
  let activePopover = null; // { mode: 'view'|'edit'|'create', ann?, draft?, el, rect }
  let pendingSelection = null; // snapshot from computeSelectionContext

  let spaObserver = null;
  let spaDebounceTimer = null;
  let spaWindowTimer = null;
  let rafScheduled = false;
  let focusRingTimer = null;
  let focusRingTarget = null;
  let selectionTimer = null;
  let mounted = false;
  let readyEmitted = false;
  let pendingCosmeticCSS = null;
  let cosmeticSheet = null;

  function createEl(tag, className, text) {
    const el = document.createElement(tag);
    if (className) el.className = className;
    if (text !== undefined && text !== null) el.textContent = text;
    return el;
  }

  function ensureMounted() {
    if (mounted && host && host.isConnected) {
      return true;
    }
    if (!document.documentElement) {
      return false;
    }

    if (!host) {
      host = document.createElement('edzet-annotation-overlay');
      host.setAttribute('data-edzet-overlay', 'true');
      host.style.cssText =
        'all: initial !important;' +
        'position: fixed !important;' +
        'inset: 0 !important;' +
        'width: 100vw !important;' +
        'height: 100vh !important;' +
        'pointer-events: none !important;' +
        'z-index: 2147483646 !important;' +
        'overflow: visible !important;' +
        'display: block !important;' +
        'background: transparent !important;' +
        'border: 0 !important;' +
        'margin: 0 !important;' +
        'padding: 0 !important;';

      shadow = host.attachShadow({ mode: 'closed' });

      // Inject overlay CSS via Constructable Stylesheets first because
      // shadow.adoptedStyleSheets is exempt from page style-src CSP in Chromium.
      let stylesAdopted = false;
      if (typeof CSSStyleSheet === 'function' && 'adoptedStyleSheets' in shadow) {
        try {
          const sheet = new CSSStyleSheet();
          if (typeof sheet.replaceSync === 'function') {
            sheet.replaceSync(OVERLAY_CSS);
            shadow.adoptedStyleSheets = [sheet];
            stylesAdopted = true;
          }
        } catch (_) {
          stylesAdopted = false;
        }
      }
      if (!stylesAdopted) {
        try {
          const style = document.createElement('style');
          style.textContent = OVERLAY_CSS;
          shadow.appendChild(style);
        } catch (_) {
          // Never disrupt the host page if inline styles are blocked.
        }
      }

      const root = createEl('div', 'edzet-root');
      shadow.appendChild(root);

      // Layers
      const highlightLayer = createEl('div', 'edzet-layer');
      hoverBox = createEl('div', 'edzet-hover-box');
      hoverBox.hidden = true;
      hoverBox.style.display = 'none';
      hoverTag = createEl('div', 'edzet-hover-tag');
      hoverBox.appendChild(hoverTag);
      focusRing = createEl('div', 'edzet-focus-ring');
      focusRing.hidden = true;
      focusRing.style.display = 'none';
      highlightLayer.appendChild(hoverBox);
      highlightLayer.appendChild(focusRing);
      root.appendChild(highlightLayer);

      pinsLayer = createEl('div', 'edzet-layer');
      if (!pinsVisible) {
        pinsLayer.classList.add('is-hidden');
        pinsLayer.hidden = true;
        pinsLayer.style.display = 'none';
      }
      root.appendChild(pinsLayer);

      pinShield = createEl('div', 'edzet-pin-shield');
      pinShield.hidden = true;
      pinShield.style.display = 'none';
      pinShield.addEventListener('mousemove', onPinShieldMouseMove);
      pinShield.addEventListener('click', onPinShieldClick);
      root.appendChild(pinShield);

      pinBanner = createEl('div', 'edzet-pin-banner');
      pinBanner.hidden = true;
      pinBanner.style.display = 'none';
      pinBannerText = createEl('span', '', 'Click any element to pin a note');
      const kbd = createEl('kbd', '', 'Esc');
      const cancelBtn = createEl('button', 'edzet-pin-banner-cancel', 'Cancel');
      cancelBtn.type = 'button';
      cancelBtn.addEventListener('click', function (e) {
        e.stopPropagation();
        cancelPinMode();
      });
      pinBanner.appendChild(pinBannerText);
      pinBanner.appendChild(kbd);
      pinBanner.appendChild(cancelBtn);
      root.appendChild(pinBanner);

      selectionPill = createEl('button', 'edzet-selection-pill');
      selectionPill.type = 'button';
      selectionPill.hidden = true;
      selectionPill.style.display = 'none';
      selectionPill.innerHTML =
        '<svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">' +
        '<path d="M2.5 3.5h11a1 1 0 0 1 1 1v6.5a1 1 0 0 1-1 1H6.2l-3.2 2.3V12H2.5a1 1 0 0 1-1-1V4.5a1 1 0 0 1 1-1z"/>' +
        '</svg><span>Add note</span>';
      selectionPill.addEventListener('mousedown', function (e) {
        // Keep the current DOM selection alive until click handler runs.
        e.preventDefault();
        e.stopPropagation();
      });
      selectionPill.addEventListener('click', function (e) {
        e.preventDefault();
        e.stopPropagation();
        onSelectionPillClick();
      });
      root.appendChild(selectionPill);

      popoverEl = createEl('div', 'edzet-popover');
      popoverEl.hidden = true;
      popoverEl.style.display = 'none';
      popoverEl.addEventListener('mousedown', function (e) {
        e.stopPropagation();
      });
      root.appendChild(popoverEl);
    }

    if (!host.isConnected) {
      document.documentElement.appendChild(host);
    }
    mounted = true;

    if (pendingCosmeticCSS !== null) {
      applyCosmeticCSS(pendingCosmeticCSS);
      pendingCosmeticCSS = null;
    }

    if (!readyEmitted) {
      readyEmitted = true;
      emit({ type: 'ready' });
    }
    return true;
  }

  // --- Hit Testing (ignoring our overlay host) ---

  function hitTestPageElement(x, y) {
    if (!document.elementFromPoint) return document.body || null;
    const prevShieldPE = pinShield ? pinShield.style.pointerEvents : '';
    const prevPinsPE = pinsLayer ? pinsLayer.style.pointerEvents : '';
    const prevPopDisplay = popoverEl ? popoverEl.style.display : '';
    if (pinShield) pinShield.style.pointerEvents = 'none';
    if (pinsLayer) pinsLayer.style.pointerEvents = 'none';
    if (popoverEl && activePopover) popoverEl.style.display = 'none';

    let target = null;
    try {
      if (typeof document.elementsFromPoint === 'function') {
        const list = document.elementsFromPoint(x, y);
        for (let i = 0; i < list.length; i++) {
          const candidate = list[i];
          if (candidate && candidate !== host && (!host || !host.contains(candidate))) {
            target = candidate;
            break;
          }
        }
      } else {
        const candidate = document.elementFromPoint(x, y);
        if (candidate && candidate !== host && (!host || !host.contains(candidate))) {
          target = candidate;
        }
      }

      // Descend into open shadow roots if the page itself uses custom elements.
      let depth = 0;
      while (target && target.shadowRoot && typeof target.shadowRoot.elementFromPoint === 'function' && depth < 6) {
        const inner = target.shadowRoot.elementFromPoint(x, y);
        if (!inner || inner === target) break;
        target = inner;
        depth++;
      }
    } catch (_) {
      target = null;
    } finally {
      if (pinShield) pinShield.style.pointerEvents = prevShieldPE;
      if (pinsLayer) pinsLayer.style.pointerEvents = prevPinsPE;
      if (popoverEl && activePopover) popoverEl.style.display = prevPopDisplay;
    }

    return target;
  }

  // --- Pin Positioning ---

  function getPinCoordinates(el, rect) {
    const r = el.getBoundingClientRect();
    const rx = rect && typeof rect.x === 'number' ? clamp(rect.x, 0, 1) : 1;
    const ry = rect && typeof rect.y === 'number' ? clamp(rect.y, 0, 1) : 0.15;
    return {
      x: r.left + r.width * rx,
      y: r.top + r.height * ry,
      bounds: r
    };
  }

  function applyPinPosition(pinEl, el, rect) {
    if (!el || !el.isConnected) {
      pinEl.style.display = 'none';
      return null;
    }
    const pos = getPinCoordinates(el, rect);
    const b = pos.bounds;
    const vw = window.innerWidth || 1280;
    const vh = window.innerHeight || 800;

    if ((b.width === 0 && b.height === 0) || b.bottom < -28 || b.top > vh + 28 || b.right < -28 || b.left > vw + 28) {
      pinEl.style.display = 'none';
      return null;
    }

    const clampedX = clamp(pos.x, 14, vw - 14);
    const clampedY = clamp(pos.y, 14, vh - 14);
    pinEl.style.display = 'inline-flex';
    pinEl.style.left = clampedX + 'px';
    pinEl.style.top = clampedY + 'px';
    return { x: clampedX, y: clampedY };
  }

  function positionPopoverNear(anchorX, anchorY) {
    if (!popoverEl || !activePopover) return;
    const vw = window.innerWidth || 1280;
    const vh = window.innerHeight || 800;
    const popRect = popoverEl.getBoundingClientRect();
    const w = popRect.width || 304;
    const h = popRect.height || 200;
    const margin = 10;
    const gap = 16;

    // Prefer right of pin; flip left if not enough space; else center horizontally.
    let left = anchorX + gap;
    if (left + w + margin > vw) {
      left = anchorX - gap - w;
    }
    if (left < margin) {
      left = clamp(anchorX - w / 2, margin, Math.max(margin, vw - w - margin));
    }

    // Align near pin vertically, clamped cleanly inside viewport.
    let top = anchorY - 24;
    if (top + h + margin > vh) {
      top = vh - h - margin;
    }
    if (top < margin) {
      top = margin;
    }

    popoverEl.style.left = Math.round(left) + 'px';
    popoverEl.style.top = Math.round(top) + 'px';
  }

  function repositionAll() {
    rafScheduled = false;
    if (!mounted) return;

    let disconnectedFound = false;
    anchoredMap.forEach(function (entry) {
      if (!entry.el || !entry.el.isConnected) {
        disconnectedFound = true;
        entry.pinEl.style.display = 'none';
        return;
      }
      const pt = applyPinPosition(entry.pinEl, entry.el, entry.rect);
      if (activePopover && activePopover.ann && activePopover.ann.id === entry.ann.id && pt) {
        positionPopoverNear(pt.x, pt.y);
      }
    });

    if (tempPin && tempPin.el) {
      const pt = applyPinPosition(tempPin.pinEl, tempPin.el, tempPin.rect);
      if (activePopover && activePopover.mode === 'create' && pt) {
        positionPopoverNear(pt.x, pt.y);
      }
    }

    if (focusRingTarget && focusRing && focusRing.classList.contains('is-visible')) {
      if (focusRingTarget.isConnected) {
        const r = focusRingTarget.getBoundingClientRect();
        focusRing.style.left = (r.left - 3) + 'px';
        focusRing.style.top = (r.top - 3) + 'px';
        focusRing.style.width = (r.width + 6) + 'px';
        focusRing.style.height = (r.height + 6) + 'px';
      } else {
        focusRing.classList.remove('is-visible');
        focusRing.hidden = true;
        focusRing.style.display = 'none';
        focusRingTarget = null;
      }
    }

    if (disconnectedFound) {
      scheduleDebouncedReconcile();
    }
  }

  function scheduleReposition() {
    if (rafScheduled) return;
    rafScheduled = true;
    if (typeof requestAnimationFrame === 'function') {
      requestAnimationFrame(repositionAll);
    } else {
      setTimeout(repositionAll, 16);
    }
  }

  // --- Temp Pin Management ---

  function clearTempPin() {
    if (tempPin && tempPin.pinEl && tempPin.pinEl.parentNode) {
      tempPin.pinEl.parentNode.removeChild(tempPin.pinEl);
    }
    tempPin = null;
  }

  function setTempPin(el, rect, color) {
    clearTempPin();
    if (!ensureMounted() || !el) return null;
    const theme = COLOR_THEME[normalizeColor(color)];
    const pin = createEl('button', 'edzet-pin is-temp is-active', '+');
    pin.type = 'button';
    pin.style.background = theme.accent;
    pin.style.boxShadow = '0 0 0 4px ' + theme.ring + ', 0 2px 8px rgba(15, 23, 42, 0.28)';
    pinsLayer.appendChild(pin);
    tempPin = { el: el, rect: rect, pinEl: pin };
    return applyPinPosition(pin, el, rect);
  }

  // --- Popover Rendering (View / Edit / Create) ---

  function closePopover() {
    activePopover = null;
    if (popoverEl) {
      popoverEl.classList.remove('is-visible');
      popoverEl.hidden = true;
      popoverEl.style.display = 'none';
      popoverEl.innerHTML = '';
    }
    anchoredMap.forEach(function (entry) {
      entry.pinEl.classList.remove('is-active');
    });
    clearTempPin();
  }

  function renderPopover() {
    if (!ensureMounted() || !activePopover) return;
    const state = activePopover;
    const isCreate = state.mode === 'create';
    const isEdit = state.mode === 'edit' || isCreate;
    const color = normalizeColor(isEdit ? state.draft.color : state.ann.color);
    const theme = COLOR_THEME[color];

    popoverEl.innerHTML = '';

    const bar = createEl('div', 'edzet-pop-bar');
    bar.style.background = theme.accent;
    popoverEl.appendChild(bar);

    const header = createEl('div', 'edzet-pop-header');
    const titleText = (isCreate ? state.draft.elementLabel : state.ann.elementLabel) || 'Element note';
    const title = createEl('div', 'edzet-pop-title', titleText);
    title.setAttribute('dir', 'auto');
    const closeBtn = createEl('button', 'edzet-pop-close', '×');
    closeBtn.type = 'button';
    closeBtn.setAttribute('aria-label', 'Close');
    closeBtn.addEventListener('click', function () {
      closePopover();
    });
    header.appendChild(title);
    header.appendChild(closeBtn);
    popoverEl.appendChild(header);

    const quoteText = isCreate
      ? (state.draft.quote || state.draft.exact || '')
      : (state.ann.quote || state.ann.exact || '');
    if (quoteText) {
      const quoteEl = createEl('div', 'edzet-pop-quote', quoteText);
      quoteEl.setAttribute('dir', 'auto');
      quoteEl.style.borderInlineStartColor = theme.accent;
      popoverEl.appendChild(quoteEl);
    }

    let textarea = null;
    if (isEdit) {
      const wrap = createEl('div', 'edzet-pop-textarea-wrap');
      textarea = createEl('textarea', 'edzet-pop-textarea');
      textarea.setAttribute('dir', 'auto');
      textarea.setAttribute('placeholder', 'Write a note…');
      textarea.value = state.draft.body || '';
      textarea.addEventListener('input', function () {
        state.draft.body = textarea.value;
      });
      textarea.addEventListener('keydown', function (e) {
        if (e.key === 'Escape') {
          e.preventDefault();
          e.stopPropagation();
          if (state.mode === 'edit') {
            state.mode = 'view';
            renderPopover();
          } else {
            closePopover();
          }
        } else if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
          e.preventDefault();
          e.stopPropagation();
          submitPopover();
        }
      });
      wrap.appendChild(textarea);
      popoverEl.appendChild(wrap);
    } else {
      const bodyEl = createEl('div', 'edzet-pop-body-view', state.ann.body || '');
      bodyEl.setAttribute('dir', 'auto');
      popoverEl.appendChild(bodyEl);
    }

    const footer = createEl('div', 'edzet-pop-footer');

    // Color chips
    const colorsRow = createEl('div', 'edzet-colors');
    for (let i = 0; i < VALID_COLORS.length; i++) {
      const cName = VALID_COLORS[i];
      const chip = createEl('button', 'edzet-color-chip' + (cName === color ? ' is-selected' : ''));
      chip.type = 'button';
      chip.setAttribute('aria-label', 'Color ' + cName);
      chip.setAttribute('data-color', cName);
      chip.style.background = COLOR_THEME[cName].accent;
      chip.addEventListener('click', function () {
        if (isEdit) {
          state.draft.color = cName;
          if (tempPin && tempPin.pinEl) {
            tempPin.pinEl.style.background = COLOR_THEME[cName].accent;
          }
          renderPopover();
        } else {
          state.ann.color = cName;
          const entry = anchoredMap.get(state.ann.id);
          if (entry && entry.pinEl) {
            entry.pinEl.style.background = COLOR_THEME[cName].accent;
          }
          emit({
            type: 'update',
            id: state.ann.id,
            body: state.ann.body || '',
            color: cName
          });
          renderPopover();
        }
      });
      colorsRow.appendChild(chip);
    }
    footer.appendChild(colorsRow);

    // Action buttons
    const actions = createEl('div', 'edzet-actions');
    if (isEdit) {
      const cancelBtn = createEl('button', 'edzet-btn', 'Cancel');
      cancelBtn.type = 'button';
      cancelBtn.addEventListener('click', function () {
        if (state.mode === 'edit') {
          state.mode = 'view';
          renderPopover();
        } else {
          closePopover();
        }
      });
      const saveBtn = createEl('button', 'edzet-btn edzet-btn-primary', 'Save');
      saveBtn.type = 'button';
      saveBtn.addEventListener('click', submitPopover);
      actions.appendChild(cancelBtn);
      actions.appendChild(saveBtn);
    } else {
      const deleteBtn = createEl('button', 'edzet-btn edzet-btn-danger', 'Delete');
      deleteBtn.type = 'button';
      deleteBtn.addEventListener('click', function () {
        const id = state.ann.id;
        closePopover();
        emit({ type: 'delete', id: id });
      });
      const editBtn = createEl('button', 'edzet-btn', 'Edit');
      editBtn.type = 'button';
      editBtn.addEventListener('click', function () {
        state.mode = 'edit';
        state.draft = {
          body: state.ann.body || '',
          color: normalizeColor(state.ann.color)
        };
        renderPopover();
      });
      actions.appendChild(deleteBtn);
      actions.appendChild(editBtn);
    }
    footer.appendChild(actions);
    popoverEl.appendChild(footer);

    popoverEl.hidden = false;
    popoverEl.style.display = 'block';
    popoverEl.classList.add('is-visible');

    // Position near pin or fallback coordinates.
    let anchorPt = null;
    if (state.el && state.el.isConnected) {
      const pos = getPinCoordinates(state.el, state.rect);
      anchorPt = {
        x: clamp(pos.x, 14, (window.innerWidth || 1280) - 14),
        y: clamp(pos.y, 14, (window.innerHeight || 800) - 14)
      };
    } else if (state.fallbackPoint) {
      anchorPt = state.fallbackPoint;
    } else {
      anchorPt = { x: (window.innerWidth || 1280) / 2, y: 120 };
    }
    positionPopoverNear(anchorPt.x, anchorPt.y);

    if (textarea) {
      try {
        textarea.focus({ preventScroll: true });
        textarea.setSelectionRange(textarea.value.length, textarea.value.length);
      } catch (_) {
        textarea.focus();
      }
    }
  }

  function submitPopover() {
    if (!activePopover) return;
    const state = activePopover;
    const body = (state.draft.body || '').trim();
    const color = normalizeColor(state.draft.color);

    if (state.mode === 'create') {
      const ann = {
        node: activeNodeId || '',
        selector: state.draft.selector || '',
        exact: state.draft.exact || '',
        elementLabel: state.draft.elementLabel || '',
        prefix: state.draft.prefix || '',
        suffix: state.draft.suffix || '',
        rect: state.draft.rect || { x: 0.5, y: 0.5 },
        color: color,
        pageLevel: false,
        unanchored: false,
        quote: state.draft.quote || state.draft.exact || '',
        body: body
      };
      closePopover();
      emit({ type: 'create', annotation: ann });
      return;
    }

    if (state.mode === 'edit' && state.ann) {
      state.ann.body = body;
      state.ann.color = color;
      const entry = anchoredMap.get(state.ann.id);
      if (entry && entry.pinEl) {
        entry.pinEl.style.background = COLOR_THEME[color].accent;
      }
      state.mode = 'view';
      emit({
        type: 'update',
        id: state.ann.id,
        body: body,
        color: color
      });
      renderPopover();
    }
  }

  function openComposerForElement(el, info, fallbackPoint) {
    if (!ensureMounted()) return;
    hideSelectionPill();
    closePopover();

    const rect = info.rect || { x: 0.5, y: 0.2 };
    const color = DEFAULT_COLOR;
    const pinPt = el ? setTempPin(el, rect, color) : null;

    activePopover = {
      mode: 'create',
      el: el,
      rect: rect,
      fallbackPoint: pinPt || fallbackPoint || { x: 200, y: 120 },
      draft: {
        selector: info.selector || '',
        elementLabel: info.elementLabel || '',
        exact: info.exact || '',
        quote: info.quote !== undefined ? info.quote : (info.exact || ''),
        prefix: info.prefix || '',
        suffix: info.suffix || '',
        rect: rect,
        color: color,
        body: ''
      }
    };
    renderPopover();
  }

  function openAnnotationPopover(id) {
    const entry = anchoredMap.get(id);
    if (!entry) return false;
    closePopover();
    entry.pinEl.classList.add('is-active');
    activePopover = {
      mode: 'view',
      ann: entry.ann,
      el: entry.el,
      rect: entry.rect
    };
    renderPopover();
    emit({ type: 'select', id: id });
    return true;
  }

  // --- Pin Reconciliation & Resilient Anchoring ---

  function reconcileAnnotations() {
    if (!ensureMounted()) return;

    const prevOpenId = activePopover && activePopover.ann ? activePopover.ann.id : null;
    const prevOpenMode = activePopover ? activePopover.mode : null;
    const prevOpenDraft = activePopover && activePopover.draft ? Object.assign({}, activePopover.draft) : null;

    // Clear previous anchored pins (preserve tempPin if composer is open).
    anchoredMap.forEach(function (entry) {
      if (entry.pinEl && entry.pinEl.parentNode) {
        entry.pinEl.parentNode.removeChild(entry.pinEl);
      }
    });
    anchoredMap.clear();

    const statuses = {};
    let lazyTextIndex = null;
    let unanchoredCount = 0;
    let pinNumber = 0;

    for (let i = 0; i < annotations.length; i++) {
      const ann = annotations[i];
      if (!ann || !ann.id) continue;

      // Step 1: Skip page-level annotations for DOM pinning.
      if (ann.pageLevel) {
        statuses[ann.id] = 'page_level';
        continue;
      }

      let matchedEl = null;
      let matchedRect = ann.rect || { x: 1, y: 0.15 };

      // Step 2: Selector + text/visibility verification.
      if (ann.selector) {
        const candidate = safeQueryOne(ann.selector);
        if (candidate && isElementVisible(candidate)) {
          if (verifyElementMatchesExact(candidate, ann.exact)) {
            matchedEl = candidate;
          }
        }
      }

      // Step 3: W3C Text-quote fallback + silent heal.
      if (!matchedEl && ann.exact && document.body) {
        if (lazyTextIndex === null) {
          lazyTextIndex = buildNormalizedTextIndex(document.body);
        }
        const quoteMatch = findByTextQuote(ann.exact, ann.prefix || '', ann.suffix || '', lazyTextIndex);
        if (quoteMatch && quoteMatch.el) {
          matchedEl = quoteMatch.el;
          const healedSelector = computeSelector(matchedEl);
          let healedRect = ann.rect;
          if (quoteMatch.rangeRect) {
            const rangeRel = computeRelativeRect(
              matchedEl,
              quoteMatch.rangeRect.right,
              quoteMatch.rangeRect.top + quoteMatch.rangeRect.height / 2
            );
            healedRect = {
              x: ann.rect && typeof ann.rect.x === 'number' ? round4(clamp(ann.rect.x, 0, 1)) : 1,
              y: rangeRel.y
            };
          } else if (!healedRect) {
            healedRect = { x: 1, y: 0.15 };
          }
          matchedRect = healedRect;

          const sig = (ann.selector || '') + '->' + healedSelector;
          if (healedSignatures.get(ann.id) !== sig) {
            healedSignatures.set(ann.id, sig);
            emit({
              type: 'heal',
              id: ann.id,
              selector: healedSelector,
              elementLabel: computeElementLabel(matchedEl),
              rect: healedRect
            });
          }
        }
      }

      // Step 4: Unanchored reporting — never render a misplaced pin.
      if (!matchedEl) {
        statuses[ann.id] = 'unanchored';
        unanchoredCount++;
        continue;
      }

      statuses[ann.id] = 'anchored';
      pinNumber++;

      const color = normalizeColor(ann.color);
      const theme = COLOR_THEME[color];
      const pinEl = createEl('button', 'edzet-pin', String(pinNumber));
      pinEl.type = 'button';
      pinEl.setAttribute('data-ann-id', ann.id);
      pinEl.setAttribute('aria-label', (ann.elementLabel || 'Note') + ' #' + pinNumber);
      pinEl.style.background = theme.accent;
      pinEl.addEventListener('click', (function (annId) {
        return function (e) {
          e.preventDefault();
          e.stopPropagation();
          if (activePopover && activePopover.ann && activePopover.ann.id === annId) {
            closePopover();
          } else {
            openAnnotationPopover(annId);
          }
        };
      })(ann.id));

      pinsLayer.appendChild(pinEl);
      anchoredMap.set(ann.id, {
        ann: ann,
        el: matchedEl,
        rect: matchedRect,
        pinEl: pinEl,
        index: pinNumber
      });
    }

    repositionAll();

    // Restore open popover if its annotation is still anchored.
    if (prevOpenId && anchoredMap.has(prevOpenId)) {
      const entry = anchoredMap.get(prevOpenId);
      entry.pinEl.classList.add('is-active');
      activePopover = {
        mode: prevOpenMode === 'edit' ? 'edit' : 'view',
        ann: entry.ann,
        el: entry.el,
        rect: entry.rect,
        draft: prevOpenMode === 'edit' ? prevOpenDraft : undefined
      };
      renderPopover();
    } else if (prevOpenId && (!activePopover || activePopover.mode !== 'create')) {
      closePopover();
    }

    const statusesJSON = JSON.stringify(statuses);
    if (statusesJSON !== lastStatusesJSON) {
      lastStatusesJSON = statusesJSON;
      emit({ type: 'anchor_status', statuses: statuses });
    }

    // If all non-page-level annotations are anchored, no need to keep SPA settling observer running.
    if (unanchoredCount === 0 && spaObserver) {
      stopSPASettling();
    }
  }

  // --- SPA MutationObserver Settling ---

  function stopSPASettling() {
    if (spaObserver) {
      spaObserver.disconnect();
      spaObserver = null;
    }
    if (spaDebounceTimer) {
      clearTimeout(spaDebounceTimer);
      spaDebounceTimer = null;
    }
    if (spaWindowTimer) {
      clearTimeout(spaWindowTimer);
      spaWindowTimer = null;
    }
  }

  function scheduleDebouncedReconcile() {
    if (spaDebounceTimer) clearTimeout(spaDebounceTimer);
    spaDebounceTimer = setTimeout(function () {
      spaDebounceTimer = null;
      reconcileAnnotations();
    }, SPA_DEBOUNCE_MS);
  }

  function startSPASettling() {
    stopSPASettling();
    if (!document.body && !document.documentElement) return;
    if (typeof MutationObserver !== 'function') return;

    // Only observe if there is at least one non-page-level annotation not yet anchored.
    let needsWatch = false;
    for (let i = 0; i < annotations.length; i++) {
      const a = annotations[i];
      if (a && a.id && !a.pageLevel && !anchoredMap.has(a.id)) {
        needsWatch = true;
        break;
      }
    }
    if (!needsWatch) return;

    spaObserver = new MutationObserver(function (mutations) {
      for (let i = 0; i < mutations.length; i++) {
        const t = mutations[i].target;
        if (host && (t === host || host.contains(t))) continue;
        scheduleDebouncedReconcile();
        return;
      }
    });

    const root = document.body || document.documentElement;
    spaObserver.observe(root, {
      childList: true,
      subtree: true,
      characterData: true
    });

    spaWindowTimer = setTimeout(function () {
      stopSPASettling();
    }, SPA_SETTLE_MS);
  }

  // --- One-Shot Crosshair Pin Mode ---

  function hideHoverHighlight() {
    if (hoverBox) {
      hoverBox.classList.remove('is-visible');
      hoverBox.hidden = true;
      hoverBox.style.display = 'none';
    }
  }

  function updateHoverHighlight(el) {
    if (!hoverBox || !el || el === document.documentElement) {
      hideHoverHighlight();
      return;
    }
    const r = el.getBoundingClientRect();
    if (r.width <= 0 && r.height <= 0) {
      hideHoverHighlight();
      return;
    }
    hoverBox.style.left = r.left + 'px';
    hoverBox.style.top = r.top + 'px';
    hoverBox.style.width = r.width + 'px';
    hoverBox.style.height = r.height + 'px';
    const tag = el.tagName ? el.tagName.toLowerCase() : 'el';
    const label = computeElementLabel(el);
    hoverTag.textContent = label && label.toLowerCase() !== tag ? tag + ' · ' + label : tag;
    hoverBox.hidden = false;
    hoverBox.style.display = 'block';
    hoverBox.classList.add('is-visible');
  }

  function onPinShieldMouseMove(e) {
    if (!pinMode.active) return;
    const el = hitTestPageElement(e.clientX, e.clientY);
    updateHoverHighlight(el);
  }

  function exitPinModeInternal(shouldEmit) {
    const wasActive = pinMode.active;
    pinMode = { active: false, repinId: '' };
    if (pinShield) {
      pinShield.classList.remove('is-active');
      pinShield.hidden = true;
      pinShield.style.display = 'none';
    }
    if (pinBanner) {
      pinBanner.classList.remove('is-active');
      pinBanner.hidden = true;
      pinBanner.style.display = 'none';
    }
    hideHoverHighlight();
    if (wasActive && shouldEmit) {
      emit({ type: 'pin_mode_changed', active: false });
    }
  }

  function onPinShieldClick(e) {
    if (!pinMode.active) return;
    e.preventDefault();
    e.stopPropagation();

    const repinId = pinMode.repinId;
    const x = e.clientX;
    const y = e.clientY;
    const target = hitTestPageElement(x, y);

    // One-shot: exit pin mode immediately on click.
    exitPinModeInternal(true);

    if (!target) return;

    const selector = computeSelector(target);
    const elementLabel = computeElementLabel(target);
    const snippet = extractElementSnippet(target);
    const rect = computeRelativeRect(target, x, y);

    if (repinId === '__edzet_clip__') {
      emit({
        type: 'clip_element',
        selector: selector,
        elementLabel: elementLabel,
        exact: snippet.exact
      });
      return;
    }

    if (repinId) {
      emit({
        type: 'repin',
        id: repinId,
        selector: selector,
        elementLabel: elementLabel,
        exact: snippet.exact,
        prefix: snippet.prefix,
        suffix: snippet.suffix,
        rect: rect
      });
      return;
    }

    openComposerForElement(
      target,
      {
        selector: selector,
        elementLabel: elementLabel,
        exact: snippet.exact,
        quote: snippet.exact,
        prefix: snippet.prefix,
        suffix: snippet.suffix,
        rect: rect
      },
      { x: x, y: y }
    );
  }

  function startPinMode(repinAnnotationId) {
    if (!ensureMounted()) return;
    hideSelectionPill();
    closePopover();
    const repinId = typeof repinAnnotationId === 'string' ? repinAnnotationId : '';
    pinMode = { active: true, repinId: repinId };
    pinBannerText.textContent = repinId === '__edzet_clip__'
      ? 'Click any element to clip to Canvas'
      : repinId
        ? 'Click an element to re-pin note'
        : 'Click any element to pin a note';
    pinShield.hidden = false;
    pinShield.style.display = 'block';
    pinShield.classList.add('is-active');
    pinBanner.hidden = false;
    pinBanner.style.display = 'inline-flex';
    pinBanner.classList.add('is-active');
    const evt = { type: 'pin_mode_changed', active: true };
    if (repinId) evt.repinId = repinId;
    emit(evt);
  }

  function cancelPinMode() {
    if (!pinMode.active) return;
    exitPinModeInternal(true);
  }

  // --- Text-Selection Floating Pill ---

  function hideSelectionPill() {
    pendingSelection = null;
    if (selectionPill) {
      selectionPill.classList.remove('is-visible');
      selectionPill.hidden = true;
      selectionPill.style.display = 'none';
    }
  }

  function updateSelectionPill() {
    if (!mounted || pinMode.active || (activePopover && activePopover.mode === 'create')) {
      hideSelectionPill();
      return;
    }
    const sel = window.getSelection ? window.getSelection() : null;
    if (!sel || sel.isCollapsed || sel.rangeCount === 0) {
      hideSelectionPill();
      return;
    }
    const text = normalizeText(sel.toString());
    if (!text) {
      hideSelectionPill();
      return;
    }
    if (
      document.activeElement === host ||
      isEditableNode(sel.anchorNode) ||
      isEditableNode(sel.focusNode) ||
      isEditableNode(document.activeElement)
    ) {
      hideSelectionPill();
      return;
    }
    if (host && (host.contains(sel.anchorNode) || host.contains(sel.focusNode))) {
      hideSelectionPill();
      return;
    }

    const range = sel.getRangeAt(0);
    const rect = range.getBoundingClientRect();
    if (rect.width === 0 && rect.height === 0) {
      hideSelectionPill();
      return;
    }

    const ctx = computeSelectionContext(range);
    if (!ctx) {
      hideSelectionPill();
      return;
    }

    pendingSelection = ctx;
    selectionPill.hidden = false;
    selectionPill.style.display = 'inline-flex';
    selectionPill.classList.add('is-visible');

    const pillRect = selectionPill.getBoundingClientRect();
    const pw = pillRect.width || 96;
    const ph = pillRect.height || 30;
    const vw = window.innerWidth || 1280;
    const vh = window.innerHeight || 800;

    let left = rect.left + rect.width / 2 - pw / 2;
    left = clamp(left, 8, Math.max(8, vw - pw - 8));

    let top = rect.top - ph - 8;
    if (top < 8) {
      top = Math.min(vh - ph - 8, rect.bottom + 8);
    }

    selectionPill.style.left = Math.round(left) + 'px';
    selectionPill.style.top = Math.round(top) + 'px';
  }

  function scheduleSelectionUpdate(delay) {
    if (selectionTimer) clearTimeout(selectionTimer);
    selectionTimer = setTimeout(function () {
      selectionTimer = null;
      updateSelectionPill();
    }, delay);
  }

  function onSelectionPillClick() {
    const snap = pendingSelection;
    hideSelectionPill();
    if (!snap) return;

    // Clear browser text selection so composer feels clean.
    try {
      const sel = window.getSelection();
      if (sel && sel.removeAllRanges) sel.removeAllRanges();
    } catch (_) {}

    openComposerForElement(
      snap.anchorEl,
      {
        selector: snap.selector,
        elementLabel: snap.elementLabel,
        exact: snap.exact,
        quote: snap.quote,
        prefix: snap.prefix,
        suffix: snap.suffix,
        rect: snap.rect
      },
      {
        x: snap.selRect.left + snap.selRect.width / 2,
        y: snap.selRect.top
      }
    );
  }

  // --- Right-click / Point Note Creation ---

  function addNoteAtPoint(x, y) {
    if (!ensureMounted()) return false;
    if (pinMode.active) {
      exitPinModeInternal(true);
    }
    hideSelectionPill();

    const target = hitTestPageElement(x, y) || document.body;
    if (!target) return false;

    const selector = computeSelector(target);
    const elementLabel = computeElementLabel(target);
    const snippet = extractElementSnippet(target);
    const rect = computeRelativeRect(target, x, y);

    openComposerForElement(
      target,
      {
        selector: selector,
        elementLabel: elementLabel,
        exact: snippet.exact,
        quote: snippet.exact,
        prefix: snippet.prefix,
        suffix: snippet.suffix,
        rect: rect
      },
      { x: x, y: y }
    );
    return true;
  }

  // --- Focus Annotation ---

  function focusAnnotation(id) {
    if (!ensureMounted()) return false;
    const entry = anchoredMap.get(id);
    if (!entry || !entry.el || !entry.el.isConnected) {
      return false;
    }

    try {
      entry.el.scrollIntoView({ behavior: 'smooth', block: 'center', inline: 'nearest' });
    } catch (_) {
      entry.el.scrollIntoView();
    }

    const theme = COLOR_THEME[normalizeColor(entry.ann.color)];
    focusRingTarget = entry.el;
    focusRing.style.setProperty('--edzet-focus-accent', theme.accent);
    focusRing.style.setProperty('--edzet-focus-ring', theme.ring);
    focusRing.style.setProperty('--edzet-focus-tint', theme.tint);
    focusRing.hidden = false;
    focusRing.style.display = 'block';
    focusRing.classList.add('is-visible');
    scheduleReposition();

    if (focusRingTimer) clearTimeout(focusRingTimer);
    focusRingTimer = setTimeout(function () {
      focusRingTimer = null;
      focusRing.classList.remove('is-visible');
      focusRing.hidden = true;
      focusRing.style.display = 'none';
      focusRingTarget = null;
    }, 1800);

    openAnnotationPopover(id);
    return true;
  }

  // --- Pin Visibility Toggle ---

  function setPinsVisible(visible) {
    pinsVisible = Boolean(visible);
    if (pinsLayer) {
      if (pinsVisible) {
        pinsLayer.classList.remove('is-hidden');
        pinsLayer.hidden = false;
        pinsLayer.style.display = '';
        scheduleReposition();
      } else {
        pinsLayer.classList.add('is-hidden');
        pinsLayer.hidden = true;
        pinsLayer.style.display = 'none';
        if (focusRing) {
          focusRing.classList.remove('is-visible');
          focusRing.hidden = true;
          focusRing.style.display = 'none';
          focusRingTarget = null;
        }
        if (focusRingTimer) {
          clearTimeout(focusRingTimer);
          focusRingTimer = null;
        }
        if (activePopover && activePopover.mode !== 'create') {
          closePopover();
        }
      }
    }
  }

  // --- Cosmetic CSS Helper (Ad-Blocker Container Hiding) ---

  function applyCosmeticCSS(css) {
    const trimmed = typeof css === 'string' ? css.trim() : '';

    // Prefer Constructable Stylesheets on document.adoptedStyleSheets so cosmetic
    // ad-blocking rules survive strict page style-src CSP policies.
    if (typeof CSSStyleSheet === 'function' && 'adoptedStyleSheets' in document) {
      try {
        if (!trimmed) {
          if (cosmeticSheet) {
            document.adoptedStyleSheets = document.adoptedStyleSheets.filter(function (s) {
              return s !== cosmeticSheet;
            });
            cosmeticSheet = null;
          }
          return;
        }
        if (!cosmeticSheet) {
          cosmeticSheet = new CSSStyleSheet();
          document.adoptedStyleSheets = document.adoptedStyleSheets.concat([cosmeticSheet]);
        }
        cosmeticSheet.replaceSync(trimmed);
        return;
      } catch (_) {
        // Fall back to <style> injection below.
      }
    }

    const parent = document.head || document.documentElement;
    if (!parent) {
      pendingCosmeticCSS = css || '';
      return;
    }
    let styleEl = document.querySelector('style[' + COSMETIC_STYLE_ATTR + '="true"]');
    if (!trimmed) {
      if (styleEl && styleEl.parentNode) {
        styleEl.parentNode.removeChild(styleEl);
      }
      return;
    }
    if (!styleEl) {
      styleEl = document.createElement('style');
      styleEl.setAttribute(COSMETIC_STYLE_ATTR, 'true');
      parent.appendChild(styleEl);
    }
    styleEl.textContent = trimmed;
  }

  function setCosmeticCSS(css) {
    applyCosmeticCSS(css);
  }

  // --- Public setAnnotations ---

  function setAnnotations(list, opts) {
    annotations = Array.isArray(list) ? list.slice() : [];
    healedSignatures.clear();
    lastStatusesJSON = '';

    if (opts && typeof opts === 'object') {
      if (typeof opts.visible === 'boolean') {
        setPinsVisible(opts.visible);
      }
      if (typeof opts.activeNodeId === 'string') {
        activeNodeId = opts.activeNodeId;
      }
    }

    if (ensureMounted() && document.body) {
      reconcileAnnotations();
      startSPASettling();
    }
  }

  // --- Global Document Listeners ---

  document.addEventListener('keydown', function (e) {
    if (e.key === 'Escape') {
      if (pinMode.active) {
        e.preventDefault();
        e.stopPropagation();
        cancelPinMode();
      } else if (activePopover) {
        e.preventDefault();
        e.stopPropagation();
        closePopover();
      } else if (pendingSelection) {
        hideSelectionPill();
      }
    }
  }, true);

  document.addEventListener('mousedown', function (e) {
    if (e.target === host) return;
    if (activePopover) {
      closePopover();
    }
  }, true);

  document.addEventListener('mouseup', function (e) {
    if (e.target === host) return;
    scheduleSelectionUpdate(20);
  }, true);

  document.addEventListener('keyup', function (e) {
    if (e.target === host) return;
    scheduleSelectionUpdate(40);
  }, true);

  document.addEventListener('selectionchange', function () {
    scheduleSelectionUpdate(SELECTION_DEBOUNCE_MS);
  });

  document.addEventListener('contextmenu', function (e) {
    if (e.target === host) return;
    emit({
      type: 'context_target',
      x: e.clientX,
      y: e.clientY
    });
  }, true);

  window.addEventListener('scroll', scheduleReposition, { passive: true, capture: true });
  window.addEventListener('resize', scheduleReposition, { passive: true });

  // --- Lifecycle Bootstrap (safe if injected at document_start) ---

  function onDOMReady() {
    if (ensureMounted() && annotations.length > 0) {
      reconcileAnnotations();
      startSPASettling();
    }
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', onDOMReady, { once: true });
    window.addEventListener('load', function () {
      if (annotations.length > 0) {
        reconcileAnnotations();
      }
    }, { once: true });
    // Mount early if documentElement already exists.
    if (document.documentElement) {
      ensureMounted();
    }
  } else {
    onDOMReady();
  }

  // --- Public API ---

  window.__edzetOverlay = {
    __initialized: true,
    setAnnotations: setAnnotations,
    startPinMode: startPinMode,
    cancelPinMode: cancelPinMode,
    addNoteAtPoint: addNoteAtPoint,
    focusAnnotation: focusAnnotation,
    setPinsVisible: setPinsVisible,
    setCosmeticCSS: setCosmeticCSS
  };
})();
