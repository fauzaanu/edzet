package remote

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode"

	"edzet/internal/ai"
	"edzet/internal/chat"
	"github.com/google/uuid"
)

type composerService interface {
	StageChatAttachmentBytes(string, string) (ai.ChatAttachment, error)
	RemoteSkillNames() []string
	DiscardRemoteFiles([]ai.ChatAttachment)
}

type chatOptions struct {
	Mode   string    `json:"mode"`
	Names  *[]string `json:"names"`
	Agents *bool     `json:"agents"`
}

func (a *access) skills() []string {
	svc, ok := a.ai.(composerService)
	names := []string{}
	if ok {
		for _, n := range svc.RemoteSkillNames() {
			if len(names) >= 128 {
				break
			}
			if len(n) > 0 && len(n) <= 80 && activityRedact(n) == n && !strings.ContainsFunc(n, func(r rune) bool {
				return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("._-", r)
			}) {
				names = append(names, n)
			}
		}
	}
	return names
}

func (a *access) threadOptions(t chat.Thread) chatOptions {
	var names *[]string
	if t.SkillNames != nil {
		selected := []string{}
		for _, n := range a.skills() {
			if slices.Contains(*t.SkillNames, n) {
				selected = append(selected, n)
			}
		}
		names = &selected
	}
	return chatOptions{Mode: t.SkillMode, Names: names, Agents: &t.SubagentsOn}
}

func (a *access) options(raw string, t *chat.Thread) (*bool, bool) {
	if raw == "" {
		return nil, true
	}
	var o chatOptions
	if json.Unmarshal([]byte(raw), &o) != nil || o.Agents == nil || !chat.ValidSkillMode(o.Mode) || (o.Mode == "manual") != (o.Names != nil) {
		return nil, false
	}
	if o.Names != nil {
		allowed := a.skills()
		for i, n := range *o.Names {
			if !slices.Contains(allowed, n) || slices.Contains((*o.Names)[:i], n) {
				return nil, false
			}
		}
	}
	t.SkillMode, t.SkillNames = o.Mode, o.Names
	return o.Agents, true
}

const (
	maxUpload            = 8 << 20
	maxBinaryUploadChunk = 256 << 10
)

type phoneFile struct {
	Name string `json:"name"`
	Size int    `json:"size"`
}

type chatUpload struct {
	token, thread, document string
	peer                    context.Context
	files                   []phoneFile
	size                    int
	data                    []byte
	timer                   *time.Timer
}

func safeFileName(n string) bool {
	return n != "" && len(n) <= 200 && !strings.ContainsAny(n, "/\\:") && !strings.ContainsFunc(n, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) && activityRedact(n) == n
}

// One transient batch per grant. The original encrypted peer, thread and
// document must all match. An interrupted upload never stages desktop files.
// Supports both legacy base64 chunks in q.Value and raw binary 0x02 chunks up
// to 256 KiB when q.Binary is true.
func (a *access) uploadPart(peer context.Context, q command, bin []byte) []byte {
	if _, ok := a.ai.(composerService); !ok {
		return failure("unavailable")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.enabled.Load() || peer.Err() != nil {
		return failure("denied")
	}
	if q.Upload == "" {
		if q.Offset != 0 || len(bin) > 0 || q.Binary {
			return failure("invalid")
		}
		var files []phoneFile
		if json.Unmarshal([]byte(q.Value), &files) != nil || len(files) == 0 || len(files) > ai.MaxChatAttachments {
			return failure("invalid")
		}
		u := &chatUpload{peer: peer, token: uuid.NewString(), thread: q.Thread, document: q.DocumentID, files: files}
		for _, f := range files {
			if !safeFileName(f.Name) || f.Size <= 0 || f.Size > maxUpload-u.size {
				return failure("invalid")
			}
			u.size += f.Size
		}
		if a.upload != nil {
			a.upload.timer.Stop()
		}
		a.upload = u
		u.timer = time.AfterFunc(5*time.Minute, func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.upload == u {
				a.upload = nil
			}
		})
		return encode(map[string]any{"ok": true, "upload": u.token})
	}
	u := a.upload
	if !u.matches(peer, q) || q.Offset != len(u.data) {
		return failure("denied")
	}
	var b []byte
	if q.Binary || len(bin) > 0 {
		if !q.Binary || q.Value != "" || len(bin) == 0 || len(bin) > maxBinaryUploadChunk {
			return failure("invalid")
		}
		b = bin
	} else {
		var err error
		b, err = base64.StdEncoding.Strict().DecodeString(q.Value)
		if err != nil || len(b) == 0 {
			return failure("invalid")
		}
	}
	if len(b) > u.size-len(u.data) {
		return failure("invalid")
	}
	u.data = append(u.data, b...)
	return encode(map[string]bool{"ok": true})
}

func (u *chatUpload) matches(peer context.Context, q command) bool {
	return u != nil && u.peer == peer && u.token == q.Upload && u.thread == q.Thread && u.document == q.DocumentID
}

func (a *access) takeFiles(ctx, peer context.Context, q command) ([]ai.ChatAttachment, bool) {
	if q.Upload == "" {
		return nil, true
	}
	a.mu.Lock()
	u := a.upload
	if !u.matches(peer, q) || len(u.data) != u.size || !a.enabled.Load() {
		a.mu.Unlock()
		return nil, false
	}
	a.upload = nil
	u.timer.Stop()
	a.mu.Unlock()
	svc, ok := a.ai.(composerService)
	if !ok {
		return nil, false
	}
	var out []ai.ChatAttachment
	for _, f := range u.files {
		if ctx.Err() != nil {
			return out, false
		}
		file, err := svc.StageChatAttachmentBytes(f.Name, base64.StdEncoding.EncodeToString(u.data[:f.Size]))
		if err != nil {
			return out, false
		}
		out = append(out, file)
		u.data = u.data[f.Size:]
	}
	return out, true
}
