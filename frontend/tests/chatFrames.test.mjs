// Headless checks for the frame pacing of a streaming chat reply.
// Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { frameTask, streamText } from '../src/lib/ai/frames.ts'

// A frame clock the test advances by hand.
function clock() {
  let next = 1
  const queue = new Map()
  return {
    schedule: work => { queue.set(next, work); return next++ },
    cancel: id => { queue.delete(id) },
    frame() {
      const due = [...queue.values()]
      queue.clear()
      for (const work of due) work()
      return due.length
    },
    get waiting() { return queue.size },
  }
}

test('any number of requests in a frame runs the work once', () => {
  const time = clock()
  let runs = 0
  const task = frameTask(() => { runs++ }, time.schedule, time.cancel)
  for (let i = 0; i < 500; i++) task.request()
  assert.equal(time.waiting, 1, 'one frame is pending')
  assert.equal(runs, 0, 'nothing runs before the frame')
  assert.equal(time.frame(), 1)
  assert.equal(runs, 1)
  assert.equal(task.pending, false)
  assert.equal(time.frame(), 0, 'no frame is left behind')
  task.request(); task.request()
  time.frame()
  assert.equal(runs, 2, 'the next frame runs it again')
})

test('a pending frame is cancelled on cleanup', () => {
  const time = clock()
  let runs = 0
  const task = frameTask(() => { runs++ }, time.schedule, time.cancel)
  task.request()
  task.cancel()
  assert.equal(time.waiting, 0)
  time.frame()
  assert.equal(runs, 0)
  task.cancel()
  task.request()
  time.frame()
  assert.equal(runs, 1, 'it can be requested again after a cancel')
  // Work that asks for another frame gets the following one.
  const again = frameTask(() => { if (++runs < 4) again.request() }, time.schedule, time.cancel)
  again.request()
  time.frame(); time.frame(); time.frame()
  assert.equal(runs, 4)
})

function chat() {
  const time = clock()
  const shown = []
  let scrolls = 0
  const frame = frameTask(() => { stream.flush(); scrolls++ }, time.schedule, time.cancel)
  const stream = streamText(text => shown.push(text), frame.request)
  return { time, shown, stream, frame, get scrolls() { return scrolls } }
}

test('streamed chunks show once per frame and lose nothing', () => {
  const view = chat()
  const reply = 'ދިވެހި ބަހުން ލިޔެފައިވާ ޖަވާބެއް. '.repeat(40) + '| a | b |\n| --- | --- |\n| 1 | 2 |'
  const chunks = reply.match(/[\s\S]{1,7}/gu)
  let text = ''
  let frames = 0
  chunks.forEach((chunk, index) => {
    text += chunk
    view.stream.push('run-1', text)
    view.frame.request() // the scroll effect asks on every chunk as well
    if (index % 9 === 8) { view.time.frame(); frames++ }
  })
  view.time.frame(); frames++
  assert.equal(view.shown[0], chunks[0], 'the first text shows at once')
  assert.equal(view.shown.at(-1), reply, 'the last frame shows every character')
  assert.ok(view.shown.length <= frames + 1, `${view.shown.length} renders for ${chunks.length} chunks in ${frames} frames`)
  assert.ok(view.shown.length < chunks.length / 4)
  assert.equal(view.scrolls, frames, 'one scroll pass per frame')
  for (let i = 1; i < view.shown.length; i++) assert.ok(view.shown[i].startsWith(view.shown[i - 1]), 'text only grows')
})

test('the end of a run and a change of run show at once', () => {
  const view = chat()
  view.stream.push('run-1', 'First')
  view.stream.push('run-1', 'First reply')
  assert.deepEqual(view.shown, ['First'])
  // The run settles before the frame: the live text clears without waiting.
  view.stream.push('', '')
  assert.deepEqual(view.shown, ['First', ''])
  view.time.frame()
  assert.deepEqual(view.shown, ['First', ''], 'the late frame shows nothing stale')
  // Another conversation's run replaces the text in the same step.
  view.stream.push('run-2', 'Second run')
  view.stream.push('run-2', 'Second run grows')
  view.stream.push('run-3', 'Third run')
  assert.deepEqual(view.shown.slice(2), ['Second run', 'Third run'])
  view.time.frame()
  assert.equal(view.shown.at(-1), 'Third run')
  // The same text again asks for nothing.
  const before = view.time.waiting
  view.stream.push('run-3', 'Third run')
  assert.equal(view.time.waiting, before)
})

test('the chat paces its reply and its scrolling by frame', () => {
  const source = readFileSync(new URL('../src/lib/ai/BottomChat.svelte', import.meta.url), 'utf8')
  assert.match(source, /<MarkdownContent text=\{liveText\}(?: streaming=\{[^}]+\}| streaming)? \/>/, 'the live reply renders the paced text')
  assert.ok(!source.includes('<MarkdownContent text={run.text} />'))
  assert.equal(source.match(/timeline\.scrollTop = timeline\.scrollHeight/g).length, 1, 'one place scrolls the timeline')
  assert.match(source, /if \(timeline && follow && !inspected\) timeline\.scrollTop = timeline\.scrollHeight/, 'the parent only follows while visible')
  assert.match(source, /if \(open && follow && !inspected\) frame\.request\(\)/)
  assert.match(source, /onDestroy\(frame\.cancel\)/)
  assert.match(source, /follow = timeline\.scrollHeight - timeline\.scrollTop - timeline\.clientHeight < 48/, 'scrolling away still pauses following')
})
