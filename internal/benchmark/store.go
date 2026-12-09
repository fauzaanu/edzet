package benchmark

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

func joinBenchmarks(appData string) string { return filepath.Join(appData, "benchmarks") }

const (
	runsDir     = "runs"
	workDir     = "work"
	fenvaruDir  = "datasets/fenvaru"
	maxRunBytes = 64 << 20
)

var safeRunID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,63}$`)

// storedRun is a run as saved in runs/<id>.json. It carries its own items so
// it can be read and resumed without the dataset.
type storedRun struct {
	ID         string       `json:"id"`
	Status     RunStatus    `json:"status"`
	CreatedAt  string       `json:"createdAt"`
	UpdatedAt  string       `json:"updatedAt"`
	FinishedAt string       `json:"finishedAt,omitempty"`
	Config     RunConfig    `json:"config"`
	Items      []Item       `json:"items"`
	Results    []ItemResult `json:"results"`
	Pairs      []storedPair `json:"pairs"`
	Error      string       `json:"error,omitempty"`
}

// storage is the benchmarks folder, confined by os.Root.
type storage struct{ dir string }

func (s storage) open() (*os.Root, error) {
	if err := os.MkdirAll(s.dir, 0700); err != nil {
		return nil, unavailable("benchmark folder could not be created")
	}
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return nil, unavailable("benchmark folder could not be opened")
	}
	return root, nil
}

// writeAtomic replaces name through a sibling temporary file.
func writeAtomic(root *os.Root, name string, data []byte) error {
	failed := unavailable("benchmark file could not be written")
	dir := path.Dir(name)
	if err := root.MkdirAll(dir, 0700); err != nil {
		return failed
	}
	suffix := make([]byte, 8)
	if _, err := rand.Read(suffix); err != nil {
		return failed
	}
	temporary := path.Join(dir, ".write-"+hex.EncodeToString(suffix))
	file, err := root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return failed
	}
	_, err = file.Write(data)
	if err = errors.Join(err, file.Close()); err == nil {
		err = root.Rename(temporary, name)
	}
	if err != nil {
		_ = root.Remove(temporary)
		return failed
	}
	return nil
}

func (s storage) write(name string, data []byte) error {
	root, err := s.open()
	if err != nil {
		return err
	}
	defer root.Close()
	return writeAtomic(root, name, data)
}

// read returns fs.ErrNotExist for a missing file.
func (s storage) read(name string, limit int64) ([]byte, error) {
	root, err := s.open()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("file is too large")
	}
	return data, nil
}

func runFile(id string) string { return path.Join(runsDir, id+".json") }

func (s storage) saveRun(run *storedRun) error {
	if !safeRunID.MatchString(run.ID) {
		return invalid("invalid benchmark run id")
	}
	data, err := json.Marshal(run)
	if err != nil {
		return unavailable("benchmark run could not be saved")
	}
	return s.write(runFile(run.ID), data)
}

func (s storage) loadRun(id string) (*storedRun, error) {
	if !safeRunID.MatchString(id) {
		return nil, invalid("invalid benchmark run id")
	}
	data, err := s.read(runFile(id), maxRunBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, notFound("benchmark run not found")
	}
	if err != nil {
		return nil, unavailable("benchmark run could not be read")
	}
	var run storedRun
	if json.Unmarshal(data, &run) != nil || run.ID != id {
		return nil, unavailable("benchmark run file is damaged")
	}
	return &run, nil
}

// runIDs lists the saved runs.
func (s storage) runIDs() ([]string, error) {
	root, err := s.open()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), runsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, unavailable("benchmark runs could not be listed")
	}
	var ids []string
	for _, entry := range entries {
		if id, ok := strings.CutSuffix(entry.Name(), ".json"); ok && !entry.IsDir() && safeRunID.MatchString(id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (s storage) deleteRun(id string) error {
	if !safeRunID.MatchString(id) {
		return invalid("invalid benchmark run id")
	}
	root, err := s.open()
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.Remove(runFile(id)); errors.Is(err, fs.ErrNotExist) {
		return notFound("benchmark run not found")
	} else if err != nil {
		return unavailable("benchmark run could not be deleted")
	}
	return nil
}

func (s storage) remove(name string) error {
	root, err := s.open()
	if err != nil {
		return err
	}
	defer root.Close()
	return root.Remove(name)
}

// workspace makes the empty working directory of a run and returns its path
// and a function that removes it.
func (s storage) workspace(id string) (string, func(), error) {
	if !safeRunID.MatchString(id) {
		return "", nil, invalid("invalid benchmark run id")
	}
	root, err := s.open()
	if err != nil {
		return "", nil, err
	}
	defer root.Close()
	name := path.Join(workDir, id)
	if err := errors.Join(root.RemoveAll(name), root.MkdirAll(name, 0700)); err != nil {
		return "", nil, unavailable("benchmark working folder could not be created")
	}
	return filepath.Join(s.dir, workDir, id), func() {
		if root, err := s.open(); err == nil {
			defer root.Close()
			_ = root.RemoveAll(name)
		}
	}, nil
}
