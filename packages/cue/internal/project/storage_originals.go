package project

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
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

type collectStorageOriginal func(ref, name, digest string) error

func (p *Project) storageOriginals(tx *catalogTx) (map[string]*StorageOriginalProblem, error) {
	originals := make(map[string]*StorageOriginalProblem)
	if tx == nil {
		return originals, nil
	}
	var collect collectStorageOriginal = func(ref, name, digest string) error {
		if !validMediaDigest(digest) || filepathLeaf(filepath.Base(name)) == "" || !filepath.IsLocal(name) {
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
	if err := tx.visitCatalogMediaRows("recording_takes", `SELECT job, digest, format FROM recording_takes WHERE job GLOB 'job:*' ORDER BY rowid`,
		func(ref, digest, format string) error {
			return collect(ref, recordingMediaName(digest, format), digest)
		}); err != nil {
		return nil, err
	}
	deliveries := `SELECT ref, audio_sha256, 'mp3' FROM spend_delivery_receipts ORDER BY rowid`
	if formats, err := tx.hasTable("spend_delivery_formats"); err != nil {
		return nil, err
	} else if formats {
		deliveries = `SELECT r.ref, r.audio_sha256, COALESCE(f.format, 'mp3') FROM spend_delivery_receipts r
			LEFT JOIN spend_delivery_formats f ON f.ref = r.ref ORDER BY r.rowid`
	}
	if err := tx.visitCatalogMediaRows("spend_delivery_receipts", deliveries, func(ref, digest, format string) error {
		return collect(ref, recordingMediaName(digest, format), digest)
	}); err != nil {
		return nil, err
	}
	if err := p.visitStorageRenders(tx, originals, collect); err != nil {
		return nil, err
	}
	if err := tx.visitStorageEvidence(originals, collect); err != nil {
		return nil, err
	}
	return originals, nil
}

func (p *Project) visitStorageRenders(tx *catalogTx, originals map[string]*StorageOriginalProblem, collect collectStorageOriginal) error {
	mixName := func(digest string) string {
		name := mixWAVName(digest)
		// Some renders intentionally share the original WAV. All other mixes
		// use their own retained path, including when its file is missing.
		if _, err := p.metadata.Lstat(name); errors.Is(err, fs.ErrNotExist) {
			original := recordingMediaName(digest, "wav")
			if originals[original] != nil {
				return original
			}
		}
		return name
	}
	if err := tx.visitCatalogMediaRows("mix_artifacts", `SELECT 'render:' || id, digest, '' FROM mix_artifacts ORDER BY rowid`,
		func(ref, digest, _ string) error { return collect(ref, mixName(digest), digest) }); err != nil {
		return err
	}
	if err := tx.visitCatalogMediaRows("scene_renders", `SELECT ref, json_extract(receipt, '$.digest'), '' FROM scene_renders
		UNION ALL SELECT r.ref, json_extract(stem.value, '$.digest'), json_extract(stem.value, '$.ref')
		FROM scene_renders r, json_each(r.receipt, '$.stems') stem`,
		func(ref, digest, stem string) error {
			name := renderWAVName(digest)
			if stem != "" && stem != ref {
				if err := collect(stem, name, digest); err != nil {
					return err
				}
			}
			return collect(ref, name, digest)
		}); err != nil {
		return err
	}
	if err := tx.visitCatalogMediaRows("program_renders", `SELECT r.ref, json_extract(chapter.value, '$.digest'), ''
		FROM program_renders r, json_each(r.receipt, '$.chapter_artifacts') chapter`,
		func(ref, digest, _ string) error { return collect(ref, mixName(digest), digest) }); err != nil {
		return err
	}
	return tx.visitCatalogMediaRows("program_deliveries", `SELECT ref, json_extract(receipt, '$.digest'), '' FROM program_deliveries
		UNION ALL SELECT d.ref, json_extract(chapter.value, '$.digest'), ''
		FROM program_deliveries d JOIN program_renders r ON r.ref = json_extract(d.receipt, '$.render'),
		json_each(r.receipt, '$.chapter_artifacts') chapter`,
		func(ref, digest, _ string) error { return collect(ref, mixName(digest), digest) })
}

func (tx *catalogTx) visitStorageEvidence(originals map[string]*StorageOriginalProblem, collect collectStorageOriginal) error {
	if err := tx.visitCatalogMediaRows("listening_audio", `SELECT a.id, coalesce(json_extract(a.body, '$.Snapshot'), ''),
		coalesce(CASE k.kind WHEN 'issue' THEN 'issue:' || k.ref ELSE k.ref END, '')
		FROM listening_audio a LEFT JOIN listening_audio_keeps k ON k.audio_id = a.id ORDER BY a.rowid`,
		func(ref, name, user string) error {
			if name == "" {
				return nil
			}
			if !validSnapshot(name) {
				return fmt.Errorf("invalid evidence identity for %q", ref)
			}
			digest := strings.TrimSuffix(strings.TrimPrefix(name, "script-"), ".wav")
			path := filepath.Join("listening", name)
			if user != "" {
				if err := collect(user, path, digest); err != nil {
					return err
				}
			}
			return collect(ref, path, digest)
		}); err != nil {
		return err
	}
	if err := tx.visitCatalogMediaRows("proposals", `SELECT id, body, '' FROM proposals ORDER BY rowid`,
		func(ref, raw, _ string) error {
			var record proposalRecord
			if err := json.Unmarshal([]byte(raw), &record); err != nil {
				return err
			}
			if record.Program != nil {
				if err := collect(ref, proposalProgramWAVName(ref), record.PreviewDigest); err != nil {
					return err
				}
			}
			var ops proposalOperations
			if err := json.Unmarshal(record.Operations, &ops); err != nil {
				return err
			}
			for _, input := range record.Dependencies {
				scene := strings.TrimPrefix(input.Source.Scene, ScenePrefix)
				digest := ops.Performance[scene].Digest
				if input.Source.Scene == record.Source.Scene {
					digest = record.PreviewDigest
				}
				if err := collect(ref, proposalWAVName(ref, scene), digest); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
		return err
	}
	if err := tx.visitCatalogMediaRows("saved_changes", `SELECT id, edits, '' FROM saved_changes
		WHERE receipt IS NULL AND NOT retired ORDER BY position`, func(ref, raw, _ string) error {
		var edit savedEdits
		if err := json.Unmarshal([]byte(raw), &edit); err != nil {
			return err
		}
		for _, asset := range edit.newAudioAssets() {
			if err := collect(ref, asset.name(), asset.Digest); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}

	byRef := make(map[string]map[string][]*StorageOriginalProblem)
	for _, original := range originals {
		for _, ref := range original.Refs {
			if byRef[ref] == nil {
				byRef[ref] = make(map[string][]*StorageOriginalProblem)
			}
			byRef[ref][original.Digest] = append(byRef[ref][original.Digest], original)
		}
	}
	addUser := func(ref, digest, user string) error {
		for _, original := range byRef[ref][digest] {
			original.Refs = append(original.Refs, user)
		}
		return nil
	}
	if err := tx.visitCatalogMediaRows("listening_ranges", `SELECT ref, digest, report_id FROM listening_ranges`, addUser); err != nil {
		return err
	}
	return tx.visitCatalogMediaRows("review_issues", `SELECT json_extract(body, '$.ref'), json_extract(body, '$.audio_sha256'),
		'issue:' || id FROM review_issues`, addUser)
}

func newStorageOriginals(originals map[string]*StorageOriginalProblem) *StorageOriginals {
	return &StorageOriginals{Checked: len(originals), Problems: []StorageOriginalProblem{}}
}

func (report *StorageOriginals) addProblem(original *StorageOriginalProblem, integrity string) {
	slices.Sort(original.Refs)
	original.Refs = slices.Compact(original.Refs)
	original.Integrity = integrity
	report.Problems = append(report.Problems, *original)
	report.Guidance = "Restore the exact original bytes at each reported path from a backup."
}

func (p *Project) verifyStorageOriginals(originals map[string]*StorageOriginalProblem) *StorageOriginals {
	report := newStorageOriginals(originals)
	for _, name := range slices.Sorted(maps.Keys(originals)) {
		original := originals[name]
		file, err := openBackupFile(p.metadata, filepath.ToSlash(filepath.Dir(name)), filepath.Base(name))
		if err == nil {
			var digest string
			digest, err = media.Digest(file)
			file.Close()
			if err == nil && digest != original.Digest {
				err = store.ErrDigestMismatch
			}
		}
		if err != nil {
			report.addProblem(original, storageIntegrity(err))
		}
	}
	return report
}

func storageIntegrity(err error) string {
	if errors.Is(err, fs.ErrNotExist) {
		return "missing"
	}
	return "damaged"
}

func (tx *catalogTx) visitCatalogOriginals(visit func(ref, name, digest string) error) error {
	for _, set := range []struct {
		table, query string
		filename     func(ref, digest, format string) string
	}{
		{"recording_takes", `SELECT 'take:' || id, digest, format FROM recording_takes`,
			func(_, digest, format string) string { return recordingMediaName(digest, format) }},
		{"retained_auditions", `SELECT handle, wav_digest, '' FROM retained_auditions`,
			func(_, digest, _ string) string { return auditionWAVName(digest) }},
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
