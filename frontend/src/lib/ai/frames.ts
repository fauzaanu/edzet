// Frame pacing for a streaming reply. Chunks can arrive many times per frame,
// while the screen can only show one state per frame.

type Schedule = (work: () => void) => number
type Cancel = (id: number) => void

const nextFrame: Schedule = work => requestAnimationFrame(work)
const dropFrame: Cancel = id => cancelAnimationFrame(id)

/** Runs `work` at most once per frame however often it is requested. */
export function frameTask(work: () => void, schedule: Schedule = nextFrame, cancel: Cancel = dropFrame) {
  let pending: number | undefined
  return {
    request() {
      pending ??= schedule(() => {
        pending = undefined
        work()
      })
    },
    cancel() {
      if (pending !== undefined) cancel(pending)
      pending = undefined
    },
    get pending() { return pending !== undefined },
  }
}

/**
 * Paces the text of a live reply. The first text of a run, a change of run and
 * the end of a run show at once. Text that grows in between waits for `flush`,
 * which the owner calls once per frame, and always shows the latest text, so
 * no character is lost and nothing is parsed for a state that is never seen.
 */
export function streamText(show: (text: string) => void, requestFrame: () => void) {
  let owner = ''
  let shown = ''
  let latest = ''
  return {
    /** `run` is empty when no reply is streaming. */
    push(run: string, text: string) {
      latest = text
      if (run !== owner || !text || !shown) {
        owner = run
        if (shown !== text) show(shown = text)
      } else if (text !== shown) {
        requestFrame()
      }
    },
    flush() {
      if (shown !== latest) show(shown = latest)
    },
  }
}
