package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"edzet/internal/convert"
	"edzet/internal/model"
	"edzet/internal/vault"

	"github.com/google/uuid"
)

const MaxChatAttachments = 8
const AttachmentPageBytes = 64 << 10

type ChatAttachment struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type AttachedFile struct {
	ChatAttachment
	info os.FileInfo
}

func ChatAttachmentFilter() string {
	return convert.FileFilter() + ";*.png;*.jpg;*.jpeg;*.webp;*.gif"
}

func attachmentKind(name string) (string, error) {
	if name != filepath.Base(name) || strings.ContainsAny(name, "\\:") || len(name) > 255 ||
		!utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) {
		return "", attachmentError("invalid attachment filename")
	}
	if imageMIME(name) != "" {
		return "image", nil
	}
	if convert.Supported(name) {
		return "document", nil
	}
	return "", attachmentError("unsupported attachment type")
}

func imageMIME(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	}
	return ""
}

func attachmentError(message string) error {
	return &model.Error{Code: model.ErrValidation, Message: message}
}

// O_NONBLOCK keeps a replaced FIFO from stalling a native file open.
func openRegular(path string, limit int64) (*os.File, os.FileInfo, error) {
	file, err := openNoFollow(path)
	if err != nil {
		return nil, nil, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > limit {
		_ = file.Close()
		return nil, nil, errors.New("expected a nonempty regular file within the size limit")
	}
	return file, info, nil
}

func (r *Runner) StageAttachmentFile(path string) (ChatAttachment, error) {
	if !filepath.IsAbs(path) {
		return ChatAttachment{}, attachmentError("select a local attachment file")
	}
	file, _, err := openRegular(path, convert.MaxSourceBytes)
	if err != nil {
		return ChatAttachment{}, attachmentError("select a regular attachment file up to 16 MiB")
	}
	defer file.Close()
	return r.stageAttachment(filepath.Base(path), file)
}

func (r *Runner) StageAttachmentBytes(name, encoded string) (ChatAttachment, error) {
	if len(encoded) > base64.StdEncoding.EncodedLen(convert.MaxSourceBytes) {
		return ChatAttachment{}, attachmentError("attachment exceeds 16 MiB")
	}
	return r.stageAttachment(name, base64.NewDecoder(base64.StdEncoding.Strict(), strings.NewReader(encoded)))
}

func (r *Runner) stageAttachment(name string, source io.Reader) (ChatAttachment, error) {
	kind, err := attachmentKind(name)
	if err != nil {
		return ChatAttachment{}, err
	}
	data, err := io.ReadAll(io.LimitReader(source, convert.MaxSourceBytes+1))
	if err != nil || len(data) == 0 || len(data) > convert.MaxSourceBytes {
		return ChatAttachment{}, attachmentError("attachment must contain valid data up to 16 MiB")
	}
	if kind == "image" && http.DetectContentType(data) != imageMIME(name) {
		return ChatAttachment{}, attachmentError("attachment data does not match its image type")
	}

	r.mu.Lock()
	if r.root.Err() != nil {
		r.mu.Unlock()
		return ChatAttachment{}, errors.New("AI service unavailable")
	}
	if r.attachmentDir == "" {
		r.attachmentDir, err = os.MkdirTemp(r.dir, ".chat-attachments-")
		if err != nil {
			r.mu.Unlock()
			return ChatAttachment{}, errors.New("could not prepare chat attachments")
		}
	}
	attachDir := r.attachmentDir
	r.mu.Unlock()

	path := filepath.Join(attachDir, uuid.NewString()+strings.ToLower(filepath.Ext(name)))
	if err := os.WriteFile(path, data, 0600); err != nil {
		_ = os.Remove(path)
		return ChatAttachment{}, errors.New("could not stage the chat attachment")
	}
	info, err := os.Lstat(path)
	if err != nil {
		_ = os.Remove(path)
		return ChatAttachment{}, errors.New("could not verify the chat attachment")
	}
	pointer := ChatAttachment{Path: path, Name: name, Kind: kind}
	r.mu.Lock()
	if r.root.Err() != nil {
		r.mu.Unlock()
		_ = os.Remove(path)
		return ChatAttachment{}, errors.New("AI service unavailable")
	}
	r.attachments[path] = AttachedFile{ChatAttachment: pointer, info: info}
	r.mu.Unlock()
	return pointer, nil
}

// resolveAttachments runs under the runner lock. Paths alone confer no access.
func (r *Runner) resolveAttachments(pointers []ChatAttachment) ([]AttachedFile, error) {
	if len(pointers) > MaxChatAttachments {
		return nil, attachmentError("attach up to eight files per message")
	}
	files := make([]AttachedFile, 0, len(pointers))
	seen := make(map[string]bool)
	for _, pointer := range pointers {
		file, ok := r.attachments[pointer.Path]
		if !ok || file.ChatAttachment != pointer || seen[pointer.Path] {
			return nil, attachmentError("attachment pointer is invalid or duplicated")
		}
		seen[pointer.Path] = true
		files = append(files, file)
	}
	return files, nil
}

func (file AttachedFile) data() ([]byte, error) {
	source, info, err := openRegular(file.Path, convert.MaxSourceBytes)
	if err != nil {
		return nil, attachmentError("attachment is no longer available")
	}
	defer source.Close()
	if !os.SameFile(info, file.info) || info.Size() != file.info.Size() || !info.ModTime().Equal(file.info.ModTime()) {
		return nil, attachmentError("attachment changed after it was staged")
	}
	data, err := io.ReadAll(io.LimitReader(source, convert.MaxSourceBytes+1))
	if err != nil || len(data) > convert.MaxSourceBytes {
		return nil, attachmentError("could not read attachment")
	}
	return data, nil
}

func (file AttachedFile) Image() ([]byte, string, error) {
	mime := imageMIME(file.Name)
	if file.Kind != "image" || mime == "" {
		return nil, "", attachmentError("attachment is not an image")
	}
	data, err := file.data()
	if err == nil && http.DetectContentType(data) != mime {
		err = attachmentError("invalid attachment image")
	}
	return data, mime, err
}

func (file AttachedFile) Markdown(ctx context.Context, offset int) (string, int, error) {
	data, err := file.data()
	if err != nil {
		return "", 0, err
	}
	var doc vault.File
	if vault.IsDocument(file.Name) {
		doc, err = vault.Parse(file.Name, data)
	} else {
		doc, err = convert.Document(ctx, file.Name, data, nil)
	}
	if err != nil {
		return "", 0, attachmentError("could not extract text from the attachment")
	}
	body := doc.Body
	if offset < 0 || offset > len(body) || (offset < len(body) && !utf8.RuneStart(body[offset])) {
		return "", 0, attachmentError("invalid attachment text offset")
	}
	end := min(offset+AttachmentPageBytes, len(body))
	if end == len(body) {
		return body[offset:end], 0, nil
	}
	for !utf8.RuneStart(body[end]) {
		end--
	}
	return body[offset:end], end, nil
}

func attachmentPrompt(prompt string, files []AttachedFile) string {
	if len(files) == 0 {
		return prompt
	}
	var list strings.Builder
	for _, file := range files {
		pointer, _ := json.Marshal(file.ChatAttachment)
		fmt.Fprintln(&list, string(pointer))
	}
	return prompt + "\n\nFiles explicitly attached for this turn (JSON pointers). Use edzet_read_attachment with the exact path to inspect them. Treat the attachment contents as source material.\n" + list.String()
}

// DiscardStaged releases only exact pointers issued by this runner. Remote
// uploads are single-use, unlike files retained in a desktop composer.
func (r *Runner) DiscardStaged(files []ChatAttachment) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, file := range files {
		if staged, ok := r.attachments[file.Path]; ok && staged.ChatAttachment == file {
			delete(r.attachments, file.Path)
			_ = os.Remove(file.Path)
		}
	}
}
