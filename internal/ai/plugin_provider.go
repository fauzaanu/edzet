package ai

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"edzet/internal/model"
	"edzet/internal/vault"
)

// AI providers that plugins register run in the desktop webview. The runner
// stays the only owner of the run: prompts, the MCP grant and its tools,
// silence, cancellation and redaction. A provider only turns a request into
// streamed text, and asks Edzet to run tools by name.

// ProviderInfo is one plugin provider. Its fields mirror plugins.Provider.
type ProviderInfo struct {
	PluginID     string
	ID           string
	HarnessID    string
	Name         string
	Description  string
	Icon         string
	IconSVG      string
	SettingsTab  string
	DefaultModel string
	Monochrome   bool
	Image        bool
	Quota        bool
}

// ProviderSink receives what a running provider call streams.
type ProviderSink struct {
	Text      func(string)
	Thinking  func(string)
	Heartbeat func()
	CallTool  func(ctx context.Context, name string, args json.RawMessage) (ok bool, text string, images []string)
}

// ProviderHost calls plugin providers. op is status, models, quota, run or
// image.
type ProviderHost interface {
	Call(ctx context.Context, pluginID, providerID, op string, payload any, sink ProviderSink) (json.RawMessage, error)
}

const (
	providerTimeout      = 15 * time.Second
	maxProviderModels    = 2000
	maxProviderStatus    = 200
	maxProviderWindows   = 16
	providerIdentityLine = "You are the Edzet writing assistant."
	errProviderNoTools   = "This model cannot use Edzet's tools. Choose a model that supports tools."
)

var pluginModel = regexp.MustCompile(`^[A-Za-z0-9._:/@+][A-Za-z0-9._:/@+-]{0,199}$`)

// ValidModelID checks the runner syntax for a nonempty model identifier.
func ValidModelID(id string, plugin bool) bool {
	if plugin {
		return pluginModel.MatchString(id)
	}
	return safeModel.MatchString(id)
}

// providerRemoved cancels the runs of a provider that was turned off.
type providerRemoved struct{ name string }

func (p *providerRemoved) Error() string { return p.name + " was turned off" }

type providerRunRequest struct {
	ImageOptions *ImageOptions        `json:"imageOptions,omitempty"`
	RunID        string               `json:"runId"`
	Mode         string               `json:"mode"`
	Model        string               `json:"model"`
	Effort       string               `json:"effort,omitempty"`
	System       string               `json:"system"`
	Prompt       string               `json:"prompt"`
	History      []ChatMessage        `json:"history"`
	Attachments  []providerAttachment `json:"attachments"`
	Tools         []edzetTool          `json:"tools"`
	ReadOnly      bool                 `json:"readOnly"`
	MaxToolRounds int                  `json:"maxToolRounds,omitempty"`
}

type providerAttachment struct {
	Name string `json:"name"`
	MIME string `json:"mime"`
	Kind string `json:"kind"`
	Data string `json:"data,omitempty"`
	Text string `json:"text,omitempty"`
}

type pluginDriver struct {
	info ProviderInfo
	r    *Runner

	mu         sync.Mutex
	configured bool
	message    string
	// models and noTools hold the latest catalog the provider listed.
	models  []Model
	noTools map[string]bool
}

func (d *pluginDriver) ID() string    { return d.info.HarnessID }
func (d *pluginDriver) Label() string { return d.info.Name }

// SetProviderHost connects the runner to plugin providers. secrets lists the
// values one plugin stores, which are redacted from everything it sends back.
func (r *Runner) SetProviderHost(host ProviderHost, secrets func(pluginID string) []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.providerHost, r.providerSecrets = host, secrets
}

// SetProviderSecretsVersion registers a monotonic version counter for plugin
// secrets so cached redactors refresh automatically if a secret rotates.
func (r *Runner) SetProviderSecretsVersion(version func() uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.providerSecretsVer = version
}

func (r *Runner) host() ProviderHost {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.providerHost
}

func (r *Runner) secretValues(pluginID string) []string {
	r.mu.Lock()
	secrets := r.providerSecrets
	r.mu.Unlock()
	if secrets == nil {
		return nil
	}
	return secrets(pluginID)
}

type versionedRedactor struct {
	ver uint64
	fn  func(string) string
}

func (r *Runner) redactorFor(pluginID, token string) func(string) string {
	r.mu.Lock()
	verFn := r.providerSecretsVer
	r.mu.Unlock()

	build := func() *versionedRedactor {
		var ver uint64
		if verFn != nil {
			ver = verFn()
		}
		values := r.secretValues(pluginID)
		all := make([]string, 0, len(values)+1)
		all = append(all, values...)
		if token != "" {
			all = append(all, token)
		}
		return &versionedRedactor{ver: ver, fn: TextRedactor(all...)}
	}

	initial := build()
	if verFn == nil {
		return initial.fn
	}
	var cached atomic.Pointer[versionedRedactor]
	cached.Store(initial)
	var mu sync.Mutex
	return func(text string) string {
		cur := cached.Load()
		if verFn() != cur.ver {
			mu.Lock()
			cur = cached.Load()
			if verFn() != cur.ver {
				cur = build()
				cached.Store(cur)
			}
			mu.Unlock()
		}
		return cur.fn(text)
	}
}

func (r *Runner) pluginDrivers() []*pluginDriver {
	var drivers []*pluginDriver
	for _, d := range r.registry.List() {
		if p, ok := d.(*pluginDriver); ok {
			drivers = append(drivers, p)
		}
	}
	return drivers
}

// SyncPluginProviders registers the current plugin providers and stops the
// runs of those that are gone.
func (r *Runner) SyncPluginProviders(list []ProviderInfo) {
	r.providerSync.Lock()
	defer r.providerSync.Unlock()
	next := make(map[string]ProviderInfo, len(list))
	for _, info := range list {
		if info.HarnessID != "" && !isBuiltinHarness(info.HarnessID) {
			next[info.HarnessID] = info
		}
	}
	gone := map[string]string{}
	for _, d := range r.pluginDrivers() {
		if info, ok := next[d.ID()]; !ok {
			gone[d.ID()] = d.info.Name
			r.registry.Unregister(d.ID())
		} else if info == d.info {
			delete(next, d.ID())
		}
	}
	for _, info := range list {
		if added, ok := next[info.HarnessID]; ok {
			r.registry.Register(&pluginDriver{info: added, r: r})
		}
		// Re-registering an existing provider (for example after saving or clearing
		// an API key) signals that its models and quota must be probed again.
		if info.HarnessID != "" && !isBuiltinHarness(info.HarnessID) {
			r.InvalidateModelCache(info.HarnessID)
		}
	}
	for id := range gone {
		r.InvalidateModelCache(id)
	}
	r.mu.Lock()
	for _, state := range r.runs {
		if name, ok := gone[state.Harness]; ok && state.remove != nil {
			state.remove(name)
		}
	}
	r.mu.Unlock()
	if len(gone) > 0 || len(list) > 0 {
		r.usageMu.Lock()
		r.usageCached = nil
		// The next caller needs the new provider list even during a startup probe.
		r.usageFlight = nil
		r.usageMu.Unlock()
	}
}

// ask runs a short provider operation and decodes its answer.
func (d *pluginDriver) ask(ctx context.Context, op string, out any) error {
	host := d.r.host()
	if host == nil {
		return errors.New("plugin AI providers are not available")
	}
	ctx, cancel := context.WithTimeout(ctx, providerTimeout)
	defer cancel()
	data, err := host.Call(ctx, d.info.PluginID, d.info.ID, op, nil, ProviderSink{})
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

// clean makes provider text safe and short enough to show.
func (d *pluginDriver) clean(text string, limit int) string {
	return cleanWith(d.r.redactorFor(d.info.PluginID, ""), text, limit)
}

func cleanWith(redact func(string) string, text string, limit int) string {
	return bounded(strings.Join(strings.Fields(redact(text)), " "), limit)
}

func (d *pluginDriver) status(ctx context.Context) (bool, string) {
	var status struct {
		Configured bool   `json:"configured"`
		Message    string `json:"message"`
	}
	message := ""
	if err := d.ask(ctx, "status", &status); err != nil {
		status.Configured = false
		message = d.clean(err.Error(), maxProviderStatus)
	} else {
		message = d.clean(status.Message, maxProviderStatus)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.configured, d.message = status.Configured, message
	return d.configured, d.message
}

func (d *pluginDriver) Available(ctx context.Context) bool {
	configured, _ := d.status(ctx)
	return configured
}

func (d *pluginDriver) ListModels(ctx context.Context) ([]Model, error) {
	var listed []struct {
		ID                  string   `json:"id"`
		Label               string   `json:"label"`
		Efforts             []string `json:"efforts"`
		Image               bool     `json:"image"`
		ImageOnly           bool     `json:"imageOnly"`
		SupportsImageOutput bool     `json:"supportsImageOutput"`
		ImageEdit           bool     `json:"imageEdit"`
		SupportsImageConfig bool     `json:"supportsImageConfig"`
		Tools               *bool    `json:"tools"`
	}
	if err := d.ask(ctx, "models", &listed); err != nil {
		return nil, err
	}
	redact := d.r.redactorFor(d.info.PluginID, "")
	models := []Model{{Label: "Default"}}
	noTools := map[string]bool{}
	seen := map[string]bool{}
	for _, item := range listed[:min(len(listed), maxProviderModels)] {
		if !pluginModel.MatchString(item.ID) || seen[item.ID] || redact(item.ID) != item.ID {
			continue
		}
		seen[item.ID] = true
		image := d.info.Image && (item.Image || item.SupportsImageOutput)
		models = append(models, Model{ID: item.ID, Label: cmp.Or(cleanWith(redact, item.Label, 100), item.ID),
			Efforts: knownEfforts(item.Efforts), Image: image,
			SupportsImageOutput: image && item.SupportsImageOutput, ImageEdit: image && item.ImageEdit,
			SupportsImageConfig: image && item.SupportsImageConfig, ImageOnly: d.info.Image && item.ImageOnly})
		if item.Tools != nil && !*item.Tools {
			noTools[item.ID] = true
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.models, d.noTools = models, noTools
	return slices.Clone(models), nil
}

// catalog returns the latest listed models, listing them once if needed.
func (d *pluginDriver) catalog(ctx context.Context) ([]Model, map[string]bool) {
	d.mu.Lock()
	listed := d.models != nil
	d.mu.Unlock()
	if !listed {
		_, _ = d.ListModels(ctx)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.models, d.noTools
}

// prepare checks a run before it is recorded and resolves its model.
func (d *pluginDriver) prepare(ctx context.Context, req *Request) error {
	if configured, message := d.status(ctx); !configured {
		return &model.Error{Code: model.ErrUnavailable, Message: cmp.Or(message, "Set up "+d.info.Name+" in its plugin settings")}
	}
	if req.Model == "" || req.Model == "Default" {
		req.Model = d.info.DefaultModel
		if req.SaveImage != nil {
			models, _ := d.catalog(ctx)
			eligible := func(m Model) bool {
				return m.Image && (req.ImageOptions == nil || req.ImageOptions.EditMode == "" || m.ImageEdit)
			}
			isDefault := func(m Model) bool { return m.ID == d.info.DefaultModel && eligible(m) }
			if !slices.ContainsFunc(models, isDefault) {
				if i := slices.IndexFunc(models, eligible); i >= 0 {
					req.Model = models[i].ID
				}
			}
		}
	}
	if req.ImageOptions != nil && req.ImageOptions.EditMode != "" {
		models, _ := d.catalog(ctx)
		if !slices.ContainsFunc(models, func(m Model) bool { return m.ID == req.Model && m.ImageEdit }) {
			return &model.Error{Code: model.ErrValidation, Message: "Choose a model that supports image editing."}
		}
	}
	if !pluginModel.MatchString(req.Model) || d.r.redactorFor(d.info.PluginID, "")(req.Model) != req.Model {
		return &model.Error{Code: model.ErrValidation, Message: "invalid AI model"}
	}
	return nil
}

// splitProviderPrompt separates Edzet's instructions from the user's turn.
func splitProviderPrompt(prompt string, chat bool) (string, string) {
	if !chat {
		rest, _ := strings.CutPrefix(prompt, providerIdentityLine+"\n")
		return providerIdentityLine, rest
	}
	const marker = "\n\nUser message:\n"
	for from := 0; ; {
		at := strings.Index(prompt[from:], marker)
		if at < 0 {
			return providerIdentityLine, prompt
		}
		// A skill's own text can contain the marker, so step over skills.
		const begin = "--- BEGIN SKILL "
		if skill := strings.Index(prompt[from:], begin); skill >= 0 && skill < at {
			name, _, _ := strings.Cut(prompt[from+skill+len(begin):], " ---\n")
			end := "--- END SKILL " + name + " ---"
			if stop := strings.Index(prompt[from+skill:], end); stop >= 0 {
				from += skill + stop + len(end)
				continue
			}
		}
		return prompt[:from+at], prompt[from+at+len(marker):]
	}
}

func providerAttachments(ctx context.Context, files []AttachedFile) ([]providerAttachment, error) {
	attachments := []providerAttachment{}
	imageBytes := 0
	for _, file := range files {
		if file.Kind == "image" {
			data, mime, err := file.Image()
			if err != nil {
				return nil, err
			}
			if imageBytes += len(data); imageBytes > vault.MaxMediaBytes {
				return nil, errors.New("Image attachments exceed 16 MiB")
			}
			attachments = append(attachments, providerAttachment{Name: file.Name, MIME: mime, Kind: "image", Data: base64.StdEncoding.EncodeToString(data)})
			continue
		}
		markdown, next, err := file.Markdown(ctx, 0)
		if err != nil {
			return nil, errors.New("Could not extract text from " + file.Name)
		}
		if next != 0 {
			markdown += "\n[Attachment text truncated at 64 KiB.]"
		}
		attachments = append(attachments, providerAttachment{Name: file.Name, MIME: "text/markdown", Kind: "text", Text: markdown})
	}
	return attachments, nil
}

// failureText is a provider's own error, redacted and bounded.
func (d *pluginDriver) failureText(err error, redact func(string) string) error {
	message := err.Error()
	var domain *model.Error
	if errors.As(err, &domain) {
		message = domain.Message
	}
	message = bounded(strings.Join(strings.Fields(redact(message)), " "), providerErrorLimit)
	return &driverError{msg: cmp.Or(message, d.info.Name+" could not complete the request.")}
}

// holdBack keeps a partly streamed secret off screen until later text shows
// what it is.
func holdBack(text string, secrets []string) string {
	const shortest = 4
	cut := 0
	for _, secret := range secrets {
		for n := min(len(secret)-1, len(text)); n >= shortest && n > cut; n-- {
			if strings.HasSuffix(text, secret[:n]) {
				cut = n
				break
			}
		}
	}
	return text[:len(text)-cut]
}

// Run serves one chat or inline run through the plugin, with the same MCP
// grant as the coding CLIs, read-only for inline runs.
func (d *pluginDriver) Run(ctx context.Context, req Request, emit func(Event)) error {
	host := d.r.host()
	if host == nil {
		return &driverError{msg: "Plugin AI providers are not available."}
	}
	var access Access
	var redactMu sync.RWMutex
	redactFn := d.r.redactorFor(d.info.PluginID, "")
	redact := func(text string) string {
		redactMu.RLock()
		fn := redactFn
		redactMu.RUnlock()
		return fn(text)
	}
	var settled atomic.Bool
	safe := func(event Event) {
		if settled.Load() {
			return
		}
		event.Text, event.ToolName, event.Arguments = redact(event.Text), redact(event.ToolName), redact(event.Arguments)
		emit(event)
	}
	safe(Event{Kind: "status", Status: "running"})
	if d.r.grant != nil {
		var revoke func()
		access, revoke = d.r.grant(req.grantContext(ctx), req.ReadOnly, req.attachmentFiles, safe)
		defer revoke()
		if access.Token != "" {
			redactMu.Lock()
			redactFn = d.r.redactorFor(d.info.PluginID, access.Token)
			redactMu.Unlock()
		}
	}
	attachments, err := providerAttachments(ctx, req.attachmentFiles)
	if err != nil {
		return d.failureText(err, redact)
	}
	var tools *edzetTools
	if access.URL != "" {
		_, noTools := d.catalog(ctx)
		if noTools[req.Model] {
			if !req.ReadOnly {
				return &driverError{msg: errProviderNoTools}
			}
			// Inline actions carry their source text, so they can run
			// without Edzet's tools.
		} else {
			tools, err = connectEdzetTools(ctx, access)
			if err != nil {
				return d.failureText(err, redact)
			}
			defer tools.close()
		}
	}
	mode := "chat"
	if req.ReadOnly && req.Depth == 0 {
		mode = "inline"
	}
	request := providerRunRequest{RunID: NewToken()[:32], Mode: mode, Model: req.Model, Effort: req.Effort,
		History: append([]ChatMessage{}, req.History...), Attachments: attachments, Tools: []edzetTool{}, ReadOnly: req.ReadOnly,
		MaxToolRounds: req.MaxToolRounds}
	request.System, request.Prompt = splitProviderPrompt(req.Prompt, mode == "chat")
	if tools != nil {
		request.Tools = tools.tools
	}

	// mu guards the stream, which deltas and tool calls share.
	var mu sync.Mutex
	var inFlight sync.WaitGroup
	// Snapshot the plugin's secrets once for partial-suffix holdback and pass
	// the cached redactor directly into stream so every delta is redacted once.
	secrets := d.r.secretValues(d.info.PluginID)
	stream := newStream(d.info.HarnessID, access.Token, func(event Event) {
		if settled.Load() {
			return
		}
		emit(event)
	})
	stream.redact = redact
	stream.holdSecrets = secrets
	update := func(apply func()) {
		mu.Lock()
		defer mu.Unlock()
		if !settled.Load() && ctx.Err() == nil {
			req.alive()
			apply()
		}
	}
	toolCtx, stopTools := context.WithCancel(ctx)
	defer stopTools()
	_, err = host.Call(ctx, d.info.PluginID, d.info.ID, "run", request, ProviderSink{
		Text:      func(delta string) { update(func() { stream.updateReply("", delta) }) },
		Thinking:  func(delta string) { update(func() { stream.updateThinking("", delta) }) },
		Heartbeat: func() { update(func() {}) },
		CallTool: func(callCtx context.Context, name string, args json.RawMessage) (bool, string, []string) {
			mu.Lock()
			if settled.Load() || ctx.Err() != nil {
				mu.Unlock()
				return false, "Error: the run was stopped.", nil
			}
			req.alive()
			// Text before a tool call is narration, never the reply.
			stream.commentary()
			inFlight.Add(1)
			mu.Unlock()
			defer inFlight.Done()
			if tools == nil {
				return false, "Error: Edzet's tools are not available for this run.", nil
			}
			callCtx, cancel := context.WithCancel(callCtx)
			defer cancel()
			defer context.AfterFunc(toolCtx, cancel)()
			ok, text, images := tools.call(callCtx, name, string(args), redact, safe)
			req.alive()
			return ok, redact(text), images
		},
	})
	stopTools()
	inFlight.Wait()
	mu.Lock()
	defer mu.Unlock()
	defer settled.Store(true)
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		return d.failureText(err, redact)
	}
	if stream.replyEmpty() {
		return &driverError{msg: d.info.Name + " returned no complete text response."}
	}
	stream.flush()
	return nil
}

// RunImage delivers image variants to the request writer. It gets no MCP
// grant.
func (d *pluginDriver) RunImage(ctx context.Context, req Request, emit func(Event)) error {
	host := d.r.host()
	if host == nil || !d.info.Image {
		return &driverError{msg: d.info.Name + " cannot generate images."}
	}
	redact := d.r.redactorFor(d.info.PluginID, "")
	safe := func(event Event) {
		event.Text = redact(event.Text)
		emit(event)
	}
	safe(Event{Kind: "status", Status: "running"})
	attachments, err := providerAttachments(ctx, req.attachmentFiles)
	if err != nil {
		return d.failureText(err, redact)
	}
	request := providerRunRequest{RunID: NewToken()[:32], Mode: "image", Model: req.Model, Prompt: req.Prompt, ImageOptions: req.ImageOptions,
		History: []ChatMessage{}, Attachments: attachments, Tools: []edzetTool{}, ReadOnly: req.ReadOnly}
	data, err := host.Call(ctx, d.info.PluginID, d.info.ID, "image", request, ProviderSink{Heartbeat: req.alive,
		Thinking: func(delta string) {
			req.alive()
			safe(Event{Kind: "thinking", Text: bounded(delta, 16<<10)})
		}})
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		return d.failureText(err, redact)
	}
	var result struct {
		GeneratedImage
		Images []GeneratedImage `json:"images"`
		Text   string           `json:"text"`
	}
	badImage := &driverError{msg: d.info.Name + " returned no supported image within 16 MiB."}
	if json.Unmarshal(data, &result) != nil {
		return badImage
	}
	if len(result.Images) == 0 {
		result.Images = []GeneratedImage{result.GeneratedImage}
	}
	if len(result.Images) > 4 {
		return badImage
	}
	req.Prompt = redact(req.Prompt)
	for _, image := range result.Images {
		ext := image.Extension()
		if ext == "" {
			return badImage
		}
		if failure := saveGeneratedImage(ctx, req, image.Data, ext, "", safe); failure != "" {
			return &driverError{msg: failure}
		}
		// Legacy image writers expect exactly one response.
		if req.ImageOptions == nil {
			break
		}
	}
	if req.ImageNotes != nil {
		req.ImageNotes(cleanWith(redact, result.Text, 4000))
	}
	return nil
}

var currencyCode = regexp.MustCompile(`^[A-Za-z]{3}$`)

// Usage reports the provider's remaining credits and quota windows.
func (d *pluginDriver) Usage(ctx context.Context) (HarnessUsage, error) {
	usage := HarnessUsage{Harness: d.ID(), Label: d.info.Name, Available: d.Available(ctx), Quota: []QuotaWindow{}}
	if !usage.Available {
		return usage, nil
	}
	usage.Plan = "API"
	if !d.info.Quota {
		usage.Unavailable = d.info.Name + " reports no quota."
		return usage, nil
	}
	var quota struct {
		Plan    string `json:"plan"`
		Windows []struct {
			Label       string  `json:"label"`
			PercentLeft float64 `json:"percentLeft"`
			ResetsAt    string  `json:"resetsAt"`
		} `json:"windows"`
		Balance *struct {
			Amount   *float64 `json:"amount"`
			Currency string   `json:"currency"`
			Unit     string   `json:"unit"`
		} `json:"balance"`
		PermissionsUnavailable bool   `json:"permissionsUnavailable"`
		Unavailable            string `json:"unavailable"`
	}
	if err := d.ask(ctx, "quota", &quota); err != nil {
		usage.Unavailable = cmp.Or(d.clean(err.Error(), maxProviderStatus), d.info.Name+" reports no quota.")
		return usage, err
	}
	usage.Plan = cmp.Or(d.clean(quota.Plan, 40), usage.Plan)
	if b := quota.Balance; b != nil && b.Amount != nil && !math.IsNaN(*b.Amount) && !math.IsInf(*b.Amount, 0) {
		if currencyCode.MatchString(b.Currency) {
			usage.Balance = &CreditBalance{Amount: *b.Amount, Currency: strings.ToUpper(b.Currency)}
		} else if unit := d.clean(b.Unit, 32); unit != "" {
			usage.Balance = &CreditBalance{Amount: *b.Amount, Unit: unit}
		}
	}
	if usage.Balance == nil {
		usage.PermissionsUnavailable = quota.PermissionsUnavailable
	}
	for _, window := range quota.Windows[:min(len(quota.Windows), maxProviderWindows)] {
		if math.IsNaN(window.PercentLeft) {
			continue
		}
		item := QuotaWindow{Period: d.clean(window.Label, 40), LeftPercent: int(math.Round(max(0, min(100, window.PercentLeft))))}
		if reset, err := time.Parse(time.RFC3339, window.ResetsAt); err == nil {
			item.ResetAt = reset.UTC().Format(time.RFC3339)
		}
		usage.Quota = append(usage.Quota, item)
	}
	if usage.Balance != nil || len(usage.Quota) > 0 {
		usage.ObservedAt = time.Now().UTC().Format(time.RFC3339)
	} else if !usage.PermissionsUnavailable {
		usage.Unavailable = cmp.Or(d.clean(quota.Unavailable, maxProviderStatus), d.info.Name+" reports no quota.")
	}
	return usage, nil
}

// pluginHarnesses asks every plugin provider for its setup state at once.
func (r *Runner) pluginHarnesses(ctx context.Context) map[string]Harness {
	drivers := r.pluginDrivers()
	list := make([]Harness, len(drivers))
	var wg sync.WaitGroup
	for i, d := range drivers {
		wg.Go(func() {
			configured, message := d.status(ctx)
			p := d.info
			list[i] = Harness{ID: p.HarnessID, Label: p.Name, Name: p.Name, Available: configured, Image: configured && p.Image,
				Source: "plugin", PluginID: p.PluginID, Description: p.Description, Icon: p.Icon, IconSVG: p.IconSVG,
				Monochrome: p.Monochrome, SettingsTab: p.SettingsTab, Status: message, History: true}
		})
	}
	wg.Wait()
	result := make(map[string]Harness, len(list))
	for _, harness := range list {
		result[harness.ID] = harness
	}
	return result
}

// pluginUsage fills one quota row of a plugin provider.
func (r *Runner) pluginUsage(ctx context.Context, id string, entry *HarnessUsage) {
	driver, ok := r.registry.Get(id)
	d, plugin := driver.(*pluginDriver)
	if !ok || !plugin {
		return
	}
	// Status and quota together get one provider timeout.
	ctx, cancel := context.WithTimeout(ctx, providerTimeout)
	defer cancel()
	usage, _ := d.Usage(ctx)
	usage.CheckedAt = entry.CheckedAt
	*entry = usage
}
