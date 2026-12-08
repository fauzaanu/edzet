// api.jobs and long-running tools: the caps of the tracked scheduler, the
// teardown when a plugin stops, and the heartbeats that keep a tool call alive.
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import {
  JobScheduler, MAX_DELAY_MS, MAX_JOB_DURATION_MS, MAX_RUNNING_JOBS, MAX_SCHEDULES, MIN_INTERVAL_MS,
} from '../src/lib/plugins/jobs.ts'
import { manifest, startHarness } from './pluginHarness.mjs'

const turns = async (count = 6) => { for (let i = 0; i < count; i++) await new Promise(resolve => setImmediate(resolve)) }
const fakeTime = t => t.mock.timers.enable({ apis: ['setTimeout', 'setInterval', 'Date'] })

function tracked() {
  const warnings = []
  const errors = []
  const changes = []
  const jobs = new JobScheduler({ warn: text => warnings.push(text), onError: (cause, what) => errors.push([what, cause.message]),
    onChange: running => changes.push(running) })
  return { jobs, warnings, errors, changes }
}

// ---- The scheduler on its own ----

test('every(100) is raised to 5000 ms, with a warning', async t => {
  fakeTime(t)
  const { jobs, warnings } = tracked()
  let runs = 0
  jobs.every(100, () => { runs++ })
  assert.equal(MIN_INTERVAL_MS, 5000)
  assert.match(warnings[0], /raised to the minimum of 5000 ms/)
  t.mock.timers.tick(4999)
  assert.equal(runs, 0, 'nothing runs before 5000 ms')
  t.mock.timers.tick(1)
  assert.equal(runs, 1)
  await turns()
  t.mock.timers.tick(100)
  await turns()
  assert.equal(runs, 1, 'the asked 100 ms is not honoured')
  t.mock.timers.tick(4900)
  assert.equal(runs, 2)

  // Zero, negative and fractional intervals are raised too. A longer one is kept.
  const second = tracked()
  let slow = 0
  for (const interval of [0, -50, 4999.9]) second.jobs.every(interval, () => undefined)
  second.jobs.every(60_000, () => { slow++ })
  assert.equal(second.warnings.length, 3)
  t.mock.timers.tick(59_999)
  assert.equal(slow, 0)
  t.mock.timers.tick(1)
  assert.equal(slow, 1)
  for (const bad of [NaN, Infinity, '5000', undefined]) assert.throws(() => second.jobs.every(bad, () => undefined), TypeError)
  assert.throws(() => second.jobs.every(MAX_DELAY_MS + 1, () => undefined), RangeError)
  assert.throws(() => second.jobs.every(5000, 'not a function'), TypeError)
  jobs.dispose()
  second.jobs.dispose()
})

test('a plugin holds at most 8 schedules, and a slow run makes the next one skip', async t => {
  fakeTime(t)
  const { jobs, errors } = tracked()
  const stops = []
  for (let i = 0; i < MAX_SCHEDULES; i++) stops.push(i % 2 ? jobs.once(60_000, () => undefined) : jobs.every(5000, () => undefined))
  assert.equal(MAX_SCHEDULES, 8)
  assert.throws(() => jobs.every(5000, () => undefined), /at most 8 schedules/)
  assert.throws(() => jobs.once(10, () => undefined), /at most 8 schedules/)
  // Cancelling one frees its slot, and cancelling twice is harmless.
  stops[0]()
  stops[0]()
  assert.equal(jobs.counts.schedules, 7)
  jobs.every(5000, () => undefined, { id: 'sync' })
  assert.throws(() => jobs.every(5000, () => undefined, { id: 'sync' }), /already exists/)
  jobs.dispose()

  const overlap = tracked()
  let started = 0
  let release
  overlap.jobs.every(5000, () => { started++; return new Promise(resolve => { release = resolve }) })
  t.mock.timers.tick(5000)
  await turns()
  t.mock.timers.tick(15_000)
  await turns()
  assert.equal(started, 1, 'ticks during a run are skipped, not queued')
  release()
  await turns()
  t.mock.timers.tick(5000)
  assert.equal(started, 2)
  overlap.jobs.dispose()

  // immediate runs once at the start, and a throwing function is reported and keeps its schedule.
  const failing = tracked()
  let calls = 0
  failing.jobs.every(5000, () => { calls++; throw new Error('boom ' + calls) }, { id: 'poll', immediate: true })
  await turns()
  assert.equal(calls, 1)
  t.mock.timers.tick(5000)
  await turns()
  assert.equal(calls, 2)
  assert.deepEqual(failing.errors, [['poll', 'boom 1'], ['poll', 'boom 2']])
  assert.deepEqual(errors, [])
  failing.jobs.dispose()
})

test('once fires one time, after a delay or at a Date, and can be cancelled', async t => {
  fakeTime(t)
  const { jobs } = tracked()
  const fired = []
  jobs.once(2000, ctx => { fired.push(['delay', ctx.signal.aborted]) })
  jobs.once(new Date(Date.now() + 3000), () => { fired.push(['date']) })
  const cancel = jobs.once(1000, () => { fired.push(['cancelled']) })
  jobs.once(-5, () => { fired.push(['past']) })
  cancel()
  assert.equal(jobs.counts.schedules, 3)
  t.mock.timers.tick(0)
  t.mock.timers.tick(2000)
  assert.deepEqual(fired, [['past'], ['delay', false]])
  t.mock.timers.tick(60_000)
  assert.deepEqual(fired, [['past'], ['delay', false], ['date']])
  await turns()
  assert.equal(jobs.counts.schedules, 0, 'a fired timer frees its slot')
  assert.throws(() => jobs.once(MAX_DELAY_MS + 1, () => undefined), RangeError)
  assert.throws(() => jobs.once('soon', () => undefined), TypeError)
  assert.throws(() => jobs.once(new Date(NaN), () => undefined), TypeError)
  jobs.dispose()
})

test('run reports progress, caps concurrency and duration, and follows the caller\'s signal', async t => {
  fakeTime(t)
  const { jobs, changes } = tracked()
  const done = jobs.run(async ctx => {
    ctx.progress('  Downloading model  ', 0.25)
    ctx.progress('Half way', 7)
    ctx.progress('Unknown')
    return 'transcript'
  }, { label: 'Transcribe' })
  assert.equal(await done, 'transcript')
  const seen = changes.flat().map(job => [job.label, job.message, job.fraction])
  assert.deepEqual(seen, [['Transcribe', '', null], ['Transcribe', 'Downloading model', 0.25], ['Transcribe', 'Half way', 1],
    ['Transcribe', 'Unknown', null]])
  assert.deepEqual(changes.at(-1), [], 'a finished job leaves the list')

  // At most three at a time; the fourth is refused, not queued.
  assert.equal(MAX_RUNNING_JOBS, 3)
  const releases = []
  const held = [1, 2, 3].map(n => jobs.run(() => new Promise(resolve => { releases.push(() => resolve(n)) })))
  await turns()
  await assert.rejects(jobs.run(async () => 4), /at most 3 jobs/)
  releases[0]()
  assert.equal(await held[0], 1)
  assert.equal(await jobs.run(async () => 4), 4)

  // The caller's signal rejects the job at once and aborts the task's signal.
  const outer = new AbortController()
  let inner
  const cancelled = jobs.run(ctx => { inner = ctx.signal; return new Promise(() => undefined) }, { signal: outer.signal })
  await turns()
  outer.abort()
  await assert.rejects(cancelled, { name: 'AbortError' })
  assert.equal(inner.aborted, true)
  const already = new AbortController()
  already.abort()
  await assert.rejects(jobs.run(async () => 1, { signal: already.signal }), { name: 'AbortError' })

  releases[1]()
  releases[2]()
  assert.deepEqual(await Promise.all(held.slice(1)), [2, 3])

  // A job that runs out of time is rejected and aborted. 30 minutes is the most.
  assert.equal(MAX_JOB_DURATION_MS, 30 * 60_000)
  let slowSignal
  const slow = jobs.run(ctx => { slowSignal = ctx.signal; return new Promise(() => undefined) }, { label: 'Sync', maxDurationMs: 20_000 })
  const longest = jobs.run(() => new Promise(() => undefined), { label: 'Index', maxDurationMs: 99 * 60 * 60_000 })
  const failures = []
  slow.catch(cause => failures.push(cause.message))
  longest.catch(cause => failures.push(cause.message))
  await turns()
  t.mock.timers.tick(20_000)
  await turns()
  assert.deepEqual(failures, ['Sync did not finish in time.'])
  assert.equal(slowSignal.aborted, true)
  t.mock.timers.tick(MAX_JOB_DURATION_MS)
  await turns()
  assert.deepEqual(failures, ['Sync did not finish in time.', 'Index did not finish in time.'])

  // A task that throws rejects with its own error; a non-function is refused.
  await assert.rejects(jobs.run(() => { throw new Error('no model') }), /no model/)
  await assert.rejects(jobs.run('task'), TypeError)
  assert.deepEqual(jobs.counts, { schedules: 0, running: 0 })
})

test('dispose clears every interval and timer and aborts every signal at once', async t => {
  fakeTime(t)
  const { jobs } = tracked()
  const signals = []
  let ticks = 0
  jobs.every(5000, ctx => { ticks++; signals.push(ctx.signal); return new Promise(() => undefined) }, { immediate: true })
  jobs.every(100, () => { ticks++ })
  jobs.once(1000, ctx => { signals.push(ctx.signal); return new Promise(() => undefined) })
  jobs.once(90_000, () => { ticks++ })
  const hanging = jobs.run(ctx => { signals.push(ctx.signal); return new Promise(() => undefined) }, { label: 'Upload' })
  const polite = jobs.run(ctx => new Promise((_, reject) => ctx.signal.addEventListener('abort', () => reject(ctx.signal.reason))))
  let outcome = ''
  hanging.catch(cause => { outcome = cause.name })
  polite.catch(() => undefined)
  await turns()
  t.mock.timers.tick(1000)
  await turns()
  assert.equal(signals.length, 3)
  assert.equal(ticks, 1)
  assert.deepEqual(jobs.counts, { schedules: 3, running: 2 })

  jobs.dispose()
  // Synchronously: nothing waits for a task to notice.
  assert.deepEqual(signals.map(signal => signal.aborted), [true, true, true])
  assert.deepEqual(jobs.counts, { schedules: 0, running: 0 })
  assert.deepEqual(jobs.list(), [])
  await turns()
  assert.equal(outcome, 'AbortError', 'a job that ignores its signal is still rejected')
  t.mock.timers.tick(10 * 60_000)
  await turns()
  assert.equal(ticks, 1, 'no interval or timer fires after dispose')

  assert.throws(() => jobs.every(5000, () => undefined), /not active/)
  assert.throws(() => jobs.once(10, () => undefined), /not active/)
  await assert.rejects(jobs.run(async () => 1), /not active/)
  jobs.dispose()
})

// ---- api.jobs in the plugin runtime ----

let h
let disconnect
before(async () => {
  h = await startHarness('plugin-jobs')
  // start() is what listens for plugins:tool_call.
  disconnect = h.plugins.start()
  await h.flush()
  for (const id of ['worker', 'bare']) h.sources[id] = { 'index.js': 'export function activate(api) { globalThis.__' + id + ' = api }' }
})
after(() => { disconnect?.(); return h?.server.close() })

test('api.jobs needs no permission and warns in the plugin log when it raises an interval', async () => {
  const { METHOD_PERMISSIONS, UNGATED_JOB_METHODS } = await h.load('/src/lib/plugins/permissions.ts')
  await h.use(manifest('bare', { permissions: [] }))
  const api = globalThis.__bare
  assert.deepEqual(Object.keys(api.jobs).sort(), ['every', 'once', 'run'])
  assert.deepEqual([...UNGATED_JOB_METHODS].sort(), ['jobs.every', 'jobs.once', 'jobs.run'])
  for (const method of UNGATED_JOB_METHODS) assert.equal(METHOD_PERMISSIONS[method], undefined, method)

  const delays = []
  const realInterval = globalThis.setInterval
  globalThis.setInterval = (fn, ms, ...rest) => { delays.push(ms); const timer = realInterval(fn, ms, ...rest); timer.unref?.(); return timer }
  try {
    api.jobs.every(100, () => undefined)
    api.jobs.every(8000, () => undefined)
  } finally {
    globalThis.setInterval = realInterval
  }
  assert.deepEqual(delays, [5000, 8000])
  assert.ok(h.plugins.inspect('bare').logs.some(entry => entry.level === 'warn' && /raised to the minimum of 5000 ms/.test(entry.message)))
  assert.equal(await api.jobs.run(async ctx => { ctx.progress('working', 0.5); return 7 }, { label: 'Sum' }), 7)
  await h.use()
})

for (const [how, stop] of [
  ['disabling', async () => h.use(manifest('worker', { enabled: false }))],
  ['reloading', async () => h.use(manifest('worker', { revision: 2 }))],
  ['uninstalling', async () => h.use()],
]) {
  test(how + ' a plugin cancels its intervals, timers and job signals immediately', async () => {
    await h.use(manifest('worker', { revision: 1 }))
    const api = globalThis.__worker
    const cleared = []
    const realClearInterval = globalThis.clearInterval
    const realClearTimeout = globalThis.clearTimeout
    const signals = []
    let ticks = 0
    api.jobs.every(5000, ctx => { ticks++; signals.push(ctx.signal); return new Promise(() => undefined) }, { immediate: true })
    api.jobs.every(100, () => { ticks++ })
    api.jobs.once(60_000, () => { ticks++ })
    const job = api.jobs.run(ctx => { signals.push(ctx.signal); return new Promise(() => undefined) }, { label: 'Transcribe' })
    let outcome = ''
    job.catch(cause => { outcome = cause.name })
    await h.flush()
    assert.equal(signals.length, 2)
    assert.equal(h.plugins.runningJobs('worker')[0].label, 'Transcribe')
    assert.ok(signals.every(signal => !signal.aborted))

    globalThis.clearInterval = timer => { cleared.push('interval'); realClearInterval(timer) }
    globalThis.clearTimeout = timer => { cleared.push('timeout'); realClearTimeout(timer) }
    try {
      await stop()
    } finally {
      globalThis.clearInterval = realClearInterval
      globalThis.clearTimeout = realClearTimeout
    }
    assert.deepEqual(signals.map(signal => signal.aborted), [true, true], how)
    assert.equal(cleared.filter(kind => kind === 'interval').length, 2, 'both intervals are cleared')
    assert.ok(cleared.includes('timeout'), 'the timer is cleared')
    await h.flush()
    assert.equal(outcome, 'AbortError')
    assert.deepEqual(h.plugins.runningJobs('worker'), [])
    assert.equal(ticks, 1)
    // The old instance's API can schedule nothing more.
    assert.throws(() => api.jobs.every(5000, () => undefined), /not active/)
    assert.throws(() => api.jobs.once(10, () => undefined), /not active/)
    await assert.rejects(async () => api.jobs.run(async () => 1), /not active/)
    await h.use()
  })
}

// ---- Long-running tool calls ----

test('a tool that sends heartbeats outlives the inactivity window, and a silent one times out', async t => {
  await h.use(manifest('worker', { revision: 5 }))
  const api = globalThis.__worker
  const contexts = {}
  const finish = {}
  for (const name of ['transcribe', 'silent', 'unloaded']) {
    api.ai.registerTool({ name, description: 'Works for a while',
      execute: (args, ctx) => { contexts[name] = { args, ctx }; return new Promise(resolve => { finish[name] = resolve }) } })
  }
  await h.flush()
  const progress = []
  const answers = new Map()
  h.backend.handlers['pluginservice.ReportPluginToolProgress'] = (callId, text, fraction) => void progress.push([callId, text, fraction])
  h.backend.handlers['pluginservice.ResolvePluginToolCall'] = (callId, result, failure) => void answers.set(callId, { result, failure })
  const callTool = (callId, name) => h.backend.listeners.get('plugins:tool_call')(
    { data: { callId, pluginId: 'worker', name, arguments: { file: 'a.wav' } } })

  fakeTime(t)
  callTool('call-long', 'transcribe')
  callTool('call-silent', 'silent')
  await h.flush()
  assert.deepEqual(contexts.transcribe.args, { file: 'a.wav' })
  const { ctx } = contexts.transcribe
  assert.equal(ctx.signal.aborted, false)

  // 50 seconds of work, with a heartbeat every 10: far past the 15 s a silent call gets.
  for (let step = 1; step <= 5; step++) {
    t.mock.timers.tick(10_000)
    ctx.progress('chunk ' + step, step / 5)
    await h.flush()
  }
  assert.equal(answers.has('call-long'), false, 'heartbeats keep the call alive')
  assert.deepEqual(progress, [1, 2, 3, 4, 5].map(step => ['call-long', 'chunk ' + step, step / 5]))
  // The silent call ended after its first window, with its signal aborted.
  assert.deepEqual(answers.get('call-silent'), { result: '', failure: 'silent did not finish in time.' })
  assert.equal(contexts.silent.ctx.signal.aborted, true)

  finish.transcribe({ text: 'ހެލޯ' })
  await h.flush()
  assert.deepEqual(answers.get('call-long'), { result: '{"text":"ހެލޯ"}', failure: '' })
  assert.equal(ctx.signal.aborted, true, 'the signal ends with the call')
  // A heartbeat after the end reaches nobody.
  ctx.progress('late', 1)
  await h.flush()
  assert.equal(progress.length, 5)

  // Heartbeats are rate limited toward Go, and odd values are tamed.
  callTool('call-burst', 'transcribe')
  await h.flush()
  const burst = contexts.transcribe.ctx
  for (let i = 0; i < 50; i++) burst.progress('tick ' + i)
  t.mock.timers.tick(300)
  burst.progress('x'.repeat(2000), 9)
  await h.flush()
  assert.deepEqual(progress.slice(5), [['call-burst', 'tick 0', -1], ['call-burst', 'x'.repeat(500), 1]])
  // Once heartbeats stop, the same inactivity window applies.
  t.mock.timers.tick(14_000)
  await h.flush()
  assert.match(answers.get('call-burst').failure, /did not finish in time/)

  // Unloading the plugin aborts a running call at once.
  callTool('call-unloaded', 'unloaded')
  await h.flush()
  const running = contexts.unloaded.ctx
  t.mock.timers.reset()
  await h.use()
  assert.equal(running.signal.aborted, true)
  assert.match(answers.get('call-unloaded').failure, /unloaded while unloaded was running/)
})
