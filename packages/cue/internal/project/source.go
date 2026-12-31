package project

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/store"
)

const (
	sourcePrefix = "source:"
	catalogName  = "catalog.sqlite"
	sourceSchema = `CREATE TABLE IF NOT EXISTS sources (
		position INTEGER PRIMARY KEY,
		id TEXT NOT NULL UNIQUE,
		revision TEXT NOT NULL UNIQUE,
		digest TEXT NOT NULL,
		body BLOB NOT NULL
	) STRICT`
)

var (
	ErrSourceID         = errors.New("invalid source ID")
	ErrSourceConflict   = errors.New("source ID already holds different bytes")
	ErrSourceMissing    = errors.New("source is not in the catalog")
	ErrSourceFile       = errors.New("cannot read source file")
	ErrSourceFileAbsent = errors.New("source file was not found")
	ErrSourceEncoding   = errors.New("source file is not UTF-8")
	ErrSourceEmpty      = errors.New("source file is empty")
	catalogID           = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
)

type SourceSummary struct {
	Ref    string `json:"ref"`
	Digest string `json:"digest"`
}

type Source struct {
	SourceSummary
	Text string `json:"text"`
}

func (p *Project) ImportSource(path, id string) (Identity, SourceSummary, error) {
	if !catalogID.MatchString(id) {
		return Identity{}, SourceSummary{}, fmt.Errorf("%w %q", ErrSourceID, id)
	}
	body, err := readSourceFile(path)
	if err != nil {
		return Identity{}, SourceSummary{}, err
	}
	tx, err := p.beginCatalog(catalogCreate)
	if err != nil {
		return Identity{}, SourceSummary{}, err
	}
	// An immediate transaction serializes the lookup and insert across processes.
	defer tx.close()
	if err := tx.ensureSchema(); err != nil {
		return Identity{}, SourceSummary{}, err
	}
	identity := p.initial
	summary := SourceSummary{Ref: sourcePrefix + id}
	var stored []byte
	err = tx.QueryRow(`SELECT revision, digest, body FROM sources WHERE id = ?`, id).
		Scan(&identity.Revision, &summary.Digest, &stored)
	switch {
	case err == nil:
		if !bytes.Equal(stored, body) {
			return Identity{}, SourceSummary{}, fmt.Errorf("%w at %s", ErrSourceConflict, summary.Ref)
		}
		return identity, summary, nil
	case !errors.Is(err, sql.ErrNoRows):
		return Identity{}, SourceSummary{}, err
	}

	if err := tx.recordRevision(&identity, nil); err != nil {
		return Identity{}, SourceSummary{}, err
	}
	summary.Digest = fmt.Sprintf("%x", sha256.Sum256(body))
	if _, err := tx.Exec(`INSERT INTO sources (id, revision, digest, body) VALUES (?, ?, ?, ?)`,
		id, identity.Revision, summary.Digest, body); err != nil {
		return Identity{}, SourceSummary{}, err
	}
	if err := tx.Commit(); err != nil {
		return Identity{}, SourceSummary{}, err
	}
	return identity, summary, nil
}

func (p *Project) ShowSource(ref string) (Identity, Source, error) {
	id, ok := strings.CutPrefix(ref, sourcePrefix)
	if !ok || !catalogID.MatchString(id) {
		return Identity{}, Source{}, fmt.Errorf("%w in reference %q", ErrSourceID, ref)
	}
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, Source{}, err
	}
	missing := fmt.Errorf("%w: %s", ErrSourceMissing, ref)
	if tx == nil {
		return Identity{}, Source{}, missing
	}
	defer tx.close()
	if !tx.hasSources {
		return Identity{}, Source{}, missing
	}
	source := Source{SourceSummary: SourceSummary{Ref: ref}}
	err = tx.QueryRow(`SELECT digest, body FROM sources WHERE id = ?`, id).Scan(&source.Digest, &source.Text)
	if errors.Is(err, sql.ErrNoRows) {
		return Identity{}, Source{}, missing
	}
	if err != nil {
		return Identity{}, Source{}, err
	}
	identity, err := tx.identity(p.initial)
	return identity, source, err
}

func (c *catalogTx) sources() ([]SourceSummary, error) {
	sources := []SourceSummary{}
	if !c.hasSources {
		return sources, nil
	}
	rows, err := c.Query(`SELECT id, digest FROM sources ORDER BY position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var summary SourceSummary
		if err := rows.Scan(&id, &summary.Digest); err != nil {
			return nil, err
		}
		summary.Ref = sourcePrefix + id
		sources = append(sources, summary)
	}
	return sources, rows.Err()
}

func (p *Project) openCatalog(ctx context.Context, access catalogMode) (*sql.DB, error) {
	var exists, hasWAL bool
	for _, name := range []string{catalogName, catalogName + "-journal", catalogName + "-wal", catalogName + "-shm"} {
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
	query := fmt.Sprintf("mode=%s&_pragma=busy_timeout(%d)&_pragma=foreign_keys(%t)", mode, busyTimeout, access != catalogUpgrade)
	switch access {
	case catalogWrite, catalogCreate, catalogUpgrade:
		query += "&_txlock=immediate"
	case catalogProbe:
		query += "&readonly_shm=1"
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

func readRegularFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("expected a regular file")
	}
	return os.ReadFile(path)
}

func readSourceFile(path string) ([]byte, error) {
	body, err := readRegularFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, fmt.Errorf("%w at %q", ErrSourceFileAbsent, path)
	case err != nil:
		return nil, fmt.Errorf("%w %q: %w", ErrSourceFile, path, err)
	case len(body) == 0:
		return nil, fmt.Errorf("%w: %q", ErrSourceEmpty, path)
	case !utf8.Valid(body):
		return nil, fmt.Errorf("%w: %q", ErrSourceEncoding, path)
	}
	return body, nil
}
