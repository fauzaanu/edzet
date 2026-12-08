// The tracked scheduler behind api.jobs. Pure TypeScript, so the runtime and
// the Node tests share it. One JobScheduler belongs to one plugin instance:
// disposing it clears every timer and aborts every signal at once, which is
// how disabling, reloading or uninstalling a plugin stops its background work.

/** The shortest interval of jobs.every. Shorter ones are raised to it. */
export const MIN_INTERVAL_MS = 5_000
/** How many every and once schedules one plugin may hold at a time. */
export const MAX_SCHEDULES = 8
/** How many jobs.run tasks one plugin may have in flight. */
export const MAX_RUNNING_JOBS = 3
/** The longest a jobs.run task may take, and its default limit. */
export const MAX_JOB_DURATION_MS = 30 * 60_000
/** Timers cannot wait longer than this, about 24.8 days. */
export const MAX_DELAY_MS = 2 ** 31 - 1

const MAX_LABEL = 80
const MAX_MESSAGE = 500

export type Dispose = () => void

/** What a scheduled function receives. signal aborts when the schedule or the plugin stops. */
export interface JobContext { signal: AbortSignal }

/** What a jobs.run task receives. */
export interface JobRunContext {
  /** Aborts when the plugin stops, the caller's signal aborts or the job runs out of time. */
  signal: AbortSignal
  /** Reports how far the job is. fraction is 0 to 1; leave it out when unknown. */
  progress(message: string, fraction?: number): void
}

export interface ScheduleOptions { id?: string; immediate?: boolean }
export interface RunOptions { label?: string; signal?: AbortSignal; maxDurationMs?: number }

/** One jobs.run task in flight, for the Plugins dialog. */
export interface RunningJob { id: number; label: string; message: string; fraction: number | null; startedAt: number }

export interface JobSchedulerOptions {
  /** Receives a notice such as a raised interval. */
  warn?(text: string): void
  /** Receives what a scheduled function threw. what names the schedule. */
  onError?(error: unknown, what: string): void
  /** Called whenever the jobs in flight or their progress change. */
  onChange?(running: RunningJob[]): void
}

interface Schedule { id: string; controller: AbortController; stop(): void }
interface Running { job: RunningJob; controller: AbortController; reject(reason: unknown): void }

function abortError(text: string) {
  return new DOMException(text, 'AbortError')
}

function requireFunction<T>(value: T, what: string): T {
  if (typeof value !== 'function') throw new TypeError(what + ' needs a function.')
  return value
}

function clip(value: unknown, limit: number) {
  return typeof value === 'string' ? value.trim().slice(0, limit) : ''
}

export class JobScheduler {
  private readonly schedules = new Set<Schedule>()
  private readonly running = new Set<Running>()
  // The signals of once schedules, kept until their function has finished.
  private readonly onceSignals = new Set<AbortController>()
  private readonly options: JobSchedulerOptions
  private disposed = false
  private serial = 0

  constructor(options: JobSchedulerOptions = {}) {
    this.options = options
  }

  /** The schedules and jobs that are live right now. */
  get counts() {
    return { schedules: this.schedules.size, running: this.running.size }
  }

  /** The jobs.run tasks in flight, oldest first. */
  list(): RunningJob[] {
    return [...this.running].map(entry => ({ ...entry.job }))
  }

  private alive() {
    if (this.disposed) throw new Error('The plugin is not active, so it cannot schedule work.')
  }

  private claim(id: unknown, kind: string): Omit<Schedule, 'stop'> {
    this.alive()
    const name = clip(id, MAX_LABEL) || kind + ' ' + (++this.serial)
    if ([...this.schedules].some(schedule => schedule.id === name)) throw new Error('The schedule ' + name + ' already exists.')
    if (this.schedules.size >= MAX_SCHEDULES) {
      throw new Error('A plugin can hold at most ' + MAX_SCHEDULES + ' schedules at a time.')
    }
    return { id: name, controller: new AbortController() }
  }

  private async call(schedule: Omit<Schedule, 'stop'>, fn: (ctx: JobContext) => unknown) {
    try {
      await fn({ signal: schedule.controller.signal })
    } catch (cause) {
      if (!schedule.controller.signal.aborted) this.options.onError?.(cause, schedule.id)
    }
  }

  /**
   * Calls fn every intervalMs, never more often than MIN_INTERVAL_MS. A run
   * that is still going when the next one is due makes that one skip.
   */
  every(intervalMs: number, fn: (ctx: JobContext) => void | Promise<void>, opts: ScheduleOptions = {}): Dispose {
    requireFunction(fn, 'jobs.every')
    if (typeof intervalMs !== 'number' || !Number.isFinite(intervalMs)) throw new TypeError('jobs.every needs an interval in milliseconds.')
    if (intervalMs > MAX_DELAY_MS) throw new RangeError('jobs.every cannot wait longer than ' + MAX_DELAY_MS + ' ms.')
    const claimed = this.claim(opts?.id, 'every')
    let interval = Math.floor(intervalMs)
    if (interval < MIN_INTERVAL_MS) {
      this.options.warn?.('jobs.every(' + intervalMs + ') was raised to the minimum of ' + MIN_INTERVAL_MS + ' ms.')
      interval = MIN_INTERVAL_MS
    }
    let busy = false
    const tick = () => {
      if (busy || claimed.controller.signal.aborted) return
      busy = true
      void this.call(claimed, fn).finally(() => { busy = false })
    }
    const timer = setInterval(tick, interval)
    const schedule: Schedule = { ...claimed, stop: () => clearInterval(timer) }
    this.schedules.add(schedule)
    if (opts?.immediate) queueMicrotask(tick)
    return () => this.cancel(schedule)
  }

  /** Calls fn once, after a delay in milliseconds or at a Date. */
  once(at: number | Date, fn: (ctx: JobContext) => void | Promise<void>, opts: { id?: string } = {}): Dispose {
    requireFunction(fn, 'jobs.once')
    const delay = at instanceof Date ? at.getTime() - Date.now() : at
    if (typeof delay !== 'number' || !Number.isFinite(delay)) throw new TypeError('jobs.once needs a delay in milliseconds or a Date.')
    if (delay > MAX_DELAY_MS) throw new RangeError('jobs.once cannot wait longer than ' + MAX_DELAY_MS + ' ms.')
    const claimed = this.claim(opts?.id, 'once')
    const timer = setTimeout(() => {
      // The slot is free as soon as the timer fires; the signal stays live
      // until the plugin stops.
      this.schedules.delete(schedule)
      void this.call(claimed, fn).finally(() => this.onceSignals.delete(claimed.controller))
    }, Math.max(0, Math.floor(delay)))
    const schedule: Schedule = { ...claimed, stop: () => clearTimeout(timer) }
    this.schedules.add(schedule)
    this.onceSignals.add(claimed.controller)
    return () => {
      this.cancel(schedule)
      this.onceSignals.delete(claimed.controller)
      claimed.controller.abort(abortError('The schedule was cancelled.'))
    }
  }

  private cancel(schedule: Schedule) {
    if (!this.schedules.delete(schedule)) return
    schedule.stop()
    schedule.controller.abort(abortError('The schedule was cancelled.'))
  }

  /**
   * Runs one long task and resolves with its result. The task should watch
   * ctx.signal; whether it does or not, the promise rejects the moment the
   * plugin stops, the caller's signal aborts or the time runs out.
   */
  run<T>(task: (ctx: JobRunContext) => T | Promise<T>, opts: RunOptions = {}): Promise<T> {
    try {
      this.alive()
      requireFunction(task, 'jobs.run')
      if (this.running.size >= MAX_RUNNING_JOBS) {
        throw new Error('A plugin can run at most ' + MAX_RUNNING_JOBS + ' jobs at a time.')
      }
      if (opts?.signal?.aborted) throw abortError('The job was cancelled.')
    } catch (cause) {
      return Promise.reject(cause)
    }
    const limit = typeof opts?.maxDurationMs === 'number' && opts.maxDurationMs > 0
      ? Math.min(opts.maxDurationMs, MAX_JOB_DURATION_MS) : MAX_JOB_DURATION_MS
    const controller = new AbortController()
    const job: RunningJob = { id: ++this.serial, label: clip(opts?.label, MAX_LABEL) || 'Job', message: '', fraction: null,
      startedAt: Date.now() }
    return new Promise<T>((resolve, reject) => {
      let settled = false
      const entry: Running = { job, controller, reject: reason => finish(() => reject(reason), reason) }
      const outer = () => entry.reject(abortError('The job was cancelled.'))
      const timer = setTimeout(() => entry.reject(new Error(job.label + ' did not finish in time.')), limit)
      const finish = (settle: () => void, reason?: unknown) => {
        if (settled) return
        settled = true
        clearTimeout(timer)
        opts?.signal?.removeEventListener('abort', outer)
        this.running.delete(entry)
        // Aborting on success too ends whatever the task left listening.
        controller.abort(reason ?? abortError('The job ended.'))
        settle()
        this.changed()
      }
      opts?.signal?.addEventListener('abort', outer, { once: true })
      this.running.add(entry)
      this.changed()
      const progress = (text: string, fraction?: number) => {
        if (settled) return
        job.message = clip(text, MAX_MESSAGE)
        job.fraction = typeof fraction === 'number' && Number.isFinite(fraction) ? Math.min(1, Math.max(0, fraction)) : null
        this.changed()
      }
      Promise.resolve().then(() => task({ signal: controller.signal, progress }))
        .then(value => finish(() => resolve(value)), cause => finish(() => reject(cause), cause))
    })
  }

  private changed() {
    try { this.options.onChange?.(this.list()) } catch { /* A listener must not break a job. */ }
  }

  /** Stops everything, at once and for good. Later calls throw. */
  dispose() {
    if (this.disposed) return
    this.disposed = true
    for (const schedule of [...this.schedules]) this.cancel(schedule)
    for (const controller of this.onceSignals) controller.abort(abortError('The plugin was unloaded.'))
    this.onceSignals.clear()
    for (const entry of [...this.running]) entry.reject(abortError('The plugin was unloaded.'))
  }
}
