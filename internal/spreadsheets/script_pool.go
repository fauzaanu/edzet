package spreadsheets

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultMaxWorkersCap     = 4
	defaultMaxCallsPerWorker = 200
	defaultWorkerIdleTimeout = 60 * time.Second
	defaultHandshakeTimeout  = 2 * time.Second
	defaultReapInterval      = 10 * time.Second
	defaultMaxStderrBytes    = 256 << 10 // 256 KiB per-call stderr capture

	workerMagicBinary = "EDZW" // 4-byte magic + 4-byte BE uint32 length + UTF-8 JSON
	workerMagicText   = "EDZA" // "EDZA" + 8-hex-digit byte length + "\n" + UTF-8 JSON + "\n"
)

var (
	errWarmUnsupported  = errors.New("script binary does not support warm worker protocol")
	errHandshakeTimeout = errors.New("warm worker handshake timed out")
	errResponseTooLarge = errors.New("script worker response exceeded output limit")
	errPoolClosed       = errors.New("script worker pool is closed")
	errWorkerTransport  = errors.New("script worker transport error")
)

type workerProtocol int

const (
	protoBinary     workerProtocol = iota // Python & binary-capable workers
	protoTextFramed                       // R (text stdout connection on all platforms)
)

// ScriptPoolConfig controls warm worker pool limits and lifecycle timeouts.
// Zero values fall back to safe production defaults.
type ScriptPoolConfig struct {
	MaxWorkersPerKey  int
	MaxCallsPerWorker int
	IdleTimeout       time.Duration
	ReapInterval      time.Duration
	HandshakeTimeout  time.Duration
	MaxOutputBytes    int

	// CustomSpecBuilder optionally overrides how worker exec specs are constructed
	// (used by deterministic cross-platform mock worker tests).
	CustomSpecBuilder func(lang, runtimeDir, binPath, tempWork string) (args []string, env []string, proto workerProtocol, err error)
}

func (c ScriptPoolConfig) withDefaults() ScriptPoolConfig {
	if c.MaxWorkersPerKey <= 0 {
		n := runtime.NumCPU()
		if n < 1 {
			n = 1
		}
		if n > defaultMaxWorkersCap {
			n = defaultMaxWorkersCap
		}
		c.MaxWorkersPerKey = n
	}
	if c.MaxCallsPerWorker <= 0 {
		c.MaxCallsPerWorker = defaultMaxCallsPerWorker
	}
	if c.IdleTimeout <= 0 {
		c.IdleTimeout = defaultWorkerIdleTimeout
	}
	if c.ReapInterval <= 0 {
		c.ReapInterval = defaultReapInterval
		if half := c.IdleTimeout / 2; half > 0 && half < c.ReapInterval {
			c.ReapInterval = half
		}
		if c.ReapInterval < 10*time.Millisecond {
			c.ReapInterval = 10 * time.Millisecond
		}
	}
	if c.HandshakeTimeout <= 0 {
		c.HandshakeTimeout = defaultHandshakeTimeout
	}
	if c.MaxOutputBytes <= 0 {
		c.MaxOutputBytes = maxScriptOutputBytes
	}
	return c
}

// ScriptPoolStats reports live counters for a ScriptWorkerPool.
type ScriptPoolStats struct {
	IdleWorkers int
	Buckets     int
	Spawns      int64
	Reuses      int64
	Recycles    int64
	Reaped      int64
}

type runtimeSlot struct {
	Lang       string
	RuntimeDir string
}

type workerPoolKey struct {
	Lang       string
	RuntimeDir string
	BinPath    string
	BinModUnix int64
	BinSize    int64
	EnvHash    string
}

type workerHandshake struct {
	Ready    bool `json:"ready"`
	PID      int  `json:"pid"`
	Protocol int  `json:"protocol"`
}

// ScriptWorkerPool manages bounded pools of warm Python and R stdio worker
// processes keyed by runtime identity (language + binary + config/manifest).
type ScriptWorkerPool struct {
	cfg ScriptPoolConfig

	mu            sync.Mutex
	closed        bool
	closedCh      chan struct{}
	buckets       map[runtimeSlot]*runtimeBucket
	reaperRunning bool
	reaperStopCh  chan struct{}
	reaperWG      sync.WaitGroup

	spawns   atomic.Int64
	reuses   atomic.Int64
	recycles atomic.Int64
	reaped   atomic.Int64
}

type runtimeBucket struct {
	key         workerPoolKey
	sem         chan struct{}
	mu          sync.Mutex
	idle        []*scriptWorker
	closed      bool
	oneShotOnly bool
}

var defaultScriptPool = NewScriptWorkerPool(ScriptPoolConfig{})

// NewScriptWorkerPool creates a warm worker pool with the supplied config.
func NewScriptWorkerPool(cfg ScriptPoolConfig) *ScriptWorkerPool {
	return &ScriptWorkerPool{
		cfg:      cfg.withDefaults(),
		closedCh: make(chan struct{}),
		buckets:  make(map[runtimeSlot]*runtimeBucket),
	}
}

// CloseDefaultScriptWorkerPool shuts down all warm workers in the package-level
// pool and resets it cleanly for future calls (primarily for process teardown
// and tests).
func CloseDefaultScriptWorkerPool() {
	defaultScriptPool.Reset()
}

// CloseScriptPool tears down all warm workers associated with this manager's
// managed runtime root directory.
func (m *RuntimeManager) CloseScriptPool() {
	if m == nil {
		return
	}
	defaultScriptPool.CloseRuntimeDir(m.RuntimeDir(RuntimePython))
	defaultScriptPool.CloseRuntimeDir(m.RuntimeDir(RuntimeR))
}

// Stats returns a point-in-time snapshot of pool activity.
func (p *ScriptWorkerPool) Stats() ScriptPoolStats {
	p.mu.Lock()
	buckets := make([]*runtimeBucket, 0, len(p.buckets))
	for _, b := range p.buckets {
		buckets = append(buckets, b)
	}
	p.mu.Unlock()

	idle := 0
	for _, b := range buckets {
		b.mu.Lock()
		idle += len(b.idle)
		b.mu.Unlock()
	}
	return ScriptPoolStats{
		IdleWorkers: idle,
		Buckets:     len(buckets),
		Spawns:      p.spawns.Load(),
		Reuses:      p.reuses.Load(),
		Recycles:    p.recycles.Load(),
		Reaped:      p.reaped.Load(),
	}
}

// Close permanently shuts down the pool, stops the background idle reaper, and
// terminates all idle workers cleanly.
func (p *ScriptWorkerPool) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		p.reaperWG.Wait()
		return nil
	}
	p.closed = true
	close(p.closedCh)
	if p.reaperRunning {
		close(p.reaperStopCh)
		p.reaperRunning = false
	}
	buckets := make([]*runtimeBucket, 0, len(p.buckets))
	for k, b := range p.buckets {
		buckets = append(buckets, b)
		delete(p.buckets, k)
	}
	p.mu.Unlock()

	p.reaperWG.Wait()
	for _, b := range buckets {
		b.closeAll()
	}
	return nil
}

// Reset closes all currently pooled workers and stops the reaper while leaving
// the pool usable for subsequent calls.
func (p *ScriptWorkerPool) Reset() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	if p.reaperRunning {
		close(p.reaperStopCh)
		p.reaperRunning = false
	}
	buckets := make([]*runtimeBucket, 0, len(p.buckets))
	for k, b := range p.buckets {
		buckets = append(buckets, b)
		delete(p.buckets, k)
	}
	p.mu.Unlock()

	p.reaperWG.Wait()
	for _, b := range buckets {
		b.closeAll()
	}
}

// CloseRuntimeDir shuts down any pooled workers for the given runtimeDir.
func (p *ScriptWorkerPool) CloseRuntimeDir(runtimeDir string) {
	cleaned := filepath.Clean(runtimeDir)
	p.mu.Lock()
	var victim []*runtimeBucket
	for slot, b := range p.buckets {
		if slot.RuntimeDir == cleaned {
			victim = append(victim, b)
			delete(p.buckets, slot)
		}
	}
	p.mu.Unlock()
	for _, b := range victim {
		b.closeAll()
	}
}

func (p *ScriptWorkerPool) buildPoolKey(lang, runtimeDir, binPath string) (workerPoolKey, error) {
	cleanDir := filepath.Clean(runtimeDir)
	canonicalBin := binPath
	if resolved, err := filepath.EvalSymlinks(binPath); err == nil {
		canonicalBin = resolved
	}
	info, err := os.Stat(canonicalBin)
	if err != nil {
		return workerPoolKey{}, err
	}

	h := sha256.New()
	_, _ = h.Write([]byte(lang))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(cleanDir))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(canonicalBin))
	_, _ = h.Write([]byte{0})

	// Fingerprint the normalized runtime environment template (excluding per-worker tempWork).
	var envTemplate []string
	if lang == RuntimePython {
		_, _, envTemplate = BuildPythonExecSpec(cleanDir, "<TEMPWORK>")
	} else {
		_, _, envTemplate = BuildRExecSpec(cleanDir, "<TEMPWORK>")
	}
	for _, kv := range envTemplate {
		_, _ = h.Write([]byte(kv))
		_, _ = h.Write([]byte{0})
	}

	// Include manifest.json contents so runtime upgrades or library installs/removals
	// immediately invalidate stale workers.
	if manifestRaw, err := os.ReadFile(filepath.Join(cleanDir, "manifest.json")); err == nil {
		_, _ = h.Write(manifestRaw)
	}

	return workerPoolKey{
		Lang:       lang,
		RuntimeDir: cleanDir,
		BinPath:    canonicalBin,
		BinModUnix: info.ModTime().UnixNano(),
		BinSize:    info.Size(),
		EnvHash:    hex.EncodeToString(h.Sum(nil)),
	}, nil
}

func (p *ScriptWorkerPool) getOrCreateBucket(key workerPoolKey) (*runtimeBucket, error) {
	slot := runtimeSlot{Lang: key.Lang, RuntimeDir: key.RuntimeDir}

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, errPoolClosed
	}
	existing := p.buckets[slot]
	if existing != nil && existing.key == key {
		p.mu.Unlock()
		return existing, nil
	}
	nb := &runtimeBucket{
		key: key,
		sem: make(chan struct{}, p.cfg.MaxWorkersPerKey),
	}
	p.buckets[slot] = nb
	p.mu.Unlock()

	// If a runtime binary or manifest changed for the same slot, close old idle workers.
	if existing != nil {
		go existing.closeAll()
	}
	return nb, nil
}

func (p *ScriptWorkerPool) ensureReaper() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.reaperRunning {
		return
	}
	stopCh := make(chan struct{})
	p.reaperStopCh = stopCh
	p.reaperRunning = true
	p.reaperWG.Add(1)
	go p.reaperLoop(stopCh)
}

func (p *ScriptWorkerPool) reaperLoop(stopCh <-chan struct{}) {
	defer p.reaperWG.Done()
	ticker := time.NewTicker(p.cfg.ReapInterval)
	defer ticker.Stop()

	for {
		select {
		case <-stopCh:
			return
		case <-p.closedCh:
			return
		case <-ticker.C:
			remainingIdle := p.reapIdleOnce(time.Now())
			if remainingIdle == 0 {
				p.mu.Lock()
				// Re-check under lock so we don't exit if a worker was just returned.
				if !p.hasIdleWorkersLocked() && p.reaperStopCh == stopCh {
					p.reaperRunning = false
					p.mu.Unlock()
					return
				}
				p.mu.Unlock()
			}
		}
	}
}

func (p *ScriptWorkerPool) hasIdleWorkersLocked() bool {
	for _, b := range p.buckets {
		b.mu.Lock()
		n := len(b.idle)
		b.mu.Unlock()
		if n > 0 {
			return true
		}
	}
	return false
}

func (p *ScriptWorkerPool) reapIdleOnce(now time.Time) int {
	p.mu.Lock()
	buckets := make([]*runtimeBucket, 0, len(p.buckets))
	for _, b := range p.buckets {
		buckets = append(buckets, b)
	}
	p.mu.Unlock()

	var toClose []*scriptWorker
	remaining := 0
	for _, b := range buckets {
		b.mu.Lock()
		if len(b.idle) > 0 {
			kept := b.idle[:0]
			for _, w := range b.idle {
				if !w.isAlive() || now.Sub(w.lastUsed) >= p.cfg.IdleTimeout {
					toClose = append(toClose, w)
				} else {
					kept = append(kept, w)
				}
			}
			// Clear trailing pointers so GC can reclaim closed workers.
			for i := len(kept); i < len(b.idle); i++ {
				b.idle[i] = nil
			}
			b.idle = kept
			remaining += len(b.idle)
		}
		b.mu.Unlock()
	}
	for _, w := range toClose {
		w.gracefulClose()
		p.reaped.Add(1)
	}
	return remaining
}

func (b *runtimeBucket) closeAll() {
	b.mu.Lock()
	b.closed = true
	workers := b.idle
	b.idle = nil
	b.mu.Unlock()

	for _, w := range workers {
		w.gracefulClose()
	}
}

func (b *runtimeBucket) isOneShotOnly() bool {
	b.mu.Lock()
	v := b.oneShotOnly
	b.mu.Unlock()
	return v
}

func (b *runtimeBucket) markOneShotOnly() {
	b.mu.Lock()
	b.oneShotOnly = true
	b.mu.Unlock()
}

func (b *runtimeBucket) popIdle(idleTimeout time.Duration, maxCalls int) *scriptWorker {
	now := time.Now()
	for {
		b.mu.Lock()
		if b.closed || len(b.idle) == 0 {
			b.mu.Unlock()
			return nil
		}
		// LIFO reuse keeps the hottest worker warm and lets older idle workers age out.
		idx := len(b.idle) - 1
		w := b.idle[idx]
		b.idle[idx] = nil
		b.idle = b.idle[:idx]
		b.mu.Unlock()

		if !w.isAlive() || now.Sub(w.lastUsed) >= idleTimeout || w.calls >= maxCalls {
			w.gracefulClose()
			continue
		}
		return w
	}
}

func (b *runtimeBucket) pushIdle(w *scriptWorker) bool {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return false
	}
	b.idle = append(b.idle, w)
	b.mu.Unlock()
	return true
}

// execResult represents the low-level outcome of running a single payload
// through a warm worker.
type poolExecResult struct {
	RawResponse []byte
	Stderr      string
	WorkerPID   int
	Reused      bool
}

// exec runs one serialized JSON payload through a warm worker for (lang, runtimeDir, binPath).
func (p *ScriptWorkerPool) exec(ctx context.Context, lang, runtimeDir, binPath string, payload []byte) (poolExecResult, *runtimeBucket, error) {
	key, err := p.buildPoolKey(lang, runtimeDir, binPath)
	if err != nil {
		return poolExecResult{}, nil, err
	}
	bucket, err := p.getOrCreateBucket(key)
	if err != nil {
		return poolExecResult{}, nil, err
	}
	if bucket.isOneShotOnly() {
		return poolExecResult{}, bucket, errWarmUnsupported
	}

	// Acquire bounded concurrency slot for this runtime bucket.
	select {
	case bucket.sem <- struct{}{}:
	case <-ctx.Done():
		return poolExecResult{}, bucket, ctx.Err()
	case <-p.closedCh:
		return poolExecResult{}, bucket, errPoolClosed
	}
	defer func() { <-bucket.sem }()

	// Retry once ONLY if a reused idle worker died before accepting the request.
	for attempt := 0; attempt < 2; attempt++ {
		w := bucket.popIdle(p.cfg.IdleTimeout, p.cfg.MaxCallsPerWorker)
		reused := w != nil
		if w == nil {
			var spawnErr error
			w, spawnErr = p.spawnWorker(ctx, lang, runtimeDir, binPath)
			if spawnErr != nil {
				return poolExecResult{}, bucket, spawnErr
			}
			p.spawns.Add(1)
		} else {
			p.reuses.Add(1)
		}

		resp, stderrText, callErr := w.call(ctx, payload, p.cfg.MaxOutputBytes)
		pid := w.pid

		if callErr != nil {
			// Never return a tainted/crashed/timed-out worker to the pool.
			w.kill()
			p.recycles.Add(1)

			// If a previously idle worker failed immediately on write (stale pipe)
			// and context is still live, transparently retry once on a fresh worker.
			if reused && attempt == 0 && errors.Is(callErr, errWorkerWriteFailed) && ctx.Err() == nil {
				continue
			}
			return poolExecResult{Stderr: stderrText, WorkerPID: pid, Reused: reused}, bucket, callErr
		}

		w.calls++
		w.lastUsed = time.Now()

		// Recycle worker once it reaches the max-calls memory-bound limit or if it exited.
		if w.calls >= p.cfg.MaxCallsPerWorker || !w.isAlive() {
			w.gracefulClose()
			p.recycles.Add(1)
		} else if !bucket.pushIdle(w) {
			w.gracefulClose()
		} else {
			p.ensureReaper()
		}

		return poolExecResult{
			RawResponse: resp,
			Stderr:      stderrText,
			WorkerPID:   pid,
			Reused:      reused,
		}, bucket, nil
	}
	return poolExecResult{}, bucket, errWorkerTransport
}

var errWorkerWriteFailed = errors.New("failed writing request frame to worker")

type scriptWorker struct {
	cmd      *exec.Cmd
	proto    workerProtocol
	tempWork string
	pid      int
	calls    int
	lastUsed time.Time

	inW  *os.File
	outR *os.File
	outB *bufio.Reader
	errR *os.File

	stderr     *lockedCappedBuffer
	stderrDone chan struct{}
	exitedCh   chan struct{}
	waitErr    error

	closeOnce sync.Once
}

func (p *ScriptWorkerPool) spawnWorker(ctx context.Context, lang, runtimeDir, binPath string) (*scriptWorker, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	tempWork, err := os.MkdirTemp("", "edzet-worker-*")
	if err != nil {
		return nil, err
	}

	var cmdArgs []string
	var cmdEnv []string
	var proto workerProtocol

	if p.cfg.CustomSpecBuilder != nil {
		cmdArgs, cmdEnv, proto, err = p.cfg.CustomSpecBuilder(lang, runtimeDir, binPath, tempWork)
		if err != nil {
			_ = os.RemoveAll(tempWork)
			return nil, err
		}
	} else {
		switch lang {
		case RuntimePython:
			_, _, cmdEnv = BuildPythonExecSpec(runtimeDir, tempWork)
			cmdArgs = []string{"-I", "-c", pythonWorkerScript}
			proto = protoBinary
		case RuntimeR:
			_, cmdArgs, cmdEnv = BuildRExecSpec(runtimeDir, tempWork)
			if err := os.WriteFile(filepath.Join(tempWork, "runner.R"), []byte(rWorkerScript), 0600); err != nil {
				_ = os.RemoveAll(tempWork)
				return nil, err
			}
			proto = protoTextFramed
		default:
			_ = os.RemoveAll(tempWork)
			return nil, fmt.Errorf("unsupported worker language %q", lang)
		}
	}

	inR, inW, err := os.Pipe()
	if err != nil {
		_ = os.RemoveAll(tempWork)
		return nil, err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		_ = inR.Close()
		_ = inW.Close()
		_ = os.RemoveAll(tempWork)
		return nil, err
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		_ = inR.Close()
		_ = inW.Close()
		_ = outR.Close()
		_ = outW.Close()
		_ = os.RemoveAll(tempWork)
		return nil, err
	}

	cmd := exec.Command(binPath, cmdArgs...)
	cmd.Dir = tempWork
	cmd.Env = cmdEnv
	cmd.Stdin = inR
	cmd.Stdout = outW
	cmd.Stderr = errW
	configureWorkerProcess(cmd)

	if err := cmd.Start(); err != nil {
		_ = inR.Close()
		_ = inW.Close()
		_ = outR.Close()
		_ = outW.Close()
		_ = errR.Close()
		_ = errW.Close()
		_ = os.RemoveAll(tempWork)
		return nil, err
	}

	// Close child-side ends in parent immediately so EOF propagates on child exit.
	_ = inR.Close()
	_ = outW.Close()
	_ = errW.Close()

	w := &scriptWorker{
		cmd:        cmd,
		proto:      proto,
		tempWork:   tempWork,
		pid:        cmd.Process.Pid,
		lastUsed:   time.Now(),
		inW:        inW,
		outR:       outR,
		outB:       bufio.NewReaderSize(outR, 64<<10),
		errR:       errR,
		stderr:     &lockedCappedBuffer{limit: defaultMaxStderrBytes},
		stderrDone: make(chan struct{}),
		exitedCh:   make(chan struct{}),
	}

	// Dedicated process reaper goroutine: guarantees zero zombie processes.
	go func() {
		w.waitErr = cmd.Wait()
		close(w.exitedCh)
	}()

	// Dedicated stderr drainer: prevents stderr pipe backpressure deadlocks.
	go func() {
		defer close(w.stderrDone)
		_, _ = io.Copy(w.stderr, w.errR)
	}()

	// Perform startup handshake so we immediately verify protocol support.
	hsTimeout := p.cfg.HandshakeTimeout
	if deadline, ok := ctx.Deadline(); ok {
		rem := time.Until(deadline)
		if rem > 0 && rem < hsTimeout {
			hsTimeout = rem
		}
	}
	hsCtx, cancel := context.WithTimeout(ctx, hsTimeout)
	defer cancel()

	if err := w.awaitHandshake(hsCtx); err != nil {
		w.kill()
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			return nil, errHandshakeTimeout
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}

	return w, nil
}

func (w *scriptWorker) awaitHandshake(ctx context.Context) error {
	type hsOutcome struct {
		raw []byte
		err error
	}
	done := make(chan hsOutcome, 1)
	go func() {
		raw, err := readFrame(w.outB, w.proto, 64<<10)
		done <- hsOutcome{raw: raw, err: err}
	}()

	select {
	case out := <-done:
		if out.err != nil {
			if errors.Is(out.err, errBadProtocolMagic) || errors.Is(out.err, io.EOF) || errors.Is(out.err, io.ErrUnexpectedEOF) {
				return fmt.Errorf("%w: %v", errWarmUnsupported, out.err)
			}
			return out.err
		}
		var hs workerHandshake
		if err := json.Unmarshal(out.raw, &hs); err != nil || !hs.Ready {
			return fmt.Errorf("%w: invalid handshake payload", errWarmUnsupported)
		}
		if hs.PID > 0 {
			w.pid = hs.PID
		}
		return nil
	case <-ctx.Done():
		w.killProcessOnly()
		select {
		case <-done:
		case <-time.After(500 * time.Millisecond):
			_ = w.outR.Close()
			<-done
		}
		return ctx.Err()
	}
}

func (w *scriptWorker) call(ctx context.Context, payload []byte, maxOutputBytes int) ([]byte, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	w.stderr.reset()

	type callOutcome struct {
		raw []byte
		err error
	}
	done := make(chan callOutcome, 1)
	go func() {
		if err := writeFrame(w.inW, w.proto, payload); err != nil {
			done <- callOutcome{err: fmt.Errorf("%w: %v", errWorkerWriteFailed, err)}
			return
		}
		raw, err := readFrame(w.outB, w.proto, maxOutputBytes)
		done <- callOutcome{raw: raw, err: err}
	}()

	select {
	case out := <-done:
		if out.err != nil {
			// If the worker crashed or returned a bad frame, wait briefly for stderr to flush.
			if errors.Is(out.err, io.EOF) || errors.Is(out.err, io.ErrUnexpectedEOF) {
				select {
				case <-w.stderrDone:
				case <-time.After(150 * time.Millisecond):
				}
			}
			return nil, w.stderr.string(), out.err
		}
		return out.raw, w.stderr.string(), nil

	case <-ctx.Done():
		// Kill immediately so writeFrame/readFrame unblock cleanly with zero goroutine leak.
		w.killProcessOnly()
		select {
		case <-done:
		case <-time.After(500 * time.Millisecond):
			_ = w.inW.Close()
			_ = w.outR.Close()
			<-done
		}
		return nil, w.stderr.string(), ctx.Err()
	}
}

func (w *scriptWorker) isAlive() bool {
	select {
	case <-w.exitedCh:
		return false
	default:
		return true
	}
}

func (w *scriptWorker) killProcessOnly() {
	killWorkerProcess(w.cmd)
}

func (w *scriptWorker) kill() {
	w.closeOnce.Do(func() {
		_ = w.inW.Close()
		killWorkerProcess(w.cmd)
		select {
		case <-w.exitedCh:
		case <-time.After(2 * time.Second):
		}
		_ = w.outR.Close()
		_ = w.errR.Close()
		select {
		case <-w.stderrDone:
		case <-time.After(500 * time.Millisecond):
		}
		_ = os.RemoveAll(w.tempWork)
	})
}

func (w *scriptWorker) gracefulClose() {
	w.closeOnce.Do(func() {
		// Close stdin first so healthy warm workers exit their loop cleanly.
		_ = w.inW.Close()
		select {
		case <-w.exitedCh:
		case <-time.After(250 * time.Millisecond):
			killWorkerProcess(w.cmd)
			select {
			case <-w.exitedCh:
			case <-time.After(2 * time.Second):
			}
		}
		_ = w.outR.Close()
		_ = w.errR.Close()
		select {
		case <-w.stderrDone:
		case <-time.After(500 * time.Millisecond):
		}
		_ = os.RemoveAll(w.tempWork)
	})
}

var errBadProtocolMagic = errors.New("unexpected protocol magic")

func writeFrame(w io.Writer, proto workerProtocol, payload []byte) error {
	switch proto {
	case protoBinary:
		var hdr [8]byte
		copy(hdr[0:4], workerMagicBinary)
		binary.BigEndian.PutUint32(hdr[4:8], uint32(len(payload)))
		if _, err := w.Write(hdr[:]); err != nil {
			return err
		}
		if len(payload) > 0 {
			if _, err := w.Write(payload); err != nil {
				return err
			}
		}
		return nil
	case protoTextFramed:
		hdrBuf := bytes.NewBuffer(make([]byte, 0, 16))
		fmt.Fprintf(hdrBuf, "%s%08x\n", workerMagicText, len(payload))
		if _, err := w.Write(hdrBuf.Bytes()); err != nil {
			return err
		}
		if len(payload) > 0 {
			if _, err := w.Write(payload); err != nil {
				return err
			}
		}
		_, err := w.Write([]byte{'\n'})
		return err
	default:
		return fmt.Errorf("unknown worker protocol %d", proto)
	}
}

func readFrame(r *bufio.Reader, proto workerProtocol, maxBytes int) ([]byte, error) {
	var magic [4]byte
	if _, err := io.ReadFull(r, magic[:]); err != nil {
		return nil, err
	}

	switch proto {
	case protoBinary:
		if string(magic[:]) != workerMagicBinary {
			return nil, fmt.Errorf("%w: got %q", errBadProtocolMagic, string(magic[:]))
		}
		var lenBuf [4]byte
		if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
			return nil, err
		}
		n := binary.BigEndian.Uint32(lenBuf[:])
		if int(n) > maxBytes {
			return nil, errResponseTooLarge
		}
		buf := make([]byte, n)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		return buf, nil

	case protoTextFramed:
		if string(magic[:]) != workerMagicText {
			return nil, fmt.Errorf("%w: got %q", errBadProtocolMagic, string(magic[:]))
		}
		lenLine, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		lenHex := strings.TrimSpace(lenLine)
		n64, err := strconv.ParseUint(lenHex, 16, 32)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid length %q", errBadProtocolMagic, lenHex)
		}
		if int(n64) > maxBytes {
			return nil, errResponseTooLarge
		}
		buf := make([]byte, n64)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		// Consume trailing line ending ("\n" or "\r\n").
		b, err := r.ReadByte()
		if err != nil {
			return nil, err
		}
		if b == '\r' {
			b, err = r.ReadByte()
			if err != nil {
				return nil, err
			}
		}
		if b != '\n' {
			return nil, fmt.Errorf("%w: missing frame terminator", errBadProtocolMagic)
		}
		return buf, nil

	default:
		return nil, fmt.Errorf("unknown worker protocol %d", proto)
	}
}

type lockedCappedBuffer struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	limit int
}

func (b *lockedCappedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rem := b.limit - b.buf.Len()
	if rem > 0 {
		if len(p) <= rem {
			_, _ = b.buf.Write(p)
		} else {
			_, _ = b.buf.Write(p[:rem])
		}
	}
	// Always report full consumption so stderr pipe never stalls child writes.
	return len(p), nil
}

func (b *lockedCappedBuffer) reset() {
	b.mu.Lock()
	b.buf.Reset()
	b.mu.Unlock()
}

func (b *lockedCappedBuffer) string() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(b.buf.String())
}

// pythonWorkerScript runs a warm length-prefixed binary stdio loop inside
// Edzet's isolated Python runtime.
//
// Protocol isolation:
//   - OS fd 0 and fd 1 are duplicated to private protocol streams and replaced
//     with os.devnull so print(), C-extension writes, os.write(1, ...), or
//     sys.stdin.read() can never corrupt framing.
//
// Per-cell state isolation:
//   - Fresh local/global execution dict per call
//   - Fresh per-call working directory cleaned up in finally
//   - os.environ, sys.path, sys.argv, sys.stdout, sys.stderr restored in finally
const pythonWorkerScript = `
import ast
import contextlib
import io
import json
import math
import os
import shutil
import struct
import sys
import tempfile

if sys.platform == "win32":
    import msvcrt
    msvcrt.setmode(0, os.O_BINARY)
    msvcrt.setmode(1, os.O_BINARY)

_proto_in_fd = os.dup(0)
_proto_out_fd = os.dup(1)
if sys.platform == "win32":
    import msvcrt
    msvcrt.setmode(_proto_in_fd, os.O_BINARY)
    msvcrt.setmode(_proto_out_fd, os.O_BINARY)

_devnull_r = os.open(os.devnull, os.O_RDONLY)
_devnull_w = os.open(os.devnull, os.O_WRONLY)
try:
    os.dup2(_devnull_r, 0)
    os.dup2(_devnull_w, 1)
finally:
    os.close(_devnull_r)
    os.close(_devnull_w)

_proto_in = os.fdopen(_proto_in_fd, "rb", buffering=0)
_proto_out = os.fdopen(_proto_out_fd, "wb", buffering=0)

_MAGIC = b"EDZW"
_MAX_OUTPUT_BYTES = 4 * 1024 * 1024

venv_site = os.environ.get("EDZET_VENV_SITE", "")
if venv_site and os.path.isdir(venv_site) and venv_site not in sys.path:
    sys.path.insert(0, venv_site)

_BASE_CWD = os.getcwd()
_BASE_ENV = dict(os.environ)
_BASE_SYS_PATH = list(sys.path)
_BASE_SYS_ARGV = list(sys.argv)
_BASE_STDOUT = sys.stdout
_BASE_STDERR = sys.stderr

def _read_exact(n):
    if n == 0:
        return b""
    chunks = []
    remaining = n
    while remaining > 0:
        chunk = _proto_in.read(remaining)
        if not chunk:
            return None
        chunks.append(chunk)
        remaining -= len(chunk)
    return b"".join(chunks)

def _write_all(data):
    view = memoryview(data)
    total = 0
    while total < len(view):
        written = _proto_out.write(view[total:])
        if not written:
            raise BrokenPipeError("short write on protocol stream")
        total += written

def _write_frame(obj):
    raw = json.dumps(obj, allow_nan=False).encode("utf-8")
    if len(raw) > _MAX_OUTPUT_BYTES:
        _write_all(_MAGIC + struct.pack(">I", len(raw)))
        return False
    _write_all(_MAGIC + struct.pack(">I", len(raw)) + raw)
    return True

def _to_scalar(v):
    if v is None:
        return None
    if isinstance(v, bool):
        return v
    if isinstance(v, (int, float)):
        f = float(v)
        if math.isnan(f) or math.isinf(f):
            return "#NUM!"
        return v
    if isinstance(v, str):
        return v
    if hasattr(v, "item") and callable(v.item):
        try:
            return _to_scalar(v.item())
        except Exception:
            pass
    return str(v)

def _normalize_output(val):
    if val is None:
        return {"ok": True, "value": None}
    cls_name = type(val).__name__
    mod_name = type(val).__module__
    if mod_name.startswith("pandas") and cls_name == "DataFrame":
        rows = [[_to_scalar(c) for c in row] for row in val.values.tolist()]
        return {"ok": True, "matrix": rows}
    if mod_name.startswith("pandas") and cls_name == "Series":
        rows = [[_to_scalar(c)] for c in val.tolist()]
        return {"ok": True, "matrix": rows}
    if mod_name.startswith("polars") and cls_name == "DataFrame":
        rows = [[_to_scalar(c) for c in row] for row in val.rows()]
        return {"ok": True, "matrix": rows}
    if mod_name.startswith("polars") and cls_name == "Series":
        rows = [[_to_scalar(c)] for c in val.to_list()]
        return {"ok": True, "matrix": rows}
    if hasattr(val, "tolist") and callable(val.tolist):
        val = val.tolist()
    if isinstance(val, (list, tuple)):
        if len(val) == 0:
            return {"ok": True, "matrix": []}
        if any(isinstance(item, (list, tuple)) for item in val):
            rows = []
            for item in val:
                if isinstance(item, (list, tuple)):
                    rows.append([_to_scalar(c) for c in item])
                else:
                    rows.append([_to_scalar(item)])
            return {"ok": True, "matrix": rows}
        return {"ok": True, "matrix": [[_to_scalar(item)] for item in val]}
    return {"ok": True, "value": _to_scalar(val)}

def _run_cell(payload):
    code = payload.get("code", "")
    args = payload.get("args") or []
    xl_data = payload.get("xl") or {}
    xl_lower = {str(k).lower(): v for k, v in xl_data.items()}

    def xl(ref):
        key = str(ref).strip()
        if key in xl_data:
            return xl_data[key]
        low = key.lower()
        if low in xl_lower:
            return xl_lower[low]
        raise KeyError(f"xl reference not found: {ref}")

    ns = {"__builtins__": __builtins__, "args": args, "xl": xl}
    if payload.get("structured"):
        ns["input"] = payload.get("input")
    for idx, val in enumerate(args):
        ns[f"arg{idx + 1}"] = val

    out_buf = io.StringIO()
    call_dir = tempfile.mkdtemp(prefix="cell-", dir=_BASE_CWD)
    try:
        os.chdir(call_dir)
        with contextlib.redirect_stdout(out_buf):
            try:
                expr_code = compile(code, "<edzet>", "eval")
                res = eval(expr_code, ns, ns)
            except SyntaxError:
                tree = ast.parse(code, "<edzet>", "exec")
                if tree.body and isinstance(tree.body[-1], ast.Expr):
                    last_expr = ast.Expression(body=tree.body[-1].value)
                    tree.body = tree.body[:-1]
                    if tree.body:
                        exec(compile(tree, "<edzet>", "exec"), ns, ns)
                    res = eval(compile(last_expr, "<edzet>", "eval"), ns, ns)
                else:
                    exec(compile(tree, "<edzet>", "exec"), ns, ns)
                    res = ns.get("result", None)
        if payload.get("structured") and isinstance(res, (dict, list, tuple)):
            resp = {"ok": True, "value": res}
        else:
            resp = _normalize_output(res)
        resp["stdout"] = out_buf.getvalue()
        return resp
    except Exception as exc:
        return {"ok": False, "error": f"{type(exc).__name__}: {exc}", "stdout": out_buf.getvalue()}
    finally:
        sys.stdout = _BASE_STDOUT
        sys.stderr = _BASE_STDERR
        sys.path[:] = _BASE_SYS_PATH
        sys.argv[:] = _BASE_SYS_ARGV
        os.environ.clear()
        os.environ.update(_BASE_ENV)
        try:
            os.chdir(_BASE_CWD)
        except Exception:
            pass
        shutil.rmtree(call_dir, ignore_errors=True)

def _main():
    _write_frame({"ready": True, "pid": os.getpid(), "protocol": 1})
    while True:
        hdr = _read_exact(8)
        if hdr is None:
            break
        if hdr[:4] != _MAGIC:
            break
        length = struct.unpack(">I", hdr[4:8])[0]
        raw = _read_exact(length)
        if raw is None:
            break
        try:
            payload = json.loads(raw.decode("utf-8")) if raw.strip() else {}
        except Exception as exc:
            if not _write_frame({"ok": False, "error": f"invalid request JSON: {exc}", "stdout": ""}):
                break
            continue
        resp = _run_cell(payload)
        try:
            if not _write_frame(resp):
                break
        except Exception as exc:
            if not _write_frame({"ok": False, "error": f"{type(exc).__name__}: {exc}", "stdout": ""}):
                break

if __name__ == "__main__":
    _main()
`

// rWorkerScript runs a warm length-prefixed stdio loop inside Edzet's isolated
// Rscript --vanilla process using the cross-platform EDZA text-safe frame format.
// All worker helpers live inside a private local() scope so .GlobalEnv starts
// empty and is wiped clean after every cell invocation.
const rWorkerScript = `
local({
  edzet_has_jsonlite <- requireNamespace("jsonlite", quietly = TRUE)

  edzet_from_json <- function(txt) {
    if (edzet_has_jsonlite) {
      return(jsonlite::fromJSON(txt, simplifyVector = FALSE))
    }
    chars <- strsplit(txt, "", fixed = TRUE)[[1]]
    n <- length(chars)
    pos <- 1L
    skip_ws <- function() {
      while (pos <= n && chars[pos] %in% c(" ", "\t", "\r", "\n")) pos <<- pos + 1L
    }
    parse_str <- function() {
      pos <<- pos + 1L
      out <- character()
      while (pos <= n) {
        ch <- chars[pos]
        pos <<- pos + 1L
        if (ch == '"') return(paste0(out, collapse = ""))
        if (ch == "\\") {
          esc <- chars[pos]; pos <<- pos + 1L
          if (esc == "n") out <- c(out, "\n")
          else if (esc == "r") out <- c(out, "\r")
          else if (esc == "t") out <- c(out, "\t")
          else if (esc == "u") {
            hex <- paste0(chars[pos:(pos + 3L)], collapse = "")
            pos <<- pos + 4L
            out <- c(out, intToUtf8(strtoi(hex, 16L)))
          } else {
            out <- c(out, esc)
          }
        } else {
          out <- c(out, ch)
        }
      }
      stop("unterminated JSON string")
    }
    parse_val <- function() {
      skip_ws()
      if (pos > n) stop("unexpected end of JSON")
      ch <- chars[pos]
      if (ch == '"') return(parse_str())
      if (ch == "{") {
        pos <<- pos + 1L
        obj <- structure(list(), names = character())
        skip_ws()
        if (pos <= n && chars[pos] == "}") { pos <<- pos + 1L; return(obj) }
        repeat {
          skip_ws()
          k <- parse_str()
          skip_ws()
          if (chars[pos] != ":") stop("expected :")
          pos <<- pos + 1L
          obj[k] <- list(parse_val())
          skip_ws()
          if (pos <= n && chars[pos] == ",") { pos <<- pos + 1L; next }
          if (pos <= n && chars[pos] == "}") { pos <<- pos + 1L; break }
          stop("expected , or }")
        }
        return(obj)
      }
      if (ch == "[") {
        pos <<- pos + 1L
        arr <- list()
        skip_ws()
        if (pos <= n && chars[pos] == "]") { pos <<- pos + 1L; return(arr) }
        repeat {
          arr[length(arr) + 1L] <- list(parse_val())
          skip_ws()
          if (pos <= n && chars[pos] == ",") { pos <<- pos + 1L; next }
          if (pos <= n && chars[pos] == "]") { pos <<- pos + 1L; break }
          stop("expected , or ]")
        }
        return(arr)
      }
      start <- pos
      while (pos <= n && !(chars[pos] %in% c(" ", "\t", "\r", "\n", ",", "}", "]"))) pos <<- pos + 1L
      tok <- paste0(chars[start:(pos - 1L)], collapse = "")
      if (tok == "true") return(TRUE)
      if (tok == "false") return(FALSE)
      if (tok == "null") return(NULL)
      val <- suppressWarnings(as.numeric(tok))
      if (is.na(val)) stop(paste("invalid JSON token:", tok))
      val
    }
    parse_val()
  }

  edzet_escape_str <- function(s) {
    s <- gsub("\\\\", "\\\\\\\\", s)
    s <- gsub("\"", "\\\\\"", s)
    s <- gsub("\n", "\\\\n", s, fixed = TRUE)
    s <- gsub("\r", "\\\\r", s, fixed = TRUE)
    s <- gsub("\t", "\\\\t", s, fixed = TRUE)
    paste0("\"", s, "\"")
  }

  edzet_to_json <- function(x) {
    if (is.null(x)) return("null")
    if (is.logical(x) && length(x) == 1L) {
      if (is.na(x)) return("null")
      return(if (x) "true" else "false")
    }
    if (is.numeric(x) && length(x) == 1L) {
      if (is.na(x) || is.nan(x) || is.infinite(x)) return("\"#NUM!\"")
      return(format(x, digits = 15, trim = TRUE, scientific = FALSE))
    }
    if (is.character(x) && length(x) == 1L) {
      if (is.na(x)) return("null")
      return(edzet_escape_str(x))
    }
    if (is.list(x)) {
      nms <- names(x)
      if (!is.null(nms)) {
        parts <- vapply(seq_along(x), function(i) {
          paste0(edzet_escape_str(nms[[i]]), ":", edzet_to_json(x[[i]]))
        }, character(1))
        return(paste0("{", paste0(parts, collapse = ","), "}"))
      }
      parts <- vapply(x, edzet_to_json, character(1))
      return(paste0("[", paste0(parts, collapse = ","), "]"))
    }
    edzet_escape_str(as.character(x)[[1]])
  }

  edzet_simplify_arg <- function(x) {
    if (is.null(x)) return(NULL)
    if (!is.list(x)) return(x)
    if (length(x) == 0L) return(numeric(0))
    is_nested <- any(vapply(x, is.list, logical(1)))
    if (!is_nested) {
      if (all(vapply(x, function(el) is.numeric(el) && length(el) == 1L, logical(1)))) {
        return(unlist(x, use.names = FALSE))
      }
      if (all(vapply(x, function(el) is.character(el) && length(el) == 1L, logical(1)))) {
        return(unlist(x, use.names = FALSE))
      }
      if (all(vapply(x, function(el) is.logical(el) && length(el) == 1L, logical(1)))) {
        return(unlist(x, use.names = FALSE))
      }
      return(x)
    }
    lapply(x, edzet_simplify_arg)
  }

  edzet_scalar <- function(v) {
    if (is.null(v) || length(v) == 0L) return(NULL)
    if (is.factor(v)) v <- as.character(v)
    v1 <- v[[1]]
    if (is.na(v1)) return(NULL)
    if (is.numeric(v1) && (is.nan(v1) || is.infinite(v1))) return("#NUM!")
    v1
  }

  edzet_normalize_out <- function(val) {
    if (is.null(val)) return(list(ok = TRUE, value = NULL))
    if (is.data.frame(val)) {
      nr <- nrow(val); nc <- ncol(val)
      rows <- vector("list", nr)
      for (r in seq_len(nr)) {
        row <- vector("list", nc)
        for (c in seq_len(nc)) row[[c]] <- edzet_scalar(val[[c]][[r]])
        rows[[r]] <- row
      }
      return(list(ok = TRUE, matrix = rows))
    }
    if (is.matrix(val)) {
      nr <- nrow(val); nc <- ncol(val)
      rows <- vector("list", nr)
      for (r in seq_len(nr)) {
        row <- vector("list", nc)
        for (c in seq_len(nc)) row[[c]] <- edzet_scalar(val[r, c])
        rows[[r]] <- row
      }
      return(list(ok = TRUE, matrix = rows))
    }
    if (is.atomic(val)) {
      if (length(val) == 1L) return(list(ok = TRUE, value = edzet_scalar(val)))
      rows <- lapply(seq_along(val), function(i) list(edzet_scalar(val[[i]])))
      return(list(ok = TRUE, matrix = rows))
    }
    if (is.list(val)) {
      if (length(val) == 0L) return(list(ok = TRUE, matrix = list()))
      has_nested <- any(vapply(val, function(it) is.list(it) || (is.atomic(it) && length(it) > 1L), logical(1)))
      if (has_nested) {
        rows <- lapply(val, function(it) {
          if (is.list(it)) lapply(it, edzet_scalar)
          else if (is.atomic(it) && length(it) > 1L) lapply(seq_along(it), function(i) edzet_scalar(it[[i]]))
          else list(edzet_scalar(it))
        })
        return(list(ok = TRUE, matrix = rows))
      }
      rows <- lapply(val, function(it) list(edzet_scalar(it)))
      return(list(ok = TRUE, matrix = rows))
    }
    list(ok = TRUE, value = edzet_scalar(val))
  }

  base_wd <- getwd()
  max_output_bytes <- 4194304L
  stdin_con <- file("stdin", open = "r", encoding = "UTF-8")
  on.exit(try(close(stdin_con), silent = TRUE), add = TRUE)

  write_frame <- function(json_txt) {
    json_utf8 <- enc2utf8(json_txt)
    nbytes <- nchar(json_utf8, type = "bytes")
    if (nbytes > max_output_bytes) {
      cat(sprintf("EDZA%08x\n", nbytes), sep = "")
      flush(stdout())
      return(FALSE)
    }
    cat(sprintf("EDZA%08x\n%s\n", nbytes, json_utf8), sep = "")
    flush(stdout())
    TRUE
  }

  write_frame(edzet_to_json(list(ready = TRUE, pid = Sys.getpid(), protocol = 1L)))

  repeat {
    hdr <- readLines(stdin_con, n = 1L, warn = FALSE)
    if (length(hdr) == 0L) break
    if (!startsWith(hdr, "EDZA") || nchar(hdr, type = "bytes") < 12L) break
    expected_len <- suppressWarnings(strtoi(substr(hdr, 5L, 12L), base = 16L))
    if (is.na(expected_len) || expected_len < 0L) break

    payload_txt <- readLines(stdin_con, n = 1L, warn = FALSE)
    if (length(payload_txt) == 0L) break
    if (nchar(enc2utf8(payload_txt), type = "bytes") != expected_len) break

    call_dir <- tempfile(pattern = "cell-", tmpdir = base_wd)
    dir.create(call_dir, recursive = TRUE, showWarnings = FALSE)
    resp <- tryCatch({
      setwd(call_dir)
      payload <- if (nzchar(trimws(payload_txt))) edzet_from_json(payload_txt) else list()
      code <- if (!is.null(payload$code)) as.character(payload$code) else ""
      raw_args <- if (!is.null(payload$args)) payload$args else list()
      xl_raw <- if (!is.null(payload$xl)) payload$xl else list()

      env <- new.env(parent = globalenv())
      structured <- isTRUE(payload$structured)
      if (structured) env$input <- payload$input
      sargs <- if (structured) raw_args else lapply(raw_args, edzet_simplify_arg)
      env$args <- sargs
      for (i in seq_along(sargs)) {
        assign(paste0("arg", i), sargs[[i]], envir = env)
      }
      xl_names <- names(xl_raw)
      xl_lower <- if (!is.null(xl_names)) tolower(xl_names) else character(0)
      env$xl <- function(ref) {
        k <- trimws(as.character(ref)[[1]])
        if (!is.null(xl_raw[[k]])) return(edzet_simplify_arg(xl_raw[[k]]))
        idx <- match(tolower(k), xl_lower)
        if (!is.na(idx)) return(edzet_simplify_arg(xl_raw[[idx]]))
        stop(paste0("xl reference not found: ", k))
      }

      exprs <- parse(text = code)
      val <- NULL
      captured <- capture.output({
        for (i in seq_along(exprs)) {
          val <- eval(exprs[[i]], envir = env)
        }
      })
      if (is.null(val) && exists("result", envir = env, inherits = FALSE)) {
        val <- get("result", envir = env, inherits = FALSE)
      }
      out <- if (structured && is.list(val) && !is.data.frame(val)) {
        list(ok = TRUE, value = val)
      } else edzet_normalize_out(val)
      out$stdout <- paste(captured, collapse = "\n")
      out
    }, error = function(e) {
      list(ok = FALSE, error = conditionMessage(e), stdout = "")
    }, finally = {
      while (sink.number() > 0L) sink()
      while (sink.number(type = "message") > 0L) sink(type = "message")
      try(setwd(base_wd), silent = TRUE)
      try(unlink(call_dir, recursive = TRUE, force = TRUE), silent = TRUE)
      rm(list = ls(envir = globalenv(), all.names = TRUE), envir = globalenv())
    })

    out_json <- tryCatch(
      edzet_to_json(resp),
      error = function(e) edzet_to_json(list(ok = FALSE, error = conditionMessage(e), stdout = ""))
    )
    if (!write_frame(out_json)) break
  }
})
`
