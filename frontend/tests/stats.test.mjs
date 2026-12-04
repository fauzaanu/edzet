// The status strip and the bundled Reading Stats plugin must never disagree.
// Run with: npm test
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { measureDocument } from '../src/lib/editor/stats.ts'
import { measure } from '../../internal/plugins/bundled/reading-stats/index.js'

const samples = [
  '',
  'One.',
  `# Q4 Product Strategy Brief

Our fourth-quarter focus is **depth over breadth**: fewer launches, each one landing with measurable adoption.

> [!NOTE]
> All targets below are measured against the Q3 baseline published on 30 September.

## Strategic bets

1. **Offline-first writing** — every core workflow must work without a network connection.
2. **Bilingual craft** — Dhivehi and English documents share one editor.

| Metric | Q3 baseline | Q4 target |
|---|---|---|
| Weekly active writers | 4,120 | 5,500 |
| Docs exported to PDF | 18% | 30% |

\`\`\`js
const answer = 42
\`\`\`

![Chart](assets/chart.png) and [a link](https://example.com).`,
  `# ދިވެހި ބަހުގެ ވޯކްޝީޓް

ފުރަތަމަ ސުވާލު: ކިޔުން

1. ދިވެހިބަހުގައި ހުރި އަކުރުތަކަކީ ކޮބާ؟
2. ތާނަ ލިޔެވެނީ ކޮން ފަރާތަކަށް؟

- މިއީ ލިސްޓެކެވެ.

> ނޯޓު: މިއީ ކޯޓެކެވެ.`,
  'Mixed ދިވެހި and English, with it’s apostrophes and well-known hyphens.\r\nSecond line?\n\nThird paragraph!',
]

test('status strip counts match the Reading Stats plugin exactly', () => {
  for (const sample of samples) assert.deepEqual(measureDocument(sample), measure(sample))
})

test('counts ignore Markdown syntax', () => {
  const stats = measureDocument('## Title\n\n- **bold** item\n- [link](https://example.com)')
  assert.equal(stats.words, 4)
  assert.equal(stats.readingMinutes, 1)
  assert.equal(measureDocument('').readingMinutes, 0)
})
