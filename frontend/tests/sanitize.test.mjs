import assert from 'node:assert/strict'
import { test } from 'node:test'
import { sanitizePluginHTML as clean } from '../src/lib/plugins/sanitize.ts'

test('scripts, frames, forms and document metadata are removed', () => {
  assert.equal(clean('a<script>alert(1)</script>b'), 'ab')
  assert.equal(clean('<SCRIPT\n>x</SCRIPT >ok'), 'ok')
  for (const html of ['<iframe src="https://x.test"></iframe>', '<object data="x"><p>y</p></object>', '<embed src="x">',
    '<meta http-equiv="refresh" content="0">', '<link rel="stylesheet" href="x">', '<base href="https://x.test">',
    '<svg><foreignObject><img src=x onerror=a></foreignObject></svg>',
    '<math><annotation-xml encoding="text/html"><img src=x></annotation-xml></math>']) {
    assert.doesNotMatch(clean(html), /<(iframe|object|embed|meta|link|base|foreignObject|img)/i, html)
  }
  assert.equal(clean('<form action="/x"><p>kept</p></form>'), '<p>kept</p>')
})

test('event handlers and script URLs are removed however they are spelled', () => {
  for (const html of ['<img src="a.png" onerror="alert(1)">', '<img src=a.png OnLoad=alert(1)>', '<svg/onload=alert(1)>',
    '<a href="javascript:alert(1)">x</a>', '<a href=" JaVa\tScRiPt:alert(1)">x</a>', '<a href="javascript&colon;alert(1)">x</a>',
    '<a href="&#106;avascript:alert(1)">x</a>', '<a href="vbscript:x">x</a>', '<a href="data:text/html,<script>x</script>">x</a>',
    '<img src="data:text/html;base64,AAAA">', '<div style="width: expression(alert(1))">x</div>',
    '<div style="@\\69mport url(x)">x</div>', '<button formaction="javascript:x">x</button>',
    '<use href="https://x.test/a.svg#b">', '<a xlink:href="javascript:x">x</a>']) {
    assert.doesNotMatch(clean(html), /onerror|onload|javascript|vbscript|data:text|expression|mport|x\.test/i, html)
  }
  assert.doesNotMatch(clean('<style>@import url(evil.css); p { width: expression(1) }</style>'), /@import|expression/)
  assert.equal(clean('a < b <<script>script>alert(1)'), 'a &lt; b &lt;')
  assert.equal(clean('<!-- <img src=x onerror=1> -->ok'), 'ok')
  assert.equal(clean('<input type="text" value="secret">'), '')
})

test('rendered Markdown, callouts and Thaana attributes survive unchanged', () => {
  for (const html of [
    '<blockquote dir="auto" class="fd-callout fd-callout-note"><p class="fd-callout-title" dir="ltr">Note</p><p>x</p></blockquote>',
    '<p dir="rtl" lang="dv" data-block="3">ދިވެހި <strong>ބަސް</strong> &amp; more</p>',
    '<div class="markdown-table"><table><thead><tr><th align="right">A</th></tr></thead><tbody><tr><td>1</td></tr></tbody></table></div>',
    '<ul><li class="task-list-item"><input checked="" disabled="" type="checkbox"> done</li></ul>',
    '<figure class="markdown-media"><img src="/edzet-media/assets/a%20b.png" alt="a" loading="lazy"></figure>',
    '<video controls playsinline preload="metadata" src="/edzet-media/assets/v.mp4"></video>',
    '<a href="https://example.test/?a=1&amp;b=2" title="t">x</a><a href="#top">y</a><a href="mailto:a@b.test">z</a>',
    '<svg viewBox="0 0 10 10"><rect x="1" y="1" width="2" height="2" fill="red"></rect></svg>',
  ]) assert.equal(clean(html), html)
})

test('MathML, classes, ids, data-ez attributes and safe styles survive', () => {
  for (const html of [
    '<math display="block"><semantics><mrow><msup><mi>E</mi><mn>2</mn></msup><mo stretchy="false">=</mo><mfrac linethickness="1px"><mn>1</mn><msqrt><mi>x</mi></msqrt></mfrac></mrow><annotation encoding="application/x-tex">E^2</annotation></semantics></math>',
    '<p class="ez-p ez-style-Lead" id="ez-intro" data-ez-tabs="4cm:start" style="font-size:12pt;color:#a00000">ދިވެހި</p>',
  ]) assert.equal(clean(html), html)
})

test('unsafe style declarations are dropped and safe ones kept', () => {
  const out = clean('<p style="color:red;background:url(https://x.test/a);width:expression(1);behavior:url(a);margin:1px">x</p>')
  assert.equal(out, '<p style="color:red;margin:1px">x</p>')
  assert.equal(clean('<math><mi style="background:u\\72l(x)">x</mi></math>'), '<math><mi>x</mi></math>')
  assert.doesNotMatch(clean('<math><mtext><style><img src=x onerror=alert(1)></style></mtext></math>'), /<img/)
  assert.doesNotMatch(clean('<math><maction actiontype="statusline" href="javascript:x"><mi>x</mi></maction></math>'), /javascript|maction/)
})
