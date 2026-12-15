// Headless checks for the plugin hook engine. Run with: npm test
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { applyExportBefore, Hooks, KNOWN_HOOKS, setUnknownHookSink } from '../src/lib/plugins/hooks.ts'

const later = (value, ms = 5) => new Promise(resolve => setTimeout(() => resolve(value), ms))

function tracked() {
  const failures = []
  let changes = 0
  const hooks = new Hooks({ onError: failure => failures.push(failure), onChange: () => { changes++ } })
  return { hooks, failures, changes: () => changes }
}

test('actions run by ascending priority, then by registration order', async () => {
  const { hooks } = tracked()
  const calls = []
  hooks.addAction('save', () => calls.push('default-a'))
  hooks.addAction('save', () => calls.push('late'), 20)
  hooks.addAction('save', () => calls.push('early'), 1)
  hooks.addAction('save', () => calls.push('default-b'), 10)
  hooks.addAction('save', () => calls.push('negative'), -5)
  hooks.addAction('save', () => calls.push('early-b'), 1)
  hooks.addAction('other', () => calls.push('other'))
  await hooks.doAction('save')
  assert.deepEqual(calls, ['negative', 'early', 'early-b', 'default-a', 'default-b', 'late'])
})

test('actions receive every argument and sync callbacks finish before doAction returns', () => {
  const { hooks } = tracked()
  const seen = []
  hooks.addAction('document:open', (document, extra) => seen.push([document.id, extra]))
  void hooks.doAction('document:open', { id: 'doc-1' }, 'x')
  assert.deepEqual(seen, [['doc-1', 'x']])
  assert.equal(hooks.hasAction('document:open'), true)
  assert.equal(hooks.hasAction('document:close'), false)
  assert.equal(hooks.hasFilter('document:open'), false)
})

test('async actions are awaited one after another in priority order', async () => {
  const { hooks } = tracked()
  const calls = []
  hooks.addAction('export:after', async () => { await later(null, 15); calls.push('slow-first') }, 5)
  hooks.addAction('export:after', async () => { await later(null, 1); calls.push('fast-second') }, 6)
  hooks.addAction('export:after', () => calls.push('sync-third'), 7)
  const pending = hooks.doAction('export:after')
  assert.deepEqual(calls, [])
  await pending
  assert.deepEqual(calls, ['slow-first', 'fast-second', 'sync-third'])
})

test('filters chain values by priority and pass extra arguments', async () => {
  const { hooks } = tracked()
  hooks.addFilter('title', (value, suffix) => value + '-b' + suffix, 10)
  hooks.addFilter('title', value => value + '-c', 30)
  hooks.addFilter('title', value => value + '-a', 2)
  assert.equal(await hooks.applyFilters('title', 'x', '!'), 'x-a-b!-c')
  assert.equal(await hooks.applyFilters('unregistered', 'same'), 'same')
  assert.equal(hooks.applyFiltersSync('title', 'y', '?'), 'y-a-b?-c')
})

test('async filter chains await each step before the next one runs', async () => {
  const { hooks } = tracked()
  const order = []
  hooks.addFilter('ai:prompt', async value => { order.push('first'); return later(value + ' one', 12) }, 1)
  hooks.addFilter('ai:prompt', value => { order.push('second'); return value + ' two' }, 2)
  hooks.addFilter('ai:prompt', async value => { order.push('third'); await later(null, 1); return value + ' three' }, 3)
  assert.equal(await hooks.applyFilters('ai:prompt', 'zero'), 'zero one two three')
  assert.deepEqual(order, ['first', 'second', 'third'])
})

test('a filter that returns undefined keeps the current value', async () => {
  const { hooks, failures } = tracked()
  hooks.addFilter('body', value => value.toUpperCase())
  hooks.addFilter('body', () => undefined)
  hooks.addFilter('body', async () => undefined)
  hooks.addFilter('body', value => value + '!')
  assert.equal(await hooks.applyFilters('body', 'text'), 'TEXT!')
  // Falsy values other than undefined are real results.
  hooks.addFilter('flag', () => false)
  hooks.addFilter('empty', () => '')
  hooks.addFilter('nothing', () => null)
  assert.equal(await hooks.applyFilters('flag', true), false)
  assert.equal(await hooks.applyFilters('empty', 'text'), '')
  assert.equal(await hooks.applyFilters('nothing', 'text'), null)
  assert.equal(failures.length, 0)
})

test('errors are isolated and reported with the owning plugin', async () => {
  const { hooks, failures } = tracked()
  const calls = []
  hooks.addAction('app:ready', () => calls.push('before'), 1, 'good')
  hooks.addAction('app:ready', () => { throw new Error('sync boom') }, 2, 'broken')
  hooks.addAction('app:ready', async () => { throw new Error('async boom') }, 3, 'broken-async')
  hooks.addAction('app:ready', () => calls.push('after'), 4, 'good')
  await hooks.doAction('app:ready')
  assert.deepEqual(calls, ['before', 'after'])
  assert.deepEqual(failures.map(failure => [failure.owner, failure.hook, failure.kind, failure.error.message]), [
    ['broken', 'app:ready', 'action', 'sync boom'],
    ['broken-async', 'app:ready', 'action', 'async boom'],
  ])

  failures.length = 0
  hooks.addFilter('markdown:beforeRender', value => value + '1', 1, 'good')
  hooks.addFilter('markdown:beforeRender', () => { throw new Error('filter boom') }, 2, 'broken')
  hooks.addFilter('markdown:beforeRender', () => Promise.reject(new Error('rejected')), 3, 'broken-async')
  hooks.addFilter('markdown:beforeRender', value => value + '2', 4, 'good')
  assert.equal(await hooks.applyFilters('markdown:beforeRender', 'v'), 'v12')
  assert.deepEqual(failures.map(failure => [failure.owner, failure.kind, failure.error.message]), [
    ['broken', 'filter', 'filter boom'],
    ['broken-async', 'filter', 'rejected'],
  ])
})

test('the sync filter pipeline rejects promises without losing the value', async () => {
  const { hooks, failures } = tracked()
  hooks.addFilter('markdown:afterRender', html => html + '<a>', 1, 'good')
  hooks.addFilter('markdown:afterRender', async html => html + '<async>', 2, 'async-plugin')
  hooks.addFilter('markdown:afterRender', () => Promise.reject(new Error('late')), 3, 'rejecting-plugin')
  hooks.addFilter('markdown:afterRender', () => { throw new Error('sync boom') }, 4, 'throwing-plugin')
  hooks.addFilter('markdown:afterRender', html => html + '<b>', 5, 'good')
  assert.equal(hooks.applyFiltersSync('markdown:afterRender', '<p>'), '<p><a><b>')
  assert.deepEqual(failures.map(failure => failure.owner), ['async-plugin', 'rejecting-plugin', 'throwing-plugin'])
  assert.match(failures[0].error.message, /cannot return a promise/)
  // Give the rejected promise a turn: it must not surface as an unhandled rejection.
  await later(null, 5)
})

test('a failing error handler does not break dispatch', async () => {
  const hooks = new Hooks({ onError: () => { throw new Error('handler boom') } })
  const calls = []
  hooks.addAction('x', () => { throw new Error('boom') })
  hooks.addAction('x', () => calls.push('ran'))
  await hooks.doAction('x')
  assert.deepEqual(calls, ['ran'])
})

test('removeAllForPlugin strips every action and filter of one plugin only', async () => {
  const { hooks, changes } = tracked()
  const calls = []
  hooks.addAction('document:open', () => calls.push('a:open'), 10, 'plugin-a')
  hooks.addAction('document:change', () => calls.push('a:change'), 10, 'plugin-a')
  hooks.addAction('document:open', () => calls.push('b:open'), 10, 'plugin-b')
  hooks.addFilter('html:css', css => css + 'a', 10, 'plugin-a')
  hooks.addFilter('ai:response', text => text + 'a', 10, 'plugin-a')
  hooks.addFilter('html:css', css => css + 'b', 10, 'plugin-b')
  hooks.addFilter('html:css', css => css + 'core')
  assert.equal(hooks.countForPlugin('plugin-a'), 4)

  const before = changes()
  assert.equal(hooks.removeAllForPlugin('plugin-a'), 4)
  assert.equal(changes(), before + 1)
  assert.equal(hooks.countForPlugin('plugin-a'), 0)
  assert.equal(hooks.countForPlugin('plugin-b'), 2)
  assert.equal(hooks.removeAllForPlugin('plugin-a'), 0)
  assert.equal(changes(), before + 1)

  await hooks.doAction('document:open')
  await hooks.doAction('document:change')
  assert.deepEqual(calls, ['b:open'])
  assert.equal(await hooks.applyFilters('html:css', ''), 'bcore')
  assert.equal(await hooks.applyFilters('ai:response', 'text'), 'text')
  assert.equal(hooks.hasAction('document:change'), false)
  assert.equal(hooks.hasFilter('ai:response'), false)
  assert.equal(hooks.hasFilter('html:css'), true)
})

test('disposers and removeAction/removeFilter remove single callbacks', async () => {
  const { hooks } = tracked()
  const calls = []
  const keep = () => calls.push('keep')
  const drop = () => calls.push('drop')
  const dispose = hooks.addAction('tick', () => calls.push('disposed'))
  hooks.addAction('tick', keep)
  hooks.addAction('tick', drop)
  dispose()
  dispose()
  assert.equal(hooks.removeAction('tick', drop), true)
  assert.equal(hooks.removeAction('tick', drop), false)
  await hooks.doAction('tick')
  assert.deepEqual(calls, ['keep'])

  const double = value => value * 2
  hooks.addFilter('n', double)
  assert.equal(hooks.removeFilter('n', double), true)
  assert.equal(await hooks.applyFilters('n', 4), 4)
})

test('callbacks removed during a dispatch do not run, and ones added wait for the next', async () => {
  const { hooks } = tracked()
  const calls = []
  hooks.addAction('teardown', () => {
    calls.push('first')
    hooks.removeAllForPlugin('victim')
    hooks.addAction('teardown', () => calls.push('added'))
  }, 1, 'killer')
  hooks.addAction('teardown', () => calls.push('victim'), 2, 'victim')
  hooks.addAction('teardown', () => calls.push('last'), 3, 'bystander')
  await hooks.doAction('teardown')
  assert.deepEqual(calls, ['first', 'last'])
  calls.length = 0
  await hooks.doAction('teardown')
  assert.deepEqual(calls, ['first', 'last', 'added'])
})

test('registration validates its arguments', () => {
  const { hooks } = tracked()
  assert.throws(() => hooks.addAction('', () => {}), TypeError)
  assert.throws(() => hooks.addAction('x', 'not a function'), TypeError)
  assert.throws(() => hooks.addFilter('x', () => {}, Number.NaN), TypeError)
  assert.throws(() => hooks.addFilter('x', () => {}, '10'), TypeError)
  assert.equal(hooks.hasAction('x'), false)
  assert.equal(hooks.hasFilter('x'), false)
})

test('Edzet hooks are listed, unknown names warn and still work between plugins', async () => {
  assert.equal(KNOWN_HOOKS.size, 44)
  assert.ok(KNOWN_HOOKS.has('html:head'))
  assert.ok(KNOWN_HOOKS.has('ai:reviewWarnings'))
  assert.ok(KNOWN_HOOKS.has('slide:change') && KNOWN_HOOKS.has('sheet:change'))
  assert.ok(KNOWN_HOOKS.has('voice:start') && KNOWN_HOOKS.has('voice:stop') && KNOWN_HOOKS.has('voice:beforeInsert') && KNOWN_HOOKS.has('voice:transcript'))
  const warned = []
  setUnknownHookSink(info => warned.push(info.hook))
  const { hooks } = tracked()
  const calls = []
  hooks.addAction('document:opened', () => calls.push('typo'), 10, 'alpha')
  hooks.addAction('document:open', () => {}, 5, 'alpha')
  hooks.addFilter('html:css', css => css, 10, 'alpha')
  hooks.addAction('core:thing', () => {})
  await hooks.doAction('document:opened')
  assert.deepEqual(warned, ['document:opened'])
  assert.deepEqual(calls, ['typo'])
  assert.deepEqual(hooks.listForPlugin('alpha'), [
    { name: 'document:opened', kind: 'action', priority: 10 }, { name: 'document:open', kind: 'action', priority: 5 },
    { name: 'html:css', kind: 'filter', priority: 10 }])
})

test('export:before is a filter that can change or cancel, and still tells action listeners', async () => {
  const { hooks } = tracked()
  const initial = { documentId: 'd', format: 'html', title: 'Draft', content: 'Body' }
  assert.deepEqual(await applyExportBefore(hooks, initial), initial, 'nothing registered leaves the payload as it was')

  const told = []
  hooks.addAction('export:before', info => { told.push(info.title); info.title = 'changed by an action' }, 10, 'legacy')
  const stop = hooks.addFilter('export:before', info => ({ ...info, title: info.title + ' (final)', content: info.content + '!' }), 10, 'shaper')
  const prepared = await applyExportBefore(hooks, initial)
  assert.deepEqual(prepared, { ...initial, title: 'Draft (final)', content: 'Body!' })
  assert.deepEqual(told, ['Draft (final)'], 'an action sees the filtered payload and cannot change it')
  assert.deepEqual(initial, { documentId: 'd', format: 'html', title: 'Draft', content: 'Body' }, 'the caller\'s payload is not mutated')

  for (const cancel of [() => false, () => null, info => ({ ...info, cancel: true }), () => 'nonsense']) {
    told.length = 0
    const remove = hooks.addFilter('export:before', cancel, 20, 'guard')
    assert.equal(await applyExportBefore(hooks, initial), null)
    assert.deepEqual(told, [], 'a cancelled export is not announced')
    remove()
  }
  stop()
  // A filter that throws is skipped, so one faulty plugin cannot block exports.
  hooks.addFilter('export:before', () => { throw new Error('boom') }, 10, 'faulty')
  assert.deepEqual(await applyExportBefore(hooks, initial), initial)
})
