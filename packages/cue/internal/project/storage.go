package project

import (
	"context"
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
	"github.com/lurkshark/cue/packages/store"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const storageDirectory = "storage"

const StorageTotalsGuidance = "The logical_bytes and distinct_objects fields cover only audio enrolled by saved copies across the project family. A project can contain files even when those fields are zero. The project_bytes total covers the selected project's .cue directory and excludes saved copies and files exported elsewhere."

const StorageCacheGuidance = "Use cue cache --clear to free render cache space."

var (
	ErrStorageNotListed   = errors.New("storage object is not listed")
	ErrStorageUnavailable = errors.New("shared recovery is unavailable")
	ErrStorageObject      = errors.New("recovery object is missing or damaged")
)

type StorageReport struct {
	Identity
	LogicalBytes            int64             `json:"logical_bytes"`
	DistinctObjects         int               `json:"distinct_objects"`
	SharedRecoveryAvailable bool              `json:"shared_recovery_available"`
	Objects                 []StorageObject   `json:"objects"`
	ProjectBytes            int64             `json:"project_bytes"`
	Usage                   map[string]int64  `json:"usage"`
	Guidance                string            `json:"guidance"`
	Originals               *StorageOriginals `json:"originals,omitempty"`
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
	shared, sharedErr := store.OpenDirectory(family.metadata, storageDirectory)
	if shared != nil {
		defer shared.Close()
	}
	report, err := p.storageInventory(family, shared != nil, verify)
	if err != nil {
		return report, err
	}
	report.ProjectBytes, report.Usage, err = p.measureStorage(report.Originals)
	if err != nil {
		return StorageReport{}, err
	}
	report.Guidance = StorageTotalsGuidance
	if report.Usage["render_cache"] > 0 {
		report.Guidance += " " + StorageCacheGuidance
	}
	if !verify {
		return report, nil
	}
	for i := range report.Objects {
		object := &report.Objects[i]
		if shared != nil {
			measurement := measureStorageFile(shared, object.Digest)
			object.Integrity = measurement.memberIntegrity(storedAudio{object.Digest, object.Digest, object.Bytes})
		} else if errors.Is(sharedErr, fs.ErrNotExist) {
			object.Integrity = "missing"
		} else {
			object.Integrity = "corrupt"
		}
	}
	report.Originals.addGuidance(report.Objects)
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
	shared, err := store.OpenDirectory(family.metadata, storageDirectory)
	if err != nil {
		return Identity{}, sceneProblem(ErrStorageUnavailable, path, err.Error())
	}
	defer shared.Close()
	report, err := p.storageInventory(family, true, false)
	if err != nil {
		return Identity{}, err
	}
	i := slices.IndexFunc(report.Objects, func(object StorageObject) bool { return object.Path == path })
	if i == -1 {
		return Identity{}, sceneProblem(ErrStorageNotListed, path, "use the exact path listed by cue storage")
	}
	object := report.Objects[i]
	file, err := store.OpenFile(shared, object.Digest)
	if err != nil {
		return Identity{}, sceneProblem(ErrStorageObject, path, err.Error())
	}
	defer file.Close()
	err = WriteAudioExport(out, func(dest io.Writer) error {
		digest, err := media.Digest(io.TeeReader(file, dest))
		if err != nil {
			return sceneProblem(ErrStorageObject, path, err.Error())
		}
		size, err := file.Seek(0, io.SeekCurrent)
		if err != nil {
			return sceneProblem(ErrStorageObject, path, err.Error())
		}
		if digest != object.Digest || size != object.Bytes {
			return sceneProblem(ErrStorageObject, path, "audio bytes differ from the recorded digest or size")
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
		selected := copy.ID() == p.ID()
		catalog, err := copy.readStorageCatalog(verify && selected)
		if err != nil {
			return err
		}
		var measurements map[string]storageMeasurement
		if selected {
			report.Identity = catalog.Identity
			if verify {
				report.Originals, measurements = copy.verifyStorageOriginals(catalog.originals)
			}
		}
		for _, file := range catalog.members {
			object := objects[file.digest]
			if object == nil {
				object = &StorageObject{Digest: file.digest, Bytes: file.bytes, Path: storageObjectPath(file.digest)}
				objects[file.digest] = object
			}
			if object.Bytes != file.bytes {
				return fmt.Errorf("conflicting recorded sizes for storage object %s", file.digest)
			}
			member := StorageMember{Project: catalog.Project, Path: filepath.Join(metadataDir, file.name)}
			if verify {
				measurement, checked := measurements[file.name]
				if !checked {
					measurement = measureStorageFile(copy.metadata, file.name)
				}
				member.Integrity, member.actual = measurement.memberIntegrity(file), measurement.digest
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

type storageCatalog struct {
	Identity
	members   []storedAudio
	originals map[string]*StorageOriginalProblem
}

func (p *Project) readStorageCatalog(originals bool) (storageCatalog, error) {
	catalog, err := p.readStorageCatalogMode(catalogProbe, originals)
	var sqliteErr *sqlite.Error
	if errors.Is(err, errCatalogProbeWAL) || errors.As(err, &sqliteErr) && sqliteErr.Code() == sqlite3.SQLITE_READONLY_ROLLBACK {
		err = p.withCatalogSnapshot(func(snapshot *Project) error {
			var err error
			catalog, err = snapshot.readStorageCatalogMode(catalogRead, originals)
			return err
		})
	}
	return catalog, err
}

func (p *Project) readStorageCatalogMode(mode catalogMode, originals bool) (storageCatalog, error) {
	tx, err := p.beginCatalogTx(context.Background(), mode)
	if err != nil {
		return storageCatalog{}, err
	}
	if tx == nil {
		return storageCatalog{Identity: p.initial}, nil
	}
	defer tx.close()
	if _, err := readCatalogVersion(tx.QueryRow(`PRAGMA user_version`)); err != nil {
		return storageCatalog{}, err
	}
	if err := tx.loadSchema(); err != nil {
		return storageCatalog{}, err
	}
	id, err := tx.identity(p.initial)
	if err != nil {
		return storageCatalog{}, err
	}
	members, err := tx.storageMembers()
	if err != nil {
		return storageCatalog{}, err
	}
	catalog := storageCatalog{Identity: id, members: members}
	if originals {
		catalog.originals, err = tx.storageOriginals()
	}
	return catalog, err
}

func (tx *catalogTx) storageMembers() ([]storedAudio, error) {
	exists, err := tx.hasDeliveryTable("storage_members")
	if err != nil || !exists {
		return nil, err
	}
	rows, err := tx.Query(`SELECT name, digest, bytes FROM storage_members ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var audio []storedAudio
	for rows.Next() {
		var member storedAudio
		if err := rows.Scan(&member.name, &member.digest, &member.bytes); err != nil {
			return nil, err
		}
		if filepathLeaf(member.name) == "" || !validMediaDigest(member.digest) || member.digest != strings.ToLower(member.digest) || member.bytes < 0 {
			return nil, fmt.Errorf("invalid storage member %q", member.name)
		}
		audio = append(audio, member)
	}
	return audio, rows.Err()
}

type storageMeasurement struct {
	digest string
	bytes  int64
	err    error
}

func measureStorageFile(root *os.Root, name string) storageMeasurement {
	digest, size, err := store.Measure(root, name, nil)
	return storageMeasurement{digest, size, err}
}

func (m storageMeasurement) integrity(digest string) string {
	switch {
	case errors.Is(m.err, fs.ErrNotExist):
		return "missing"
	case m.err == nil && m.digest == digest:
		return "verified"
	default:
		return "corrupt"
	}
}

func (m storageMeasurement) memberIntegrity(audio storedAudio) string {
	integrity := m.integrity(audio.digest)
	if integrity == "verified" && m.bytes != audio.bytes {
		return "corrupt"
	}
	return integrity
}
