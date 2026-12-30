package remote

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"net"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/browser"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/remote/transport"
	"edzet/internal/remote/transport/transporttest"
)

// Both routes run the same encrypted phone protocol and desktop dispatch.
// The provider and visible page are synthetic. Timings exclude UI scheduling.
func TestRemoteRoundTrips(t *testing.T) {
	t.Parallel()
	for _, route := range []string{"direct", "relay"} {
		t.Run(route, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			w := workspace(t)
			f := openFolder(t, w)
			project := f.Workspace.ID
			note := create(t, w, project, model.DocumentNote, "before")
			page := create(t, w, project, model.DocumentBrowser, "")
			for range 32 {
				create(t, w, project, model.DocumentNote, strings.Repeat("text ", 4096))
			}
			activity := make(chan time.Time, 1)
			runner := ai.NewRunner(t.TempDir(), nil, func(e ai.Event) {
				if e.Kind == "status" && e.Status == "running" {
					select {
					case activity <- time.Now():
					default:
					}
				}
			}, nil)
			defer runner.Close()
			driver := &phoneDriver{started: make(chan ai.Request, 1), finish: make(chan struct{}, 1)}
			runner.RegisterHarness(driver)
			service := app.NewAI(w, runner)
			s, m := phoneSession(t, w, f, phoneAI{service})
			service.SetChats(s.access.chats, nil)
			ended := make(chan ai.Terminal, 1)
			runner.OnTerminal(func(e ai.Terminal) { ended <- e })
			display := &testDisplay{tab: browser.TabState{ID: "tab", Active: true, Visible: true, ProjectID: project, DocumentID: page.ID, Epoch: 1}}
			var frames [2][]byte
			for i := range frames {
				img := image.NewGray(image.Rect(0, 0, 800, 480))
				for j := range img.Pix {
					img.Pix[j] = byte(j * (13 + i))
				}
				var b bytes.Buffer
				if err := jpeg.Encode(&b, img, nil); err != nil {
					t.Fatal(err)
				}
				frames[i] = b.Bytes()
			}
			display.onCapture = func() { display.frame.JPEG = frames[display.inputs%2] }
			display.frame.Width, display.frame.Height = 800, 480
			s.browser = display
			s.sidebarReader = func(context.Context, string, bool) []byte { return nil }
			g := m.current
			life, stop := context.WithCancel(ctx)
			g.cancel = stop
			var key [32]byte
			rand.Read(key[:])
			// Use the normal invitation -> resume key transition without a
			// platform keychain, network adapter or externally hosted relay.
			m.store.backend = plugins.NewMemorySecretBackend()
			m.status = Status{State: "waiting", ExpiresAt: time.Now().Add(invitationLifetime).UnixMilli()}
			g.access.enabled.Store(false)
			g.expiry = time.AfterFunc(invitationLifetime, func() {})
			g.pairing.Key = key
			current := func() [32]byte {
				m.mu.Lock()
				defer m.mu.Unlock()
				if m.current != g {
					return [32]byte{}
				}
				return g.pairing.Key
			}
			handle := func(peer context.Context, data []byte) []byte { return m.dispatch(g, s, peer, data) }
			done := make(chan struct{})
			var endpoint string
			if route == "relay" {
				relay := httptest.NewServer(transport.Relay())
				defer relay.Close()
				endpoint = "ws" + strings.TrimPrefix(relay.URL, "http")
				go func() { defer close(done); _ = transport.RunPaired(life, endpoint, current, handle) }()
			} else {
				l, err := net.Listen("tcp4", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				endpoint = "ws://" + l.Addr().String()
				go func() { defer close(done); _ = transport.ServeDirect(life, l, current, handle) }()
			}
			defer func() { stop(); <-done }()
			var phone *transporttest.Phone
			dial := func() {
				t.Helper()
				for ctx.Err() == nil {
					p, err := transporttest.Dial(ctx, endpoint, key)
					if err == nil {
						phone = p
						t.Cleanup(func() { p.Close() })
						return
					}
					time.Sleep(5 * time.Millisecond)
				}
				t.Fatal("connection failed")
			}
			type result struct {
				phoneReply
				ProjectID string
				ResumeKey string
				Actions   bool
				Image     []byte
				Files     []file
			}
			call := func(q command, want string) result {
				t.Helper()
				if q.Op != "list" && q.ProjectID == "" {
					q.ProjectID = project
				}
				data, err := phone.Request(ctx, encode(q))
				var r result
				if err != nil || json.Unmarshal(data, &r) != nil || r.OK != (want == "") || r.Error != want {
					t.Fatalf("%s: %v, error %q", q.Op, err, r.Error)
				}
				return r
			}
			m.mu.Lock()
			g.pairing.Endpoint = endpoint
			m.mu.Unlock()
			dial()
			list := command{request: request{Op: "list"}}
			createNote := command{request: request{Op: "create"}, Kind: "note", Message: "once"}
			call(createNote, "denied")
			call(command{request: request{Op: "threads"}}, "denied")
			first := call(list, "")
			resume, err := base64.RawURLEncoding.DecodeString(first.ResumeKey)
			if err != nil || len(resume) != 32 || [32]byte(resume) == key || !first.Actions {
				t.Fatal("missing rotated grant")
			}
			key = [32]byte(resume)
			call(createNote, "")
			call(command{request: request{Op: "create", ProjectID: "other"}, Kind: "note", Message: "outside"}, "denied")
			open := command{request: request{Op: "open", DocumentID: note.ID}}
			gesture := command{request: request{Op: "browser", DocumentID: page.ID}, Kind: "frame"}
			call(gesture, "")
			gesture.Kind, gesture.Value = "tap", "0.4,0.5"
			samples := map[string][]time.Duration{}
			for i := range 9 {
				start := time.Now()
				call(open, "")
				samples["open"] = append(samples["open"], time.Since(start))
				start = time.Now()
				frame := call(gesture, "")
				samples["tap"] = append(samples["tap"], time.Since(start))
				if !bytes.Equal(frame.Image, frames[(i+1)%2]) {
					t.Fatal("stale frame")
				}
				thread := call(command{request: request{Op: "newChat", DocumentID: note.ID}, Harness: "synthetic"}, "").Thread
				start = time.Now()
				call(command{request: request{Op: "send"}, Thread: thread, Message: "Hello"}, "")
				samples["activity"] = append(samples["activity"], phoneReceive(t, activity).Sub(start))
				phoneReceive(t, driver.started)
				messages := command{request: request{Op: "messages"}, Thread: thread}
				if r := call(messages, ""); !r.Running || r.Stream != "Working" {
					t.Fatal("missing streamed reply")
				}
				samples["stream"] = append(samples["stream"], time.Since(start))
				driver.finish <- struct{}{}
				phoneReceive(t, ended)
				// The runner and the synthetic harness may both emit running.
				select {
				case <-activity:
				default:
				}
				if call(messages, "").Running {
					t.Fatal("still running")
				}
				// Separate consecutive turns while staying well below the relay's
				// 128-frame token-bucket burst capacity.
				time.Sleep(5 * time.Millisecond)
			}
			for _, metric := range []string{"open", "activity", "stream", "tap"} {
				times := samples[metric]
				slices.Sort(times)
				t.Logf("%s median %v max %v", metric, times[len(times)/2], times[len(times)-1])
			}
			note.Title = "after"
			if _, err := w.UpdateDocument(ctx, note, note.Version); err != nil {
				t.Fatal(err)
			}
			call(command{request: request{Op: "rename", DocumentID: note.ID}, Version: note.Version, Message: "stale"}, "conflict")
			call(command{request: request{Op: "sidebar"}}, "unavailable")
			folder, err := w.CreateFolder(ctx, model.Folder{ProjectID: project, Name: "destination"})
			if err != nil {
				t.Fatal(err)
			}
			currentNote, err := w.GetDocument(ctx, note.ID)
			if err != nil {
				t.Fatal(err)
			}
			call(command{request: request{Op: "move", DocumentID: note.ID}, Version: currentNote.Version, FolderID: folder.ID}, "")
			call(open, "")
			checkProject := func(files []file) {
				t.Helper()
				var once, updated int
				for _, item := range files {
					if item.Title == "once" {
						once++
					}
					if item.ID == note.ID && item.Title == "after" && item.FolderID == folder.ID {
						updated++
					}
				}
				if once != 1 || updated != 1 {
					t.Fatal("duplicate or stale project")
				}
			}
			checkProject(call(list, "").Files)
			start := time.Now()
			phone.Close()
			dial()
			reply := call(list, "")
			t.Logf("reconnect %v", time.Since(start))
			checkProject(reply.Files)
			if reply.ResumeKey != "" || !reply.Actions {
				t.Fatal("invalid resumed grant")
			}
			call(gesture, "stale")
			nextFolder := openFolder(t, w)
			nextList := call(list, "")
			if nextList.ProjectID != nextFolder.Workspace.ID {
				t.Fatalf("list did not follow desktop folder switch: got %q want %q", nextList.ProjectID, nextFolder.Workspace.ID)
			}
			call(createNote, "denied")
			call(command{request: request{Op: "threads"}}, "denied")
			if m.Stop().State != "off" {
				t.Fatal("revoke failed")
			}
			<-done
			if _, err := phone.Request(ctx, encode(list)); err == nil {
				t.Fatal("revoked peer still connected")
			}
			if saved, err := m.store.load(); err != nil || saved != nil {
				t.Fatal("revoked pairing still persisted")
			}
			probe, end := context.WithTimeout(ctx, 250*time.Millisecond)
			defer end()
			if p, err := transporttest.Dial(probe, endpoint, key); err == nil {
				p.Close()
				t.Fatal("revoked key reconnected")
			}
		})
	}
}
