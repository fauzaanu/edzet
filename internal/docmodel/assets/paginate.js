/* Edzet paginator. ES2020, no requestAnimationFrame, no network.
 *
 * Splits rendered docmodel HTML (the `.ez-doc` tree) into fixed-size pages.
 * Configuration comes from `<template id="ez-pages" data-config="{json}">`
 * (whose content may hold band templates marked
 * `data-ez-band="header:default|first|even"` / `"footer:..."`), or from
 * `window.edzetPaginate(root, config)`.
 *
 * Config (CSS px unless a unit is given; lengths accept px, pt, in, cm, mm, tw):
 *   width, height, margin: {top, end, bottom, start} | "top end bottom start"
 *   size ("A4", "Letter", ...), orientation ("portrait" | "landscape")
 *   direction ("rtl" | "ltr"), columns, gap, rule
 *   headerOffset, footerOffset, differentFirst, evenOdd
 *   pageStart, pageFormat (decimal, lower-roman, upper-roman, arabic-indic, thaana)
 *   watermark: {text, image, opacity, angle, color}
 *   border: CSS border shorthand drawn inside the page edge
 *   widows, orphans (default 2), maxPages (cap 2000), footnotes (default true)
 *   gap between pages on screen: pageGap
 *
 * Returns a promise of {pages, width, height, links, anchors, warnings}:
 * links are [{page, x, y, width, height, href}] and anchors [{id, page, x, y}]
 * in CSS px relative to each page's top left corner (page is 1-based).
 */
(function () {
  'use strict';

  const PX = { px: 1, pt: 4 / 3, in: 96, cm: 96 / 2.54, mm: 96 / 25.4, tw: 1 / 15, pc: 16 };
  const SIZES = {
    A3: ['297mm', '420mm'], A4: ['210mm', '297mm'], A5: ['148mm', '210mm'], B5: ['176mm', '250mm'],
    Letter: ['8.5in', '11in'], Legal: ['8.5in', '14in'],
  };
  const THAANA = ['ހ', 'ށ', 'ނ', 'ރ', 'ބ', 'ޅ', 'ކ', 'އ', 'ވ', 'މ', 'ފ', 'ދ', 'ތ', 'ލ', 'ގ', 'ޏ', 'ސ', 'ޑ', 'ޒ', 'ޓ', 'ޔ', 'ޕ', 'ޖ', 'ޗ'];
  const MAX_PAGES = 2000;
  const EPS = 0.5;

  function length(v, fallback) {
    if (typeof v === 'number' && isFinite(v)) return v;
    if (typeof v !== 'string') return fallback;
    const m = /^\s*(-?\d+(?:\.\d+)?)\s*(px|pt|in|cm|mm|tw|pc)?\s*$/.exec(v);
    if (!m) return fallback;
    return parseFloat(m[1]) * PX[m[2] || 'px'];
  }

  function margins(v, fallback) {
    if (v && typeof v === 'object') {
      return {
        top: length(v.top, fallback), end: length(v.end ?? v.right, fallback),
        bottom: length(v.bottom, fallback), start: length(v.start ?? v.left, fallback),
      };
    }
    const parts = typeof v === 'string' ? v.trim().split(/\s+/).map((p) => length(p, fallback)) : [];
    const [top = fallback, end = top, bottom = top, start = end] = parts;
    return { top, end, bottom, start };
  }

  function roman(n) {
    const table = [[1000, 'M'], [900, 'CM'], [500, 'D'], [400, 'CD'], [100, 'C'], [90, 'XC'], [50, 'L'], [40, 'XL'], [10, 'X'], [9, 'IX'], [5, 'V'], [4, 'IV'], [1, 'I']];
    let out = '';
    for (const [v, s] of table) while (n >= v) { out += s; n -= v; }
    return out;
  }

  function formatNumber(n, format) {
    switch (format) {
      case 'lower-roman': return n >= 1 && n < 4000 ? roman(n).toLowerCase() : String(n);
      case 'upper-roman': return n >= 1 && n < 4000 ? roman(n) : String(n);
      case 'arabic-indic': return String(n).replace(/\d/g, (d) => String.fromCharCode(0x0660 + Number(d)));
      case 'thaana': {
        if (n < 1) return String(n);
        return THAANA[(n - 1) % THAANA.length].repeat(Math.floor((n - 1) / THAANA.length) + 1);
      }
      case 'lower-alpha':
      case 'upper-alpha': {
        if (n < 1) return String(n);
        const c = String.fromCharCode(((n - 1) % 26) + 97).repeat(Math.floor((n - 1) / 26) + 1);
        return format === 'upper-alpha' ? c.toUpperCase() : c;
      }
    }
    return String(n);
  }

  // parseTabs reads the canonical docmodel tab list "720tw:start:dot,...".
  function parseTabs(s) {
    if (typeof s !== 'string' || !s.trim()) return [];
    return s.split(',').map((part) => {
      const [pos, align = 'start', leader = 'none'] = part.trim().split(':');
      return { pos: length(pos, NaN), align, leader };
    }).filter((t) => isFinite(t.pos)).sort((a, b) => a.pos - b.pos);
  }

  // nextStop picks the stop after `at` (px from the paragraph's start edge),
  // falling back to default stops every `every` px.
  function nextStop(stops, at, every) {
    for (const stop of stops) if (stop.pos > at + 0.5) return stop;
    const step = every > 0 ? every : 48;
    return { pos: (Math.floor(at / step) + 1) * step, align: 'start', leader: 'none' };
  }

  function readConfig(root, given) {
    const doc = root.ownerDocument;
    const tpl = doc.getElementById('ez-pages');
    let cfg = {};
    if (tpl) {
      try { cfg = JSON.parse(tpl.getAttribute('data-config') || '{}') || {}; } catch (_) { cfg = {}; }
    }
    cfg = Object.assign({}, cfg, given || {});
    const bands = {};
    if (tpl && tpl.content) {
      for (const el of tpl.content.querySelectorAll('[data-ez-band]')) bands[el.getAttribute('data-ez-band')] = el;
    }
    if (cfg.bands) for (const k of Object.keys(cfg.bands)) bands[k] = cfg.bands[k];
    return normalize(cfg, bands);
  }

  function normalize(cfg, bands) {
    const size = SIZES[cfg.size] || SIZES.A4;
    let width = length(cfg.width, length(size[0]));
    let height = length(cfg.height, length(size[1]));
    if (cfg.orientation === 'landscape' && width < height) [width, height] = [height, width];
    if (cfg.orientation === 'portrait' && width > height) [width, height] = [height, width];
    const margin = margins(cfg.margin, 96);
    const maxPages = Math.min(MAX_PAGES, Math.max(1, Number(cfg.maxPages) || MAX_PAGES));
    return {
      width, height, margin,
      direction: cfg.direction === 'rtl' ? 'rtl' : cfg.direction === 'ltr' ? 'ltr' : '',
      columns: Math.max(1, Math.min(4, Number(cfg.columns) || 1)),
      gap: length(cfg.gap, 24), rule: !!cfg.rule,
      headerOffset: length(cfg.headerOffset, Math.min(48, margin.top / 2)),
      footerOffset: length(cfg.footerOffset, Math.min(48, margin.bottom / 2)),
      differentFirst: !!cfg.differentFirst, evenOdd: !!cfg.evenOdd,
      pageStart: Number(cfg.pageStart) || 1, pageFormat: cfg.pageFormat || 'decimal',
      watermark: cfg.watermark || null, border: typeof cfg.border === 'string' ? cfg.border : '',
      widows: Math.max(1, Number(cfg.widows) || 2), orphans: Math.max(1, Number(cfg.orphans) || 2),
      footnotes: cfg.footnotes !== false, pageGap: length(cfg.pageGap, 0),
      maxPages, bands: bands || {},
    };
  }

  // ---------------------------------------------------------------- waiting

  async function settle(root) {
    const doc = root.ownerDocument;
    if (doc.fonts && doc.fonts.ready) {
      try { await doc.fonts.ready; } catch (_) { /* fonts are best effort */ }
    }
    const images = Array.from(root.querySelectorAll('img'));
    await Promise.all(images.map((img) => {
      if (img.complete) return img.decode ? img.decode().catch(() => {}) : null;
      return new Promise((resolve) => {
        img.addEventListener('load', resolve, { once: true });
        img.addEventListener('error', resolve, { once: true });
      });
    }));
  }

  // ---------------------------------------------------------------- tabs

  function layoutTabs(scope, every) {
    if (!scope.querySelector('.ez-tab')) return;
    const groups = [];
    for (const para of scope.querySelectorAll('[data-ez-tabs], .ez-p, .ez-h, .ez-li-body')) {
      const tabs = para.querySelectorAll(':scope .ez-tab');
      if (!tabs.length) continue;
      groups.push({ para, tabs, stops: parseTabs(para.getAttribute('data-ez-tabs')) });
    }
    if (!groups.length) return;
    // Phase 1 (writes): reset all tabs across all paragraphs before measuring.
    for (const g of groups) {
      for (const tab of g.tabs) {
        tab.style.display = 'inline-block';
        tab.style.width = '0px';
        tab.textContent = '';
      }
    }
    const applyTab = (tab, width, stop) => {
      tab.style.width = width + 'px';
      if (stop.leader && stop.leader !== 'none') {
        tab.classList.add('ez-tab-leader');
        const dash = { dot: 'dotted', hyphen: 'dashed', underscore: 'solid', middleDot: 'dotted' }[stop.leader] || 'dotted';
        tab.style.borderBottom = '1px ' + dash + ' currentColor';
        tab.style.verticalAlign = 'baseline';
        tab.style.height = '0.3em';
      }
    };
    const computeTab = (tab, g) => {
      const r = tab.getBoundingClientRect();
      const at = g.rtl ? g.box.right - g.padStart - r.right : r.left - g.box.left - g.padStart;
      const stop = nextStop(g.stops, at, every);
      let width = stop.pos - at;
      if (stop.align === 'end' || stop.align === 'center' || stop.align === 'right' || stop.align === 'decimal') {
        const seg = segmentWidth(tab);
        width -= stop.align === 'center' ? seg / 2 : seg;
      }
      return { width: Math.max(0, width), stop };
    };
    // Phase 2 (reads): read paragraph geometry and first tab stop in one batch.
    const firstWrites = [];
    for (const g of groups) {
      const style = getComputedStyle(g.para);
      g.rtl = style.direction === 'rtl';
      g.padStart = parseFloat(g.rtl ? style.paddingRight : style.paddingLeft) || 0;
      g.box = g.para.getBoundingClientRect();
      const res = computeTab(g.tabs[0], g);
      firstWrites.push([g.tabs[0], res.width, res.stop]);
    }
    // Phase 3 (writes): apply first tab widths in one batch.
    for (const [tab, width, stop] of firstWrites) applyTab(tab, width, stop);
    // Phase 4: paragraphs with multiple tabs depend on prior tab widths.
    for (const g of groups) {
      for (let i = 1; i < g.tabs.length; i++) {
        const res = computeTab(g.tabs[i], g);
        applyTab(g.tabs[i], res.width, res.stop);
      }
    }
  }

  // segmentWidth measures the text after a tab up to the next tab or the end.
  function segmentWidth(tab) {
    const range = tab.ownerDocument.createRange();
    range.setStartAfter(tab);
    let end = tab.nextSibling;
    let last = null;
    while (end && !(end.nodeType === 1 && end.classList.contains('ez-tab'))) { last = end; end = end.nextSibling; }
    if (!last) return 0;
    range.setEndAfter(last);
    return range.getBoundingClientRect().width;
  }

  // ---------------------------------------------------------------- pages

  class Paginator {
    constructor(root, cfg) {
      this.root = root;
      this.doc = root.ownerDocument;
      this.cfg = cfg;
      this.pages = [];
      this.warnings = [];
      this.notes = new Map();
      this.carry = [];
      this.sectionIndex = 0;
      this.section = this.sectionConfig(null);
    }

    sectionConfig(el, parent) {
      const base = this.cfg;
      if (!el) return Object.assign({}, base, { columnsStyle: base.columns });
      const attr = (k) => el.getAttribute('data-ez-' + k);
      const out = Object.assign({}, base);
      if (parent) {
        if (parent.headerName) out.headerName = parent.headerName;
        if (parent.footerName) out.footerName = parent.footerName;
        if (typeof parent.watermarkText === 'string') out.watermarkText = parent.watermarkText;
      }
      if (attr('size') && SIZES[attr('size')]) {
        out.width = length(SIZES[attr('size')][0]);
        out.height = length(SIZES[attr('size')][1]);
      }
      const orientation = attr('orientation');
      if (orientation === 'landscape' && out.width < out.height) [out.width, out.height] = [out.height, out.width];
      if (orientation === 'portrait' && out.width > out.height) [out.width, out.height] = [out.height, out.width];
      if (attr('margin')) out.margin = margins(attr('margin'), 96);
      if (attr('columns')) out.columns = Math.max(1, Math.min(4, Number(attr('columns')) || 1));
      if (attr('gap')) out.gap = length(attr('gap'), out.gap);
      if (attr('rule')) out.rule = attr('rule') === 'true';
      if (attr('pageformat')) out.pageFormat = attr('pageformat');
      if (attr('pagestart')) out.restart = Number(attr('pagestart')) || 1;
      if (attr('verticalalign')) out.verticalAlign = attr('verticalalign');
      if (attr('header')) out.headerName = attr('header');
      if (attr('footer')) out.footerName = attr('footer');
      if (el.hasAttribute('data-ez-watermark')) out.watermarkText = attr('watermark') || '';
      out.break = attr('break') || 'page';
      return out;
    }

    newPage() {
      if (this.pages.length >= this.cfg.maxPages) {
        if (!this.capped) {
          this.capped = true;
          this.warnings.push({ code: 'page_cap', message: 'Stopped at ' + this.cfg.maxPages + ' pages.' });
        }
        return null;
      }
      const s = this.section;
      const page = this.doc.createElement('div');
      page.className = 'ez-page';
      const dir = this.cfg.direction || '';
      if (dir) page.setAttribute('dir', dir);
      Object.assign(page.style, {
        position: 'relative', boxSizing: 'border-box', overflow: 'hidden',
        width: s.width + 'px', height: s.height + 'px', breakAfter: 'page', pageBreakAfter: 'always',
        marginBlockEnd: this.cfg.pageGap ? this.cfg.pageGap + 'px' : '0',
      });
      const body = this.doc.createElement('div');
      body.className = 'ez-page-body';
      Object.assign(body.style, {
        position: 'absolute', top: s.margin.top + 'px', bottom: s.margin.bottom + 'px',
        insetInlineStart: s.margin.start + 'px', insetInlineEnd: s.margin.end + 'px',
        display: 'flex', flexDirection: 'column',
      });
      const flow = this.doc.createElement('div');
      flow.className = 'ez-page-flow';
      Object.assign(flow.style, { flex: '1 1 auto', minHeight: '0', position: 'relative', display: 'flow-root' });
      if (s.columns > 1) {
        Object.assign(flow.style, {
          columnCount: String(s.columns), columnGap: s.gap + 'px', columnFill: 'auto',
          columnRule: s.rule ? '0.75pt solid currentColor' : '',
        });
      }
      if (s.verticalAlign === 'center' || s.verticalAlign === 'bottom') {
        flow.style.display = 'flex';
        flow.style.flexDirection = 'column';
        flow.style.justifyContent = s.verticalAlign === 'center' ? 'center' : 'flex-end';
      }
      const notes = this.doc.createElement('div');
      notes.className = 'ez-page-notes';
      notes.style.flex = '0 0 auto';
      body.append(flow, notes);
      page.append(body);
      const info = { el: page, flow, notes, noteList: null, section: s, sectionIndex: this.sectionIndex, refs: [], flowBox: null };
      this.pages.push(info);
      this.root.append(page);
      this.page = info;
      for (const li of this.carry.splice(0)) this.addNote(li);
      return info;
    }

    flowRect() {
      if (!this.page.flowBox) this.page.flowBox = this.page.flow.getBoundingClientRect();
      return this.page.flowBox;
    }

    // With pre-wrap, a line's trailing spaces hang outside the inline
    // margin and still get range rectangles. A page break cannot fix this.
    // Only multicolumn layout puts later lines past the inline edge, in
    // another column across the gutter (on the left for RTL).
    outsideFlow(r, box) {
      if (r.width <= 0 && r.height <= 0) return false;
      if (r.bottom > box.bottom + EPS || r.top < box.top - EPS) return true;
      const section = this.page.section;
      return section.columns > 1 &&
        (r.left >= box.right + section.gap - EPS || r.right <= box.left - section.gap + EPS);
    }

    overflowing(node) {
      const box = this.flowRect();
      const target = node || this.page.flow;
      // Keep real, oversized block boxes on the scale-to-fit path.
      if (target.nodeType === 1 && target !== this.page.flow) {
        for (const r of target.getClientRects()) {
          if (r.width > box.width + EPS || this.outsideFlow(r, box)) return true;
        }
      }
      const range = this.doc.createRange();
      range.selectNodeContents(target);
      return !this.rangeFits(range, box);
    }

    rangeFits(range, box = this.flowRect()) {
      for (const r of range.getClientRects()) {
        if (this.outsideFlow(r, box)) return false;
      }
      return true;
    }

    empty() {
      return !this.page.flow.firstChild;
    }

    // ------------------------------------------------------------ footnotes

    collectNotes(root) {
      for (const list of root.querySelectorAll('.ez-footnotes')) {
        for (const li of list.querySelectorAll('li[id^="ez-fn-"]')) this.notes.set(li.id, li);
        list.remove();
      }
    }

    addNote(li) {
      const page = this.page;
      if (!page.noteList) {
        const box = this.doc.createElement('div');
        box.className = 'ez-footnotes ez-page-footnotes';
        const ol = this.doc.createElement('ol');
        box.append(ol);
        page.notes.append(box);
        page.noteList = ol;
      }
      page.noteList.append(li);
      page.flowBox = null;
    }

    placeNotes(node) {
      if (!this.notes.size || node.nodeType !== 1) return;
      const refs = node.matches('sup.ez-fnref') ? [node] : Array.from(node.querySelectorAll('sup.ez-fnref'));
      for (const sup of refs) {
        const a = sup.querySelector('a[href^="#ez-fn-"]');
        const id = a && a.getAttribute('href').slice(1);
        const li = id && this.notes.get(id);
        if (!li) continue;
        this.notes.delete(id);
        this.addNote(li);
        if (this.overflowing(null)) {
          // Word continues a footnote that does not fit on the next page.
          li.remove();
          this.page.flowBox = null;
          this.carry.push(li);
        }
      }
    }

    // ------------------------------------------------------------ splitting

    isKeepNext(el) {
      if (!el || el.nodeType !== 1) return false;
      if (el.matches('h1, h2, h3, h4, h5, h6, .ez-h, [data-ez-keep-next]')) return true;
      const cs = getComputedStyle(el);
      return cs.breakAfter === 'avoid' || cs.pageBreakAfter === 'avoid';
    }

    unsplittable(el) {
      if (el.matches('h1, h2, h3, h4, h5, h6, .ez-h, figure, img, svg, math, .ez-keep, .ez-math, .ez-rule, hr, [data-ez-cant-split], tr')) return true;
      const cs = getComputedStyle(el);
      return cs.breakInside === 'avoid' || cs.pageBreakInside === 'avoid';
    }

    isTextBlock(el) {
      if (el.matches('p, pre, figcaption, .ez-p, .ez-li-body, .ez-code, dd, dt')) return true;
      for (const c of el.children) {
        const d = getComputedStyle(c).display;
        if (d === 'block' || d === 'flex' || d === 'grid' || d === 'table' || d === 'list-item') return false;
      }
      return true;
    }

    // split is called with `node` attached inside the flow and overflowing.
    // It leaves a head that fits in place of node and returns the tail, or
    // returns null when nothing of node fits (node is left attached).
    split(node) {
      if (node.nodeType !== 1 || this.unsplittable(node)) return null;
      if (node.matches('table')) return this.splitTable(node);
      if (this.isTextBlock(node)) return this.splitText(node);
      return this.splitContainer(node);
    }

    splitContainer(node) {
      const head = node.cloneNode(false);
      node.parentNode.insertBefore(head, node);
      let moved = 0;
      let tail = null;
      while (node.firstChild) {
        const child = node.firstChild;
        head.append(child);
        if (!this.overflowing(head)) { if (child.nodeType === 1 || child.textContent.trim()) moved++; continue; }
        const part = child.nodeType === 1 ? this.split(child) : null;
        if (part) {
          node.insertBefore(part, node.firstChild);
          moved++;
        } else {
          node.insertBefore(child, node.firstChild);
          // keep a heading with what follows it
          const prev = head.lastElementChild;
          if (prev && this.isKeepNext(prev) && head.children.length > 1) node.insertBefore(prev, node.firstChild);
        }
        break;
      }
      if (!moved || !head.firstChild) {
        while (head.firstChild) node.insertBefore(head.lastChild, node.firstChild);
        head.remove();
        return null;
      }
      tail = node;
      tail.parentNode.removeChild(tail);
      this.continueAttrs(head, tail);
      return tail;
    }

    continueAttrs(head, tail) {
      tail.removeAttribute('id');
      tail.setAttribute('data-ez-continued', 'true');
      if (tail.matches('ol')) {
        const start = Number(head.getAttribute('start') || 1);
        const count = head.querySelectorAll(':scope > li').length;
        tail.setAttribute('start', String(start + count));
      }
      const ids = new Set(Array.from(head.querySelectorAll('[id]'), (e) => e.id));
      for (const el of tail.querySelectorAll('[id]')) if (ids.has(el.id)) el.removeAttribute('id');
    }

    splitTable(table) {
      const head = table.cloneNode(false);
      const tail = table.cloneNode(false);
      const caption = table.querySelector(':scope > caption');
      const colgroup = table.querySelector(':scope > colgroup');
      const thead = table.querySelector(':scope > thead');
      const repeat = table.getAttribute('data-ez-repeat-header') !== 'false';
      const rows = Array.from(table.querySelectorAll(':scope > tbody > tr, :scope > tr, :scope > tfoot > tr'));
      if (!rows.length) return null;
      table.parentNode.insertBefore(head, table);
      table.remove();
      if (caption) head.append(caption);
      if (colgroup) head.append(colgroup.cloneNode(true));
      if (thead) head.append(thead);
      const body = this.doc.createElement('tbody');
      head.append(body);
      // Exponential galloping + binary search over row count: O(log R) reflows
      // instead of O(R) synchronous table re-layouts.
      let cur = 0;
      const setRowCount = (target) => {
        if (target > cur) {
          const frag = this.doc.createDocumentFragment();
          for (let j = cur; j < target; j++) frag.append(rows[j]);
          body.append(frag);
        } else if (target < cur) {
          for (let j = cur - 1; j >= target; j--) rows[j].remove();
        }
        cur = target;
      };
      let fitted = 0;
      setRowCount(1);
      if (!this.overflowing(head)) {
        let lo = 1;
        let hi = rows.length;
        let step = 1;
        while (lo < rows.length) {
          const probe = Math.min(rows.length, lo + step);
          setRowCount(probe);
          if (!this.overflowing(head)) {
            lo = probe;
            step *= 2;
          } else {
            hi = probe - 1;
            break;
          }
        }
        while (lo < hi) {
          const mid = (lo + hi + 1) >> 1;
          setRowCount(mid);
          if (!this.overflowing(head)) lo = mid; else hi = mid - 1;
        }
        setRowCount(lo);
        fitted = lo;
      } else {
        setRowCount(0);
      }
      if (!fitted) {
        // put the table back untouched
        head.replaceWith(table);
        if (caption) table.prepend(caption);
        if (thead) table.insertBefore(thead, table.querySelector(':scope > tbody, :scope > tr'));
        for (const row of rows) (table.querySelector(':scope > tbody') || table).append(row);
        return null;
      }
      if (colgroup) tail.append(colgroup);
      if (thead && repeat) {
        const again = thead.cloneNode(true);
        again.setAttribute('data-ez-repeated', 'true');
        for (const el of again.querySelectorAll('[id]')) el.removeAttribute('id');
        tail.append(again);
      }
      const rest = this.doc.createElement('tbody');
      for (const row of rows.slice(fitted)) rest.append(row);
      tail.append(rest);
      tail.removeAttribute('id');
      tail.setAttribute('data-ez-continued', 'true');
      return tail;
    }

    textPoint(el, offset) {
      const walker = this.doc.createTreeWalker(el, NodeFilter.SHOW_TEXT);
      let node = walker.nextNode();
      let last = null;
      while (node) {
        if (offset <= node.data.length) return [node, offset];
        offset -= node.data.length;
        last = node;
        node = walker.nextNode();
      }
      return last ? [last, last.data.length] : [el, el.childNodes.length];
    }

    lineCount(range) {
      const lines = new Set();
      for (const r of range.getClientRects()) if (r.height > 0) lines.add(Math.round(r.bottom / 2));
      return lines.size;
    }

    splitText(el) {
      // Collect text nodes once instead of creating a new TreeWalker on every
      // binary-search probe.
      const nodes = [];
      const ends = [];
      const parts = [];
      let total = 0;
      const walker = this.doc.createTreeWalker(el, NodeFilter.SHOW_TEXT);
      for (let n = walker.nextNode(); n; n = walker.nextNode()) {
        nodes.push(n);
        total += n.data.length;
        ends.push(total);
        parts.push(n.data);
      }
      if (total < 2) return null;
      const text = parts.length === 1 ? parts[0] : parts.join('');
      const pointAt = (offset) => {
        if (!nodes.length) return [el, el.childNodes.length];
        if (offset > total) {
          const last = nodes[nodes.length - 1];
          return [last, last.data.length];
        }
        let lo = 0;
        let hi = nodes.length - 1;
        while (lo < hi) {
          const mid = (lo + hi) >> 1;
          if (ends[mid] < offset) lo = mid + 1; else hi = mid;
        }
        const prevEnd = lo > 0 ? ends[lo - 1] : 0;
        return [nodes[lo], offset - prevEnd];
      };
      const box = this.flowRect();
      const range = this.doc.createRange();
      const upTo = (k) => {
        range.setStart(el, 0);
        const [n, o] = pointAt(k);
        range.setEnd(n, o);
        return range;
      };
      // largest k whose text stays inside the page
      let lo = 0;
      let hi = total;
      while (lo < hi) {
        const mid = Math.ceil((lo + hi) / 2);
        if (this.rangeFits(upTo(mid), box)) lo = mid; else hi = mid - 1;
      }
      let k = lo;
      // back off to a line break opportunity
      if (k > 0 && k < total && !/\s/.test(text[k]) && !/\s/.test(text[k - 1])) {
        let j = k;
        while (j > 0 && !/\s/.test(text[j - 1])) j--;
        if (j > 0) k = j;
      }
      if (k <= 0) return null;
      const all = this.lineCount(upTo(total));
      let first = this.lineCount(upTo(k));
      const { widows, orphans } = this.cfg;
      if (all - first < widows && all > first) {
        const target = all - widows;
        if (target < orphans) return null;
        let a = 0;
        let b = k;
        while (a < b) {
          const mid = Math.ceil((a + b) / 2);
          if (this.lineCount(upTo(mid)) <= target) a = mid; else b = mid - 1;
        }
        k = a;
        while (k > 0 && !/\s/.test(text[k - 1])) k--;
        first = this.lineCount(upTo(k));
      }
      if (k <= 0 || first < Math.min(orphans, all)) return null;
      const cut = upTo(k);
      const head = el.cloneNode(false);
      head.append(cut.extractContents());
      el.parentNode.insertBefore(head, el);
      el.remove();
      const cs = getComputedStyle(head);
      if (cs.textAlign === 'justify') head.style.textAlignLast = 'justify';
      el.style.textIndent = '0';
      el.style.marginBlockStart = '0';
      head.style.marginBlockEnd = '0';
      // trim the leading space the break consumed
      const [n] = this.textPoint(el, 0);
      if (n && n.nodeType === 3) n.data = n.data.replace(/^\s+/, '');
      this.continueAttrs(head, el);
      return el;
    }

    // ------------------------------------------------------------ main loop

    flatten(doc) {
      // Top-level flow items, with sections unwrapped into section markers.
      const items = [];
      const walk = (parent, parentSection) => {
        const children = Array.from(parent.childNodes);
        for (let idx = 0; idx < children.length; idx++) {
          const child = children[idx];
          if (child.nodeType === 3 && !child.data.trim()) continue;
          if (child.nodeType === 1 && child.matches('header.ez-header, footer.ez-footer')) { child.remove(); continue; }
          if (child.nodeType === 1 && child.matches('section.ez-section')) {
            items.push({ section: child, parentSection });
            walk(child, child);
            if (parentSection) {
              const hasMore = children.slice(idx + 1).some((n) => n.nodeType === 1 || (n.nodeType === 3 && n.data.trim()));
              if (hasMore) items.push({ section: parentSection, restore: true });
            }
            continue;
          }
          items.push({ node: child });
        }
      };
      walk(doc, null);
      return items;
    }

    async run(source, meta) {
      this.collectNotes(source);
      const items = this.flatten(source);
      source.remove();
      if (!this.newPage()) return;
      const queue = items;
      const contentWidth = this.cfg.width - this.cfg.margin.start - this.cfg.margin.end;
      const canBatchPage = () => {
        const s = this.page.section;
        return meta && s.columns === 1 &&
          s.width === this.cfg.width &&
          s.margin.start === this.cfg.margin.start &&
          s.margin.end === this.cfg.margin.end &&
          s.verticalAlign !== 'center' && s.verticalAlign !== 'bottom';
      };
      let i = 0;
      while (i < queue.length) {
        const item = queue[i];
        if (item.section) {
          const parentCfg = item.parentSection ? this.sectionConfig(item.parentSection, null) : null;
          const next = this.sectionConfig(item.section, parentCfg);
          if (item.restore) delete next.restart;
          this.sectionIndex++;
          const geometry = next.width !== this.section.width || next.height !== this.section.height ||
            next.columns !== this.section.columns || JSON.stringify(next.margin) !== JSON.stringify(this.section.margin);
          this.section = next;
          if (next.break !== 'continuous' || geometry) {
            if (!this.empty() || this.pages.length === 0) { if (!this.newPage()) return; } else this.restyle();
            if ((next.break === 'odd' || next.break === 'even') && this.parityWrong(next.break)) {
              if (!this.newPage()) return;
            }
          }
          if (item.restore) this.page.restored = true;
          if (next.restart) this.page.restart = next.restart;
          i++;
          continue;
        }
        // Batch-append consecutive blocks conservatively estimated to fit on an
        // empty single-column page, turning ~30 reflows/page into 1 reflow.
        if (this.empty() && canBatchPage()) {
          const box = this.flowRect();
          const budget = box.height * 0.85;
          let sum = 0;
          let end = i;
          while (end < queue.length) {
            const q = queue[end];
            if (q.section) break;
            const n = q.node;
            if (n.nodeType !== 1) break;
            const m = meta.get(n);
            if (!m || m.pageBreak || m.breakBefore || m.hasFn || m.w > contentWidth - 1 || m.h <= 0) break;
            if (sum + m.h > budget) break;
            sum += m.h;
            end++;
          }
          if (end - i >= 2) {
            const frag = this.doc.createDocumentFragment();
            for (let k = i; k < end; k++) frag.append(queue[k].node);
            this.page.flow.append(frag);
            const lastNode = queue[end - 1].node;
            const lastRect = lastNode.getBoundingClientRect();
            if (!this.outsideFlow(lastRect, box) && !this.overflowing(this.page.flow)) {
              i = end;
              continue;
            }
            for (let k = end - 1; k >= i; k--) queue[k].node.remove();
          }
        }
        const node = item.node;
        const m = meta && node.nodeType === 1 ? meta.get(node) : null;
        if (node.nodeType === 1 && (m ? m.pageBreak : node.matches('.ez-pagebreak, [data-ez-break="page"]'))) {
          if (!this.newPage()) return;
          i++;
          continue;
        }
        if (node.nodeType === 1 && !this.empty() && (m ? m.breakBefore : getComputedStyle(node).breakBefore === 'page')) {
          if (!this.newPage()) return;
        }
        this.page.flow.append(node);
        if (!this.overflowing(node)) {
          this.placeNotes(node);
          i++;
          continue;
        }
        const tail = this.empty() ? null : this.split(node);
        if (tail) {
          this.placeNotes(this.page.flow.lastChild);
          queue[i] = { node: tail };
          if (!this.newPage()) return;
          continue;
        }
        if (this.page.flow.firstChild === node) {
          // nothing else on the page: shrink it to fit and move on
          const rest = this.split(node);
          if (rest) {
            queue[i] = { node: rest };
            this.placeNotes(this.page.flow.lastChild);
          } else {
            this.scaleToFit(node);
            this.placeNotes(node);
            i++;
          }
          if (i < queue.length && !this.newPage()) return;
          continue;
        }
        node.remove();
        const prev = this.page.flow.lastElementChild;
        if (prev && this.isKeepNext(prev) && this.page.flow.childElementCount > 1) {
          prev.remove();
          queue.splice(i, 0, { node: prev });
        }
        if (!this.newPage()) return;
      }
      // footnotes whose references never placed (should not happen) and carried notes
      for (const li of this.carry.splice(0)) this.addNote(li);
    }

    restyle() {
      const page = this.pages.pop();
      page.el.remove();
      this.newPage();
    }

    parityWrong(kind) {
      const n = this.pages.length;
      return kind === 'odd' ? n % 2 === 0 : n % 2 === 1;
    }

    scaleToFit(node) {
      if (node.nodeType !== 1) return;
      const box = this.flowRect();
      const r = node.getBoundingClientRect();
      const sx = r.width > box.width ? box.width / r.width : 1;
      const sy = r.height > box.height ? box.height / r.height : 1;
      const scale = Math.min(sx, sy);
      if (scale >= 1) return;
      const img = node.matches('img') ? node : node.querySelector(':scope img');
      if (img && node.querySelectorAll('img').length <= 1 && (node.matches('figure, img'))) {
        img.style.maxHeight = Math.max(24, box.height - (r.height - img.getBoundingClientRect().height)) + 'px';
        img.style.width = 'auto';
        img.style.maxWidth = '100%';
      } else {
        node.style.transformOrigin = this.cfg.direction === 'rtl' ? 'top right' : 'top left';
        node.style.transform = 'scale(' + scale.toFixed(4) + ')';
        node.style.marginBlockEnd = -(r.height * (1 - scale)) + 'px';
      }
      this.warnings.push({ code: 'scaled', message: 'Scaled an oversized block to fit the page.' });
    }

    // ------------------------------------------------------------ chrome

    numbers() {
      const counts = new Map();
      let n = this.cfg.pageStart - 1;
      let sectionStart = 0;
      const out = [];
      this.pages.forEach((page, idx) => {
        if (page.restart) { n = page.restart - 1; sectionStart = idx; }
        if (idx > 0 && page.sectionIndex !== this.pages[idx - 1].sectionIndex) sectionStart = idx;
        n++;
        out.push({ n, format: page.section.pageFormat || this.cfg.pageFormat, sectionIndex: page.sectionIndex, sectionStart });
        counts.set(page.sectionIndex, (counts.get(page.sectionIndex) || 0) + 1);
      });
      for (const o of out) o.sectionPages = counts.get(o.sectionIndex);
      return out;
    }

    decorate() {
      const nums = this.numbers();
      const total = this.pages.length;
      this.pages.forEach((page, idx) => {
        const num = nums[idx];
        const first = !page.restored && (idx === 0 || page.sectionIndex !== this.pages[idx - 1].sectionIndex);
        const even = num.n % 2 === 0;
        const variant = first && this.cfg.differentFirst ? 'first' : even && this.cfg.evenOdd ? 'even' : 'default';
        for (const kind of ['header', 'footer']) {
          const secName = kind === 'header' ? page.section.headerName : page.section.footerName;
          let band = null;
          if (secName === 'none') {
            band = null;
          } else if (secName && secName !== 'default') {
            band = (variant !== 'default' && this.cfg.bands[kind + ':' + secName + '_' + variant])
              || this.cfg.bands[kind + ':' + secName]
              || (variant !== 'default' && this.cfg.bands[kind + ':' + variant])
              || this.cfg.bands[kind + ':default']
              || null;
          } else {
            band = this.cfg.bands[kind + ':' + variant] || this.cfg.bands[kind + ':default'] || null;
          }
          if (!band || (band.getAttribute && band.getAttribute('data-ez-none') === 'true')) continue;
          const el = (band.content ? band.content.firstElementChild || band.content : band).cloneNode(true);
          const wrap = this.doc.createElement('div');
          wrap.className = 'ez-page-' + kind;
          const s = page.section;
          Object.assign(wrap.style, {
            position: 'absolute', insetInlineStart: s.margin.start + 'px', insetInlineEnd: s.margin.end + 'px',
          });
          if (kind === 'header') wrap.style.top = s.headerOffset + 'px'; else wrap.style.bottom = s.footerOffset + 'px';
          wrap.append(el);
          this.fillFields(wrap, num, total);
          page.el.append(wrap);
        }
        this.watermark(page);
        if (this.cfg.border) {
          const frame = this.doc.createElement('div');
          frame.className = 'ez-page-border';
          Object.assign(frame.style, { position: 'absolute', inset: Math.max(12, Math.min(page.section.margin.top, 24)) + 'px', border: this.cfg.border, pointerEvents: 'none' });
          page.el.append(frame);
        }
        page.el.setAttribute('data-ez-page', String(idx + 1));
      });
      return nums;
    }

    fillFields(scope, num, total) {
      for (const f of scope.querySelectorAll('[data-ez-field]')) {
        const kind = f.getAttribute('data-ez-field');
        if (kind === 'page') f.textContent = formatNumber(num.n, num.format);
        else if (kind === 'pages') f.textContent = formatNumber(total, num.format);
        else if (kind === 'sectionpages') f.textContent = formatNumber(num.sectionPages, num.format);
      }
      // literal {page} tokens written straight into band text
      const walker = this.doc.createTreeWalker(scope, NodeFilter.SHOW_TEXT);
      for (let t = walker.nextNode(); t; t = walker.nextNode()) {
        if (t.data.indexOf('{') < 0) continue;
        t.data = t.data.replace(/\{page\}/g, formatNumber(num.n, num.format))
          .replace(/\{pages\}/g, formatNumber(total, num.format))
          .replace(/\{sectionpages\}/g, formatNumber(num.sectionPages, num.format));
      }
    }

    watermark(page) {
      const baseWm = this.cfg.watermark;
      const hasOverride = page.section && typeof page.section.watermarkText === 'string';
      const wm = hasOverride
        ? Object.assign({}, baseWm || {}, { text: page.section.watermarkText })
        : baseWm;
      if (!wm || (!wm.text && !wm.image)) return;
      const el = this.doc.createElement('div');
      el.className = 'ez-watermark';
      Object.assign(el.style, {
        position: 'absolute', inset: '0', display: 'flex', alignItems: 'center', justifyContent: 'center',
        pointerEvents: 'none', opacity: String(wm.opacity ?? 0.15), zIndex: '0',
      });
      if (wm.image) {
        const img = this.doc.createElement('img');
        img.src = wm.image;
        img.alt = '';
        img.style.maxWidth = '70%';
        img.style.maxHeight = '70%';
        el.append(img);
      } else {
        const span = this.doc.createElement('span');
        span.textContent = wm.text;
        Object.assign(span.style, {
          fontSize: Math.round(page.section.width / Math.max(4, String(wm.text).length) * 1.3) + 'px',
          fontWeight: '700', color: wm.color || '#888888', whiteSpace: 'nowrap',
          transform: 'rotate(' + (wm.angle ?? -45) + 'deg)',
        });
        el.append(span);
      }
      page.el.prepend(el);
    }

    // ------------------------------------------------------------ geometry

    anchors() {
      const map = new Map();
      this.pages.forEach((page, idx) => {
        const origin = page.el.getBoundingClientRect();
        for (const el of page.el.querySelectorAll('[id]')) {
          if (map.has(el.id)) continue;
          const r = el.getBoundingClientRect();
          map.set(el.id, { id: el.id, page: idx + 1, x: r.left - origin.left, y: r.top - origin.top });
        }
      });
      return map;
    }

    links() {
      const out = [];
      this.pages.forEach((page, idx) => {
        const origin = page.el.getBoundingClientRect();
        for (const a of page.el.querySelectorAll('a[href]')) {
          const href = a.getAttribute('href');
          for (const r of a.getClientRects()) {
            if (r.width <= 0 || r.height <= 0) continue;
            out.push({ page: idx + 1, x: r.left - origin.left, y: r.top - origin.top, width: r.width, height: r.height, href });
          }
        }
      });
      return out;
    }
  }

  function fillPageRefs(scope, anchors, nums) {
    let changed = false;
    for (const el of scope.querySelectorAll('[data-ez-pageref]')) {
      const a = anchors.get(el.getAttribute('data-ez-pageref'));
      const text = a ? formatNumber(nums[a.page - 1].n, nums[a.page - 1].format) : '?';
      if (el.textContent !== text) { el.textContent = text; changed = true; }
    }
    return changed;
  }

  function sourceOf(root) {
    return root.matches('.ez-doc') ? root : root.querySelector('.ez-doc') || root;
  }

  async function paginate(root, given) {
    const cfg = readConfig(root, given);
    const doc = root.ownerDocument;
    const original = sourceOf(root);
    if (!cfg.direction) {
      const d = original.getAttribute('dir');
      if (d === 'rtl' || d === 'ltr') cfg.direction = d;
    }
    await settle(original);
    const host = doc.createElement('div');
    host.className = 'ez-pages';
    host.setAttribute('data-ez-paged', 'true');
    for (const a of original.attributes) if (a.name !== 'class' && a.name !== 'id') host.setAttribute(a.name, a.value);
    host.classList.add('ez-doc');
    original.replaceWith(host);
    // Only clone the entire DOM when a second pass is needed for page refs.
    const pristine = original.querySelector('[data-ez-pageref]') ? original.cloneNode(true) : null;

    // tab stops and initial block heights are measured once at the page content width
    const contentWidth = cfg.width - cfg.margin.start - cfg.margin.end;
    const measure = (src) => {
      const probe = doc.createElement('div');
      probe.style.width = contentWidth + 'px';
      probe.append(src);
      host.append(probe);
      layoutTabs(src, 48);
      const hasNotes = !!src.querySelector('.ez-footnotes');
      const meta = new WeakMap();
      const collectMeta = (parent) => {
        for (const child of parent.children) {
          if (child.matches('header.ez-header, footer.ez-footer, .ez-footnotes')) continue;
          if (child.matches('section.ez-section')) {
            collectMeta(child);
            continue;
          }
          const r = child.getBoundingClientRect();
          const cs = getComputedStyle(child);
          const mt = parseFloat(cs.marginTop) || 0;
          const mb = parseFloat(cs.marginBottom) || 0;
          meta.set(child, {
            h: r.height + mt + mb,
            w: r.width,
            pageBreak: child.matches('.ez-pagebreak, [data-ez-break="page"]'),
            breakBefore: cs.breakBefore === 'page',
            hasFn: hasNotes && (child.matches('sup.ez-fnref') || !!child.querySelector('sup.ez-fnref')),
          });
        }
      };
      collectMeta(src);
      probe.remove();
      return { src, meta };
    };

    let run = async (src) => {
      while (host.firstChild) host.firstChild.remove();
      const p = new Paginator(host, cfg);
      const measured = measure(src);
      await p.run(measured.src, measured.meta);
      return p;
    };

    let p = await run(original);
    let nums = p.decorate();
    let anchors = p.anchors();
    if (pristine) {
      // second pass: lay out again with the page numbers in place
      fillPageRefs(pristine, anchors, nums);
      p = await run(pristine);
      nums = p.decorate();
      anchors = p.anchors();
      if (fillPageRefs(host, anchors, nums)) p.warnings.push({ code: 'pageref_shift', message: 'Page references were updated after the final layout.' });
    }
    return {
      pages: p.pages.length,
      width: cfg.width,
      height: cfg.height,
      links: p.links(),
      anchors: Array.from(anchors.values()),
      warnings: p.warnings,
    };
  }

  const api = paginate;
  api.internals = { length, margins, formatNumber, parseTabs, nextStop, normalize, MAX_PAGES };
  if (typeof window !== 'undefined') {
    window.edzetPaginate = api;
    const auto = typeof document !== 'undefined' && document.getElementById('ez-pages');
    if (auto && auto.getAttribute('data-auto') === 'true') {
      const start = () => paginate(document.querySelector('.ez-doc') || document.body).then((r) => { window.edzetPaginated = r; }, (e) => { window.edzetPaginated = { error: String(e) }; });
      if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start, { once: true }); else start();
    }
  }
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
})();
