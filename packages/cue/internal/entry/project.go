package entry

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/cue/internal/wave"
)

type project struct {
	ID        string            `json:"project"`
	Revision  string            `json:"revision"`
	Story     string            `json:"story,omitempty"`
	Brief     map[string]string `json:"brief,omitempty"`
	Scene     *scene            `json:"scene,omitempty"`
	Take      *wave.Info        `json:"take,omitempty"`
	Notes     []note            `json:"notes,omitempty"`
	Issue     *issue            `json:"issue,omitempty"`
	Frozen    []frozen          `json:"frozen,omitempty"`
	Policy    *policy           `json:"policy,omitempty"`
	Active    string            `json:"active_id,omitempty"`
	Receipts  []receipt         `json:"receipts,omitempty"`
	Reversals []reversal        `json:"reversals,omitempty"`
	Checks    []verification    `json:"checks,omitempty"`
	Direct    []directKey       `json:"direct,omitempty"`
	snapshot  [32]byte
	marker    string
}

func create(root string) (*project, *diagnostic) {
	if err := os.Mkdir(root, 0700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, &diagnostic{"PROJECT_EXISTS", "Use cue --project PATH next to resume or choose a new folder."}
		}
		return nil, &diagnostic{"CREATE_FAILED", "Choose a new folder in a writable directory."}
	}
	// Let the OS resolve any ".." after a symlink in the caller's path.
	dir, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, &diagnostic{"CREATE_FAILED", "Check access to the new production folder."}
	}
	dir = filepath.Join(dir, ".cue")
	p := &project{ID: rand.Text(), Revision: rand.Text()}
	data, err := json.Marshal(p)
	if err == nil {
		err = os.Mkdir(dir, 0700)
	}
	if err == nil {
		err = publish(filepath.Join(dir, "project.json"), data)
	}
	if err != nil {
		return nil, &diagnostic{"CREATE_FAILED", "Check space and permissions in the new production folder."}
	}
	return p, nil
}

func publish(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".pending-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func resolve(root string) (*project, *diagnostic) {
	explicit := root != ""
	missing := &diagnostic{"NO_PROJECT", "Use cue --project PATH next with the production root."}
	invalid := &diagnostic{"INVALID_PROJECT", "Check permissions and restore the selected .cue/project.json from a good copy."}
	if !explicit {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, invalid
		}
		root = cwd
	}
	root, err := filepath.EvalSymlinks(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, missing
	}
	if err != nil {
		return nil, invalid
	}
	for {
		// Resolve links to the root, but never follow a redirected metadata
		// directory or walk past a broken link into an enclosing production.
		dir := filepath.Join(root, ".cue")
		if info, err := os.Lstat(dir); err == nil {
			if !info.IsDir() {
				return nil, invalid
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, invalid
		}
		marker := filepath.Join(dir, "project.json")
		info, err := os.Lstat(marker)
		if err == nil {
			if !info.Mode().IsRegular() {
				return nil, invalid
			}
			data, err := os.ReadFile(marker)
			var p project
			if err != nil || !utf8.Valid(data) || json.Unmarshal(data, &p) != nil || !p.valid() {
				return nil, invalid
			}
			p.snapshot = sha256.Sum256(data)
			p.marker = marker
			return &p, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, invalid
		}
		parent := filepath.Dir(root)
		if explicit || parent == root {
			return nil, missing
		}
		root = parent
	}
}

func (p *project) valid() bool {
	if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(p.Revision) == "" {
		return false
	}
	if p.Story == "" && len(p.Brief) != 0 {
		return false
	}
	for name, value := range p.Brief {
		if !validAnswer(name, value) {
			return false
		}
	}
	if p.Scene != nil && (!p.briefComplete() || !p.Scene.valid()) {
		return false
	}
	if !p.validOptions() || !p.validChoices() {
		return false
	}
	for _, k := range p.Direct {
		if !meaningful(k.Key) || p.receiptFor(k.ID) == nil {
			return false
		}
	}
	if p.Issue != nil && (!p.Issue.valid(p) || p.Issue.Observation.Revision != p.Revision) {
		return false
	}
	w := p.Take
	if w == nil {
		return len(p.Notes) == 0
	}
	if p.Scene == nil || w.Frames == 0 || !w.Valid() {
		return false
	}
	// Notes from earlier brief revisions still refer to this immutable take.
	for _, n := range p.Notes {
		if n.Digest != w.Digest || n.Revision == "" || strings.TrimSpace(n.Text) == "" ||
			n.Start < 0 || n.Start >= n.End || n.End > w.Frames {
			return false
		}
	}
	return true
}

// Serialize the revision check and atomic replacement across invocations.
func (p *project) save(updated project) *diagnostic {
	lock := p.marker + ".lock"
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		return &diagnostic{"PROJECT_BUSY", "Retry after the other writer finishes. Check for an abandoned .cue/project.json.lock if this persists."}
	}
	failed := &diagnostic{"SAVE_FAILED", "Check production folder permissions and free space before retrying."}
	if err != nil {
		return failed
	}
	defer os.Remove(lock)
	if f.Close() != nil {
		return failed
	}
	current, err := os.ReadFile(p.marker)
	// Notes and issue citations may change without a content revision.
	if err != nil || sha256.Sum256(current) != p.snapshot {
		return &diagnostic{"STALE_PROJECT", "Run cue next to check the current production before retrying."}
	}
	data, err := json.Marshal(updated)
	if err != nil || publish(p.marker, data) != nil {
		return failed
	}
	return nil
}
