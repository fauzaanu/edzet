package remote

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/app"
)

func TestPhoneComposer(t *testing.T) {
	t.Parallel()
	w := workspace(t)
	f := openFolder(t, w)
	driver := &phoneDriver{started: make(chan ai.Request, 1), finish: make(chan struct{}, 1)}
	runner := ai.NewRunner(t.TempDir(), nil, nil, nil)
	t.Cleanup(runner.Close)
	runner.RegisterHarness(driver)
	service := app.NewAI(w, runner)
	service.SetSkills(func() []ai.SkillSummary {
		return []ai.SkillSummary{{Name: "proofread", Description: "private description"}}
	})
	service.SetSkillReader(func(string) (string, error) { return "Read the entire text carefully.", nil })
	s, _ := phoneSession(t, w, f, phoneAI{service})
	service.SetChats(s.access.chats, nil)
	thread := phoneCall(t, s, command{request: request{Op: "newChat"}, Harness: "synthetic"}, true).Thread
	q := command{request: request{Op: "chatUpload", ProjectID: s.testProjectID()}, Thread: thread}
	for _, bad := range []string{`[{"name":"../x.html","size":3}]`, `[{"name":"x.html","size":8388609}]`, `[]`} {
		q.Value = bad
		phoneCall(t, s, q, false)
	}
	q.Value = `[{"name":"note.html","size":3}]`
	var result struct{ Upload string }
	if json.Unmarshal(s.Handle(t.Context(), encode(q)), &result) != nil || result.Upload == "" {
		t.Fatal("no upload")
	}
	q.Upload = result.Upload
	q.Value = "YWJj"
	other, cancel := context.WithCancel(t.Context())
	defer cancel()
	if string(s.Handle(other, encode(q))) != string(failure("denied")) {
		t.Fatal("cross peer")
	}
	different := q
	different.Thread = phoneCall(t, s, command{request: request{Op: "newChat"}, Harness: "synthetic"}, true).Thread
	phoneCall(t, s, different, false)
	different = q
	different.ProjectID = "another-project"
	if string(s.Handle(t.Context(), encode(different))) != string(failure("denied")) {
		t.Fatal("cross project")
	}
	different = q
	different.Upload = "invented"
	phoneCall(t, s, different, false)
	q.Offset = 2
	phoneCall(t, s, q, false)
	q.Offset = 0
	q.Value = "YWJjZA=="
	phoneCall(t, s, q, false)
	q.Value = "YWJj"
	phoneCall(t, s, q, true)
	phoneCall(t, s, q, false)
	send := command{request: request{Op: "send"}, Thread: thread, Upload: q.Upload, Options: `{"mode":"manual","names":["unknown"],"agents":false}`}
	phoneCall(t, s, send, false)
	for _, bad := range []string{`{"mode":"auto","names":[],"agents":true}`, `{"mode":"manual","names":["proofread","proofread"],"agents":true}`, `{"mode":"manual","agents":true}`} {
		send.Options = bad
		phoneCall(t, s, send, false)
	}
	send.Options = `{"mode":"manual","names":["proofread"],"agents":false}`
	phoneCall(t, s, send, true)
	req := phoneReceive(t, driver.started)
	if req.Delegation || req.SkillMode != "manual" || !strings.Contains(req.Prompt, "Read the entire text carefully.") || len(req.Attachments) != 1 || req.Attachments[0].Name != "note.html" {
		t.Fatal("turn lost composer fields")
	}
	raw := s.Handle(t.Context(), encode(command{request: request{Op: "messages", ProjectID: s.testProjectID()}, Thread: thread}))
	var reply struct{ FilesByItem map[int][]string }
	if json.Unmarshal(raw, &reply) != nil || len(reply.FilesByItem[0]) != 1 || reply.FilesByItem[0][0] != "note.html" || strings.Contains(string(raw), req.Attachments[0].Path) {
		t.Fatal("missing sent file")
	}
	threadState, err := s.access.chats.GetThread(t.Context(), thread)
	if err != nil || threadState.SubagentsOn || threadState.SkillNames == nil || len(*threadState.SkillNames) != 1 {
		t.Fatal("options not persisted")
	}
	driver.finish <- struct{}{}
	if s.access.upload != nil {
		t.Fatal("reusable upload")
	}
}

func TestPhoneUploadDiscardAndRevocation(t *testing.T) {
	t.Parallel()
	w := workspace(t)
	f := openFolder(t, w)
	dir := t.TempDir()
	runner := ai.NewRunner(dir, nil, nil, nil)
	t.Cleanup(runner.Close)
	runner.RegisterHarness(&phoneDriver{})
	service := app.NewAI(w, runner)
	s, _ := phoneSession(t, w, f, phoneAI{service})
	service.SetChats(s.access.chats, nil)
	thread := phoneCall(t, s, command{request: request{Op: "newChat"}, Harness: "synthetic"}, true).Thread
	begin := command{request: request{Op: "chatUpload", ProjectID: s.testProjectID()}, Thread: thread, Value: `[{"name":"note.html","size":3},{"name":"fake.png","size":3}]`}
	start := func() string {
		var result struct{ Upload string }
		if json.Unmarshal(s.Handle(t.Context(), encode(begin)), &result) != nil || result.Upload == "" {
			t.Fatal("no upload")
		}
		return result.Upload
	}
	part := begin
	part.Upload = start()
	part.Value = "YWJjZGVm"
	phoneCall(t, s, part, true)
	send := command{request: request{Op: "send"}, Thread: thread, Upload: part.Upload}
	phoneCall(t, s, send, false)
	if paths, err := filepath.Glob(filepath.Join(dir, ".chat-attachments-*", "*")); err != nil || len(paths) != 0 {
		t.Fatal("partial files retained")
	}
	phoneCall(t, s, send, false)
	part.Upload = start()
	s.access.revoke()
	phoneCall(t, s, part, false)
	if s.access.upload != nil {
		t.Fatal("revocation retained upload")
	}
}
