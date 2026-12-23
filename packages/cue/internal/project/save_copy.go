package project

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	SavedCopyPrefix = "revision:"
	savedCopiesDir  = "revisions"
)

var (
	ErrSaveName     = errors.New("invalid saved-copy name")
	ErrSaveExists   = errors.New("saved-copy name is occupied")
	ErrSaveMissing  = errors.New("saved copy is not in this project")
	ErrSaveEvidence = errors.New("saved-copy evidence is missing or damaged")
)

type SavedCopy struct {
	Ref  string `json:"ref"`
	Path string `json:"path"`
}

func (p *Project) savedCopy(name string) SavedCopy {
	return SavedCopy{Ref: SavedCopyPrefix + name, Path: filepath.Join(p.RootPath(), savedCopiesDir, name)}
}

func (p *Project) CheckSaveName(name string) error {
	if !catalogID.MatchString(name) {
		return sceneProblem(ErrSaveName, name, "use a bare name with letters, digits, underscores or hyphens")
	}
	root, err := p.openSaveRoot()
	if err != nil {
		return err
	}
	defer root.Close()
	_, err = root.Lstat(filepath.Join(savedCopiesDir, name))
	if err == nil {
		return sceneProblem(ErrSaveExists, SavedCopyPrefix+name, "choose an unused saved-copy name")
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func (p *Project) ShowSavedCopy(ref string) (Identity, SavedCopy, error) {
	name := strings.TrimPrefix(ref, SavedCopyPrefix)
	missing := sceneProblem(ErrSaveMissing, ref, "save a named copy from this project or use the name of an existing copy")
	if !catalogID.MatchString(name) {
		return Identity{}, SavedCopy{}, missing
	}
	root, err := p.openSaveRoot()
	if err != nil {
		return Identity{}, SavedCopy{}, err
	}
	defer root.Close()
	info, err := root.Lstat(filepath.Join(savedCopiesDir, name))
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
		return Identity{}, SavedCopy{}, missing
	}
	if err != nil {
		return Identity{}, SavedCopy{}, err
	}
	copy := p.savedCopy(name)
	child, err := openProject(copy.Path)
	if errors.Is(err, ErrMissing) {
		return Identity{}, SavedCopy{}, missing
	}
	if err != nil {
		return Identity{}, SavedCopy{}, err
	}
	defer child.Close()
	origin, err := child.readSaveOrigin()
	if errors.Is(err, fs.ErrNotExist) || err == nil && (origin.Ref != ref || origin.Parent.Project != p.ID()) {
		return Identity{}, SavedCopy{}, missing
	}
	if err != nil {
		return Identity{}, SavedCopy{}, err
	}
	view, err := p.Inspect(context.Background())
	if err != nil {
		return Identity{}, SavedCopy{}, err
	}
	defer view.Close()
	return view.Identity, copy, nil
}

type saveOrigin struct {
	Parent Identity   `json:"parent"`
	Ref    string     `json:"ref"`
	Save   RunReceipt `json:"save"`
}

const saveOriginFile = "saved-from.json"

func (p *Project) readSaveOrigin() (saveOrigin, error) {
	var origin saveOrigin
	file, err := p.openStoredMedia(saveOriginFile)
	if err != nil {
		return origin, err
	}
	defer file.Close()
	err = json.NewDecoder(file).Decode(&origin)
	return origin, err
}

type SaveCommit struct {
	run RunCommit
	SavedCopy
}

func (w *WorkingCopy) PrepareSave(name string, inputs RunInputs, recordedAt int64) SaveCommit {
	inputs.Key = rand.Text()
	inputs.Reason = "Save working copy " + name
	run := w.PrepareCommit(inputs, recordedAt)
	run.identity.Project = "project_" + rand.Text()
	return SaveCommit{run: run, SavedCopy: w.project.savedCopy(name)}
}

func (c SaveCommit) ResultIdentity() Identity { return c.run.ResultIdentity() }
func (c SaveCommit) Receipt() RunReceipt      { return c.run.Receipt() }

func (c SaveCommit) Commit(ctx context.Context, result []byte, auditions []RunAudition, quotes []RecordingQuote) error {
	parent := c.run.work.project
	name := strings.TrimPrefix(c.Ref, SavedCopyPrefix)
	if err := parent.CheckSaveName(name); err != nil {
		return err
	}
	stage := "save-stage-" + rand.Text()
	if err := parent.metadata.Mkdir(stage, 0o700); err != nil {
		return err
	}
	defer parent.metadata.RemoveAll(stage)
	root, err := parent.metadata.OpenRoot(stage)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.Mkdir(metadataDir, 0o755); err != nil {
		return err
	}
	initial := Identity{Project: c.run.identity.Project, Revision: parent.initial.Revision}
	if err := publishMarker(root, marker{Version: markerVersion, Identity: initial}); err != nil {
		return err
	}
	child, err := openProject(root.Name())
	if err != nil {
		return err
	}
	err = c.build(ctx, parent, child, result, auditions, quotes)
	child.Close()
	if err != nil {
		return err
	}
	return parent.publishSavedCopy(ctx, stage, name)
}

func (c SaveCommit) build(ctx context.Context, parent, child *Project, result []byte, auditions []RunAudition, quotes []RecordingQuote) error {
	if err := parent.copySaveCatalog(ctx, child); err != nil {
		return err
	}
	var storage savedStorage
	identity, err := c.capture(ctx, parent, child, &storage)
	if err != nil {
		return err
	}

	// Apply the script's staged operations against the copied live policy and
	// issue ledger, using the same write and authority checks as direct apply.
	work := c.run.work.snapshot()
	work.project, work.tx, work.Identity = child, nil, identity
	c.run.work = work
	var published []string
	if _, err := c.run.commit(ctx, result, auditions, quotes, &published); err != nil {
		return err
	}
	if err := storage.addPublished(ctx, child, published); err != nil {
		return err
	}
	if err := storage.retain(ctx, parent, child); err != nil {
		return err
	}
	provenance := saveOrigin{Identity{Project: parent.ID(), Revision: identity.Revision}, c.Ref, c.run.receipt}
	body, err := json.Marshal(provenance)
	if err != nil {
		return err
	}
	return child.stageMedia(saveOriginFile, func(file *os.File) error {
		_, err := file.Write(append(body, '\n'))
		return err
	})
}

func (c SaveCommit) capture(ctx context.Context, parent, child *Project, storage *savedStorage) (Identity, error) {
	tx, err := child.beginCatalogContext(ctx, catalogWrite)
	if err != nil {
		return Identity{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	identity, err := tx.identity(child.initial)
	if err != nil {
		return Identity{}, err
	}
	if identity.Revision != c.run.work.Revision {
		return Identity{}, ErrStaleRunBase
	}
	if tx != nil {
		view := &Inspection{Identity: identity, project: child, tx: tx}
		if err := child.copySaveEvidence(parent, view, c.run.receipt.RecordedAt, storage); err != nil {
			return Identity{}, err
		}
		if err := tx.Commit(); err != nil {
			return Identity{}, err
		}
	}
	return identity, nil
}

func (p *Project) openSaveRoot() (*os.Root, error) {
	root, err := os.OpenRoot(p.RootPath())
	if err != nil {
		return nil, err
	}
	if err := p.checkSaveRoot(root); err != nil {
		root.Close()
		return nil, err
	}
	return root, nil
}

func (p *Project) checkSaveRoot(root *os.Root) error {
	expected, err := p.metadata.Stat(".")
	if err != nil {
		return err
	}
	live, err := root.Lstat(metadataDir)
	if err != nil || !os.SameFile(expected, live) {
		return errors.New("project metadata changed before saving the copy")
	}
	info, err := root.Lstat(savedCopiesDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return sceneProblem(ErrSaveName, savedCopiesDir, "the saved-copy directory must be a real directory in this project")
	}
	return nil
}

func (p *Project) publishSavedCopy(ctx context.Context, stage, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	root, err := p.openSaveRoot()
	if err != nil {
		return err
	}
	defer root.Close()
	madeDir := false
	if err := root.Mkdir(savedCopiesDir, 0o755); err == nil {
		madeDir = true
	} else if !errors.Is(err, fs.ErrExist) {
		return err
	}
	dest := filepath.Join(savedCopiesDir, name)
	var reserved, published bool
	defer func() {
		if !published {
			if reserved {
				root.Remove(dest)
			}
			if madeDir {
				root.Remove(savedCopiesDir)
			}
		}
	}()
	if err := root.Mkdir(dest, 0o755); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return sceneProblem(ErrSaveExists, SavedCopyPrefix+name, "choose an unused saved-copy name")
		}
		return err
	}
	reserved = true
	if err := ctx.Err(); err != nil {
		return err
	}
	// Publish the completed marker, catalog and media together.
	if err := root.Rename(filepath.Join(metadataDir, stage, metadataDir), filepath.Join(dest, metadataDir)); err != nil {
		return err
	}
	published = true
	return nil
}
