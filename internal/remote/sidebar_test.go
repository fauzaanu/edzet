package remote

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"edzet/internal/model"
)

func TestSidebarProjection(t *testing.T) {
	t.Parallel()
	w := workspace(t)
	f := openFolder(t, w)
	p := f.Workspace.ID
	d := create(t, w, p, model.DocumentNote, "private")
	web := create(t, w, p, model.DocumentBrowser, "")
	s, err := NewSession(w, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	s.access = &access{}
	q := command{request: request{Op: "sidebar", ProjectID: p}}
	icon := base64.StdEncoding.EncodeToString(make([]byte, 1024))
	checks := 3
	now := time.Now().UnixMilli()
	read := func(_ context.Context, project string, actions bool) []byte {
		if project != p || actions != s.allowed() {
			t.Fatal("incorrect scope")
		}
		data, _ := json.Marshal([]sidebarRow{
			{ID: "foreign", Save: "dirty", Active: true},
			{ID: d.ID, Version: d.Version + 1, Save: "failed"},
			{ID: d.ID, Version: d.Version, Active: true, Working: now, Save: "saving", Checks: &checks, Icons: []string{icon}},
			{ID: web.ID, Version: web.Version, Save: "https://private.invalid", Checks: &checks, Icons: []string{"https://private.invalid", strings.Repeat("!", 1368), icon}},
		})
		return data
	}
	for _, actions := range []bool{false, true} {
		s.access.enabled.Store(actions)
		data := s.sidebar(t.Context(), q, read)
		var reply struct{ Rows []sidebarRow }
		if json.Unmarshal(data, &reply) != nil || strings.Contains(string(data), "private") || len(reply.Rows) != map[bool]int{true: 2, false: 1}[actions] {
			t.Fatal("wrong projection")
		}
		row := reply.Rows[0]
		if row.ID != d.ID || !row.Active || row.Save != "saving" || row.Checks == nil || *row.Checks != 3 || len(row.Icons) > 0 || (row.Working == now) != actions {
			t.Fatal("wrong metadata")
		}
		if actions && (reply.Rows[1].Checks != nil || len(reply.Rows[1].Icons) != 1 || reply.Rows[1].Icons[0] != icon) {
			t.Fatal("wrong pixels")
		}
	}
	denied := func(context.Context, string, bool) []byte { t.Fatal("unexpected callback"); return nil }
	bad := q
	bad.DocumentID = d.ID
	if string(s.sidebar(t.Context(), bad, denied)) != string(failure("invalid")) {
		t.Fatal("extra argument accepted")
	}
	if string(s.sidebar(t.Context(), q, func(context.Context, string, bool) []byte { s.access.revoke(); return []byte("[]") })) != string(failure("denied")) {
		t.Fatal("revoked")
	}
	if string(s.sidebar(t.Context(), q, func(context.Context, string, bool) []byte { openFolder(t, w); return []byte("[]") })) != string(failure("denied")) {
		t.Fatal("switched")
	}
}

func TestSidebarEventScope(t *testing.T) {
	t.Parallel()
	var receive func(any)
	off := false
	read := SidebarEvents(func(fn func(any)) func() { receive = fn; return func() { off = true } }, func(name string, args ...any) bool {
		req := args[0].(map[string]any)
		if name != "remote:sidebar" || req["projectId"] != "p" || req["actions"] != false {
			t.Fatal("scope")
		}
		receive(map[string]any{"requestId": "wrong", "projectId": "p", "rows": "wrong"})
		receive(map[string]any{"requestId": req["requestId"], "projectId": "other", "rows": "wrong"})
		receive(map[string]any{"requestId": req["requestId"], "projectId": "p", "rows": "[]"})
		return false
	})
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if string(read(ctx, "p", false)) != "[]" || !off {
		t.Fatal("unexpected response or leaked listener")
	}
}
