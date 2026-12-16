import assert from 'node:assert/strict'
import { test } from 'node:test'
import { canCorrect, correctionInstruction, designFeedback } from '../src/lib/htmlDesign/repair.ts'

const current = { documentId: 'draft', version: 7, prompt: 'Simple layout', harness: 'codex', model: 'selected', completed: true }
const request = { target: { documentId: 'draft', version: 7 }, instruction: current.prompt, harness: 'codex', model: 'selected' }

test('one correction includes the validator reason and preserves the original instruction on Retry', () => {
  const first = designFeedback('validation', 'Design CSS cannot contain backslashes.')
  assert.equal(canCorrect(request, false, current), true)
  const instruction = correctionInstruction(current.prompt, first)
  assert.ok(instruction.startsWith(current.prompt))
  assert.ok(instruction.includes(first))
  assert.equal(canCorrect(request, true, current), false)
  const retry = correctionInstruction(current.prompt, designFeedback('validation', 'Design CSS cannot use url().'))
  assert.ok(retry.includes('url()'))
  assert.ok(!retry.includes(first))
})

test('do not repair on unrelated errors or silently change prompt, file version, provider or model', () => {
  for (const [code, message] of [['unavailable', 'Design CSS failed'], ['validation', 'Plugin disabled'], ['validation', 'Design CSS ' + 'x'.repeat(250)]]) {
    assert.equal(designFeedback(code, message), '')
  }
  for (const change of [{ completed: false }, { documentId: 'other' }, { version: 8 }, { prompt: 'Changed' }, { harness: 'other' }, { model: 'new' }]) {
    assert.equal(canCorrect(request, false, { ...current, ...change }), false)
  }
  assert.equal(correctionInstruction(current.prompt, ''), current.prompt)
})
