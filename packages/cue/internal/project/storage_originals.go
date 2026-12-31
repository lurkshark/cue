package project

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

type StorageOriginals struct {
	Checked  int                      `json:"checked"`
	Problems []StorageOriginalProblem `json:"problems"`
	Guidance string                   `json:"guidance,omitempty"`
}

type StorageOriginalProblem struct {
	Refs      []string `json:"refs"`
	Path      string   `json:"path"`
	Digest    string   `json:"digest"`
	Integrity string   `json:"integrity"`
}

func (tx *catalogTx) storageOriginals() (map[string]*StorageOriginalProblem, error) {
	originals := make(map[string]*StorageOriginalProblem)
	collect := func(ref, name, digest string) error {
		if !validMediaDigest(digest) || filepathLeaf(name) == "" || !filepath.IsLocal(name) {
			return fmt.Errorf("invalid catalog media identity for %q", ref)
		}
		original := originals[name]
		if original == nil {
			original = &StorageOriginalProblem{Path: filepath.Join(metadataDir, name), Digest: digest}
			originals[name] = original
		}
		if original.Digest != digest {
			return fmt.Errorf("conflicting recorded digests for %q", original.Path)
		}
		original.Refs = append(original.Refs, ref)
		return nil
	}
	if err := tx.visitCatalogOriginals(collect); err != nil {
		return nil, err
	}
	// A playable audition can also be addressed by its job, including in saved copies.
	if err := tx.saveRows("recording_takes", `SELECT job, digest, format FROM recording_takes WHERE job GLOB 'job:*' ORDER BY rowid`,
		func(ref, digest, format string) error {
			return collect(ref, recordingMediaName(digest, format), digest)
		}); err != nil {
		return nil, err
	}
	// A paid delivery can have a retained MP3 before its take is installed.
	if err := tx.saveRows("spend_delivery_receipts", `SELECT ref, audio_sha256, '' FROM spend_delivery_receipts ORDER BY rowid`,
		func(ref, digest, _ string) error { return collect(ref, recordingMediaName(digest, "mp3"), digest) }); err != nil {
		return nil, err
	}
	return originals, nil
}

func (p *Project) verifyStorageOriginals(originals map[string]*StorageOriginalProblem) (*StorageOriginals, map[string]storageMeasurement) {
	report := &StorageOriginals{Checked: len(originals), Problems: []StorageOriginalProblem{}}
	measurements := make(map[string]storageMeasurement, len(originals))
	for _, name := range slices.Sorted(maps.Keys(originals)) {
		original := originals[name]
		measurement := measureStorageFile(p.metadata, name)
		measurements[name] = measurement
		integrity := measurement.integrity(original.Digest)
		if integrity != "verified" {
			slices.Sort(original.Refs)
			original.Refs = slices.Compact(original.Refs)
			original.Integrity = integrity
			report.Problems = append(report.Problems, *original)
		}
	}
	return report, measurements
}

func (r *StorageOriginals) addGuidance(objects []StorageObject) {
	if len(r.Problems) == 0 {
		return
	}
	r.Guidance = "Restore the exact original bytes at each reported path from a backup or another copy of the project."
	for _, problem := range r.Problems {
		i, found := slices.BinarySearchFunc(objects, problem.Digest, func(object StorageObject, digest string) int {
			return strings.Compare(object.Digest, digest)
		})
		if found && objects[i].Integrity == "verified" {
			r.Guidance += " For a matching verified recovery object, use cue storage --export OBJECT_PATH --out NEW_FILE with the exact path listed in objects, then copy the exported bytes to the reported original path."
			return
		}
	}
}
