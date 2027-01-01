package project

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/store"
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
	// A playable audition can also be addressed by its job, for verification.
	if err := tx.visitCatalogMediaRows("recording_takes", `SELECT job, digest, format FROM recording_takes WHERE job GLOB 'job:*' ORDER BY rowid`,
		func(ref, digest, format string) error {
			return collect(ref, recordingMediaName(digest, format), digest)
		}); err != nil {
		return nil, err
	}
	// A paid delivery can have a retained original before its take is installed.
	deliveries := `SELECT ref, audio_sha256, 'mp3' FROM spend_delivery_receipts ORDER BY rowid`
	if formats, err := tx.hasTable("spend_delivery_formats"); err != nil {
		return nil, err
	} else if formats {
		deliveries = `SELECT r.ref, r.audio_sha256, COALESCE(f.format, 'mp3') FROM spend_delivery_receipts r
			LEFT JOIN spend_delivery_formats f ON f.ref = r.ref ORDER BY r.rowid`
	}
	if err := tx.visitCatalogMediaRows("spend_delivery_receipts", deliveries,
		func(ref, digest, format string) error {
			return collect(ref, recordingMediaName(digest, format), digest)
		}); err != nil {
		return nil, err
	}
	return originals, nil
}

func (p *Project) verifyStorageOriginals(originals map[string]*StorageOriginalProblem) *StorageOriginals {
	report := &StorageOriginals{Checked: len(originals), Problems: []StorageOriginalProblem{}}
	for _, name := range slices.Sorted(maps.Keys(originals)) {
		original := originals[name]
		integrity := p.storedOriginalIntegrity(name, original.Digest)
		if integrity != "verified" {
			slices.Sort(original.Refs)
			original.Refs = slices.Compact(original.Refs)
			original.Integrity = integrity
			report.Problems = append(report.Problems, *original)
		}
	}
	if len(report.Problems) != 0 {
		report.Guidance = "Restore the exact original bytes at each reported path from a backup."
	}
	return report
}

func (p *Project) storedOriginalIntegrity(name, wantDigest string) string {
	digest, _, err := store.Measure(p.metadata, name, nil)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "missing"
	case err == nil && digest == wantDigest:
		return "verified"
	default:
		return "corrupt"
	}
}

func (tx *catalogTx) visitCatalogOriginals(visit func(ref, name, digest string) error) error {
	for _, set := range []struct {
		table, query string
		filename     func(ref, digest, format string) string
	}{
		{"recording_takes", `SELECT 'take:' || id, digest, format FROM recording_takes`,
			func(_, digest, format string) string { return recordingMediaName(digest, format) }},
		{"performance_edits", `SELECT ref, digest, '' FROM performance_edits`,
			func(ref, _, _ string) string { return editWAVName(ref) }},
		{"sound_assets", `SELECT ref, digest, '' FROM sound_assets`,
			func(_, digest, _ string) string { return (Sound{Digest: digest}).wavName() }},
		{"voice_listening_samples", `SELECT 'voice:' || voice_id, source_digest, format FROM voice_listening_samples`,
			func(_, digest, format string) string {
				return (ListeningSample{SourceDigest: digest, format: format}).filename()
			}},
		{"voice_script_samples", `SELECT 'voice:' || voice_id, source_digest, format FROM voice_script_samples`,
			func(_, digest, format string) string {
				return (ListeningSample{SourceDigest: digest, format: format}).filename()
			}},
		{"voice_generation_details", `SELECT (SELECT 'voice:' || voice_id FROM voice_generation_events WHERE position = event),
			(SELECT source_digest FROM voice_generation_events WHERE position = event), source_format FROM voice_generation_details`,
			func(_, digest, format string) string {
				return (ListeningSample{SourceDigest: digest, format: format}).filename()
			}},
		{"voice_generation_events", `SELECT 'voice:' || voice_id, digest, '' FROM voice_generation_events WHERE digest <> ''`,
			func(_, digest, _ string) string { return (GenerationReference{Digest: digest}).filename() }},
		{"scene_placement_mixes", `SELECT ref, digest, '' FROM scene_placement_mixes WHERE frames > 0`,
			func(_, digest, _ string) string { return placementMixWAV(digest) }},
	} {
		err := tx.visitCatalogMediaRows(set.table, set.query+` ORDER BY rowid`, func(ref, digest, format string) error {
			return visit(ref, set.filename(ref, digest, format), digest)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func filepathLeaf(name string) string {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
		return ""
	}
	return name
}

func (tx *catalogTx) visitCatalogMediaRows(table, query string, visit func(string, string, string) error) error {
	exists, err := tx.hasDeliveryTable(table)
	if err != nil || !exists {
		return err
	}
	rows, err := tx.Query(query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var first, second, third string
		if err := rows.Scan(&first, &second, &third); err != nil {
			return err
		}
		if err := visit(first, second, third); err != nil {
			return err
		}
	}
	return rows.Err()
}
