package browser

import (
	"fmt"
	"strings"
	"sync"

	"edzet/internal/model"
)

// ControlState describes the current turn-taking ownership and monotonic
// snapshot epoch for a browser tab.
type ControlState struct {
	Controller ControllerKind `json:"controller"`
	AgentID    string         `json:"agentId,omitempty"`
	Epoch      uint64         `json:"epoch"`
}

// RefInvalidator is invoked whenever a tab's epoch advances (control handoff,
// navigation, reload, or teardown) so snapshot element refs are invalidated.
type RefInvalidator func(tabID string, epoch uint64, reason string)

// SessionControl coordinates human vs. agent turn-taking per tab and tracks
// monotonic epochs for safe snapshot ref invalidation.
type SessionControl struct {
	mu           sync.Mutex
	tabs         map[string]*ControlState
	aiAllowed    func() bool
	onInvalidate RefInvalidator
}

// NewSessionControl creates a SessionControl coordinator. If aiAllowed is nil,
// global AI access defaults to enabled.
func NewSessionControl(aiAllowed func() bool, onInvalidate RefInvalidator) *SessionControl {
	return &SessionControl{
		tabs:         make(map[string]*ControlState),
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

// RegisterTab initializes tracking for tabID with epoch 1 and controller none.
func (c *SessionControl) RegisterTab(tabID string) ControlState {
	c.mu.Lock()
	defer c.mu.Unlock()
	if existing, ok := c.tabs[tabID]; ok {
		return *existing
	}
	st := &ControlState{
		Controller: ControllerNone,
		Epoch:      1,
	}
	c.tabs[tabID] = st
	return *st
}

// RemoveTab deletes tracking state for tabID and triggers ref invalidation.
func (c *SessionControl) RemoveTab(tabID string) {
	c.mu.Lock()
	st, ok := c.tabs[tabID]
	var nextEpoch uint64
	if ok {
		st.Epoch++
		nextEpoch = st.Epoch
		delete(c.tabs, tabID)
	}
	cb := c.onInvalidate
	c.mu.Unlock()

	if ok && cb != nil {
		cb(tabID, nextEpoch, "tab_closed")
	}
}

// State returns the current ControlState for tabID.
func (c *SessionControl) State(tabID string) ControlState {
	c.mu.Lock()
	defer c.mu.Unlock()
	if st, ok := c.tabs[tabID]; ok {
		return *st
	}
	return ControlState{Controller: ControllerNone, Epoch: 0}
}

// Epoch returns the current monotonic epoch for tabID.
func (c *SessionControl) Epoch(tabID string) uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if st, ok := c.tabs[tabID]; ok {
		return st.Epoch
	}
	return 0
}

// BumpEpoch increments the monotonic epoch for tabID and invokes the ref
// invalidation hook.
func (c *SessionControl) BumpEpoch(tabID, reason string) uint64 {
	c.mu.Lock()
	st := c.ensureTabLocked(tabID)
	st.Epoch++
	epoch := st.Epoch
	cb := c.onInvalidate
	c.mu.Unlock()

	if cb != nil {
		cb(tabID, epoch, reason)
	}
	return epoch
}

// TakeControl transfers ownership of tabID to the human user, clears any agent
// claim, bumps the epoch, and invalidates existing snapshot refs.
func (c *SessionControl) TakeControl(tabID string) (ControlState, error) {
	if strings.TrimSpace(tabID) == "" {
		return ControlState{}, NewError(model.ErrValidation, "tabId is required")
	}
	c.mu.Lock()
	st := c.ensureTabLocked(tabID)
	st.Controller = ControllerHuman
	st.AgentID = ""
	st.Epoch++
	snapshot := *st
	cb := c.onInvalidate
	c.mu.Unlock()

	if cb != nil {
		cb(tabID, snapshot.Epoch, "take_control")
	}
	return snapshot, nil
}

// HandBack releases human (or agent) control of tabID back to ControllerNone,
// bumps the epoch, and invalidates existing snapshot refs so the next snapshot
// reflects any changes made by the human.
func (c *SessionControl) HandBack(tabID string) (ControlState, error) {
	if strings.TrimSpace(tabID) == "" {
		return ControlState{}, NewError(model.ErrValidation, "tabId is required")
	}
	c.mu.Lock()
	st := c.ensureTabLocked(tabID)
	st.Controller = ControllerNone
	st.AgentID = ""
	st.Epoch++
	snapshot := *st
	cb := c.onInvalidate
	c.mu.Unlock()

	if cb != nil {
		cb(tabID, snapshot.Epoch, "hand_back")
	}
	return snapshot, nil
}

// ClaimAgent assigns tabID to agentID when global AI access is enabled and no
// human (or different agent) currently controls the tab.
func (c *SessionControl) ClaimAgent(tabID, agentID string) (ControlState, error) {
	if strings.TrimSpace(tabID) == "" {
		return ControlState{}, NewError(model.ErrValidation, "tabId is required")
	}
	if !c.isAIAllowed() {
		return ControlState{}, NewError(ErrAIDisabled, "AI browser access is disabled in settings")
	}

	c.mu.Lock()
	st := c.ensureTabLocked(tabID)
	switch st.Controller {
	case ControllerHuman:
		c.mu.Unlock()
		return ControlState{}, NewError(ErrHumanControl, "a human currently has control of this tab")
	case ControllerAgent:
		if agentID != "" && st.AgentID != "" && st.AgentID != agentID {
			other := st.AgentID
			c.mu.Unlock()
			return ControlState{}, NewError(model.ErrBusy, fmt.Sprintf("tab is currently controlled by agent %q", other))
		}
		if st.AgentID == "" && agentID != "" {
			st.AgentID = agentID
		}
		snapshot := *st
		c.mu.Unlock()
		return snapshot, nil
	default:
		st.Controller = ControllerAgent
		st.AgentID = agentID
		snapshot := *st
		c.mu.Unlock()
		return snapshot, nil
	}
}

// EnsureAgentWrite enforces turn-taking before an agent performs any mutating
// browser operation on tabID. It returns:
//   - ErrAIDisabled when global AI access is turned off
//   - ErrHumanControl when a human owns tabID
//   - model.ErrBusy when a different agent owns tabID
func (c *SessionControl) EnsureAgentWrite(tabID, agentID string) error {
	_, _, err := c.EnsureAgentWriteClaim(tabID, agentID)
	return err
}

// EnsureAgentWriteClaim enforces turn-taking like EnsureAgentWrite and also
// reports whether the tab newly transitioned to ControllerAgent so callers can
// emit a control_changed event without bumping the snapshot epoch.
func (c *SessionControl) EnsureAgentWriteClaim(tabID, agentID string) (ControlState, bool, error) {
	if strings.TrimSpace(tabID) == "" {
		return ControlState{}, false, NewError(model.ErrValidation, "tabId is required")
	}
	if !c.isAIAllowed() {
		return ControlState{}, false, NewError(ErrAIDisabled, "AI browser access is disabled in settings")
	}

	c.mu.Lock()
	st := c.ensureTabLocked(tabID)
	switch st.Controller {
	case ControllerHuman:
		c.mu.Unlock()
		return ControlState{}, false, NewError(ErrHumanControl, "a human currently has control of this tab; hand back control before agent actions")
	case ControllerAgent:
		if agentID != "" && st.AgentID != "" && st.AgentID != agentID {
			other := st.AgentID
			c.mu.Unlock()
			return ControlState{}, false, NewError(model.ErrBusy, fmt.Sprintf("tab is currently controlled by agent %q", other))
		}
		claimed := false
		if st.AgentID == "" && agentID != "" {
			st.AgentID = agentID
			claimed = true
		}
		snapshot := *st
		c.mu.Unlock()
		return snapshot, claimed, nil
	default:
		st.Controller = ControllerAgent
		st.AgentID = agentID
		snapshot := *st
		c.mu.Unlock()
		return snapshot, true, nil
	}
}

// EnsureAgentRead verifies that global AI browser access is enabled before an
// agent observes tab state or takes a read-only snapshot.
func (c *SessionControl) EnsureAgentRead() error {
	if !c.isAIAllowed() {
		return NewError(ErrAIDisabled, "AI browser access is disabled in settings")
	}
	return nil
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

func (c *SessionControl) ensureTabLocked(tabID string) *ControlState {
	st, ok := c.tabs[tabID]
	if !ok {
		st = &ControlState{
			Controller: ControllerNone,
			Epoch:      1,
		}
		c.tabs[tabID] = st
	}
	return st
}
