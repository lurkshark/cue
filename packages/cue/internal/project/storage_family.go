package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

var errSaveParentUnavailable = errors.New("saved project's parent is unavailable")

// A saved project follows its recorded lineage only while its expected
// revisions/NAME location and parent's identity still match.
func (p *Project) storageFamily() (*Project, error) {
	return p.saveFamily(false)
}

func (p *Project) saveFamily(requireConnected bool) (*Project, error) {
	current := p
	for {
		parent, err := current.storageParent()
		if parent == nil && (err == nil || !requireConnected && errors.Is(err, errSaveParentUnavailable)) {
			return current, nil
		}
		if current != p {
			current.Close()
		}
		if err != nil {
			return nil, err
		}
		current = parent
	}
}

func (p *Project) storageParent() (*Project, error) {
	path := p.RootPath()
	revisions := filepath.Dir(path)
	if filepath.Base(revisions) != savedCopiesDir {
		return nil, nil
	}
	origin, err := p.readSaveOrigin()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if origin.Ref != SavedCopyPrefix+filepath.Base(path) {
		return nil, nil
	}
	parent, err := openProject(filepath.Dir(revisions))
	if err != nil {
		return nil, errSaveParentUnavailable
	}
	if parent.ID() != origin.Parent.Project {
		parent.Close()
		return nil, errSaveParentUnavailable
	}
	return parent, nil
}

func (p *Project) walkStorageFamily(seen map[string]bool, visit func(*Project) error) error {
	if seen[p.ID()] {
		return fmt.Errorf("duplicate project identity %q in storage family", p.ID())
	}
	seen[p.ID()] = true
	if err := visit(p); err != nil {
		return err
	}
	root, err := os.OpenRoot(p.RootPath())
	if err != nil {
		return err
	}
	defer root.Close()
	if err := p.checkSaveRoot(root); err != nil {
		return err
	}
	dir, err := openStorageDirectory(root, savedCopiesDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer dir.Close()
	index, err := dir.Open(".")
	if err != nil {
		return err
	}
	names, err := index.Readdirnames(-1)
	index.Close()
	if err != nil {
		return err
	}
	slices.Sort(names)
	for _, name := range names {
		if !catalogID.MatchString(name) {
			continue
		}
		child, err := p.openStorageChild(dir, name)
		if err != nil {
			return err
		}
		if child == nil {
			continue
		}
		err = child.walkStorageFamily(seen, visit)
		child.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func (p *Project) openStorageChild(parent *os.Root, name string) (*Project, error) {
	// Ignore unrelated directories and links in the reserved save directory.
	info, err := parent.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	dir, err := openStorageDirectory(parent, name)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	metadata, err := openStorageDirectory(dir, metadataDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	id, err := readMarker(metadata)
	if err != nil {
		metadata.Close()
		return nil, err
	}
	child := &Project{initial: id, metadata: metadata}
	origin, err := child.readSaveOrigin()
	if err == nil && origin.Parent.Project == p.ID() && origin.Ref == SavedCopyPrefix+name {
		return child, nil
	}
	child.Close()
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return nil, err
}

func openStorageDirectory(parent *os.Root, name string) (*os.Root, error) {
	info, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%q must be a real directory", name)
	}
	dir, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	if opened, err := dir.Stat("."); err != nil || !os.SameFile(info, opened) {
		dir.Close()
		return nil, fmt.Errorf("directory %q changed while opening it", name)
	}
	return dir, nil
}
