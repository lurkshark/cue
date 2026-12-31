package project

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/store"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const catalogVersion = 6

var (
	ErrCatalogTooNew   = errors.New("project catalog is too new")
	errCatalogChanged  = errors.New("catalog changed during the compatibility check")
	errCatalogProbeWAL = errors.New("catalog version must be read from a WAL snapshot")
)

func readCatalogVersion(row *sql.Row) (int, error) {
	var version int
	if err := row.Scan(&version); err != nil {
		return 0, err
	}
	if version > catalogVersion {
		return 0, fmt.Errorf("%w: catalog schema version %d, Cue supports version %d", ErrCatalogTooNew, version, catalogVersion)
	}
	if version < 0 {
		return 0, fmt.Errorf("invalid catalog schema version %d", version)
	}
	return version, nil
}

// PrepareCatalog checks compatibility before a command can use project files
// or a provider. Only older catalogs need to acquire the writer.
func (p *Project) PrepareCatalog() error {
	ctx := context.Background()
	deadline := time.Now().Add(catalogBusyWait)
	for {
		version, found, err := p.probeCatalogVersion(ctx)
		if errors.Is(err, errCatalogChanged) && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if err != nil || !found || version == catalogVersion {
			return err
		}
		return p.upgradeCatalog(ctx)
	}
}

func (p *Project) probeCatalogVersion(ctx context.Context) (version int, found bool, err error) {
	db, err := p.openCatalog(ctx, catalogProbe)
	if errors.Is(err, errCatalogProbeWAL) {
		version, err = p.probeCatalogSnapshot(ctx)
		return version, true, err
	}
	if db == nil || err != nil {
		return 0, false, err
	}
	version, err = readCatalogVersion(db.QueryRowContext(ctx, `PRAGMA user_version`))
	db.Close()
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) && sqliteErr.Code() == sqlite3.SQLITE_READONLY_ROLLBACK {
		version, err = p.probeCatalogSnapshot(ctx)
	}
	return version, true, err
}

// Let SQLite examine a private snapshot before allowing it to touch the real
// journal or WAL. In particular, recovery must not rewrite a newer catalog.
func (p *Project) probeCatalogSnapshot(ctx context.Context) (int, error) {
	var version int
	err := p.withCatalogSnapshot(func(snapshot *Project) error {
		db, err := snapshot.openCatalog(ctx, catalogRead)
		if err != nil {
			return err
		}
		defer db.Close()
		version, err = readCatalogVersion(db.QueryRowContext(ctx, `PRAGMA user_version`))
		return err
	})
	return version, err
}

func (p *Project) withCatalogSnapshot(read func(*Project) error) error {
	dir, err := os.MkdirTemp("", "cue-catalog-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	files := []string{catalogName, catalogName + "-journal", catalogName + "-wal"}
	stats := make([]fs.FileInfo, len(files))
	for i, name := range files {
		file, err := store.OpenFile(p.metadata, name)
		if i > 0 && errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		stats[i], err = file.Stat()
		if err == nil {
			var dst *os.File
			dst, err = root.Create(name)
			if err == nil {
				_, err = io.Copy(dst, file)
				err = errors.Join(err, dst.Close())
			}
		}
		file.Close()
		if err != nil {
			return err
		}
	}
	for i, name := range files {
		before := stats[i]
		after, err := p.metadata.Lstat(name)
		if before == nil && errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if before == nil || err != nil || !os.SameFile(before, after) ||
			before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
			return errCatalogChanged
		}
	}
	return read(&Project{initial: p.initial, metadata: root})
}

func (p *Project) upgradeCatalog(ctx context.Context) error {
	c, err := p.beginCatalogTx(ctx, catalogUpgrade)
	if c == nil || err != nil {
		return err
	}
	defer c.close()
	// Recheck under the immediate transaction. A competing opener may have
	// upgraded the catalog while this connection was waiting for the writer.
	version, err := readCatalogVersion(c.QueryRow(`PRAGMA user_version`))
	if err != nil || version == catalogVersion {
		return err
	}
	if err := c.installCatalogSchema(); err != nil {
		return err
	}
	return c.Commit()
}

func (c *catalogTx) installCatalogSchema() error {
	// Version zero includes catalogs with just a source as well as catalogs
	// that already have most of the production and spending tables.
	if err := c.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'scenes')`).
		Scan(&c.legacyScenes); err != nil {
		return err
	}
	if err := c.ensureSceneBook(); err != nil {
		return err
	}
	for _, schema := range []string{
		briefReplacementsSchema, strategyChangesSchema, strategySchema, voiceSchema,
		voiceListeningSchema, voiceGenerationSchema,
		recordingSchema, recordingReceiptSchema, recordingSwitchSchema, performanceNamesSchema, editNamesSchema,
		reviewObservationsSchema, transcriptSchema, decisionSchema, issueSchema, issueResolutionSchema,
		issueOutcomeSchema, regenerationSchema, regenerationGrantSchema, runReceiptsSchema,
		editSchema, proposalSchema, proposalReceiptsSchema, soundSchema, placementMixSchema, takeMarkSchema,
		recipeSchema, recordingQuoteSchema, pronunciationNoteSchema, retainedAuditionSchema,
		roleAuditionSchema,
		mixArtifactSchema, programRenderSchema, programEditHistorySchema, programRepairSchema, deliverySchema, storageMembersSchema,
		spendLedgerSchema, externalChargeSchema, spendSubmissionSchema, spendDeliverySchema, spendFalQueueSchema,
		providerRecordingSchema, manualChargeSchema, unusableCostSchema, recordedDeliverySchema,
	} {
		if _, err := c.ExecContext(c.ctx, schema); err != nil {
			return err
		}
	}
	var hasReason bool
	if err := c.QueryRow(`SELECT EXISTS(SELECT 1 FROM pragma_table_info('spend_submission_failures') WHERE name = 'failure_reason')`).Scan(&hasReason); err != nil {
		return err
	}
	if !hasReason {
		if _, err := c.Exec(`ALTER TABLE spend_submission_failures ADD COLUMN failure_reason TEXT`); err != nil {
			return err
		}
	}
	var hasWithdrawalReason bool
	if err := c.QueryRow(`SELECT EXISTS(SELECT 1 FROM pragma_table_info('review_observations') WHERE name = 'withdrawn_reason')`).
		Scan(&hasWithdrawalReason); err != nil {
		return err
	}
	if !hasWithdrawalReason {
		if _, err := c.Exec(`ALTER TABLE review_observations ADD COLUMN withdrawn_reason TEXT`); err != nil {
			return err
		}
	}
	c.hasVoiceSamples = true
	if err := c.QueryRow(`SELECT EXISTS(SELECT 1 FROM pragma_table_info('voice_generation_events') WHERE name = 'source_take')`).
		Scan(&c.hasReferenceProvenance); err != nil {
		return err
	}
	if err := c.ensureVoiceSamples(); err != nil {
		return err
	}
	// Older catalogs retain their recorded extents. These columns are null
	// until a take is measured with the gapless decoder at import.
	for _, column := range []string{"start_trim_frames", "end_trim_frames"} {
		var exists bool
		if err := c.QueryRow(`SELECT EXISTS(SELECT 1 FROM pragma_table_info('recording_takes') WHERE name = ?)`, column).
			Scan(&exists); err != nil {
			return err
		}
		if !exists {
			if _, err := c.Exec(`ALTER TABLE recording_takes ADD COLUMN ` + column + ` INTEGER`); err != nil {
				return err
			}
		}
	}
	if err := c.allowScenelessTakes(); err != nil {
		return err
	}
	_, err := c.ExecContext(c.ctx, fmt.Sprintf("PRAGMA user_version = %d", catalogVersion))
	return err
}

func (c *catalogTx) allowScenelessTakes() error {
	var sceneRequired bool
	if err := c.QueryRow(`SELECT "notnull" FROM pragma_table_info('recording_takes') WHERE name = 'scene_id'`).
		Scan(&sceneRequired); err != nil || !sceneRequired {
		return err
	}
	// Rebuild the table under the schema writer with foreign keys disabled.
	// Keeping the original name preserves incoming references from take evidence.
	schema := strings.Replace(recordingTakeSchema, "recording_takes", "recording_takes_v6", 1)
	if _, err := c.Exec(schema + `
		INSERT INTO recording_takes_v6
			(rowid, id, scene_id, job, revision, source_path, format, digest, sample_rate,
			 channels, frames, duration_ms, peak, downmixed_peak, start_trim_frames, end_trim_frames)
		SELECT rowid, id, scene_id, job, revision, source_path, format, digest, sample_rate,
			channels, frames, duration_ms, peak, downmixed_peak, start_trim_frames, end_trim_frames
		FROM recording_takes ORDER BY rowid;
		DROP TABLE recording_takes;
		ALTER TABLE recording_takes_v6 RENAME TO recording_takes;`); err != nil {
		return err
	}
	var invalid bool
	if err := c.QueryRow(`SELECT EXISTS(SELECT 1 FROM pragma_foreign_key_check)`).Scan(&invalid); err != nil {
		return err
	}
	if invalid {
		return errors.New("take catalog migration found invalid foreign keys")
	}
	return nil
}
