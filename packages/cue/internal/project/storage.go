package project

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

const storageDirectory = "storage"

var (
	ErrStorageNotListed   = errors.New("storage object is not listed")
	ErrStorageUnavailable = errors.New("shared recovery is unavailable")
	ErrStorageObject      = errors.New("recovery object is missing or damaged")
)

type StorageReport struct {
	Identity
	LogicalBytes            int64           `json:"logical_bytes"`
	DistinctObjects         int             `json:"distinct_objects"`
	SharedRecoveryAvailable bool            `json:"shared_recovery_available"`
	Objects                 []StorageObject `json:"objects"`
}

type StorageObject struct {
	Digest    string          `json:"digest"`
	Bytes     int64           `json:"bytes"`
	Path      string          `json:"path"`
	Integrity string          `json:"integrity,omitempty"`
	Members   []StorageMember `json:"members"`
}

type StorageMember struct {
	Project   string `json:"project"`
	Path      string `json:"path"`
	Integrity string `json:"integrity,omitempty"`
	actual    string
}

func storageObjectPath(digest string) string {
	return filepath.Join(metadataDir, storageDirectory, digest)
}

func (p *Project) Storage(verify bool) (StorageReport, error) {
	family, err := p.storageFamily()
	if err != nil {
		return StorageReport{}, err
	}
	if family != p {
		defer family.Close()
	}
	store, storeErr := openStorageDirectory(family.metadata, storageDirectory)
	if store != nil {
		defer store.Close()
	}
	report, err := p.storageInventory(family, store != nil, verify)
	if err != nil || !verify {
		return report, err
	}
	for i := range report.Objects {
		object := &report.Objects[i]
		if store != nil {
			object.Integrity, _ = checkStorageFile(store, storedAudio{object.Digest, object.Digest, object.Bytes})
		} else if errors.Is(storeErr, fs.ErrNotExist) {
			object.Integrity = "missing"
		} else {
			object.Integrity = "corrupt"
		}
	}
	return report, nil
}

func (p *Project) ExportStorage(path, out string) (Identity, error) {
	family, err := p.storageFamily()
	if err != nil {
		return Identity{}, err
	}
	if family != p {
		defer family.Close()
	}
	store, err := openStorageDirectory(family.metadata, storageDirectory)
	if err != nil {
		return Identity{}, sceneProblem(ErrStorageUnavailable, path, err.Error())
	}
	defer store.Close()
	report, err := p.storageInventory(family, true, false)
	if err != nil {
		return Identity{}, err
	}
	i := slices.IndexFunc(report.Objects, func(object StorageObject) bool { return object.Path == path })
	if i == -1 {
		return Identity{}, sceneProblem(ErrStorageNotListed, path, "use the exact path listed by cue storage")
	}
	object := report.Objects[i]
	file, err := openStoredFile(store, object.Digest)
	if err != nil {
		return Identity{}, sceneProblem(ErrStorageObject, path, err.Error())
	}
	defer file.Close()
	err = WriteAudioExport(out, func(dest io.Writer) error {
		err := copyStorageBytes(file, dest, storedAudio{object.Digest, object.Digest, object.Bytes}, nil)
		if err != nil {
			return sceneProblem(ErrStorageObject, path, err.Error())
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrStorageObject) {
			return Identity{}, err
		}
		return Identity{}, exportDestinationError(out, err)
	}
	return report.Identity, nil
}

func (p *Project) storageInventory(family *Project, shared, verify bool) (StorageReport, error) {
	report := StorageReport{SharedRecoveryAvailable: shared, Objects: []StorageObject{}}
	objects := make(map[string]*StorageObject)
	visit := func(copy *Project) error {
		id, audio, err := copy.readStorageMembers()
		if err != nil {
			return err
		}
		if copy == p || id.Project == p.ID() {
			report.Identity = id
		}
		for _, file := range audio {
			object := objects[file.digest]
			if object == nil {
				object = &StorageObject{Digest: file.digest, Bytes: file.bytes, Path: storageObjectPath(file.digest)}
				objects[file.digest] = object
			}
			if object.Bytes != file.bytes {
				return fmt.Errorf("conflicting recorded sizes for storage object %s", file.digest)
			}
			member := StorageMember{Project: id.Project, Path: filepath.Join(metadataDir, file.name)}
			if verify {
				member.Integrity, member.actual = checkStorageFile(copy.metadata, file)
			}
			object.Members = append(object.Members, member)
			report.LogicalBytes += file.bytes
		}
		return nil
	}
	if err := family.walkStorageFamily(make(map[string]bool), visit); err != nil {
		return StorageReport{}, err
	}
	if report.Project == "" {
		return StorageReport{}, errors.New("project left the storage family during inventory")
	}
	for _, digest := range slices.Sorted(maps.Keys(objects)) {
		object := objects[digest]
		for j := range object.Members {
			member := &object.Members[j]
			if member.Integrity == "corrupt" && member.actual != digest && objects[member.actual] != nil {
				member.Integrity = "substituted"
			}
		}
		report.Objects = append(report.Objects, *object)
	}
	report.DistinctObjects = len(report.Objects)
	return report, nil
}

func (p *Project) readStorageMembers() (Identity, []storedAudio, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, nil, err
	}
	if tx != nil {
		defer tx.close()
	}
	id, err := tx.identity(p.initial)
	if err != nil || tx == nil {
		return id, nil, err
	}
	exists, err := tx.hasDeliveryTable("storage_members")
	if err != nil || !exists {
		return id, nil, err
	}
	rows, err := tx.Query(`SELECT name, digest, bytes FROM storage_members ORDER BY name`)
	if err != nil {
		return id, nil, err
	}
	defer rows.Close()
	var audio []storedAudio
	for rows.Next() {
		var member storedAudio
		if err := rows.Scan(&member.name, &member.digest, &member.bytes); err != nil {
			return id, nil, err
		}
		if filepathLeaf(member.name) == "" || !validMediaDigest(member.digest) || member.digest != strings.ToLower(member.digest) || member.bytes < 0 {
			return id, nil, fmt.Errorf("invalid storage member %q", member.name)
		}
		audio = append(audio, member)
	}
	return id, audio, rows.Err()
}

func storageDigest(file *os.File, target io.Writer, check func() error) (string, int64, error) {
	var input io.Reader = file
	if target != nil {
		input = io.TeeReader(file, target)
	}
	digestMedia := media.Digest
	if check != nil {
		digestMedia = func(input io.Reader) (string, error) { return media.DigestChecked(input, check) }
	}
	digest, err := digestMedia(input)
	if err != nil {
		return "", 0, err
	}
	size, err := file.Seek(0, io.SeekCurrent)
	return digest, size, err
}

func readStorageDigest(root *os.Root, name string, check func() error) (string, int64, error) {
	file, err := openStoredFile(root, name)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	return storageDigest(file, nil, check)
}

func checkStorageFile(root *os.Root, audio storedAudio) (integrity, actual string) {
	digest, size, err := readStorageDigest(root, audio.name, nil)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "missing", ""
	case err != nil:
		return "corrupt", ""
	case digest == audio.digest && size == audio.bytes:
		return "verified", digest
	default:
		return "corrupt", digest
	}
}
