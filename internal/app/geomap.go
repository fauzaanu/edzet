package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path"

	"edzet/internal/ai"
	"edzet/internal/spreadsheets"
	"edzet/internal/spreadsheets/geomaps"
)

// MaxMapAssetBytes matches geomaps.MaxBytes (8 MiB) for local GeoJSON assets.
const MaxMapAssetBytes = geomaps.MaxBytes

// withMapAssetLoader attaches a workspace-confined local GeoJSON loader bound
// strictly to projectID's authorized folder.
func (w *Workspace) withMapAssetLoader(ctx context.Context, projectID string) context.Context {
	return spreadsheets.WithMapAssetLoader(ctx, func(callCtx context.Context, assetPath string) ([]byte, error) {
		return w.loadProjectMapAsset(callCtx, projectID, assetPath)
	})
}

// loadProjectMapAsset reads a project-relative GeoJSON file strictly confined
// to the authorized project folder on disk. It rejects URLs, path traversal,
// symlinks escaping the project root, non-regular files, and files > 8 MiB.
func (w *Workspace) loadProjectMapAsset(ctx context.Context, projectID, assetPath string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := spreadsheets.ValidateMapAssetPath(assetPath); err != nil {
		return nil, invalid("%s", err)
	}
	if grant, ok := ai.GrantOptionsFromContext(ctx); ok && grant.ProjectID != "" && grant.ProjectID != projectID {
		return nil, invalid("map asset is outside this run's project")
	}
	folder, err := w.SidebarFolder(ctx, projectID)
	if err != nil {
		return nil, invalid("local map assets require an open project folder in the sidebar")
	}
	root, err := os.OpenRoot(folder.Path)
	if err != nil {
		return nil, invalid("cannot open project folder for map asset")
	}
	defer root.Close()

	cleanPath := path.Clean(assetPath)
	f, err := root.Open(cleanPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, invalid("map asset %q was not found in the project folder", cleanPath)
		}
		return nil, invalid("map asset %q is not readable within the project folder", cleanPath)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, invalid("cannot inspect map asset %q", cleanPath)
	}
	if !info.Mode().IsRegular() {
		return nil, invalid("map asset %q must be a regular file", cleanPath)
	}
	if info.Size() > MaxMapAssetBytes {
		return nil, invalid("map asset %q exceeds the %d MiB size limit", cleanPath, MaxMapAssetBytes>>20)
	}

	data, err := io.ReadAll(io.LimitReader(f, MaxMapAssetBytes+1))
	if err != nil {
		return nil, invalid("cannot read map asset %q", cleanPath)
	}
	if len(data) > MaxMapAssetBytes {
		return nil, invalid("map asset %q exceeds the %d MiB size limit", cleanPath, MaxMapAssetBytes>>20)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return data, nil
}
