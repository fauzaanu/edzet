package remote

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"

	"edzet/internal/model"
)

// remoteProject is the safe wire projection of a known desktop project.
// Raw host filesystem paths are never included on the wire.
type remoteProject struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Documents int    `json:"documents"`
	Active    bool   `json:"active"`
}

func (q command) onlyProjectsFields() bool {
	if q.Op != "projects" {
		return false
	}
	cleared := q
	cleared.Op, cleared.RID = "", nil
	return reflect.ValueOf(cleared).IsZero()
}

func (q command) onlySwitchProjectFields() bool {
	if q.Op != "switchProject" {
		return false
	}
	cleared := q
	cleared.Op, cleared.ProjectID, cleared.RID = "", "", nil
	return reflect.ValueOf(cleared).IsZero()
}

func opaqueProjectID(cleanPath, dbID string) string {
	if dbID != "" {
		return dbID
	}
	sum := sha256.Sum256([]byte(cleanPath))
	return "v:" + hex.EncodeToString(sum[:])[:16]
}

// resolveKnownProjects enumerates valid desktop project folders (sidebar cards
// plus recent folders) without ever returning filesystem paths to the client.
// The returned map resolves opaque remote IDs back to verified local paths.
func (s *Session) resolveKnownProjects(ctx context.Context) ([]remoteProject, map[string]string, error) {
	cards, err := s.workspace.ListFolderCards(ctx)
	if err != nil {
		return nil, nil, err
	}
	recents, _ := s.workspace.ListRecentFolders(ctx)
	activePath, activeProj, hasActive := s.workspace.ActiveProjectSnapshot()
	var (
		activeClean string
		activeInfo  os.FileInfo
	)
	if hasActive && activePath != "" {
		activeClean = filepath.Clean(activePath)
		if fi, statErr := os.Stat(activeClean); statErr == nil && fi.IsDir() {
			activeInfo = fi
		}
	}

	seenClean := make(map[string]bool, len(cards)+len(recents))
	seenInfos := make([]os.FileInfo, 0, len(cards)+len(recents))
	isDuplicate := func(clean string, info os.FileInfo) bool {
		if seenClean[clean] {
			return true
		}
		for _, prev := range seenInfos {
			if os.SameFile(prev, info) {
				return true
			}
		}
		return false
	}
	isActiveDir := func(clean string, info os.FileInfo) bool {
		if !hasActive || activeClean == "" {
			return false
		}
		if clean == activeClean {
			return true
		}
		return activeInfo != nil && os.SameFile(activeInfo, info)
	}

	list := make([]remoteProject, 0, len(cards))
	byID := make(map[string]string, len(cards))

	addEntry := func(rawPath, dbID, fallbackName string, documents int) {
		if rawPath == "" {
			return
		}
		clean := filepath.Clean(rawPath)
		info, statErr := os.Stat(clean)
		if statErr != nil || !info.IsDir() {
			return
		}
		if isDuplicate(clean, info) {
			return
		}
		seenClean[clean] = true
		seenInfos = append(seenInfos, info)

		active := isActiveDir(clean, info)
		id := opaqueProjectID(clean, dbID)
		name := cmp.Or(fallbackName, filepath.Base(clean))
		if active {
			if activeProj.ID != "" {
				id = activeProj.ID
			}
			if activeProj.Name != "" {
				name = activeProj.Name
			}
		}
		list = append(list, remoteProject{
			ID:        id,
			Name:      name,
			Documents: documents,
			Active:    active,
		})
		byID[id] = clean
	}

	for _, card := range cards {
		if card.Missing {
			continue
		}
		addEntry(card.Path, card.ProjectID, card.Name, card.Documents)
	}
	for _, rpath := range recents {
		addEntry(rpath, "", filepath.Base(filepath.Clean(rpath)), 0)
	}
	if hasActive && activeClean != "" {
		addEntry(activeClean, activeProj.ID, activeProj.Name, 0)
	}
	return list, byID, nil
}

func (s *Session) handleProjects(ctx context.Context, req command) []byte {
	if !req.onlyProjectsFields() {
		return failure("invalid")
	}
	ap, hasActive := s.currentProject(ctx)
	list, _, err := s.resolveKnownProjects(ctx)
	if err != nil {
		return failure("unavailable")
	}
	activeID := ""
	if hasActive {
		activeID = ap.project.ID
	}
	for _, p := range list {
		if p.Active {
			activeID = p.ID
			break
		}
	}
	return encode(map[string]any{
		"ok":              true,
		"activeProjectId": activeID,
		"projects":        list,
	})
}

func (s *Session) handleSwitchProject(ctx context.Context, req command) []byte {
	if !req.onlySwitchProjectFields() {
		return failure("invalid")
	}
	if !s.allowed() || req.ProjectID == "" {
		return failure("denied")
	}
	_, byID, err := s.resolveKnownProjects(ctx)
	if err != nil {
		return failure("unavailable")
	}
	targetPath, ok := byID[req.ProjectID]
	if !ok {
		return failure("denied")
	}
	info, statErr := os.Stat(targetPath)
	if statErr != nil || !info.IsDir() {
		return failure("denied")
	}
	if ap, active := s.currentProject(ctx); active {
		if ap.project.ID == req.ProjectID || filepath.Clean(ap.path) == filepath.Clean(targetPath) {
			return encode(map[string]any{
				"ok":          true,
				"projectId":   ap.project.ID,
				"projectName": ap.project.Name,
			})
		}
	}
	var (
		opened    model.OpenFolder
		switchErr error
	)
	if s.switchProject != nil {
		opened, switchErr = s.switchProject(ctx, targetPath)
	} else {
		opened, switchErr = s.workspace.OpenFolder(ctx, targetPath)
	}
	if switchErr != nil {
		if errors.Is(switchErr, ErrSwitchBlocked) {
			return failure("blocked")
		}
		return failure("unavailable")
	}
	s.SyncActiveProject(opened.Path, opened.Workspace.ID)
	return encode(map[string]any{
		"ok":          true,
		"projectId":   opened.Workspace.ID,
		"projectName": opened.Workspace.Name,
	})
}
