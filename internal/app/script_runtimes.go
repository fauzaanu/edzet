package app

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"edzet/internal/model"
	"edzet/internal/spreadsheets"
)

// WorkbookScriptTrust reports whether a spreadsheet document is locally trusted
// to execute script formulas (=GO, =PYTHON, =PY, =R).
type WorkbookScriptTrust struct {
	DocumentID string `json:"documentId"`
	Trusted    bool   `json:"trusted"`
}

// ScriptCellDiagnostic captures per-cell execution output or errors from one
// trusted workbook script evaluation pass.
type ScriptCellDiagnostic struct {
	Sheet     string `json:"sheet"`
	Cell      string `json:"cell"`
	Lang      string `json:"lang"`
	Error     string `json:"error,omitempty"`
	Stdout    string `json:"stdout,omitempty"`
	RuntimeMs int64  `json:"runtimeMs,omitempty"`
}

// EvaluateWorkbookScriptsResult returns the updated script cache and per-cell
// diagnostics from evaluating a workbook's script formulas.
type EvaluateWorkbookScriptsResult struct {
	DocumentID  string                               `json:"documentId"`
	Trusted     bool                                 `json:"trusted"`
	Evaluated   int                                  `json:"evaluated"`
	ScriptCache map[string]spreadsheets.ScriptResult `json:"scriptCache"`
	Diagnostics []ScriptCellDiagnostic               `json:"diagnostics,omitempty"`
}

// ScriptRuntimes returns the Edzet-managed script runtime manager rooted under
// <appDataDir>/runtimes.
func (w *Workspace) ScriptRuntimes() *spreadsheets.RuntimeManager {
	w.scriptRuntimesMu.Lock()
	defer w.scriptRuntimesMu.Unlock()
	if w.scriptRuntimes == nil {
		rootDir := ""
		if w.store != nil && w.store.Dir() != "" {
			rootDir = filepath.Join(w.store.Dir(), "runtimes")
		}
		w.scriptRuntimes = spreadsheets.NewRuntimeManager(spreadsheets.RuntimeManagerOptions{
			RootDir: rootDir,
		})
	}
	return w.scriptRuntimes
}

// SetScriptRuntimeManager overrides the runtime manager (primarily for tests).
func (w *Workspace) SetScriptRuntimeManager(m *spreadsheets.RuntimeManager) {
	w.scriptRuntimesMu.Lock()
	defer w.scriptRuntimesMu.Unlock()
	w.scriptRuntimes = m
}

func mapRuntimeErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, spreadsheets.ErrRuntimeValidation) {
		return &model.Error{Code: model.ErrValidation, Message: err.Error()}
	}
	return err
}

// GetScriptRuntimeStatus returns the runtime and library inventory.
func (w *Workspace) GetScriptRuntimeStatus(ctx context.Context) (spreadsheets.ScriptRuntimeStatus, error) {
	return w.ScriptRuntimes().Status(ctx), nil
}

// InstallScriptRuntime downloads, verifies, and installs a managed runtime.
func (w *Workspace) InstallScriptRuntime(ctx context.Context, runtimeID string) (spreadsheets.ScriptRuntimeStatus, error) {
	st, err := w.ScriptRuntimes().InstallRuntime(ctx, runtimeID)
	return st, mapRuntimeErr(err)
}

// RemoveScriptRuntime removes a managed runtime from <appDataDir>/runtimes.
func (w *Workspace) RemoveScriptRuntime(ctx context.Context, runtimeID string) (spreadsheets.ScriptRuntimeStatus, error) {
	st, err := w.ScriptRuntimes().RemoveRuntime(ctx, runtimeID)
	return st, mapRuntimeErr(err)
}

// InstallScriptLibrary installs one hardcoded allowlisted data library.
func (w *Workspace) InstallScriptLibrary(ctx context.Context, runtimeID, libraryID string) (spreadsheets.ScriptRuntimeStatus, error) {
	st, err := w.ScriptRuntimes().InstallLibrary(ctx, runtimeID, libraryID)
	return st, mapRuntimeErr(err)
}

// InstallCustomScriptLibrary installs one user-approved registry package.
func (w *Workspace) InstallCustomScriptLibrary(ctx context.Context, runtimeID, packageSpec string, approved bool) (spreadsheets.ScriptRuntimeStatus, error) {
	st, err := w.ScriptRuntimes().InstallCustomLibrary(ctx, runtimeID, packageSpec, approved)
	return st, mapRuntimeErr(err)
}

// RemoveScriptLibrary removes a curated or custom library from a managed runtime.
func (w *Workspace) RemoveScriptLibrary(ctx context.Context, runtimeID, libraryID string) (spreadsheets.ScriptRuntimeStatus, error) {
	st, err := w.ScriptRuntimes().RemoveLibrary(ctx, runtimeID, libraryID)
	return st, mapRuntimeErr(err)
}

// GetWorkbookScriptTrust reports local script execution trust for docID.
func (w *Workspace) GetWorkbookScriptTrust(ctx context.Context, docID string) (WorkbookScriptTrust, error) {
	if _, _, err := w.spreadsheet(ctx, docID); err != nil {
		return WorkbookScriptTrust{}, err
	}
	trusted, err := w.store.GetScriptWorkbookTrust(ctx, docID)
	if err != nil {
		return WorkbookScriptTrust{}, err
	}
	return WorkbookScriptTrust{DocumentID: docID, Trusted: trusted}, nil
}

// SetWorkbookScriptTrust updates local script execution trust for docID.
func (w *Workspace) SetWorkbookScriptTrust(ctx context.Context, docID string, trusted bool) (WorkbookScriptTrust, error) {
	if _, _, err := w.spreadsheet(ctx, docID); err != nil {
		return WorkbookScriptTrust{}, err
	}
	if err := w.store.SetScriptWorkbookTrust(ctx, docID, trusted); err != nil {
		return WorkbookScriptTrust{}, err
	}
	return WorkbookScriptTrust{DocumentID: docID, Trusted: trusted}, nil
}

// EvaluateWorkbookScripts checks Edzet's local trust store for docID. If the
// workbook is untrusted, it returns Trusted=false without executing any script
// code. If trusted, it evaluates all script formulas via the built-in Go
// sandbox and Edzet-managed runtimes and returns the updated ScriptCache and
// per-cell diagnostics.
func (w *Workspace) EvaluateWorkbookScripts(ctx context.Context, docID string, wb *spreadsheets.Workbook) (EvaluateWorkbookScriptsResult, error) {
	if strings.TrimSpace(docID) == "" {
		return EvaluateWorkbookScriptsResult{}, invalid("spreadsheet id is required")
	}
	_, storedWB, err := w.spreadsheet(ctx, docID)
	if err != nil {
		return EvaluateWorkbookScriptsResult{}, err
	}
	if wb == nil {
		wb = storedWB
	}

	trusted, err := w.store.GetScriptWorkbookTrust(ctx, docID)
	if err != nil {
		return EvaluateWorkbookScriptsResult{}, err
	}
	if !trusted {
		existing := map[string]spreadsheets.ScriptResult{}
		for k, v := range wb.ScriptCache {
			existing[k] = v
		}
		return EvaluateWorkbookScriptsResult{
			DocumentID:  docID,
			Trusted:     false,
			Evaluated:   0,
			ScriptCache: existing,
		}, nil
	}

	baseRunner := w.ScriptRuntimes().ScriptRunner(ctx)
	nextCache := map[string]spreadsheets.ScriptResult{}
	var diagnostics []ScriptCellDiagnostic
	evaluated := 0

	trackedRunner := func(req spreadsheets.ScriptRequest) spreadsheets.ScriptResult {
		res := baseRunner(req)
		evaluated++
		if res.Error != "" || res.Stdout != "" {
			diagnostics = append(diagnostics, ScriptCellDiagnostic{
				Sheet:     req.Sheet,
				Cell:      req.Cell,
				Lang:      req.Lang,
				Error:     res.Error,
				Stdout:    res.Stdout,
				RuntimeMs: res.RuntimeMs,
			})
		}
		return res
	}

	eval := spreadsheets.NewEvaluatorWithOptions(wb, spreadsheets.EvalOptions{
		ScriptCache:  nextCache,
		ScriptRunner: trackedRunner,
	})
	for i := range wb.Sheets {
		if wb.Sheets[i] != nil {
			eval.EvaluateSheet(i)
		}
	}

	return EvaluateWorkbookScriptsResult{
		DocumentID:  docID,
		Trusted:     true,
		Evaluated:   evaluated,
		ScriptCache: nextCache,
		Diagnostics: diagnostics,
	}, nil
}
