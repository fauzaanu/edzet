//go:build (darwin && cgo) || windows || (linux && (cgo || purego))

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/browser"
	"edzet/internal/browser/trail"
	"edzet/internal/model"
	"edzet/internal/remote"
	"edzet/internal/spreadsheets"
	"edzet/internal/store"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// TestAndroidRemote requires a dedicated emulator with the debug and test APKs
// installed. Android decodes the desktop QR and connects directly. Only the native
// window is replaced by a pipe to headless Chromium and fixture read bindings.
func TestAndroidRemote(t *testing.T) {
	serial := os.Getenv("EDZET_ANDROID_TEST_EMULATOR")
	if !strings.HasPrefix(serial, "emulator-") {
		t.Skip("set EDZET_ANDROID_TEST_EMULATOR to an isolated emulator serial")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 180*time.Second)
	defer cancel()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(os.MkdirAll("../../agentdocs/_remote-checks", 0700))
	dir := t.TempDir()
	db, err := store.Open(ctx, dir)
	check(err)
	defer db.Close()
	w := app.NewWorkspace(db, nil)
	path := filepath.Join(dir, "Field notes")
	check(os.Mkdir(path, 0700))
	f, err := w.OpenFolder(ctx, path)
	check(err)
	wb := spreadsheets.NewWorkbook("Travel", false)
	wb.Sheets[0].Cells = map[string]string{"A1": "Expense", "B1": "Amount", "A2": "Ferry", "B2": "120", "A3": "Lunch", "B3": "80", "A4": "Total", "B4": "=SUM(B2:B3)"}
	summary, err := wb.AddSheet("Summary", true, -1)
	check(err)
	summary.Cells = map[string]string{"A1": "ޖުމްލަ", "B1": "200"}
	body, err := spreadsheets.Stored(wb)
	check(err)
	// Two distinct textured illustrations force multiple encrypted frames.
	check(os.MkdirAll(filepath.Join(path, "assets"), 0700))
	for i, name := range []string{"sunrise", "sunset"} {
		img := image.NewRGBA(image.Rect(0, 0, 1200, 900))
		noise := rand.New(rand.NewSource(int64(i)))
		for y := 0; y < 900; y++ {
			for x := 0; x < 1200; x++ {
				r, g, b := 220, 120+y/5, 90
				if (x-400-400*i)*(x-400-400*i)+(y-390)*(y-390) < 155*155 {
					r, g, b = 230, 211, 140
				}
				if y > 480 {
					r, g, b = 10, 180-y/12, 163
				}
				if y > 700+x*x/10000 {
					r, g, b = 219, 184, 116
				}
				img.SetRGBA(x, y, color.RGBA{uint8(r + noise.Intn(24)), uint8(g + noise.Intn(24)), uint8(b + noise.Intn(24)), 255})
			}
		}
		out, err := os.Create(filepath.Join(path, "assets", name+".png"))
		check(err)
		check(png.Encode(out, img))
		pixels, err := os.ReadFile(out.Name())
		check(err)
		check(os.WriteFile(filepath.Join("../../agentdocs/_remote-checks", name+".png"), pixels, 0600))
		check(out.Close())
	}
	var layout map[string]any
	check(json.Unmarshal([]byte(`{"dialect":2,"page":{"size":"A5","background":"#fffcef","margins":{"top":"32pt","bottom":"32pt","start":"36pt","end":"36pt"}},"styles":{"Heading1":{"align":"center","color":"#087e77","size":"24pt"},"Normal":{"color":"#103c50","align":"center","size":"17pt","lineHeight":1.8}}}`), &layout))
	research := trail.NewDocument()
	root := research.AddRoot("https://example.invalid/reef", "Coral atlas")
	_, err = research.NavigateFrom(root.ID, "https://example.invalid/study", "Lagoon study")
	check(err)
	for i, d := range []model.Document{
		{Title: "Research trail", Kind: model.DocumentBrowser, Body: trail.SerializeStored(research)},
		{Title: "Reef briefing", Kind: model.DocumentPresentation, Body: `<!-- slide {"id":"cover","layout":"blank","background":"#073d4b"} -->

<!-- el {"id":"title","type":"text","x":90,"y":250,"w":1100,"h":130,"style":{"fontSize":82,"bold":true,"color":"#ffffff"}} -->
Reef monitoring

<!-- el {"id":"subtitle","type":"text","x":94,"y":400,"w":960,"h":100,"style":{"fontSize":44,"color":"#86e6d9"}} -->
Survey at dawn

---

<!-- slide {"id":"results","layout":"blank","background":"#effaf7"} -->

<!-- el {"id":"heading","type":"text","x":90,"y":100,"w":1100,"h":130,"style":{"fontSize":72,"bold":true,"color":"#073d4b"}} -->
Findings

<!-- el {"id":"body","type":"text","x":90,"y":280,"w":1100,"h":320,"style":{"fontSize":48,"color":"#087e77"}} -->
- Three nests
- Clear water`},
		{Title: "Travel budget", Kind: model.DocumentSpreadsheet, Body: body},
		{Title: "ދިވެހި ނޯޓު", Kind: model.DocumentNote, Direction: model.DirectionRTL, Layout: layout, Body: `# ރަށުގެ ރީތި ހެނދުން

![އިރު](assets/sunrise.png){width=100% align=center}

މިއީ ދިވެހި ނޯޓެކެވެ. ކަނޑުގެ ރާޅުތައް ދޮންވެލި ގޮނޑުދޮށަށް އަރައެވެ.

:::pagebreak

![ހަވީރު](assets/sunset.png){width=100% align=center}

Island observations · 12 June`},
		{Title: "Island journal", Kind: model.DocumentNote, Body: "# Island journal\n\nThe tide turned at sunrise. We followed the reef north and marked **three nesting sites**.\n\nމިއީ ދިވެހި ނޯޓެކެވެ."},
	} {
		d.ProjectID = f.Workspace.ID
		d.Position = 4 - i
		_, err = w.CreateDocument(ctx, d)
		check(err)
	}
	docs, err := w.ListProjectDocuments(ctx, f.Workspace.ID)
	check(err)

	var browserID string
	for _, d := range docs {
		if d.Kind == model.DocumentBrowser {
			browserID = d.ID
		}
		if d.Direction == model.DirectionRTL && strings.Contains(d.Body, "sunrise.png") {
			pdf, err := w.RenderRemotePages(ctx, f.Path, d)
			check(err)
			if len(pdf) <= 1<<20 {
				t.Fatalf("expected multi-frame PDF, got %d bytes", len(pdf))
			}
			t.Logf("illustrated PDF %d bytes", len(pdf))
			check(os.WriteFile("../../agentdocs/_remote-checks/desktop-pages.pdf", pdf, 0600))
		}
	}
	renderer := exec.CommandContext(ctx, "node", "tests/remote/desktop.mjs")
	renderer.Dir = "../../frontend"
	renderer.Stderr = os.Stderr
	in, err := renderer.StdinPipe()
	check(err)
	out, err := renderer.StdoutPipe()
	check(err)
	check(renderer.Start())
	defer renderer.Wait()
	defer in.Close()
	js := json.NewEncoder(in)
	check(js.Encode(map[string]any{"projectId": f.Workspace.ID, "projectName": f.Workspace.Name, "files": docs, "browserId": browserID, "trail": research}))
	lines := bufio.NewScanner(out)
	lines.Buffer(nil, 2<<20)
	if !lines.Scan() || lines.Text() != "READY" {
		t.Fatal("desktop did not render the starting file")
	}
	var acknowledged atomic.Int32
	var pipe sync.Mutex
	exchange := func(event any, reply any) error {
		pipe.Lock()
		defer pipe.Unlock()
		if err := js.Encode(event); err != nil {
			return err
		}
		if !lines.Scan() {
			return fmt.Errorf("desktop fixture stopped: %v", lines.Err())
		}
		return json.Unmarshal(lines.Bytes(), reply)
	}
	var bus navigationBus
	bus.EventProcessor = application.NewWailsEventProcessor(func(event *application.CustomEvent) {
		reply := "remote:opened"
		if event.Name == "remote:sidebar" {
			reply = "remote:sidebarState"
		} else if event.Name == "remote:modelPreferences" {
			reply = "remote:modelPreferenceState"
		} else if event.Name != "remote:open" {
			return
		}
		var ack map[string]any
		if exchange(map[string]any{"name": event.Name, "data": event.Data}, &ack) != nil {
			return
		}
		_ = bus.EventProcessor.Emit(&application.CustomEvent{Name: reply, Sender: "main", Data: ack})
	})
	manager := remote.NewManager(w, func(ctx context.Context, p, d string) error {
		err := navigateRemote(ctx, bus, p, d)
		if err == nil {
			acknowledged.Add(1)
		}
		return err
	}, false, emulatorListener, remote.NewPairingStore(dir))
	windowResponse := func(name string) func(func(any)) func() {
		return func(receive func(any)) func() {
			return bus.On(name, func(event *application.CustomEvent) {
				if event.Sender == "main" {
					receive(event.Data)
				}
			})
		}
	}
	manager.Sidebar = remote.SidebarEvents(windowResponse("remote:sidebarState"), bus.Emit)
	manager.ModelPreferences = remote.ModelPreferenceEvents(windowResponse("remote:modelPreferenceState"), bus.Emit)
	runner := ai.NewRunner(t.TempDir(), nil, nil, nil)
	defer runner.Close()
	display := &androidDisplay{tab: browser.TabState{ID: "study", ProjectID: f.Workspace.ID, DocumentID: browserID, Active: true, Visible: true, Epoch: 1}, exchange: exchange}
	manager.Browser = display
	host := &androidProvider{}
	runner.SetProviderHost(host, nil)
	runner.SyncPluginProviders(androidProviders)
	chats := app.NewChats(w, nil)
	service := app.NewAI(w, runner)
	service.SetChats(chats, nil)
	manager.ConfigureChat(chats, androidAssistant{service})
	defer manager.Close()
	defer manager.Stop()
	invitation := manager.Start(ctx, "")
	if invitation.State != "waiting" {
		t.Fatal("pairing did not start", invitation.Error)
	}
	png, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(invitation.QR, "data:image/png;base64,"))
	check(err)
	adb := func(args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "adb", append([]string{"-s", serial}, args...)...)
	}
	push := adb("shell", `run-as com.edzet.remote sh -c "mkdir -p files && cat > files/fixture.png"`)
	push.Stdin = bytes.NewReader(png)
	check(push.Run())
	instrument := adb("shell", "am", "instrument", "-w", "-e", "class", "com.edzet.remote.DesktopTest", "com.edzet.remote.test/androidx.test.runner.AndroidJUnitRunner")
	var report bytes.Buffer
	instrument.Stdout = &report
	check(instrument.Run())
	if !strings.Contains(report.String(), "OK (1 test)") {
		for _, line := range strings.Split(report.String(), "\n") {
			if strings.Contains(line, "at com.edzet.remote.") || strings.HasPrefix(line, "java.lang.IllegalStateException: Timed out waiting for ") {
				t.Log(line)
			}
		}
		t.Fatal("Android instrumentation failed or was skipped")
	}
	if host.runs.Load() != 2 || !display.clicked.Load() || !display.scrolled.Load() {
		t.Fatalf("plugin runs %d, Chromium clicked %v, scrolled %v", host.runs.Load(), display.clicked.Load(), display.scrolled.Load())
	}
	if acknowledged.Load() != 2 {
		t.Fatalf("expected browser and note navigation, got %d", acknowledged.Load())
	}
	deadline := time.Now().Add(2 * time.Second)
	for manager.Status().State == "connected" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if manager.Status().State != "paired" {
		t.Fatal("desktop did not retain the offline pairing")
	}
	if manager.Stop().State != "off" {
		t.Fatal("desktop could not revoke the pairing")
	}
}

// Android's standard emulator routes 10.0.2.2 to host loopback. Exercise the
// same local listener without opening a LAN port from the test runner.
type emulatorNetwork struct{ net.Listener }

func (e emulatorNetwork) Addr() net.Addr {
	addr := *e.Listener.Addr().(*net.TCPAddr)
	addr.IP = net.IPv4(10, 0, 2, 2)
	return &addr
}
func emulatorListener() (net.Listener, error) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	return emulatorNetwork{l}, nil
}

// Only provider discovery and inference are synthetic. Use the real runner,
// message persistence, and encrypted phone requests.
type androidAssistant struct{ *app.AI }

func (a androidAssistant) StartChat(ctx context.Context, r app.ChatRequest) (string, error) {
	if r.Message == "Verify the reef" && (r.SubagentsEnabled == nil || *r.SubagentsEnabled || r.SkillMode != "auto" || len(r.Attachments) != 1) {
		return "", os.ErrInvalid
	}
	return a.AI.StartChat(ctx, r)
}

var androidProviders = []ai.ProviderInfo{
	{PluginID: "synthetic", ID: "local", HarnessID: "p.synthetic.local", Name: "Synthetic"},
	{PluginID: "atlas", ID: "local", HarnessID: "p.atlas.local", Name: "Atlas"},
	{PluginID: "lagoon", ID: "local", HarnessID: "p.lagoon.local", Name: "Lagoon"},
	{PluginID: "openrouter", ID: "openrouter", HarnessID: "p.openrouter.openrouter", Name: "OpenRouter"},
}

func (androidAssistant) ListHarnesses() []ai.Harness {
	var result []ai.Harness
	for _, p := range androidProviders {
		result = append(result, ai.Harness{ID: p.HarnessID, Label: p.Name, Available: true, Source: "plugin", PluginID: p.PluginID})
	}
	return append(result, ai.Harness{ID: "p.coast.local", Label: "Coast", Source: "plugin"})
}

func (androidAssistant) GetUsage(context.Context) ([]ai.HarnessUsage, error) {
	var result []ai.HarnessUsage
	for i, p := range androidProviders {
		result = append(result, ai.HarnessUsage{Harness: p.HarnessID, Available: true, Quota: []ai.QuotaWindow{{Period: "5h", LeftPercent: 30 + 20*i}}})
	}
	return result, nil
}

type androidProvider struct{ runs atomic.Int32 }

const surveyModel = "google/gemini-survey-299:free"

func (p *androidProvider) Call(_ context.Context, plugin, provider, op string, payload any, sink ai.ProviderSink) (json.RawMessage, error) {
	switch op {
	case "status":
		return json.RawMessage(`{"configured":true}`), nil
	case "models":
		if plugin != "openrouter" {
			return json.Marshal([]ai.Model{{ID: plugin + "/local", Label: "Local"}})
		}
		models := []ai.Model{{ID: "anthropic/claude-haiku", Label: "Claude Haiku"}, {ID: "google/gemini-hydrogen", Label: "Gemini Hydrogen"}}
		for i := 0; i < 299; i++ {
			models = append(models, ai.Model{ID: fmt.Sprintf("studio/survey-%03d", i), Label: fmt.Sprintf("Survey %03d", i)})
		}
		models = append(models, ai.Model{ID: "reef/report-low", Label: "Reef Report Low"}, ai.Model{ID: "reef/report-xhigh", Label: "Reef Report Extra"})
		return json.Marshal(append(models, ai.Model{ID: surveyModel, Label: "Gemini Survey", Efforts: []string{"low", "medium", "high"}}))
	case "run":
		var request struct {
			Model, Effort, Prompt string
			Attachments           []struct{ Name, Text string }
		}
		data, err := json.Marshal(payload)
		if err != nil || json.Unmarshal(data, &request) != nil || plugin != "openrouter" || provider != "openrouter" {
			return nil, os.ErrInvalid
		}
		if p.runs.Add(1) == 2 {
			if len(request.Attachments) != 1 || !strings.Contains(request.Attachments[0].Text, "Coral sample") || request.Model != "reef/report-xhigh" || request.Effort != "" || strings.TrimSpace(request.Prompt) != "Verify the reef" {
				return nil, os.ErrInvalid
			}
			sink.Text("Reef report verified")
			return nil, nil
		}
		if request.Model != surveyModel || request.Effort != "high" || strings.TrimSpace(request.Prompt) != "Summarize the survey" {
			return nil, os.ErrInvalid
		}
		sink.Text("**Survey results**\n\n- Three nests\n- Clear water")
		return nil, nil
	}
	return nil, os.ErrInvalid
}

type androidDisplay struct {
	tab               browser.TabState
	exchange          func(any, any) error
	clicked, scrolled atomic.Bool
}

func (d *androidDisplay) ActiveTabID() string { return d.tab.ID }
func (d *androidDisplay) GetTab(id string) (browser.TabState, error) {
	if id != d.tab.ID {
		return browser.TabState{}, os.ErrInvalid
	}
	return d.tab, nil
}
func (d *androidDisplay) RemoteFrame(_ context.Context, doc string) (browser.RemoteViewport, error) {
	if doc != d.tab.DocumentID {
		return browser.RemoteViewport{}, os.ErrInvalid
	}
	frame := browser.RemoteViewport{TabID: d.tab.ID, Epoch: d.tab.Epoch}
	err := d.exchange(map[string]any{"name": "frame"}, &frame)
	return frame, err
}
func (d *androidDisplay) RemoteInput(_ context.Context, doc string, tab browser.TabState, action string, x, y, dx, dy float64) error {
	if doc != d.tab.DocumentID || tab.ID != d.tab.ID || tab.Epoch != d.tab.Epoch || dx != 0 {
		return os.ErrInvalid
	}
	var result struct{ Clicked, Scrolled bool }
	if err := d.exchange(map[string]any{"name": "input", "action": action, "x": x, "y": y, "dy": dy}, &result); err != nil {
		return err
	}
	if action == "click" && result.Clicked {
		d.clicked.Store(true)
	}
	if action == "scroll" && result.Scrolled {
		d.scrolled.Store(true)
	}
	return nil
}
