package desktop

import (
	"context"
	"sync"

	"edzet/internal/app"
	"edzet/internal/model"
)

// Only the host Files tree may list metadata (including disabled formats).
func (s *WorkspaceService) ListPluginFiles(ctx context.Context, project string) ([]app.PluginVaultFile, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.ListPluginFiles(ctx, project)
}

func (s *PluginHostService) RegisterFileFormat(ctx context.Context, token, id string) error {
	session, err := s.session(ctx, token, workspaceRead)
	if err != nil {
		return err
	}
	return s.plugins.Sessions().RegisterFileFormat(session, id)
}

func (s *PluginHostService) UnregisterFileFormat(ctx context.Context, token, id string) error {
	session, err := s.session(ctx, token, workspaceRead)
	if err != nil {
		return err
	}
	s.plugins.Sessions().UnregisterFileFormat(session, id)
	return nil
}

func (s *PluginHostService) files(ctx context.Context, token, id, permission string) (app.PluginFiles, error) {
	session, err := s.session(ctx, token, permission)
	if err != nil {
		return app.PluginFiles{}, err
	}
	spec, err := s.plugins.Sessions().FileFormat(session, id)
	if err != nil {
		return app.PluginFiles{}, err
	}
	return app.PluginFiles{Workspace: s.workspace, Session: session, Spec: spec}, nil
}

func (s *PluginHostService) ReadVaultFile(ctx context.Context, token, id, name string) (app.PluginFileContent, error) {
	files, err := s.files(ctx, token, id, workspaceRead)
	if err != nil {
		return app.PluginFileContent{}, err
	}
	return files.Read(ctx, name)
}

func (s *PluginHostService) CreateVaultFile(ctx context.Context, token, id, name, base64 string) (app.PluginVaultFile, error) {
	files, err := s.files(ctx, token, id, workspaceWrite)
	if err != nil {
		return app.PluginVaultFile{}, err
	}
	return files.Write(ctx, name, base64, "", true)
}

func (s *PluginHostService) SaveVaultFile(ctx context.Context, token, id, name, base64, expectedRevision string) (app.PluginVaultFile, error) {
	files, err := s.files(ctx, token, id, workspaceWrite)
	if err != nil {
		return app.PluginVaultFile{}, err
	}
	if expectedRevision == "" {
		return app.PluginVaultFile{}, &model.Error{Code: model.ErrValidation, Message: "A file revision is required."}
	}
	return files.Write(ctx, name, base64, expectedRevision, false)
}

func (s *PluginHostService) MoveVaultFile(ctx context.Context, token, id, name, to, expectedRevision string) (app.PluginVaultFile, error) {
	files, err := s.files(ctx, token, id, workspaceWrite)
	if err != nil {
		return app.PluginVaultFile{}, err
	}
	return files.Move(ctx, name, to, expectedRevision)
}

func (s *PluginHostService) DeleteVaultFile(ctx context.Context, token, id, name, expectedRevision string) error {
	files, err := s.files(ctx, token, id, workspaceWrite)
	if err != nil {
		return err
	}
	return files.Delete(ctx, name, expectedRevision)
}

// The native close event cannot wait for a webview promise. Cancel it while
// an editor is mounted, then resume the user's original action after flush.
type pluginFileClose struct {
	mu                  sync.Mutex
	open, pending, quit bool
	resume              func(bool)
}

func GuardPluginFileClose(s *WorkspaceService, request func(), resume func(bool)) func(bool) bool {
	c := &s.fileClose
	c.resume = resume
	return func(quit bool) bool {
		c.mu.Lock()
		if !c.open {
			c.mu.Unlock()
			return true
		}
		notify := !c.pending
		c.pending = true
		c.quit = c.quit || quit
		c.mu.Unlock()
		if notify {
			go request()
		}
		return false
	}
}

func (s *WorkspaceService) SetPluginFileOpen(ctx context.Context, open bool) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	c := &s.fileClose
	c.mu.Lock()
	c.open = open
	c.mu.Unlock()
	return nil
}

func (s *WorkspaceService) FinishPluginFileClose(ctx context.Context, saved bool) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	c := &s.fileClose
	c.mu.Lock()
	pending, quit := c.pending, c.quit
	c.pending, c.quit = false, false
	if pending && saved {
		c.open = false
	}
	c.mu.Unlock()
	if pending && saved {
		go c.resume(quit)
	}
	return nil
}
