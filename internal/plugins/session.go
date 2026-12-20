package plugins

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"sync"
	"time"

	"edzet/internal/model"
)

// sessionDrain is how long a revoked session may still save the plugin's own
// settings, so deactivate() can persist state after a disable or reload.
const sessionDrain = 5 * time.Second

// PluginSession is what a loaded plugin instance holds in place of an
// identity. Go derives the plugin id from the session alone and never from an
// argument the webview sends.
type PluginSession struct {
	Token       string
	PluginID    string
	Revision    int
	Permissions map[string]bool
	// VaultPath is the vault that was open when the session was issued.
	VaultPath string
	// Ctx ends the moment the session is revoked.
	Ctx       context.Context
	Cancel    context.CancelFunc
	CreatedAt time.Time

	revokedAt time.Time
	formats   []FileFormatSpec
	bindings  map[string]FileFormatSpec
}

// HasPermission reports whether the plugin's manifest declared a permission.
func (s *PluginSession) HasPermission(permission string) bool {
	return s != nil && s.Permissions[permission]
}

// SessionManager issues and revokes per-plugin session tokens.
type SessionManager struct {
	mu       sync.RWMutex
	byToken  map[string]*PluginSession
	byPlugin map[string][]*PluginSession
	// current returns the enabled registration of a plugin.
	current func(id string) (Plugin, bool)
	now     func() time.Time
	// Called synchronously under mu. Must not re-enter the registry or sessions.
	onRevoke func(pluginID string)
}

// NewSessionManager builds a manager that checks sessions against current,
// which returns a plugin only while it is enabled.
func NewSessionManager(current func(id string) (Plugin, bool)) *SessionManager {
	return &SessionManager{byToken: map[string]*PluginSession{}, byPlugin: map[string][]*PluginSession{},
		current: current, now: time.Now}
}

func sessionRefused(message string) error {
	return &model.Error{Code: model.ErrUnauthorized, Message: message}
}

// Issue creates a session for an enabled plugin with a 32-byte random token.
func (sm *SessionManager) Issue(plugin Plugin, vaultPath string) (*PluginSession, error) {
	if !ValidID(plugin.ID) || !plugin.Enabled || plugin.Error != "" {
		return nil, sessionRefused("plugin is not enabled")
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, &model.Error{Code: model.ErrUnavailable, Message: "plugin session could not be created"}
	}
	permissions := make(map[string]bool, len(plugin.Permissions))
	for _, permission := range plugin.Permissions {
		permissions[permission] = true
	}
	ctx, cancel := context.WithCancel(context.Background())
	session := &PluginSession{Token: hex.EncodeToString(raw), PluginID: plugin.ID, Revision: plugin.Revision,
		formats: cloneFileFormats(plugin.FileFormats), Permissions: permissions, VaultPath: vaultPath, Ctx: ctx, Cancel: cancel, CreatedAt: sm.now()}
	sm.mu.Lock()
	sm.sweep()
	sm.byToken[session.Token] = session
	sm.byPlugin[plugin.ID] = append(sm.byPlugin[plugin.ID], session)
	sm.mu.Unlock()
	return session, nil
}

// find looks a token up and compares it in constant time.
func (sm *SessionManager) find(token string) *PluginSession {
	if len(token) != 64 {
		return nil
	}
	sm.mu.RLock()
	session := sm.byToken[token]
	sm.mu.RUnlock()
	if session == nil || subtle.ConstantTimeCompare([]byte(session.Token), []byte(token)) != 1 {
		return nil
	}
	return session
}

// Resolve returns the live session for a token. It refuses a revoked session
// and one whose plugin was disabled, removed, paused or reloaded since.
func (sm *SessionManager) Resolve(token string) (*PluginSession, error) {
	session := sm.find(token)
	if session == nil {
		return nil, sessionRefused("plugin session is not valid")
	}
	sm.mu.RLock()
	revoked := !session.revokedAt.IsZero()
	sm.mu.RUnlock()
	if revoked {
		return nil, sessionRefused("plugin session was revoked")
	}
	plugin, ok := sm.current(session.PluginID)
	if !ok || plugin.Revision != session.Revision {
		sm.RevokeToken(token)
		return nil, sessionRefused("plugin session was revoked")
	}
	return session, nil
}

// ResolveDraining is Resolve, except that it also accepts a session revoked
// within the last few seconds. Only a plugin's own settings use it.
func (sm *SessionManager) ResolveDraining(token string) (*PluginSession, error) {
	session := sm.find(token)
	if session == nil {
		return nil, sessionRefused("plugin session is not valid")
	}
	sm.mu.RLock()
	revokedAt := session.revokedAt
	sm.mu.RUnlock()
	if revokedAt.IsZero() {
		if plugin, ok := sm.current(session.PluginID); !ok || plugin.Revision != session.Revision {
			sm.RevokeToken(token)
			sm.mu.RLock()
			revokedAt = session.revokedAt
			sm.mu.RUnlock()
		}
	}
	if !revokedAt.IsZero() && sm.now().Sub(revokedAt) > sessionDrain {
		return nil, sessionRefused("plugin session was revoked")
	}
	return session, nil
}

// RequirePermission resolves a token and checks one manifest permission.
func (sm *SessionManager) RequirePermission(token, permission string) (*PluginSession, error) {
	session, err := sm.Resolve(token)
	if err != nil {
		return nil, err
	}
	if !session.HasPermission(permission) {
		return nil, sessionRefused("plugin " + session.PluginID + " needs the \"" + permission + "\" permission")
	}
	return session, nil
}

// RequireRuntime permits inventory access without granting execution in other languages.
func (sm *SessionManager) RequireRuntime(token string) (*PluginSession, error) {
	session, err := sm.Resolve(token)
	if err != nil {
		return nil, err
	}
	if !session.HasPermission("runtime:go") && !session.HasPermission("runtime:python") && !session.HasPermission("runtime:r") {
		return nil, sessionRefused("plugin needs a runtime permission")
	}
	return session, nil
}

// revoke marks a session revoked. The caller holds sm.mu.
func (sm *SessionManager) revoke(session *PluginSession) {
	if session.revokedAt.IsZero() {
		session.bindings = nil
		session.revokedAt = sm.now()
		session.Cancel()
		if sm.onRevoke != nil {
			sm.onRevoke(session.PluginID)
		}
	}
}

// A completed headless invocation has no settings drain or database handles.
// Forget it without closing another (desktop) instance's databases.
func (sm *SessionManager) finishTool(s *PluginSession) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	s.Cancel()
	sm.forget(s)
}

func (sm *SessionManager) forget(session *PluginSession) {
	delete(sm.byToken, session.Token)
	rest := sm.byPlugin[session.PluginID][:0]
	for _, other := range sm.byPlugin[session.PluginID] {
		if other != session {
			rest = append(rest, other)
		}
	}
	if len(rest) == 0 {
		delete(sm.byPlugin, session.PluginID)
	} else {
		sm.byPlugin[session.PluginID] = rest
	}
}

// sweep forgets sessions whose drain time has passed. The caller holds sm.mu.
func (sm *SessionManager) sweep() {
	now := sm.now()
	for _, session := range sm.byToken {
		if session.revokedAt.IsZero() || now.Sub(session.revokedAt) <= sessionDrain {
			continue
		}
		sm.forget(session)
	}
}

func (sm *SessionManager) RevokeToken(token string) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	if session := sm.byToken[token]; session != nil {
		sm.revoke(session)
	}
}

// RevokePlugin ends every session of one plugin.
func (sm *SessionManager) RevokePlugin(pluginID string) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	for _, session := range sm.byPlugin[pluginID] {
		sm.revoke(session)
	}
}

func (sm *SessionManager) RevokeAll() {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	for _, session := range sm.byToken {
		sm.revoke(session)
	}
}
