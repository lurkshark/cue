package project

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type storageInode struct{ device, file uint64 }

type countedStorageFile struct {
	info fs.FileInfo
	part string
}

func (p *Project) measureStorage(originals *StorageOriginals) (int64, map[string]int64, error) {
	usage := map[string]int64{
		"recordings": 0, "voice_samples": 0, "sounds": 0, "edits": 0, "renders": 0,
		"evidence": 0, "playback": 0, "finished_parts": 0, "catalog": 0, "other": 0,
	}
	dir, err := p.metadata.Open(".")
	if err != nil {
		return 0, nil, err
	}
	defer dir.Close()
	inodes := make(map[storageInode]*countedStorageFile)
	var files []*countedStorageFile
	var total int64
	damaged := make(map[string]bool)
	if originals != nil {
		for _, problem := range originals.Problems {
			damaged[problem.Path] = true
		}
	}
	err = walkStorageUsage(dir, "", damaged, func(parent string, info fs.FileInfo) error {
		part := storageUsagePart(parent, info)
		inode, indexed := storageFileInode(info)
		previous := inodes[inode]
		if !indexed {
			if i := slices.IndexFunc(files, func(file *countedStorageFile) bool { return os.SameFile(file.info, info) }); i >= 0 {
				previous = files[i]
			}
		}
		if previous != nil {
			// Prefer a recognized published name over a staging or unknown alias.
			if previous.part == "other" && part != "other" {
				size := previous.info.Size()
				usage["other"] -= size
				usage[part] += size
				previous.part = part
			}
			return nil
		}
		file := &countedStorageFile{info: info, part: part}
		if indexed {
			inodes[inode] = file
		} else {
			files = append(files, file)
		}
		usage[part] += info.Size()
		total += info.Size()
		return nil
	})
	if err != nil {
		return 0, nil, fmt.Errorf("measure project storage: %w", err)
	}
	return total, usage, nil
}

func walkStorageUsage(dir *os.File, path string, damaged map[string]bool, visit func(string, fs.FileInfo) error) error {
	files, err := dir.Readdir(-1)
	// A render can remove its staging directory after we open it.
	if path != "" && errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	slices.SortFunc(files, func(a, b fs.FileInfo) int { return cmp.Compare(a.Name(), b.Name()) })
	for _, file := range files {
		switch {
		case file.Mode().IsRegular():
			if err := visit(path, file); err != nil {
				return err
			}
		case file.IsDir():
			childPath := file.Name()
			if path != "" {
				childPath = path + "/" + childPath
			}
			child, err := openStorageUsageDir(dir, file)
			if err == nil && child != nil {
				err = walkStorageUsage(child, childPath, damaged, visit)
				child.Close()
			}
			// An unreadable directory replacing an original is already reported as corrupt.
			if errors.Is(err, fs.ErrPermission) && damaged[filepath.Join(metadataDir, childPath)] {
				continue
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

var reviewStorageName = regexp.MustCompile(`^review-v2-[0-9a-f]{64}-[0-9]+-[0-9]+-[0-9]+$`)

func storageUsagePart(parent string, info fs.FileInfo) string {
	name := info.Name()
	if isFinishedPart(parent, name) {
		return "finished_parts"
	}
	if parent == "listening" && validSnapshot(name) {
		return "evidence"
	}
	if parent != "" {
		if job, found := strings.CutPrefix(strings.TrimPrefix(parent, "fal-result-"), "kept-delivery-"); found && catalogID.MatchString(job) {
			if name == keptDeliveryReceipt {
				return "catalog"
			}
			if digest, ext, _ := strings.Cut(name, "."); (ext == "mp3" || ext == "wav") && validMediaDigest(digest) {
				return "recordings"
			}
		}
		return "other"
	}
	if reviewStorageName.MatchString(name) {
		return "playback"
	}
	switch name {
	case markerName, catalogName, catalogName + "-journal", catalogName + "-wal", catalogName + "-shm":
		return "catalog"
	}
	stem, extension, _ := strings.Cut(name, ".")
	if extension != "wav" && extension != "mp3" {
		return "other"
	}
	for _, kind := range []struct {
		prefix, part string
		mp3          bool
	}{
		{"recording-", "recordings", true}, {"voice-listening-", "voice_samples", true},
		{"voice-generation-", "voice_samples", false}, {"sound-", "sounds", false},
		{"edit-", "edits", false}, {"mix-", "renders", false}, {"render-", "renders", false},
		{"placement-mix-", "renders", false}, {"proposal-", "evidence", false},
		{"audition-", "evidence", false},
	} {
		id, found := strings.CutPrefix(stem, kind.prefix)
		if found && (extension == "wav" || kind.mp3) && validStorageMediaID(kind.prefix, id) {
			return kind.part
		}
	}
	return "other"
}

func validStorageMediaID(prefix, id string) bool {
	switch prefix {
	case "edit-":
		return isStorageToken(id)
	case "proposal-":
		if id, found := strings.CutPrefix(id, "program-"); found {
			return isStorageToken(id)
		}
		proposal, scene, found := strings.Cut(id, "-")
		return found && isStorageToken(proposal) && catalogID.MatchString(scene)
	default:
		return validMediaDigest(id) && id == strings.ToLower(id)
	}
}

// crypto/rand.Text tokens have 26 unpadded base32 characters.
func isStorageToken(token string) bool {
	return len(token) == 26 && strings.Trim(token, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == ""
}
