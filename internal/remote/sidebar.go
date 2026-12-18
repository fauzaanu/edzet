package remote

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"time"

	"edzet/internal/model"
)

// SidebarReader is installed on the desktop before accepting connections.
// The callback accepts only responses from a desktop window.
type SidebarReader func(context.Context, string, bool) []byte

func SidebarEvents(on func(func(any)) func(), emit func(string, ...any) bool) SidebarReader {
	return func(ctx context.Context, project string, actions bool) []byte {
		id := rand.Text()
		result := make(chan []byte, 1)
		off := on(func(data any) {
			ack, ok := data.(map[string]any)
			if !ok || ack["requestId"] != id || ack["projectId"] != project {
				return
			}
			raw, ok := ack["rows"].(string)
			if !ok || len(raw) > 256<<10 {
				return
			}
			select {
			case result <- []byte(raw):
			default:
			}
		})
		defer off()
		if emit("remote:sidebar", map[string]any{"requestId": id, "projectId": project, "actions": actions}) {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case rows := <-result:
			return rows
		}
	}
}

type sidebarRow struct {
	ID        string   `json:"id"`
	Version   int      `json:"version"`
	UpdatedAt string   `json:"updatedAt,omitempty"`
	Active    bool     `json:"active,omitempty"`
	Save      string   `json:"save,omitempty"`
	Working   int64    `json:"working,omitempty"`
	Checks    *int     `json:"checks,omitempty"`
	Icons     []string `json:"icons,omitempty"`
}

func (s *Session) sidebar(ctx context.Context, req command, read SidebarReader) []byte {
	if read == nil || !req.onlySidebarFields() {
		return failure("invalid")
	}
	ap, fail := s.requireProject(ctx, req.ProjectID)
	if fail != nil {
		return fail
	}
	poll, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	var rows []sidebarRow
	allowed := s.allowed()
	raw := read(poll, ap.project.ID, allowed)
	if poll.Err() != nil || len(raw) > 256<<10 || json.Unmarshal(raw, &rows) != nil || rows == nil {
		return failure("unavailable")
	}
	// Re-resolve membership and revision without loading full document bodies.
	docs, err := s.workspace.ListProjectDocumentSummaries(ctx, ap.project.ID)
	if err != nil {
		return failure("unavailable")
	}
	out := sidebarRows(ap.project.ID, docs, rows, allowed, time.Now().UnixMilli())
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
	}
	if allowed && !s.allowed() {
		return failure("denied")
	}
	rev := sidebarRev(ap.project.ID, out)
	if req.Rev != "" && req.Rev == rev {
		return encode(map[string]any{"ok": true, "unchanged": true, "rev": rev})
	}
	return encode(map[string]any{"ok": true, "projectId": ap.project.ID, "rev": rev, "rows": out})
}

func sidebarRev(projectID string, rows []sidebarRow) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(projectID))
	raw, _ := json.Marshal(rows)
	_, _ = h.Write(raw)
	return fmt.Sprintf("%016x", h.Sum64())
}

func sidebarRows(project string, docs []model.Document, rows []sidebarRow, actions bool, now int64) []sidebarRow {
	visible := make(map[string]model.Document, len(docs))
	for _, d := range docs {
		if d.ProjectID == project && d.ID != "" && d.DeletedAt == nil && supported(d.Kind) {
			visible[d.ID] = d
		}
	}
	out := []sidebarRow{}
	budget := 48
	for _, r := range rows {
		d, ok := visible[r.ID]
		if !ok || d.Version != r.Version {
			continue
		}
		delete(visible, r.ID)
		r.UpdatedAt = d.UpdatedAt
		switch r.Save {
		case "saving", "dirty", "failed", "conflict":
		default:
			r.Save = ""
		}
		if !actions || r.Working < 1 || r.Working > now {
			r.Working = 0
		}
		if r.Checks != nil && (*r.Checks < 0 || *r.Checks > 1000000 || !(markdownKind(d.Kind) || d.Kind == model.DocumentPresentation)) {
			r.Checks = nil
		}
		icons := r.Icons
		r.Icons = nil
		// Only fixed-size, locally rasterized RGBA pixels. No image containers,
		// metadata, browser addresses, tab names or remote image requests.
		if actions && d.Kind == model.DocumentBrowser {
			for _, icon := range icons {
				if budget == 0 || len(r.Icons) == 3 {
					break
				}
				if len(icon) != 1368 {
					continue
				}
				pixels, err := base64.StdEncoding.Strict().DecodeString(icon)
				if err == nil && len(pixels) == 1024 {
					r.Icons = append(r.Icons, base64.StdEncoding.EncodeToString(pixels))
					budget--
				}
			}
		}
		if r.Active || r.Save != "" || r.Working != 0 || r.Checks != nil || len(r.Icons) > 0 {
			out = append(out, r)
		}
	}
	return out
}
