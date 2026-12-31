package plugins

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"edzet/internal/model"
)

// A plugin with the ai:provider permission registers AI providers in the
// webview. The webview syncs them to the Manager, and the AI runner calls them
// through CallProvider: each call is sent to the webview as an event and
// answered through ProviderStream, ProviderCallTool and ResolveProviderCall,
// keyed by a random call id that only Edzet's own runtime sees.

const (
	// ProviderCall is the desktop event that asks the webview to run one
	// operation of a plugin provider.
	ProviderCall = "plugins:provider_call"
	// ProviderCancel is the desktop event that aborts a provider call.
	ProviderCancel = "plugins:provider_cancel"

	// PermissionAIProvider lets a plugin act as an AI provider.
	PermissionAIProvider = "ai:provider"

	providerCallTimeout   = 15 * time.Second
	maxProvidersPerPlugin = 4
	maxProviders          = 32
	maxProviderIconBytes  = 16 << 10
	maxProviderMeta       = 1 << 20
	maxProviderImage      = 48 << 20 // bounded variants plus the first image for legacy clients
	maxProviderDelta      = 1 << 20
	maxProviderArgs       = 4 << 20
	maxProviderFailure    = 2000
)

var (
	providerIDPattern    = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	providerModelPattern = regexp.MustCompile(`^[A-Za-z0-9._:/@+][A-Za-z0-9._:/@+-]{0,199}$`)
	providerTabPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,63}$`)
)

// reservedProviderIDs maps a provider id to the one built-in plugin that may
// use it unprefixed, so saved model choices and usage rows stay valid.
var reservedProviderIDs = map[string]string{"openrouter": "openrouter"}

// builtinHarnessIDs are the CLI providers no plugin can register.
var builtinHarnessIDs = map[string]bool{"codex": true, "claude": true, "antigravity": true, "agy": true, "grok": true}

// Provider is one AI provider an enabled plugin registers.
type Provider struct {
	PluginID string `json:"pluginId"`
	ID       string `json:"id"`
	// HarnessID is set by the Manager: the provider id for a reserved built-in
	// provider, otherwise "p.<plugin>.<provider>".
	HarnessID    string `json:"harnessId"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	Icon         string `json:"icon"`
	IconSVG      string `json:"iconSvg"`
	SettingsTab  string `json:"settingsTab"`
	DefaultModel string `json:"defaultModel"`
	Monochrome   bool   `json:"monochrome"`
	// Image reports that the provider has generateImage.
	Image bool `json:"image"`
	// Quota reports that the provider has quota.
	Quota bool `json:"quota"`
}

// ProviderCallEvent asks the webview to run Op of a provider and answer with
// CallID. Op is status, models, quota, run or image.
type ProviderCallEvent struct {
	CallID     string `json:"callId"`
	PluginID   string `json:"pluginId"`
	ProviderID string `json:"providerId"`
	Op         string `json:"op"`
	Request    any    `json:"request,omitempty"`
}

// ProviderCancelEvent aborts the webview's side of a call.
type ProviderCancelEvent struct {
	CallID string `json:"callId"`
}

// ProviderToolResult is what ProviderCallTool returns to the webview.
type ProviderToolResult struct {
	OK     bool     `json:"ok"`
	Text   string   `json:"text"`
	Images []string `json:"images,omitempty"`
}

// ProviderSink receives what a running call streams. Nil functions ignore it.
type ProviderSink struct {
	Text      func(string)
	Thinking  func(string)
	Heartbeat func()
	CallTool  func(ctx context.Context, name string, args json.RawMessage) (ok bool, text string, images []string)
}

type providerAnswer struct {
	result json.RawMessage
	err    error
	// dropped marks a call Edzet ended while the webview was still running it.
	dropped bool
}

type providerCall struct {
	pluginID, providerID, op string
	sink                     ProviderSink
	ctx                      context.Context
	answer                   chan providerAnswer
	// stream keeps deltas in order and one at a time.
	stream sync.Mutex
}

type providerState struct {
	mu       sync.Mutex
	list     []Provider
	calls    map[string]*providerCall
	dispatch func(ProviderCallEvent)
	cancel   func(ProviderCancelEvent)
	changed  func([]Provider)
	timeout  time.Duration
	// generation increases whenever providers are dropped, so a sync that
	// raced a disable validates again.
	generation int
	// publish orders OnProvidersChanged calls.
	publish sync.Mutex
}

// SetProviderDispatcher connects provider calls to the webview. Without one,
// as in the stdio server, plugin providers cannot be called.
func (m *Manager) SetProviderDispatcher(call func(ProviderCallEvent), cancel func(ProviderCancelEvent)) {
	m.providers.mu.Lock()
	defer m.providers.mu.Unlock()
	m.providers.dispatch, m.providers.cancel = call, cancel
}

// OnProvidersChanged sets the listener told about every catalog change. It can
// run while the registry is locked, so it must not call back into the Manager.
func (m *Manager) OnProvidersChanged(fn func([]Provider)) {
	m.providers.mu.Lock()
	defer m.providers.mu.Unlock()
	m.providers.changed = fn
}

func (m *Manager) publishProviders() {
	m.providers.publish.Lock()
	defer m.providers.publish.Unlock()
	m.providers.mu.Lock()
	changed, list := m.providers.changed, slices.Clone(m.providers.list)
	m.providers.mu.Unlock()
	if changed != nil {
		changed(list)
	}
}

// SyncProviders replaces the catalog with the providers the webview has
// registered. Providers of plugins that are off are dropped silently. A
// provider that breaks the rules is rejected and named in the error, and the
// others still register.
func (m *Manager) SyncProviders(list []Provider) error {
	if len(list) > maxProviders {
		return invalid("plugins can register at most %d AI providers", maxProviders)
	}
	for {
		m.providers.mu.Lock()
		generation := m.providers.generation
		m.providers.mu.Unlock()
		catalog, rejected := m.validateProviders(list)
		m.providers.mu.Lock()
		if generation != m.providers.generation {
			m.providers.mu.Unlock()
			continue
		}
		m.providers.list = catalog
		// A registration that is gone takes its running calls with it.
		for _, call := range m.providers.calls {
			if !slices.ContainsFunc(catalog, func(p Provider) bool { return p.PluginID == call.pluginID && p.ID == call.providerID }) {
				failProviderCall(call, m.providerName(call.pluginID, call.providerID))
			}
		}
		m.providers.mu.Unlock()
		m.publishProviders()
		return rejected
	}
}

func (m *Manager) validateProviders(list []Provider) ([]Provider, error) {
	var errs []error
	count := map[string]int{}
	for _, p := range list {
		count[p.PluginID]++
	}
	catalog := []Provider{}
	for _, p := range list {
		if !ValidID(p.PluginID) || !providerIDPattern.MatchString(p.ID) {
			errs = append(errs, invalid("a plugin AI provider needs a plugin id and a short lowercase id"))
			continue
		}
		plugin, enabled := m.enabled(p.PluginID)
		if !enabled {
			continue
		}
		if full, err := m.Get(p.PluginID); err != nil || !HasPermission(full.Permissions, PermissionAIProvider) {
			errs = append(errs, invalid("plugin %s needs the %s permission to register an AI provider", p.PluginID, PermissionAIProvider))
			continue
		}
		if count[p.PluginID] > maxProvidersPerPlugin {
			errs = append(errs, invalid("plugin %s can register at most %d AI providers", p.PluginID, maxProvidersPerPlugin))
			continue
		}
		owner, reserved := reservedProviderIDs[p.ID]
		if builtinHarnessIDs[p.ID] || (reserved && (owner != p.PluginID || plugin.Source != SourceBundled)) {
			errs = append(errs, invalid("AI provider id %q is reserved", p.ID))
			continue
		}
		p.HarnessID = "p." + p.PluginID + "." + p.ID
		if reserved {
			p.HarnessID = p.ID
		}
		p.Name, p.Description = strings.TrimSpace(p.Name), strings.TrimSpace(p.Description)
		if p.Name == "" || !plainText(p.Name, 40) || (p.Description != "" && !plainText(p.Description, 200)) {
			errs = append(errs, invalid("AI provider %s needs a name of up to 40 characters and a description of up to 200", p.ID))
			continue
		}
		if !providerModelPattern.MatchString(p.DefaultModel) {
			errs = append(errs, invalid("AI provider %s needs a valid default model", p.ID))
			continue
		}
		if slices.ContainsFunc(catalog, func(other Provider) bool { return other.HarnessID == p.HarnessID }) {
			errs = append(errs, invalid("AI provider %s is registered twice", p.ID))
			continue
		}
		if !iconPattern.MatchString(p.Icon) {
			p.Icon = ""
		}
		if !providerTabPattern.MatchString(p.SettingsTab) {
			p.SettingsTab = ""
		}
		if !safeProviderSVG(p.IconSVG) {
			p.IconSVG = ""
		}
		catalog = append(catalog, p)
	}
	return catalog, errors.Join(errs...)
}

var providerSVGElements = map[string]bool{
	"svg": true, "g": true, "path": true, "circle": true, "ellipse": true, "rect": true, "line": true,
	"polyline": true, "polygon": true, "defs": true, "lineargradient": true, "radialgradient": true,
	"stop": true, "clippath": true, "mask": true, "title": true, "desc": true,
}

// safeProviderSVG accepts only a small drawing: no scripts, event handlers,
// links, styles that load anything or foreign content. The webview sanitizes
// it again before showing it.
func safeProviderSVG(source string) bool {
	if source == "" || len(source) > maxProviderIconBytes {
		return false
	}
	decoder := xml.NewDecoder(strings.NewReader(source))
	root := false
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return root
		}
		if err != nil {
			return false
		}
		switch element := token.(type) {
		case xml.Directive:
			return false
		case xml.ProcInst:
			if element.Target != "xml" {
				return false
			}
		case xml.StartElement:
			name := strings.ToLower(element.Name.Local)
			if !providerSVGElements[name] || (!root && name != "svg") {
				return false
			}
			root = true
			for _, attr := range element.Attr {
				key, value := strings.ToLower(attr.Name.Local), strings.ToLower(attr.Value)
				// url(#id) points inside the drawing; anything else could load.
				local := strings.ReplaceAll(value, "url(#", "")
				if strings.HasPrefix(key, "on") || key == "href" || key == "src" || strings.Contains(local, "url(") ||
					strings.Contains(value, "javascript:") || strings.Contains(value, "@import") || (key == "style" && strings.Contains(value, `\`)) {
					return false
				}
			}
		}
	}
}

// Providers returns the providers of plugins that are enabled right now.
func (m *Manager) Providers() []Provider {
	m.providers.mu.Lock()
	catalog := slices.Clone(m.providers.list)
	m.providers.mu.Unlock()
	result := []Provider{}
	if len(catalog) == 0 {
		return result
	}
	enabled := m.enabledIDs()
	for _, p := range catalog {
		if enabled[p.PluginID] {
			result = append(result, p)
		}
	}
	return result
}

// providerName is called with providers.mu held.
func (m *Manager) providerName(pluginID, providerID string) string {
	for _, p := range m.providers.list {
		if p.PluginID == pluginID && p.ID == providerID {
			return p.Name
		}
	}
	for _, p := range m.providers.list {
		if p.PluginID == pluginID {
			return p.Name
		}
	}
	return providerID
}

func failProviderCall(call *providerCall, name string) {
	select {
	case call.answer <- providerAnswer{err: failure(model.ErrUnavailable, name+" was turned off"), dropped: true}:
	default:
	}
}

// dropProviders unregisters the matching providers and fails their calls. It
// takes no registry lock, so notify can call it while holding one.
func (m *Manager) dropProviders(match func(pluginID string) bool) {
	m.providers.mu.Lock()
	m.providers.generation++
	for _, call := range m.providers.calls {
		if match(call.pluginID) {
			failProviderCall(call, m.providerName(call.pluginID, call.providerID))
		}
	}
	before := len(m.providers.list)
	m.providers.list = slices.DeleteFunc(slices.Clone(m.providers.list), func(p Provider) bool { return match(p.PluginID) })
	removed := before != len(m.providers.list)
	m.providers.mu.Unlock()
	if removed {
		m.publishProviders()
	}
}

// providersChanged follows a registry change reported through notify.
func (m *Manager) providersChanged(operation, id string) {
	switch operation {
	case "disable", "remove", "update", "reload", "pending_review":
		m.dropProviders(func(pluginID string) bool { return id == "" || pluginID == id })
	case "safe_mode", "vault", "vault_override":
		// These can run under the registry lock, so look up what is still on
		// from another goroutine.
		go m.pruneProviders()
	}
}

func (m *Manager) pruneProviders() {
	m.providers.mu.Lock()
	empty := len(m.providers.list) == 0
	m.providers.mu.Unlock()
	if empty {
		return
	}
	enabled := m.enabledIDs()
	m.dropProviders(func(pluginID string) bool { return !enabled[pluginID] })
}

// CallProvider runs one provider operation in the webview and returns its JSON
// result. status, models and quota must answer within 15 seconds. run and
// image have no deadline here: the AI runner owns silence and cancels ctx.
func (m *Manager) CallProvider(ctx context.Context, pluginID, providerID, op string, payload any, sink ProviderSink) (json.RawMessage, error) {
	switch op {
	case "status", "models", "quota", "run", "image":
	default:
		return nil, invalid("unknown AI provider operation")
	}
	_, enabled := m.enabled(pluginID)
	token := make([]byte, 16)
	if _, err := rand.Read(token); err != nil {
		return nil, failure(model.ErrUnavailable, "AI provider could not be called")
	}
	id := hex.EncodeToString(token)
	callCtx, finish := context.WithCancel(ctx)
	defer finish()
	call := &providerCall{pluginID: pluginID, providerID: providerID, op: op, sink: sink, ctx: callCtx, answer: make(chan providerAnswer, 1)}

	m.providers.mu.Lock()
	registered := slices.ContainsFunc(m.providers.list, func(p Provider) bool { return p.PluginID == pluginID && p.ID == providerID })
	dispatch, cancel, timeout := m.providers.dispatch, m.providers.cancel, m.providers.timeout
	if enabled && registered && dispatch != nil {
		if m.providers.calls == nil {
			m.providers.calls = map[string]*providerCall{}
		}
		m.providers.calls[id] = call
	}
	m.providers.mu.Unlock()
	if !enabled || !registered {
		return nil, failure(model.ErrNotFound, "no enabled plugin provides this AI")
	}
	if dispatch == nil {
		return nil, failure(model.ErrUnavailable, "plugin AI providers run in the Edzet desktop app, which is not open")
	}
	answered := false
	defer func() {
		m.providers.mu.Lock()
		delete(m.providers.calls, id)
		m.providers.mu.Unlock()
		if !answered && cancel != nil {
			cancel(ProviderCancelEvent{CallID: id})
		}
	}()

	var deadline <-chan time.Time
	if op != "run" && op != "image" {
		if timeout == 0 {
			timeout = providerCallTimeout
		}
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		deadline = timer.C
	}
	dispatch(ProviderCallEvent{CallID: id, PluginID: pluginID, ProviderID: providerID, Op: op, Request: payload})
	select {
	case answer := <-call.answer:
		answered = !answer.dropped
		return answer.result, answer.err
	case <-deadline:
		return nil, failure(model.ErrUnavailable, "the AI provider did not answer in time")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (m *Manager) providerCallByID(callID string) (*providerCall, error) {
	m.providers.mu.Lock()
	defer m.providers.mu.Unlock()
	call := m.providers.calls[callID]
	if call == nil || call.ctx.Err() != nil {
		return nil, failure(model.ErrNotFound, "the AI provider call is no longer waiting")
	}
	return call, nil
}

// ResolveProviderCall delivers the webview's answer. failed is the provider's
// error message, if it failed. A late answer is refused and changes nothing.
func (m *Manager) ResolveProviderCall(callID, resultJSON, failed string) error {
	call, err := m.providerCallByID(callID)
	if err != nil {
		return err
	}
	limit := maxProviderMeta
	if call.op == "image" {
		limit = maxProviderImage
	}
	var answer providerAnswer
	failed = strings.ToValidUTF8(strings.TrimSpace(failed), "")
	switch {
	case failed != "":
		if len(failed) > maxProviderFailure {
			failed = strings.ToValidUTF8(failed[:maxProviderFailure], "")
		}
		answer.err = failure(model.ErrUnavailable, failed)
	case len(resultJSON) > limit:
		answer.err = failure(model.ErrUnavailable, "the AI provider's answer is too large")
	case strings.TrimSpace(resultJSON) == "":
	case !json.Valid([]byte(resultJSON)):
		answer.err = failure(model.ErrUnavailable, "the AI provider's answer is not valid JSON")
	default:
		answer.result = json.RawMessage(resultJSON)
	}
	m.providers.mu.Lock()
	defer m.providers.mu.Unlock()
	if m.providers.calls[callID] != call {
		return failure(model.ErrNotFound, "the AI provider call is no longer waiting")
	}
	delete(m.providers.calls, callID)
	select {
	case call.answer <- answer:
	default:
	}
	return nil
}

// ProviderStream passes on one delta of a running call. kind is text, thinking
// or heartbeat.
func (m *Manager) ProviderStream(callID, kind, text string) error {
	if len(text) > maxProviderDelta {
		return invalid("an AI provider delta exceeds 1 MiB")
	}
	call, err := m.providerCallByID(callID)
	if err != nil {
		return err
	}
	var receive func(string)
	switch kind {
	case "text":
		receive = call.sink.Text
	case "thinking":
		receive = call.sink.Thinking
	case "heartbeat":
	default:
		return invalid("unknown AI provider stream kind")
	}
	call.stream.Lock()
	defer call.stream.Unlock()
	if call.sink.Heartbeat != nil {
		call.sink.Heartbeat()
	}
	if receive != nil && text != "" {
		receive(strings.ToValidUTF8(text, ""))
	}
	return nil
}

// ProviderCallTool runs an Edzet tool for a running call, through that run's
// own MCP grant, which the plugin never sees.
func (m *Manager) ProviderCallTool(ctx context.Context, callID, name string, args json.RawMessage) (ProviderToolResult, error) {
	if len(args) > maxProviderArgs || len(name) > 128 {
		return ProviderToolResult{}, invalid("the tool call exceeds 4 MiB")
	}
	call, err := m.providerCallByID(callID)
	if err != nil {
		return ProviderToolResult{}, err
	}
	if call.op != "run" || call.sink.CallTool == nil {
		return ProviderToolResult{}, invalid("this AI provider call has no tools")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(call.ctx, cancel)()
	ok, text, images := call.sink.CallTool(ctx, name, args)
	return ProviderToolResult{OK: ok, Text: text, Images: images}, nil
}

// ProviderSecrets returns the secret values a plugin stores, so the AI runner
// can keep them out of replies, tool arguments and errors. They never leave Go.
func (m *Manager) ProviderSecrets(pluginID string) []string {
	values, _ := m.Secrets().Values(pluginID)
	return values
}

// ProviderSecretsVersion returns a monotonic counter bumped whenever any plugin
// secret changes, allowing callers to cache derived redactors safely.
func (m *Manager) ProviderSecretsVersion() uint64 {
	if m == nil {
		return 0
	}
	return m.Secrets().Version()
}
