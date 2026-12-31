package project

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// Allow a script to finish within its default deadline before refusing a writer.
const catalogBusyWait = 20 * time.Second

type catalogMode int

const (
	catalogRead catalogMode = iota
	catalogWrite
	catalogCreate
	catalogProbe
	catalogUpgrade
)

func IsCatalogBusy(err error) bool {
	if errors.Is(err, errCatalogChanged) {
		return true
	}
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) {
		return false
	}
	// The low byte is the primary result code, including for extended errors.
	code := sqliteErr.Code() & 0xff
	return code == sqlite3.SQLITE_BUSY || code == sqlite3.SQLITE_LOCKED
}

const productionSchema = `
CREATE TABLE IF NOT EXISTS content_revisions (
	position INTEGER PRIMARY KEY,
	revision TEXT NOT NULL UNIQUE,
	interview TEXT
) STRICT;
CREATE TABLE IF NOT EXISTS brief (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	revision TEXT NOT NULL,
	body TEXT NOT NULL
) STRICT;`

type catalogTx struct {
	*sql.Tx
	db                    *sql.DB
	ctx                   context.Context
	projectID             string
	hasSources            bool
	hasVoices             bool
	versioned             bool
	hasBriefReplacements  bool
	legacyScenes          bool
	hasSceneBook          bool
	hasRecordings         bool
	hasRecordingReceipts  bool
	hasPerformanceNames   bool
	hasEditNames          bool
	hasRecordingSwitches  bool
	hasVoiceSamples       bool
	hasReviewObservations bool
	hasAlignments         bool
	hasDecisions          bool
	hasIssues             bool
	hasIssueResolutions   bool
	hasIssueOutcomeEvents bool
	hasRegenerations      bool
	hasRegenerationGrants bool
	hasRunReceipts        bool
	hasStrategyChanges    bool
	hasStrategies         bool
	hasPerformanceEdits   bool
	hasProposals          bool
	hasProposalReceipts   bool
	hasSounds             bool
	hasPlacementMixes     bool
	hasTakeMarks          bool
	hasRecipes            bool
	hasRecordingQuotes    bool
	hasPronunciationNotes bool
	hasSpendLedger        bool
	hasSpendSubmissions   bool
	hasSpendDelivery      bool
	hasFalQueue           bool
	hasProviderRecordings bool
	hasUnusableCosts      bool

	hasReferenceProvenance bool
}

func (p *Project) beginCatalog(mode catalogMode) (*catalogTx, error) {
	return p.beginCatalogContext(context.Background(), mode)
}

func (p *Project) beginCatalogContext(ctx context.Context, mode catalogMode) (*catalogTx, error) {
	for {
		c, err := p.beginCatalogTx(ctx, mode)
		if c == nil || err != nil {
			return nil, err
		}
		version, err := readCatalogVersion(c.QueryRow(`PRAGMA user_version`))
		if err == nil && version < catalogVersion {
			c.close()
			if err := p.upgradeCatalog(ctx); err != nil {
				return nil, err
			}
			continue
		}
		if err == nil {
			err = c.loadSchema()
		}
		if err != nil {
			c.close()
			return nil, err
		}
		return c, nil
	}
}

func (p *Project) beginCatalogTx(ctx context.Context, mode catalogMode) (*catalogTx, error) {
	db, err := p.openCatalog(ctx, mode)
	if db == nil || err != nil {
		return nil, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &catalogTx{Tx: tx, db: db, ctx: ctx, projectID: p.initial.Project}, nil
}

func (c *catalogTx) loadSchema() error {
	return c.QueryRow(`SELECT
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'sources'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'voices'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'content_revisions'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'brief_replacements'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'scenes'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'scene_book'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'recording_takes'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'recording_receipts'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'performance_names'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'performance_edit_names'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'recording_switches'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'voice_listening_samples'),
		EXISTS(SELECT 1 FROM pragma_table_info('voice_generation_events') WHERE name = 'source_take'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'review_observations'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'transcript_alignments'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'review_decisions'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'review_issues'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'issue_resolutions'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'issue_outcome_events'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'issue_regenerations'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'regeneration_grants'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'run_receipts'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'strategy_changes'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'strategy_definitions'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'performance_edits'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'proposals'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'proposal_receipts'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'sound_assets'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'scene_placement_mixes'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'take_marks'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'named_recipes'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'recording_quotes'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'pronunciation_notes'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'spend_budget'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'spend_submissions'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'spend_delivery_receipts'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'spend_fal_queue'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'provider_recording_takes'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'spend_unusable_costs')`).
		Scan(&c.hasSources, &c.hasVoices, &c.versioned, &c.hasBriefReplacements, &c.legacyScenes, &c.hasSceneBook, &c.hasRecordings, &c.hasRecordingReceipts, &c.hasPerformanceNames, &c.hasEditNames, &c.hasRecordingSwitches, &c.hasVoiceSamples, &c.hasReferenceProvenance, &c.hasReviewObservations, &c.hasAlignments, &c.hasDecisions, &c.hasIssues, &c.hasIssueResolutions, &c.hasIssueOutcomeEvents, &c.hasRegenerations, &c.hasRegenerationGrants, &c.hasRunReceipts, &c.hasStrategyChanges, &c.hasStrategies, &c.hasPerformanceEdits, &c.hasProposals, &c.hasProposalReceipts, &c.hasSounds, &c.hasPlacementMixes, &c.hasTakeMarks, &c.hasRecipes, &c.hasRecordingQuotes, &c.hasPronunciationNotes, &c.hasSpendLedger, &c.hasSpendSubmissions, &c.hasSpendDelivery, &c.hasFalQueue, &c.hasProviderRecordings, &c.hasUnusableCosts)
}

func (c *catalogTx) Query(query string, args ...any) (*sql.Rows, error) {
	return c.Tx.QueryContext(c.ctx, query, args...)
}

func (c *catalogTx) QueryRow(query string, args ...any) *sql.Row {
	return c.Tx.QueryRowContext(c.ctx, query, args...)
}

func (c *catalogTx) close() {
	c.Rollback()
	c.db.Close()
}

func (c *catalogTx) ensureSchema() error {
	if !c.hasSources {
		if _, err := c.Exec(sourceSchema); err != nil {
			return err
		}
		c.hasSources = true
	}
	if !c.versioned {
		if _, err := c.Exec(productionSchema); err != nil {
			return err
		}
		c.versioned = true
	}
	return nil
}

func (c *catalogTx) identity(initial Identity) (Identity, error) {
	id := initial
	if c == nil {
		return id, nil
	}
	if c.versioned {
		query := `SELECT revision FROM content_revisions`
		if c.hasRecordings {
			// Role takes have immutable evidence revisions outside the script's
			// content history. They leave the program input revision intact.
			query += ` AS v WHERE NOT EXISTS (
				SELECT 1 FROM recording_takes t WHERE t.revision = v.revision AND t.scene_id IS NULL
			)`
		}
		err := c.QueryRow(query + ` ORDER BY position DESC LIMIT 1`).Scan(&id.Revision)
		if !errors.Is(err, sql.ErrNoRows) {
			return id, err
		}
	}
	// Older catalogs kept the current content revision on the last source.
	if c.hasSources {
		err := c.QueryRow(`SELECT revision FROM sources ORDER BY position DESC LIMIT 1`).Scan(&id.Revision)
		if !errors.Is(err, sql.ErrNoRows) {
			return id, err
		}
	}
	return id, nil
}

func (c *catalogTx) recordRevision(id *Identity, interview *string) error {
	id.Revision = newContentRevision()
	return c.insertRevision(id.Revision, interview)
}

func newContentRevision() string { return "revision_" + rand.Text() }

func (c *catalogTx) insertRevision(revision string, interview *string) error {
	_, err := c.Exec(`INSERT INTO content_revisions (revision, interview) VALUES (?, ?)`, revision, interview)
	return err
}
