package project

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/store"
	"modernc.org/sqlite"
)

var ErrStorageDamage = errors.New("retained project files are missing or damaged")

type OriginalWork struct {
	Orders  []string `json:"orders"`
	Parts   []string `json:"parts"`
	Changes []string `json:"changes"`
}

type DuplicateReport struct {
	Identity
	Path                    string            `json:"path"`
	LeftWithOriginal        *OriginalWork     `json:"left_with_original,omitempty"`
	VoicesNeedingPermission []string          `json:"voices_needing_permission,omitempty"`
	Originals               *StorageOriginals `json:"originals,omitempty"`
	NextArgs                []string          `json:"next_args,omitempty"`
}

func (p *Project) Duplicate(path string, backup bool) (DuplicateReport, error) {
	report := DuplicateReport{Path: path}
	target, err := filepath.Abs(path)
	if err != nil {
		return report, err
	}
	if _, err := os.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			err = occupied(path)
		}
		return report, err
	}
	parentPath, err := filepath.EvalSymlinks(filepath.Dir(target))
	if err != nil {
		return report, err
	}
	relative, err := filepath.Rel(p.metadata.Name(), parentPath)
	if err == nil && filepath.IsLocal(relative) {
		return report, errors.New("the destination cannot be inside the source project data")
	}
	parent, err := os.OpenRoot(parentPath)
	if err != nil {
		return report, err
	}
	defer parent.Close()
	stage := ".cue-transfer-" + rand.Text()
	if err := parent.Mkdir(stage, 0o700); err != nil {
		return report, err
	}
	defer parent.RemoveAll(stage)
	metadata, err := store.OpenDirectory(parent, stage)
	if err != nil {
		return report, err
	}
	defer metadata.Close()

	dest := &Project{initial: p.initial, metadata: metadata}
	if err := p.copyCatalog(dest); err != nil {
		return report, err
	}
	if !backup {
		dest.initial.Project = "project_" + rand.Text()
	}
	if err := dest.prepareDuplicate(p.initial.Project, backup, &report); err != nil {
		return report, err
	}
	var originals map[string]*StorageOriginalProblem
	err = dest.readCatalog(func(tx *catalogTx) error {
		originals, err = p.storageOriginals(tx)
		return err
	})
	if err != nil {
		return report, err
	}
	report.Originals, err = p.copyStorageOriginals(metadata, originals)
	if err != nil {
		return report, err
	}
	if backup {
		if err := copyBackupFiles(p.metadata, metadata, originals); err != nil {
			return report, err
		}
	}
	if err := publishMarker(metadata, marker{Version: markerVersion, Identity: dest.initial}); err != nil {
		return report, err
	}

	// Reserve the destination exclusively. The staged metadata has no project
	// root until the single rename installs it under this new directory.
	name := filepath.Base(target)
	if err := parent.Mkdir(name, 0o755); err != nil {
		if errors.Is(err, fs.ErrExist) {
			err = occupied(path)
		}
		return report, err
	}
	if err := store.PublishDirectory(parent, stage, filepath.Join(name, metadataDir)); err != nil {
		// If publication already happened, the destination is complete.
		// Remove the reservation only if still empty.
		_ = parent.Remove(name)
		return report, err
	}
	report.NextArgs = []string{"--project", path, "next"}
	return report, nil
}

func (p *Project) copyCatalog(dest *Project) error {
	ctx := context.Background()
	db, err := p.openCatalog(ctx, catalogRead)
	if err != nil {
		return err
	}
	if db == nil {
		return dest.initCatalog()
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	path := filepath.ToSlash(filepath.Join(dest.metadata.Name(), catalogName))
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	dsn := url.URL{Scheme: "file", Path: path}
	return conn.Raw(func(dc any) error {
		source := dc.(interface {
			NewBackup(string) (*sqlite.Backup, error)
		})
		backup, err := source.NewBackup(dsn.String())
		if err != nil {
			return err
		}
		_, err = backup.Step(-1)
		return errors.Join(err, backup.Finish())
	})
}

func (p *Project) prepareDuplicate(originalID string, backup bool, report *DuplicateReport) error {
	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return err
	}
	defer tx.close()
	report.Identity, err = tx.identity(p.initial)
	if err != nil {
		return err
	}
	if backup {
		if err := tx.disableInheritedSpending(); err != nil {
			return err
		}
		return tx.Commit()
	}
	left := &OriginalWork{Orders: []string{}, Parts: []string{}, Changes: []string{}}
	if err := tx.leftWithOriginal(left, originalID); err != nil {
		return err
	}
	report.LeftWithOriginal = left
	if err := tx.removeInheritedWork(originalID); err != nil {
		return err
	}
	if err := tx.markCopiedGenerationHistory(originalID, &report.VoicesNeedingPermission); err != nil {
		return err
	}
	return tx.Commit()
}

func (tx *catalogTx) markCopiedGenerationHistory(original string, voices *[]string) error {
	if !tx.hasVoiceSamples {
		return nil
	}
	if _, err := tx.Exec(generationScopeSchema); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO voice_generation_scope (event, origin_project)
		SELECT position, ? FROM voice_generation_events WHERE true
		ON CONFLICT (event) DO UPDATE SET origin_project = excluded.origin_project
		WHERE voice_generation_scope.origin_project = ''`, original); err != nil {
		return err
	}
	return tx.collectDuplicateRefs("voice_generation_events", `SELECT voice_id FROM voice_generation_events
		WHERE position IN (SELECT max(position) FROM voice_generation_events GROUP BY voice_id)
		AND withdrawal_reason = '' ORDER BY voice_id`, voices)
}

func (tx *catalogTx) leftWithOriginal(left *OriginalWork, original string) error {
	if err := tx.collectDuplicateRefs("saved_changes", `SELECT id FROM saved_changes
		WHERE project_id = ? AND receipt IS NULL AND NOT retired ORDER BY position`,
		&left.Changes, original); err != nil {
		return err
	}
	if err := tx.collectDuplicateRefs("recording_orders", `SELECT id FROM recording_orders o
		WHERE project_id = ? AND EXISTS (
			SELECT 1 FROM recording_order_parts p LEFT JOIN spend_attempts a ON p.attempt_ref = a.ref
			WHERE p.order_id = o.id AND ((p.attempt_ref IS NULL AND
			json_extract(CAST(p.summary AS TEXT), '$.state') IN ('ready', 'pending')) OR
			(a.ref IS NOT NULL AND a.charge_micros IS NULL))) ORDER BY position`,
		&left.Orders, original); err != nil {
		return err
	}
	return tx.collectDuplicateRefs("recording_order_parts", `SELECT p.id FROM recording_order_parts p
		JOIN recording_orders o ON o.id = p.order_id JOIN spend_attempts a ON a.ref = p.attempt_ref
		WHERE o.project_id = ? AND a.charge_micros IS NULL ORDER BY p.position`, &left.Parts, original)
}

func (tx *catalogTx) collectDuplicateRefs(table, query string, dest *[]string, args ...any) error {
	exists, err := tx.hasTable(table)
	if err != nil || !exists {
		return err
	}
	rows, err := tx.Query(query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var ref string
		if err := rows.Scan(&ref); err != nil {
			return err
		}
		*dest = append(*dest, ref)
	}
	return rows.Err()
}

func (tx *catalogTx) removeInheritedWork(original string) error {
	if _, err := tx.Exec(`PRAGMA defer_foreign_keys = ON`); err != nil {
		return err
	}
	if exists, err := tx.hasTable("listening_audio"); err != nil {
		return err
	} else if exists {
		if _, err := tx.Exec(`DELETE FROM listening_audio WHERE id IN (
			SELECT audio_id FROM listening_audio_keeps WHERE kind = 'change'
			AND ref IN (SELECT id FROM saved_changes WHERE receipt IS NULL))
			AND id NOT IN (SELECT audio_id FROM listening_audio_keeps WHERE kind != 'change'
			OR ref IN (SELECT id FROM saved_changes WHERE receipt IS NOT NULL));
			DELETE FROM listening_audio_keeps WHERE kind = 'change'
			AND ref IN (SELECT id FROM saved_changes WHERE receipt IS NULL)`); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM saved_changes WHERE receipt IS NULL;
		DELETE FROM saved_change_runs WHERE NOT EXISTS (SELECT 1 FROM saved_changes c
		WHERE c.project_id = saved_change_runs.project_id AND c.run_id = saved_change_runs.id);
		DELETE FROM role_auditions WHERE state != 'playable';
		DELETE FROM proposals WHERE NOT EXISTS
		(SELECT 1 FROM proposal_receipts r WHERE r.proposal_id = proposals.id)`); err != nil {
		return err
	}
	for _, table := range []string{"saved_changes", "saved_change_runs", "run_receipts", "proposal_receipts"} {
		if _, err := tx.Exec("UPDATE "+table+" SET project_id = ? WHERE project_id = ?", tx.projectID, original); err != nil {
			return err
		}
	}
	for _, table := range []string{
		"recording_order_retakes", "recording_order_sends", "recording_order_allocations",
		"recording_order_grants", "recording_order_parts", "recording_orders", "inherited_recording_orders",
		"regeneration_grants", "spend_grant_policies", "inherited_spend_grants", "spend_grants",
		"spend_fal_queue", "spend_delivery_formats", "spend_delivery_receipts", "spend_recorded_deliveries",
		"spend_submission_failures", "spend_submissions", "spend_unusable_costs", "spend_manual_charges",
		"spend_attempts", "spend_budget", "spend_external_charges", "recording_quotes", "result_pages",
	} {
		exists, err := tx.hasTable(table)
		if err != nil {
			return err
		}
		if exists {
			if _, err := tx.Exec("DELETE FROM " + table); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *Project) copyStorageOriginals(dest *os.Root, originals map[string]*StorageOriginalProblem) (*StorageOriginals, error) {
	report := newStorageOriginals(originals)
	for _, name := range slices.Sorted(maps.Keys(originals)) {
		item := originals[name]
		err := copyStorageOriginal(p.metadata, dest, name, item.Digest)
		if err != nil {
			report.addProblem(item, storageIntegrity(err))
		}
	}
	if len(report.Problems) != 0 {
		return report, ErrStorageDamage
	}
	return report, nil
}

func copyStorageOriginal(source, dest *os.Root, name, digest string) error {
	if dir := filepath.Dir(name); dir != "." {
		src, err := store.OpenDirectory(source, dir)
		if err != nil {
			return err
		}
		defer src.Close()
		if err := dest.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		dst, err := store.OpenDirectory(dest, dir)
		if err != nil {
			return err
		}
		defer dst.Close()
		source, dest, name = src, dst, filepath.Base(name)
	}
	_, err := store.Copy(context.Background(), source, name, dest, name, digest)
	return err
}

func copyBackupFiles(source, dest *os.Root, originals map[string]*StorageOriginalProblem) error {
	folder, err := source.Open(".")
	if err != nil {
		return err
	}
	defer folder.Close()
	return walkStorageUsage(folder, "", nil, func(parent string, info fs.FileInfo) error {
		name := filepath.Join(parent, info.Name())
		if originals[name] != nil || parent == "" && (name == markerName || slices.Contains(catalogFiles[:], name)) {
			return nil
		}
		path := filepath.Join(source.Name(), name)
		input, err := openBackupFile(source, parent, info.Name())
		if errors.Is(err, fs.ErrNotExist) {
			return nil // Transient staging and disposable cache files can disappear.
		}
		if err != nil {
			return fmt.Errorf("read backup source %q: %w", path, err)
		}
		defer input.Close()
		if parent != "" {
			if err := dest.MkdirAll(parent, 0o700); err != nil {
				return err
			}
		}
		output, err := dest.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
		if err != nil {
			return err
		}
		_, err = io.Copy(output, input)
		if err == nil {
			err = output.Sync()
		}
		return errors.Join(err, output.Close())
	})
}

func openBackupFile(root *os.Root, parent, name string) (*os.File, error) {
	for component := range strings.SplitSeq(parent, "/") {
		if component == "" || component == "." {
			continue
		}
		child, err := store.OpenDirectory(root, component)
		if err != nil {
			return nil, err
		}
		defer child.Close()
		root = child
	}
	return store.OpenFile(root, name)
}
