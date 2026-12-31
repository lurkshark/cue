package project

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/store"
)

type savedMediaCopy struct {
	parent, child *Project
	tx            *catalogTx
	copied        map[string]string
	storage       *savedStorage
}

func (child *Project) copySaveEvidence(parent *Project, snapshot *Inspection, now int64, storage *savedStorage) error {
	if snapshot.tx == nil {
		return nil
	}
	c := savedMediaCopy{parent: parent, child: child, tx: snapshot.tx, copied: make(map[string]string), storage: storage}
	if err := c.copyCatalogMedia(now); err != nil {
		return err
	}
	if err := validateSavedRecipes(snapshot); err != nil {
		return err
	}
	// Replace project-local identities after all referenced bytes are safe.
	if err := c.remapProposals(); err != nil {
		return err
	}
	if err := c.remapDeliveries(); err != nil {
		return err
	}
	if err := c.tx.checkSavedCitations(); err != nil {
		return err
	}
	return nil
}

func (c *savedMediaCopy) copyCatalogMedia(now int64) error {
	copyMedia := func(ref, name, digest string) error { return c.copyFile(ref, name, name, digest) }
	if err := c.tx.visitCatalogOriginals(copyMedia); err != nil {
		return err
	}
	if err := c.tx.saveRows("mix_artifacts", `SELECT 'render:' || id, digest, '' FROM mix_artifacts ORDER BY rowid`,
		func(ref, digest, _ string) error {
			name := mixWAVName(digest)
			// An exact render may use the catalog's original WAV instead.
			_, err := c.parent.metadata.Lstat(name)
			if errors.Is(err, fs.ErrNotExist) && c.copied[recordingMediaName(digest, "wav")] == digest {
				return nil
			}
			return copyMedia(ref, name, digest)
		}); err != nil {
		return err
	}
	if err := c.tx.saveRows("retained_auditions", fmt.Sprintf(`SELECT handle, wav_digest, '' FROM retained_auditions WHERE expires_at > %d ORDER BY rowid`, now),
		func(ref, digest, _ string) error { return copyMedia(ref, auditionWAVName(digest), digest) }); err != nil {
		return err
	}
	return c.tx.saveRows("sources", `SELECT 'source:' || id, digest, body FROM sources ORDER BY position`,
		func(ref, digest, body string) error {
			if fmt.Sprintf("%x", sha256.Sum256([]byte(body))) != digest {
				return sceneProblem(ErrSaveEvidence, ref, "restore the imported source bytes before saving")
			}
			return nil
		})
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
		{"voice_generation_events", `SELECT 'voice:' || voice_id, digest, '' FROM voice_generation_events WHERE digest <> ''`,
			func(_, digest, _ string) string { return (GenerationReference{Digest: digest}).filename() }},
		{"scene_placement_mixes", `SELECT ref, digest, '' FROM scene_placement_mixes WHERE frames > 0`,
			func(_, digest, _ string) string { return placementMixWAV(digest) }},
	} {
		err := tx.saveRows(set.table, set.query+` ORDER BY rowid`, func(ref, digest, format string) error {
			return visit(ref, set.filename(ref, digest, format), digest)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (c *savedMediaCopy) copyFile(ref, source, destination, digest string) error {
	fail := func(err error) error {
		if c.tx.ctx.Err() != nil {
			return c.tx.ctx.Err()
		}
		return sceneProblem(ErrSaveEvidence, ref, err.Error())
	}
	if !validMediaDigest(digest) || filepathLeaf(source) == "" || filepathLeaf(destination) == "" {
		return fail(errors.New("invalid catalog media identity"))
	}
	if retained, known := c.copied[destination]; known {
		if retained != digest {
			return fail(errors.New("conflicting catalog digests for the same media"))
		}
		return nil
	}
	size, err := store.Copy(c.tx.ctx, c.parent.metadata, source, c.child.metadata, destination, digest)
	if err != nil {
		return fail(err)
	}
	c.copied[destination] = digest
	c.storage.Parent = append(c.storage.Parent, storedAudio{source, digest, size})
	c.storage.Local = append(c.storage.Local, storedAudio{destination, digest, size})
	return nil
}

func filepathLeaf(name string) string {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
		return ""
	}
	return name
}

func (tx *catalogTx) saveRows(table, query string, visit func(string, string, string) error) error {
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

func validateSavedRecipes(view *Inspection) error {
	recipes, err := view.Recipes()
	if err != nil {
		return err
	}
	for _, recipe := range recipes {
		pin, err := view.Recipe(recipe.Ref)
		if err != nil {
			return sceneProblem(ErrSaveEvidence, recipe.Ref, err.Error())
		}
		pins := maps.Clone(pin.Dependencies)
		pins[recipe.Ref] = pin.Digest
		for _, ref := range slices.Sorted(maps.Keys(pins)) {
			if _, err := view.RecipeBytes(ref, pins[ref], 1<<20); err != nil {
				return sceneProblem(ErrSaveEvidence, ref, err.Error())
			}
		}
	}
	return nil
}

func (tx *catalogTx) checkSavedCitations() error {
	check := func(ref, digest, stage string) error {
		source, err := tx.reviewSource(ref)
		if err != nil {
			return sceneProblem(ErrSaveEvidence, ref, err.Error())
		}
		if source.Digest != digest || source.Stage != stage {
			return sceneProblem(ErrSaveEvidence, ref, "the cited audio no longer matches its retained identity")
		}
		return nil
	}
	if err := tx.saveRows("review_issues", `SELECT id, body, '' FROM review_issues ORDER BY position`,
		func(id, body, _ string) error {
			input, err := parseIssue([]byte(body), IssuePrefix+id)
			if err != nil {
				return sceneProblem(ErrSaveEvidence, IssuePrefix+id, err.Error())
			}
			return check(input.Ref, input.AudioSHA256, input.Stage)
		}); err != nil {
		return err
	}
	if err := tx.saveRows("issue_outcome_events", `SELECT version, verification, '' FROM issue_outcome_events
		WHERE verification IS NOT NULL ORDER BY rowid`, func(version, body, _ string) error {
		var result IssueVerification
		if err := json.Unmarshal([]byte(body), &result); err != nil {
			return sceneProblem(ErrSaveEvidence, version, err.Error())
		}
		return check(result.Ref, result.AudioSHA256, result.Stage)
	}); err != nil {
		return err
	}
	return tx.saveRows("review_observations", `SELECT ref, digest, stage FROM review_observations ORDER BY position`, check)
}

func (c *savedMediaCopy) remapDeliveries() error {
	refs, err := c.tx.programRenderRefs()
	if err != nil {
		return err
	}
	observationTable, err := c.tx.hasDeliveryTable("review_observations")
	if err != nil {
		return err
	}
	publicationTable, err := c.tx.hasDeliveryTable("program_deliveries")
	if err != nil {
		return err
	}
	for _, render := range refs {
		old, local := deliveryRef(c.parent.ID(), render), deliveryRef(c.child.ID(), render)
		if c.tx.hasDecisions {
			if _, err := c.tx.Exec(`UPDATE review_decisions SET target = ? WHERE target = ?`, local, old); err != nil {
				return err
			}
		}
		if observationTable {
			if _, err := c.tx.Exec(`UPDATE review_observations SET ref = ? WHERE ref = ?`, local, old); err != nil {
				return err
			}
		}
		if publicationTable {
			if _, err := c.tx.Exec(`UPDATE program_deliveries SET ref = ?, receipt = json_set(receipt, '$.ref', ?) WHERE ref = ?`,
				local, local, old); err != nil {
				return err
			}
		}
	}
	return nil
}
