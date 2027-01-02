package project

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var ErrPageUnavailable = errors.New("result page is unavailable or expired")

const resultPagesSchema = `
CREATE TABLE IF NOT EXISTS result_pages (
	project_id TEXT NOT NULL,
	id TEXT NOT NULL,
	revision TEXT NOT NULL,
	expires_at INTEGER NOT NULL,
	value BLOB NOT NULL,
	PRIMARY KEY (project_id, id)
) STRICT;
CREATE INDEX IF NOT EXISTS result_pages_expiry ON result_pages (expires_at);
`

type ResultPage struct {
	ID       string
	Revision string
	Value    json.RawMessage
}

type ResultPages struct {
	Created time.Time
	Pages   []ResultPage
}

func (v *Inspection) ResultPage(ctx context.Context, id string, now time.Time) (ResultPage, error) {
	var exists bool
	if err := v.tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sqlite_schema
		WHERE type = 'table' AND name = 'result_pages')`).Scan(&exists); err != nil {
		return ResultPage{}, err
	}
	if !exists {
		return ResultPage{}, missingPage(id)
	}
	page := ResultPage{ID: id}
	err := v.tx.QueryRowContext(ctx, `SELECT revision, value FROM result_pages
		WHERE project_id = ? AND id = ? AND expires_at > ?`, v.Project, id, now.UnixMilli()).
		Scan(&page.Revision, &page.Value)
	if errors.Is(err, sql.ErrNoRows) {
		return ResultPage{}, missingPage(id)
	}
	return page, err
}

func missingPage(id string) error { return fmt.Errorf("%w: %q", ErrPageUnavailable, id) }

func (p *Project) SaveResultPages(ctx context.Context, pages ResultPages) error {
	return (&PreparedChanges{project: p}).Save(ctx, pages, SavedRunInputs{}, PlaybackStore{})
}

func (c *catalogTx) saveResultPages(ctx context.Context, pages ResultPages) error {
	if len(pages.Pages) == 0 {
		return nil
	}
	if _, err := c.ExecContext(ctx, resultPagesSchema); err != nil {
		return err
	}
	if _, err := c.ExecContext(ctx, `DELETE FROM result_pages WHERE expires_at <= ?`, pages.Created.UnixMilli()); err != nil {
		return err
	}
	expiry := pages.Created.Add(15 * time.Minute).UnixMilli()
	statement, err := c.PrepareContext(ctx, `INSERT INTO result_pages (project_id, id, revision, expires_at, value)
		VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer statement.Close()
	for _, page := range pages.Pages {
		if _, err := statement.ExecContext(ctx, c.projectID, page.ID, page.Revision, expiry, []byte(page.Value)); err != nil {
			return err
		}
	}
	return nil
}
