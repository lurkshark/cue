package project

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/store"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// Allow a script to finish within its default deadline before refusing a writer.
const catalogBusyWait = 20 * time.Second

var catalogFiles = [...]string{catalogName, catalogName + "-journal", catalogName + "-wal", catalogName + "-shm"}

type catalogMode int

const (
	catalogRead catalogMode = iota
	catalogWrite
	catalogCreate
	catalogProbe
)

func IsCatalogBusy(err error) bool {
	if errors.Is(err, errCatalogChanged) || errors.Is(err, errCatalogProbeWAL) {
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
	hasBriefAnswers       bool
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
	hasRecordingQuotes    bool
	hasPronunciationNotes bool
	hasReadingVersions    bool
	hasSpendLedger        bool
	hasSpendSubmissions   bool
	hasSpendDelivery      bool
	hasFalQueue           bool
	hasProviderRecordings bool
	hasUnusableCosts      bool
}

func (p *Project) beginCatalog(mode catalogMode) (*catalogTx, error) {
	return p.beginCatalogContext(context.Background(), mode)
}

func (p *Project) beginCatalogContext(ctx context.Context, mode catalogMode) (*catalogTx, error) {
	c, err := p.beginCatalogTx(ctx, mode)
	if c == nil || err != nil {
		return nil, err
	}
	if err := c.checkVersion(); err != nil {
		c.close()
		return nil, err
	}
	if err := c.loadSchema(); err != nil {
		c.close()
		return nil, err
	}
	return c, nil
}

func (c *catalogTx) checkVersion() error {
	var version int
	if err := c.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version != catalogVersion {
		return formatError("The catalog", version, catalogVersion)
	}
	return nil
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
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'brief_answer_versions'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'scene_book'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'recording_takes'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'recording_receipts'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'performance_names'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'performance_edit_names'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'recording_switches'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'voice_listening_samples'),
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
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'recording_quotes'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'pronunciation_notes'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'pronunciation_revisions'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'spend_budget'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'spend_submissions'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'spend_delivery_receipts'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'spend_fal_queue'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'provider_recording_takes'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'spend_unusable_costs')`).
		Scan(&c.hasSources, &c.hasVoices, &c.versioned, &c.hasBriefReplacements, &c.hasBriefAnswers, &c.hasSceneBook, &c.hasRecordings, &c.hasRecordingReceipts, &c.hasPerformanceNames, &c.hasEditNames, &c.hasRecordingSwitches, &c.hasVoiceSamples, &c.hasReviewObservations, &c.hasAlignments, &c.hasDecisions, &c.hasIssues, &c.hasIssueResolutions, &c.hasIssueOutcomeEvents, &c.hasRegenerations, &c.hasRegenerationGrants, &c.hasRunReceipts, &c.hasStrategyChanges, &c.hasStrategies, &c.hasPerformanceEdits, &c.hasProposals, &c.hasProposalReceipts, &c.hasSounds, &c.hasPlacementMixes, &c.hasTakeMarks, &c.hasRecordingQuotes, &c.hasPronunciationNotes, &c.hasReadingVersions, &c.hasSpendLedger, &c.hasSpendSubmissions, &c.hasSpendDelivery, &c.hasFalQueue, &c.hasProviderRecordings, &c.hasUnusableCosts)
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

var errCatalogProbeWAL = errors.New("read the catalog from a private WAL snapshot")

// Read the catalog without letting SQLite update the project's journal or WAL.
func (p *Project) readCatalog(read func(*catalogTx) error) error {
	deadline := time.Now().Add(catalogBusyWait)
	for {
		err := p.readCatalogMode(catalogProbe, read)
		var sqliteErr *sqlite.Error
		if errors.Is(err, errCatalogProbeWAL) || errors.As(err, &sqliteErr) && sqliteErr.Code() == sqlite3.SQLITE_READONLY_ROLLBACK {
			err = p.withCatalogSnapshot(func(snapshot *Project) error {
				return snapshot.readCatalogMode(catalogRead, read)
			})
		}
		if !errors.Is(err, errCatalogChanged) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (p *Project) readCatalogMode(mode catalogMode, read func(*catalogTx) error) error {
	c, err := p.beginCatalogContext(context.Background(), mode)
	if err != nil {
		return err
	}
	if c != nil {
		defer c.close()
	}
	return read(c)
}

func (p *Project) ReadIdentity() (Identity, error) {
	id := p.initial
	err := p.readCatalog(func(c *catalogTx) error {
		var err error
		id, err = c.identity(p.initial)
		return err
	})
	return id, err
}

func (p *Project) openCatalog(ctx context.Context, access catalogMode) (*sql.DB, error) {
	var exists, hasWAL bool
	for _, name := range catalogFiles {
		info, err := p.metadata.Lstat(name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			return nil, err
		case !info.Mode().IsRegular():
			return nil, fmt.Errorf("project catalog file %q must be a regular file", name)
		}
		exists = exists || name == catalogName
		hasWAL = hasWAL || name == catalogName+"-wal"
	}
	if !exists && access != catalogCreate {
		return nil, nil
	}
	if access == catalogProbe && hasWAL {
		// Even a read-only SQLite connection can update the WAL read
		// marks if it shares a mapping with another connection.
		return nil, errCatalogProbeWAL
	}
	mode := "rw"
	switch access {
	case catalogCreate:
		mode = "rwc"
	case catalogProbe:
		mode = "ro"
	}
	path := filepath.ToSlash(filepath.Join(p.metadata.Name(), catalogName))
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	busyTimeout := catalogBusyWait.Milliseconds()
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil, context.DeadlineExceeded
		}
		busyTimeout = min(busyTimeout, (remaining + time.Millisecond - 1).Milliseconds())
	}
	query := fmt.Sprintf("mode=%s&_pragma=busy_timeout(%d)&_pragma=foreign_keys(1)", mode, busyTimeout)
	switch access {
	case catalogWrite, catalogCreate:
		query += "&_txlock=immediate"
	case catalogProbe:
		query += "&readonly_shm=1&_pragma=temp_store(MEMORY)"
		file, err := store.OpenFile(p.metadata, catalogName)
		if err != nil {
			return nil, err
		}
		// SQLite stores the WAL read and write format at header bytes 18
		// and 19. A checkpointed WAL catalog has no sidecars to open.
		var format [2]byte
		_, err = file.ReadAt(format[:], 18)
		file.Close()
		if err == nil && format == [2]byte{2, 2} {
			query += "&immutable=1"
		}
	}
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: query}
	return sql.Open("sqlite", dsn.String())
}
