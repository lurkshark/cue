package project

import (
	"bytes"
	"context"
	"crypto/rand"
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
	"unicode/utf8"

	_ "modernc.org/sqlite"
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
	sourceID            = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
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
	if !sourceID.MatchString(id) {
		return Identity{}, SourceSummary{}, fmt.Errorf("%w %q", ErrSourceID, id)
	}
	body, err := readSourceFile(path)
	if err != nil {
		return Identity{}, SourceSummary{}, err
	}
	db, err := p.openCatalog(true)
	if err != nil {
		return Identity{}, SourceSummary{}, err
	}
	defer db.Close()
	// An immediate transaction serializes the lookup and insert across processes.
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		return Identity{}, SourceSummary{}, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(sourceSchema); err != nil {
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

	identity.Revision = "revision_" + rand.Text()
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
	if !ok || !sourceID.MatchString(id) {
		return Identity{}, Source{}, fmt.Errorf("%w in reference %q", ErrSourceID, ref)
	}
	db, err := p.readCatalog()
	if err != nil {
		return Identity{}, Source{}, err
	}
	missing := fmt.Errorf("%w: %s", ErrSourceMissing, ref)
	if db == nil {
		return Identity{}, Source{}, missing
	}
	defer db.Close()
	identity := p.initial
	source := Source{SourceSummary: SourceSummary{Ref: ref}}
	err = db.QueryRow(`SELECT (SELECT revision FROM sources ORDER BY position DESC LIMIT 1),
		digest, body FROM sources WHERE id = ?`, id).Scan(&identity.Revision, &source.Digest, &source.Text)
	if errors.Is(err, sql.ErrNoRows) {
		return Identity{}, Source{}, missing
	}
	return identity, source, err
}

func (p *Project) Sources() (Identity, []SourceSummary, error) {
	identity := p.initial
	sources := []SourceSummary{}
	db, err := p.readCatalog()
	if db == nil || err != nil {
		return identity, sources, err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT id, revision, digest FROM sources ORDER BY position`)
	if err != nil {
		return Identity{}, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var summary SourceSummary
		if err := rows.Scan(&id, &identity.Revision, &summary.Digest); err != nil {
			return Identity{}, nil, err
		}
		summary.Ref = sourcePrefix + id
		sources = append(sources, summary)
	}
	return identity, sources, rows.Err()
}

func (p *Project) readCatalog() (*sql.DB, error) {
	db, err := p.openCatalog(false)
	if db == nil || err != nil {
		return nil, err
	}
	// The file can be visible before the first import transaction commits its schema.
	var exists bool
	err = db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'sources')`).Scan(&exists)
	if err != nil || !exists {
		db.Close()
		return nil, err
	}
	return db, nil
}

func (p *Project) openCatalog(write bool) (*sql.DB, error) {
	exists := false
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
	}
	if !exists && !write {
		return nil, nil
	}
	mode := "rw"
	if write {
		mode = "rwc"
	}
	path := filepath.ToSlash(filepath.Join(p.metadata.Name(), catalogName))
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: "mode=" + mode + "&_txlock=immediate&_pragma=busy_timeout(5000)"}
	return sql.Open("sqlite", dsn.String())
}

func readSourceFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err == nil && !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w %q: expected a regular file", ErrSourceFile, path)
	}
	var body []byte
	if err == nil {
		body, err = os.ReadFile(path)
	}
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
