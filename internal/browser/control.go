package browser

import "sync"

// RefInvalidator is invoked whenever a tab's epoch advances (navigation,
// reload, viewport resize, or teardown) so snapshot element refs are
// invalidated.
type RefInvalidator func(tabID string, epoch uint64, reason string)

// SessionControl tracks monotonic per-tab snapshot ref epochs and enforces the
// global AI browser access setting.
type SessionControl struct {
	mu           sync.Mutex
	epochs       map[string]uint64
	aiAllowed    func() bool
	onInvalidate RefInvalidator
}

// NewSessionControl creates a SessionControl epoch tracker. If aiAllowed is
// nil, global AI access defaults to enabled.
func NewSessionControl(aiAllowed func() bool, onInvalidate RefInvalidator) *SessionControl {
	return &SessionControl{
		epochs:       make(map[string]uint64),
		aiAllowed:    aiAllowed,
		onInvalidate: onInvalidate,
	}
}

// SetAIAccessChecker configures the callback that checks global AI access.
func (c *SessionControl) SetAIAccessChecker(fn func() bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.aiAllowed = fn
}

// SetRefInvalidator installs or replaces the ref invalidation callback hook.
func (c *SessionControl) SetRefInvalidator(fn RefInvalidator) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onInvalidate = fn
}

// RegisterTab initializes epoch tracking for tabID starting at epoch 1.
func (c *SessionControl) RegisterTab(tabID string) uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if existing, ok := c.epochs[tabID]; ok {
		return existing
	}
	c.epochs[tabID] = 1
	return 1
}

// RemoveTab deletes tracking state for tabID and triggers ref invalidation.
func (c *SessionControl) RemoveTab(tabID string) {
	c.mu.Lock()
	cur, ok := c.epochs[tabID]
	var nextEpoch uint64
	if ok {
		nextEpoch = cur + 1
		delete(c.epochs, tabID)
	}
	cb := c.onInvalidate
	c.mu.Unlock()

	if ok && cb != nil {
		cb(tabID, nextEpoch, "tab_closed")
	}
}

// CurrentEpoch returns the current monotonic epoch for tabID (0 if unknown).
func (c *SessionControl) CurrentEpoch(tabID string) uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.epochs[tabID]
}

// Epoch returns the current monotonic epoch for tabID.
func (c *SessionControl) Epoch(tabID string) uint64 {
	return c.CurrentEpoch(tabID)
}

// NextEpoch increments the monotonic epoch for tabID and invokes the ref
// invalidation hook.
func (c *SessionControl) NextEpoch(tabID, reason string) uint64 {
	c.mu.Lock()
	cur := c.ensureTabLocked(tabID)
	next := cur + 1
	c.epochs[tabID] = next
	cb := c.onInvalidate
	c.mu.Unlock()

	if cb != nil {
		cb(tabID, next, reason)
	}
	return next
}

// BumpEpoch increments the monotonic epoch for tabID and invokes the ref
// invalidation hook.
func (c *SessionControl) BumpEpoch(tabID, reason string) uint64 {
	return c.NextEpoch(tabID, reason)
}

// InvalidateRefs advances tabID's epoch and notifies any registered ref
// invalidator so stale snapshot refs are rejected.
func (c *SessionControl) InvalidateRefs(tabID, reason string) uint64 {
	return c.NextEpoch(tabID, reason)
}

// EnsureAIAccess verifies that global AI browser access is enabled.
func (c *SessionControl) EnsureAIAccess() error {
	if !c.isAIAllowed() {
		return NewError(ErrAIDisabled, "AI browser access is disabled in settings")
	}
	return nil
}

// EnsureAgentRead verifies that global AI browser access is enabled.
func (c *SessionControl) EnsureAgentRead() error {
	return c.EnsureAIAccess()
}

func (c *SessionControl) isAIAllowed() bool {
	c.mu.Lock()
	fn := c.aiAllowed
	c.mu.Unlock()
	if fn == nil {
		return true
	}
	return fn()
}

func (c *SessionControl) ensureTabLocked(tabID string) uint64 {
	epoch, ok := c.epochs[tabID]
	if !ok {
		epoch = 1
		c.epochs[tabID] = epoch
	}
	return epoch
}
