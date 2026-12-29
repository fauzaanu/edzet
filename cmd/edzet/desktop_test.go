package main

import (
	"slices"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/browser"
	"edzet/internal/browser/electron"
	"edzet/internal/desktop"
	"edzet/internal/desktop/rpc"
)

func TestDesktopLaunchFlags(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{nil, true},
		{[]string{"--safe-mode"}, true},
		{[]string{"--headless"}, true},
		{[]string{"--safe-mode", "--headless"}, true},
		{[]string{"version"}, false},
		{[]string{"mcp"}, false},
		{[]string{"--unknown"}, false},
	} {
		if got := desktopLaunch(tc.args); got != tc.want {
			t.Errorf("desktopLaunch(%v) = %v, want %v", tc.args, got, tc.want)
		}
	}
}

func TestMakeFileFilters(t *testing.T) {
	filters := makeFileFilters("Images", "*.png;*.jpg;*.jpeg;*.webp")
	if len(filters) != 1 || filters[0].Name != "Images" {
		t.Fatalf("unexpected filters: %+v", filters)
	}
	want := []string{"png", "jpg", "jpeg", "webp"}
	if !slices.Equal(filters[0].Extensions, want) {
		t.Fatalf("extensions = %v, want %v", filters[0].Extensions, want)
	}

	pdf := makeFileFilters(".pdf", "*.pdf")
	if len(pdf) != 1 || !slices.Equal(pdf[0].Extensions, []string{"pdf"}) {
		t.Fatalf("unexpected pdf filter: %+v", pdf)
	}

	attachments := makeFileFilters("Chat attachments", ai.ChatAttachmentFilter())
	if len(attachments) != 1 || !slices.Contains(attachments[0].Extensions, "png") {
		t.Fatalf("unexpected attachment filter: %+v", attachments)
	}
}

func TestElectronBrowserManagerSystemManaged(t *testing.T) {
	for _, target := range []struct {
		goos, goarch string
	}{
		{"darwin", "arm64"},
		{"linux", "amd64"},
		{"windows", "amd64"},
	} {
		t.Run(target.goos+"/"+target.goarch, func(t *testing.T) {
			shell, err := rpc.NewShellBridge()
			if err != nil {
				t.Fatal(err)
			}
			defer shell.Close()

			be := electron.NewBackend(shell)
			mgr, err := browser.NewManager(browser.ManagerOptions{
				AppDataDir:       t.TempDir(),
				InstallerOptions: electronInstallerOptions(target.goos, target.goarch),
				Backends: []browser.EngineRegistration{
					{
						ID:      browser.EngineChromium,
						Backend: be,
						CDP:     be.CDPProvider(),
					},
				},
			})
			if err != nil {
				t.Fatalf("NewManager: %v", err)
			}
			defer mgr.Close()

			engines := mgr.ListEngines(t.Context())
			if engines.DefaultEngine != browser.EngineChromium {
				t.Fatalf("DefaultEngine = %q, want %q", engines.DefaultEngine, browser.EngineChromium)
			}
			var found *browser.EngineInfo
			for i := range engines.Engines {
				if engines.Engines[i].ID == browser.EngineChromium {
					found = &engines.Engines[i]
					break
				}
			}
			if found == nil {
				t.Fatalf("chromium engine missing from %+v", engines.Engines)
			}
			if !found.Installed || !found.Ready || !found.SystemManaged || !found.IsDefault {
				t.Fatalf("expected installed/ready/systemManaged/default chromium, got %+v", *found)
			}

			gate, err := desktop.NewCoreGate()
			if err != nil {
				t.Fatal(err)
			}
			svc := desktop.NewBrowserService(gate, mgr)
			status, err := svc.GetStatus(gate.WithCore(t.Context()))
			if err != nil {
				t.Fatalf("GetStatus: %v", err)
			}
			if !status.Installed || !status.SystemManaged || status.State != "installed" {
				t.Fatalf("unexpected BrowserEngineStatus: %+v", status)
			}
		})
	}
}
