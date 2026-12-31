package desktop

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"edzet/internal/app"
	"edzet/internal/mcp"
	"edzet/internal/model"
	"edzet/internal/vault"
)

type WorkspaceService struct {
	core
	fileClose  pluginFileClose
	workspace  *app.Workspace
	appearance *mcp.AppearanceBridge
	pickFolder func(context.Context) (string, error)
	pickFile   func(ctx context.Context, kind, pattern string) (string, error)
	revealPath func(string) error
	openPath   func(string) error
}

func NewWorkspaceService(gate *CoreGate, workspace *app.Workspace, appearance *mcp.AppearanceBridge, pickFolder func(context.Context) (string, error), pickFile func(ctx context.Context, kind, pattern string) (string, error)) *WorkspaceService {
	return &WorkspaceService{core: core{gate}, workspace: workspace, appearance: appearance, pickFolder: pickFolder, pickFile: pickFile}
}

// TakeAppearanceRequest claims a single desktop request by its event ID.
func (s *WorkspaceService) TakeAppearanceRequest(ctx context.Context, callID string) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	return s.appearance.Take(callID)
}

func (s *WorkspaceService) ResolveAppearance(ctx context.Context, callID, resultJSON, failure string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.appearance.Resolve(callID, resultJSON, failure)
}

func (s *WorkspaceService) GetOpenFolder(ctx context.Context) (model.OpenFolder, error) {
	if err := s.check(ctx); err != nil {
		return model.OpenFolder{}, err
	}
	// An empty sidebar is a valid desktop state. Operations that need a
	// vault still use the domain method directly and fail when none is open.
	// Read the active folder via the lock-free atomic snapshot and fetch fresh
	// project metadata via the concurrent SQLite read pool so file navigation
	// never blocks behind vaultMu during agent disk/SQLite writes.
	path, project, ok := s.workspace.ActiveProjectSnapshot()
	if !ok {
		return model.OpenFolder{}, nil
	}
	latest, err := s.workspace.GetProject(ctx, project.ID)
	if err != nil {
		return model.OpenFolder{}, err
	}
	return model.OpenFolder{Path: path, Name: filepath.Base(path), Workspace: latest}, nil
}

func (s *WorkspaceService) OpenFolder(ctx context.Context, path string) (*model.OpenFolder, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	if path == "" {
		if s.pickFolder == nil {
			return nil, &model.Error{Code: model.ErrUnavailable, Message: "folder picker is unavailable"}
		}
		var err error
		path, err = s.pickFolder(ctx)
		if err != nil || path == "" {
			return nil, err
		}
	}
	folder, err := s.workspace.OpenFolder(ctx, path)
	return &folder, err
}

func (s *WorkspaceService) PickMedia(ctx context.Context, kind string) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	pattern := vault.MediaFilter(kind)
	if pattern == "" {
		return "", &model.Error{Code: model.ErrValidation, Message: "unsupported media kind"}
	}
	if s.pickFile == nil {
		return "", &model.Error{Code: model.ErrUnavailable, Message: "media picker is unavailable"}
	}
	vaultPath, _, ok := s.workspace.ActiveProjectSnapshot()
	if !ok {
		folder, err := s.workspace.GetOpenFolder(ctx)
		if err != nil {
			return "", err
		}
		vaultPath = folder.Path
	}
	filename, err := s.pickFile(ctx, kind, pattern)
	if err != nil || filename == "" {
		return "", err
	}
	return s.workspace.ImportMediaFile(vaultPath, filename, kind)
}

func (s *WorkspaceService) ImportDocument(ctx context.Context, folderID, sourcePath string) (*model.Document, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	var expectedVault string
	if sourcePath == "" {
		if s.pickFile == nil {
			return nil, &model.Error{Code: model.ErrUnavailable, Message: "document picker is unavailable"}
		}
		vaultPath, _, ok := s.workspace.ActiveProjectSnapshot()
		if !ok {
			folder, err := s.workspace.GetOpenFolder(ctx)
			if err != nil {
				return nil, err
			}
			vaultPath = folder.Path
		}
		expectedVault = vaultPath
		var err error
		sourcePath, err = s.pickFile(ctx, "Documents", app.ImportFilter())
		if err != nil || sourcePath == "" {
			return nil, err
		}
	}
	document, err := s.workspace.ImportDocument(ctx, folderID, sourcePath, expectedVault)
	if err != nil {
		return nil, err
	}
	return &document, nil
}

func (s *WorkspaceService) ImportDocumentBytes(ctx context.Context, folderID, filename, dataBase64 string) (model.Document, error) {
	if err := s.check(ctx); err != nil {
		return model.Document{}, err
	}
	return s.workspace.ImportDocumentBytes(ctx, folderID, filename, dataBase64)
}

func (s *WorkspaceService) ImportMediaBytes(ctx context.Context, filename, dataBase64 string) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	return s.workspace.ImportMediaBytes(filename, dataBase64)
}

// ListMedia lists the files in the open vault's assets folder and the documents that use them.
func (s *WorkspaceService) ListMedia(ctx context.Context) ([]model.MediaItem, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.ListMedia(ctx)
}

// DeleteMedia removes a file from assets/. Referenced files need force.
func (s *WorkspaceService) DeleteMedia(ctx context.Context, path string, force bool) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.workspace.DeleteMedia(ctx, path, force)
}

// ListFolderAssets lists all regular files in the open vault's .edzet-assets/ and assets/ folders.
func (s *WorkspaceService) ListFolderAssets(ctx context.Context) ([]vault.VaultAsset, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.ListFolderAssets(ctx)
}

// ListAllFolderFiles lists all non-internal regular files in the open vault root and 1-level visible subfolders.
func (s *WorkspaceService) ListAllFolderFiles(ctx context.Context) ([]vault.FolderEntry, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.ListAllFolderFiles(ctx)
}

// RevealVaultFile validates relPath is strictly confined inside the open vault and reveals it in the OS file manager.
func (s *WorkspaceService) RevealVaultFile(ctx context.Context, relPath string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	fullPath, err := s.workspace.ResolveVaultFile(relPath)
	if err != nil {
		return err
	}
	if s.revealPath != nil {
		return s.revealPath(fullPath)
	}
	return openExport(fullPath, true)
}

// OpenVaultFile validates relPath is strictly confined inside the open vault and opens it with the OS default app.
func (s *WorkspaceService) OpenVaultFile(ctx context.Context, relPath string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	fullPath, err := s.workspace.ResolveVaultFile(relPath)
	if err != nil {
		return err
	}
	if s.openPath != nil {
		return s.openPath(fullPath)
	}
	return openExport(fullPath, false)
}

// DeleteVaultAsset removes one regular file strictly confined to .edzet-assets/<name> or assets/<name>.
func (s *WorkspaceService) DeleteVaultAsset(ctx context.Context, relPath string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.workspace.DeleteVaultAsset(ctx, relPath)
}

func (s *WorkspaceService) ListRecentFolders(ctx context.Context) ([]string, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.ListRecentFolders(ctx)
}

func (s *WorkspaceService) FileChatCounts(ctx context.Context, projectID string) (map[string]int, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.FileChatCounts(ctx, projectID)
}

// ProjectCounts loads all visible sidebar summaries in one call.
func (s *WorkspaceService) ProjectCounts(ctx context.Context, ids []string) (map[string]model.ProjectCounts, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.ProjectCounts(ctx, ids)
}

// ListFolderCards lists the sidebar's opened folders in order, marking the active one.
func (s *WorkspaceService) ListFolderCards(ctx context.Context) ([]model.FolderCard, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.ListFolderCards(ctx)
}

// RemoveFolderCard takes a folder off the sidebar list without touching its files.
func (s *WorkspaceService) RemoveFolderCard(ctx context.Context, path string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.workspace.RemoveFolderCard(ctx, path)
}

func (s *WorkspaceService) RefreshVault(ctx context.Context) (model.WorkspaceChangedEvent, error) {
	if err := s.check(ctx); err != nil {
		return model.WorkspaceChangedEvent{}, err
	}
	return s.workspace.RefreshVault(ctx)
}

func (s *WorkspaceService) GetWorkspace(ctx context.Context) (model.Workspace, error) {
	if err := s.check(ctx); err != nil {
		return model.Workspace{}, err
	}
	return s.workspace.GetWorkspace(ctx)
}

func (s *WorkspaceService) UpdateProject(ctx context.Context, item model.Project, version int) (model.Project, error) {
	if err := s.check(ctx); err != nil {
		return model.Project{}, err
	}
	return s.workspace.UpdateProject(ctx, item, version)
}

func (s *WorkspaceService) ListFolders(ctx context.Context, projectID string, parentID *string) ([]model.Folder, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.ListFolders(ctx, projectID, parentID)
}

func (s *WorkspaceService) GetFolder(ctx context.Context, id string) (model.Folder, error) {
	if err := s.check(ctx); err != nil {
		return model.Folder{}, err
	}
	return s.workspace.GetFolder(ctx, id)
}

func (s *WorkspaceService) CreateFolder(ctx context.Context, item model.Folder) (model.Folder, error) {
	if err := s.check(ctx); err != nil {
		return model.Folder{}, err
	}
	return s.workspace.CreateFolder(ctx, item)
}

func (s *WorkspaceService) UpdateFolder(ctx context.Context, item model.Folder, version int) (model.Folder, error) {
	if err := s.check(ctx); err != nil {
		return model.Folder{}, err
	}
	return s.workspace.UpdateFolder(ctx, item, version)
}

func (s *WorkspaceService) DeleteFolder(ctx context.Context, id string, version int) (model.WorkspaceChangedEvent, error) {
	if err := s.check(ctx); err != nil {
		return model.WorkspaceChangedEvent{}, err
	}
	return s.workspace.DeleteFolder(ctx, id, version)
}

func (s *WorkspaceService) MoveFolder(ctx context.Context, move model.FolderMove) (model.Folder, error) {
	if err := s.check(ctx); err != nil {
		return model.Folder{}, err
	}
	return s.workspace.MoveFolder(ctx, move)
}

func (s *WorkspaceService) ReorderFolders(ctx context.Context, order model.SiblingOrder) ([]model.Folder, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.ReorderFolders(ctx, order)
}

func (s *WorkspaceService) GetSettings(ctx context.Context) ([]model.Setting, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.GetSettings(ctx)
}

func (s *WorkspaceService) UpdateSettings(ctx context.Context, updates []model.SettingUpdate) ([]model.Setting, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.UpdateSettings(ctx, updates)
}

func (s *WorkspaceService) ListSystemFonts(ctx context.Context, refresh bool) ([]model.SystemFont, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.ListSystemFonts(ctx, refresh)
}

func (s *WorkspaceService) Batch(ctx context.Context, commands []model.Command) (model.WorkspaceChangedEvent, error) {
	if err := s.check(ctx); err != nil {
		return model.WorkspaceChangedEvent{}, err
	}
	return s.workspace.Batch(ctx, commands)
}

func (s *WorkspaceService) GetMCPSetup(ctx context.Context) (model.MCPSetupInfo, error) {
	if err := s.check(ctx); err != nil {
		return model.MCPSetupInfo{}, err
	}
	exe, _ := os.Executable()
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	active, folders, err := mcp.FolderSummaries(ctx, s.workspace)
	if err != nil {
		return model.MCPSetupInfo{}, err
	}
	info := model.MCPSetupInfo{
		ExecutablePath: exe,
		Packaged:       mcp.IsPackagedExecutable(exe),
		Platform:       runtime.GOOS,
		DesktopRunning: true,
		ActiveFolder:   active,
		OpenFolders:    folders,
	}
	if err := mcp.ValidateExecutable(exe); err != nil {
		info.Issue = err.Error()
	}
	return info, nil
}

func (s *WorkspaceService) CheckMCPConnection(ctx context.Context) (model.MCPCheckResult, error) {
	if err := s.check(ctx); err != nil {
		return model.MCPCheckResult{}, err
	}
	exe, _ := os.Executable()
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	checkCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return mcp.CheckExecutableConnection(checkCtx, exe, mcp.ModeSearch), nil
}

func (s *WorkspaceService) ListImportSources(ctx context.Context, projectID string) ([]app.ImportSource, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	return s.workspace.ListImportSources(ctx, projectID)
}

func (s *WorkspaceService) ImportProjectFile(ctx context.Context, projectID, key string) (string, error) {
	if err := s.check(ctx); err != nil {
		return "", err
	}
	return s.workspace.ImportProjectFile(ctx, projectID, key)
}
