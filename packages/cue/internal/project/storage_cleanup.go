package project

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/store"
)

func isFinishedPart(dir, name string) bool {
	switch dir {
	case deliveryCacheDir:
		key, ok := strings.CutSuffix(name, ".part")
		return ok && validMediaDigest(key) && strings.ToLower(key) == key
	case programCacheDir:
		return isCacheFile(name)
	}
	return false
}

func (p *Project) clearStorage() (int64, error) {
	var freed int64
	for _, name := range []string{deliveryCacheDir, programCacheDir} {
		root, err := optionalStorageDirectory(p.metadata, name)
		if err != nil {
			return freed, err
		}
		if root == nil {
			continue
		}
		bytes, err := clearFinishedParts(root, name)
		root.Close()
		freed += bytes
		if err != nil {
			return freed, err
		}
	}
	return freed, nil
}

func clearFinishedParts(root *os.Root, dir string) (int64, error) {
	folder, err := root.Open(".")
	if err != nil {
		return 0, err
	}
	defer folder.Close()
	files, err := folder.Readdir(-1)
	if err != nil {
		return 0, err
	}
	var finished []string
	for _, file := range files {
		if file.Mode().IsRegular() && isFinishedPart(dir, file.Name()) && knownFinishedPart(root, dir, file.Name()) {
			finished = append(finished, file.Name())
		}
	}
	var freed int64
	for _, name := range finished {
		bytes, err := removeStorageFile(root, name)
		freed += bytes
		if err != nil {
			return freed, err
		}
	}
	return freed, nil
}

// A caller file in a cache directory can have a cache-shaped name.
func knownFinishedPart(root *os.Root, dir, name string) bool {
	if dir == deliveryCacheDir {
		file, err := store.OpenFile(root, name)
		if err != nil {
			return false
		}
		defer file.Close()
		_, ok := readDeliveryIndex(file, strings.TrimSuffix(name, ".part"))
		return ok
	}
	key, _, _ := strings.Cut(name, ".")
	record, err := readDryCacheRecord(root, key)
	return err == nil && (key+".json" == name || record.pcmName() == name)
}

func optionalStorageDirectory(root *os.Root, name string) (*os.Root, error) {
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	dir, err := store.OpenDirectory(root, name)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, store.ErrFileChanged) {
		return nil, nil
	}
	return dir, err
}

func removeStorageFile(root *os.Root, name string) (int64, error) {
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) || err == nil && (!info.Mode().IsRegular() || storageFileHasAliases(info)) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if err := root.Remove(name); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	return info.Size(), nil
}

// Walk each component without following a link or creating a cache directory.
func openStoragePath(path string) (*os.Root, error) {
	volume := filepath.VolumeName(path)
	base := volume + string(filepath.Separator)
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	for component := range strings.SplitSeq(strings.TrimPrefix(path, base), string(filepath.Separator)) {
		child, err := optionalStorageDirectory(root, component)
		root.Close()
		if child == nil || err != nil {
			return nil, err
		}
		root = child
	}
	return root, nil
}

func (s PlaybackStore) measureStorage() (int64, error) {
	var bytes int64
	var seen []fs.FileInfo
	for _, path := range s.paths {
		dir, err := openStoragePath(filepath.Clean(path))
		if err != nil {
			return 0, err
		}
		if dir == nil {
			continue
		}
		folder, err := dir.Open(".")
		dir.Close()
		if err != nil {
			return 0, err
		}
		entries, err := folder.Readdir(-1)
		folder.Close()
		if err != nil {
			return 0, err
		}
		for _, entry := range entries {
			digest, ok := strings.CutPrefix(entry.Name(), "page-")
			digest, wav := strings.CutSuffix(digest, ".wav")
			if !entry.Mode().IsRegular() || !ok || !wav || !validMediaDigest(digest) {
				continue
			}
			if !slices.ContainsFunc(seen, func(info fs.FileInfo) bool { return os.SameFile(info, entry) }) {
				seen = append(seen, entry)
				bytes += entry.Size()
			}
		}
	}
	return bytes, nil
}

func (s PlaybackStore) clearStorage() (int64, error) {
	var freed int64
	for _, path := range s.paths {
		dir, err := openStoragePath(filepath.Clean(path))
		if err != nil {
			return freed, err
		}
		if dir == nil {
			continue
		}
		bytes, err := s.clearStoredPages(dir)
		dir.Close()
		freed += bytes
		if err != nil {
			return freed, err
		}
	}
	return freed, nil
}

func (s PlaybackStore) clearStoredPages(dir *os.Root) (int64, error) {
	info, err := dir.Lstat("pages.sqlite")
	if errors.Is(err, fs.ErrNotExist) || err == nil && (!info.Mode().IsRegular() || info.Mode().Perm() != 0o600) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	db, err := openPlaybackLeases(dir)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	bytes, err := s.cleanPages(dir, tx, "", false)
	if err != nil {
		return bytes, err
	}
	return bytes, tx.Commit()
}
