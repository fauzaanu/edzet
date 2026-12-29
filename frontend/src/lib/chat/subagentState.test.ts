// Headless checks for the sub-agent display helpers.
// Run with: node --test src/lib/chat/*.test.ts
import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { Subagent } from '../../../bindings/edzet/internal/chat/models'

// Loaded by URL so Node reads the TypeScript source directly.
const m: typeof import('./subagentState') = await import(new URL('./subagentState.ts', import.meta.url).href)

function task(patch: Partial<Subagent> = {}): Subagent {
  return {
    taskId: 't1', parentThreadId: 'p', childThreadId: 'c1', parentRunId: 'r1', childRunId: 'cr1', role: 'general', mode: 'async',
    title: 'Check the figures', task: 'Check every figure in the report.', harness: 'codex', model: 'gpt-5', effort: 'low',
    status: 'running', workState: 'working', summary: '', resultTruncated: false, error: '', delivered: false,
    createdAt: '2026-01-01T10:00:00Z', ...patch,
  }
}

test('status labels and icon keys cover every status', () => {
  const expected = [
    ['queued', 'Queued', 'clock'], ['running', 'Running', 'loader'], ['done', 'Done', 'check'],
    ['failed', 'Failed', 'circle-x'], ['cancelled', 'Cancelled', 'ban'],
  ] as const
  for (const [status, label, icon] of expected) {
    assert.equal(m.statusLabel({ status }), label)
    assert.equal(m.statusIcon({ status }), icon)
  }
})

test('an unknown status is queued until the task has ended', () => {
  assert.equal(m.subagentStatus({ status: 'mystery' }), 'queued')
  assert.equal(m.subagentStatus({ status: 'mystery', finishedAt: '2026-01-01T10:05:00Z' }), 'failed')
  assert.equal(m.subagentStatus({ status: 'completed' }), 'done')
})

test('only queued and running tasks are live', () => {
  assert.deepEqual(['queued', 'running', 'done', 'failed', 'cancelled'].map(status => m.isLive({ status })),
    [true, true, false, false, false])
})

test('roles map to a label and an icon key, falling back to general', () => {
  assert.deepEqual([m.roleLabel('research'), m.roleIcon('research')], ['Research', 'search'])
  assert.deepEqual([m.roleLabel('review'), m.roleIcon('review')], ['Review', 'clipboard-check'])
  assert.deepEqual([m.roleLabel('image'), m.roleIcon('image')], ['Image', 'image'])
  assert.deepEqual([m.roleLabel('other'), m.roleIcon('other')], ['General', 'bot'])
})

test('delivery is named only for finished tasks', () => {
  assert.equal(m.deliveryLabel({ status: 'running', delivered: false }), '')
  assert.equal(m.deliveryLabel({ status: 'done', delivered: false }), 'Result waiting')
  assert.equal(m.deliveryLabel({ status: 'done', delivered: true }), 'Result delivered')
})

test('tasks are ordered by start time, then id, without changing the input', () => {
  const input = [
    task({ taskId: 'b', createdAt: '2026-01-01T10:00:02Z' }),
    task({ taskId: 'c', createdAt: '2026-01-01T10:00:01Z' }),
    task({ taskId: 'a', createdAt: '2026-01-01T10:00:02Z' }),
  ]
  assert.deepEqual(m.orderSubagents(input).map(item => item.taskId), ['c', 'a', 'b'])
  assert.deepEqual(input.map(item => item.taskId), ['b', 'c', 'a'])
})

test('tasks group by the parent run that started them', () => {
  const groups = m.groupByParentRun([
    task({ taskId: 'a', parentRunId: 'r2', createdAt: '2026-01-01T10:00:03Z' }),
    task({ taskId: 'b', parentRunId: 'r1', createdAt: '2026-01-01T10:00:02Z' }),
    task({ taskId: 'c', parentRunId: 'r1', createdAt: '2026-01-01T10:00:01Z' }),
  ])
  assert.deepEqual([...groups.keys()], ['r1', 'r2'])
  assert.deepEqual(groups.get('r1')?.map(item => item.taskId), ['c', 'b'])
  assert.deepEqual(groups.get('r2')?.map(item => item.taskId), ['a'])
})

test('upsert adds, replaces and ignores a stale live event', () => {
  const first = m.upsertSubagent([], task({ taskId: 'a' }))
  assert.equal(first.length, 1)
  const done = m.upsertSubagent(first, task({ taskId: 'a', status: 'done', summary: 'All good' }))
  assert.deepEqual(done.map(item => item.status), ['done'])
  const stale = m.upsertSubagent(done, task({ taskId: 'a', status: 'running' }))
  assert.deepEqual(stale.map(item => item.status), ['done'])
  const two = m.upsertSubagent(done, task({ taskId: 'b', createdAt: '2026-01-01T09:00:00Z' }))
  assert.deepEqual(two.map(item => item.taskId), ['b', 'a'])
})

test('a running task card can be cancelled and shows no result yet', () => {
  const card = m.subagentCard(task({ summary: 'partial' }))
  assert.equal(card.title, 'Check the figures')
  assert.deepEqual([card.status, card.statusLabel, card.statusIcon, card.tone], ['running', 'Running', 'loader', 'working'])
  assert.deepEqual([card.live, card.canCancel, card.canOpen], [true, true, true])
  assert.deepEqual([card.detail, card.detailKind], ['', 'none'])
  assert.deepEqual([card.roleLabel, card.roleIcon, card.harness, card.model], ['General', 'bot', 'codex', 'gpt-5'])
})

test('a finished task card shows its summary, a failed one its error', () => {
  const done = m.subagentCard(task({ status: 'done', summary: '  Totals\n match.  ' }))
  assert.deepEqual([done.detail, done.detailKind, done.canCancel, done.tone], ['Totals match.', 'summary', false, 'success'])
  const failed = m.subagentCard(task({ status: 'failed', error: 'Quota used up', summary: 'half' }))
  assert.deepEqual([failed.detail, failed.detailKind, failed.tone], ['Quota used up', 'error', 'danger'])
  const cancelled = m.subagentCard(task({ status: 'cancelled' }))
  assert.deepEqual([cancelled.statusLabel, cancelled.statusIcon, cancelled.detailKind], ['Cancelled', 'ban', 'none'])
})

test('a card without a title uses the start of the task, and clips long Thaana text by character', () => {
  assert.equal(m.subagentCard(task({ title: '', task: 'Check  every\nfigure.' })).title, 'Check every figure.')
  assert.equal(m.subagentCard(task({ title: '', task: '' })).title, 'Sub-agent task')
  const long = 'ދިވެހި '.repeat(60)
  const title = m.subagentCard(task({ title: long })).title
  assert.equal(Array.from(title).length, 121)
  assert.ok(title.endsWith('…'))
  assert.equal(m.subagentCard(task({ childThreadId: '' })).canOpen, false)
})

test('late snapshots cannot undo a start, result delivery, or pending cancel', () => {
  assert.equal(m.upsertSubagent([task()], task({ status: 'queued' }))[0].status, 'running')
  const delivered = task({ status: 'done', delivered: true, summary: 'Checked' })
  assert.deepEqual(m.upsertSubagent([delivered], task({ status: 'done' })), [delivered])
  const cancelling = task({ status: 'running', cancelledBy: 'user' })
  const merged = m.upsertSubagent([cancelling], task({ status: 'running', cancelledBy: '' }))
  assert.equal(merged[0].cancelledBy, 'user')
  assert.equal(m.subagentCard(merged[0]).cancelling, true)
  assert.equal(m.subagentCard(task({ status: 'cancelled', cancelledBy: 'user' })).cancelling, false)
})
