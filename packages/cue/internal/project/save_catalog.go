package project

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
)

// Only these production tables are portable. Live spending authority,
// provider queue state, caches, and the parent's other copies stay local.
var savedCatalogTables = []string{
	"sources", "content_revisions", "brief", "brief_replacements", "strategy_changes", "strategy_definitions",
	"voices", "voice_listening_samples", "voice_generation_events",
	"scenes", "scene_book", "scene_documents", "scene_membership", "pronunciations", "pronunciation_notes",
	"recording_takes", "recording_receipts", "provider_recording_takes", "raw_recordings", "recording_switches", "performance_names", "performance_edit_names",
	"transcript_alignments", "take_marks",
	"review_decisions", "review_observations", "review_issues", "issue_resolutions", "issue_outcome_events", "issue_regenerations",
	"run_receipts", "retained_auditions", "performance_edits", "performance_repair_links",
	"proposals", "proposal_receipts", "sound_assets", "scene_placement_mixes", "placement_repair_links",
	"program_edit", "program_edit_history", "program_repair_results", "program_repair_links",
	"mix_artifacts", "program_renders", "latest_program_render", "program_deliveries",
	"recipe_sources", "named_recipes",
}

func (p *Project) copySaveCatalog(ctx context.Context, child *Project) error {
	// Validate the source and its sidecar paths using the normal resolver
	// before attaching it read-only. All tables come from one SQLite snapshot.
	source, err := p.openCatalog(ctx, catalogRead)
	if source == nil || err != nil {
		return err
	}
	source.Close()

	db, err := child.openCatalog(ctx, catalogCreate)
	if err != nil {
		return err
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	uri := url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(p.metadata.Name(), catalogName)), RawQuery: "mode=ro"}
	if _, err := conn.ExecContext(ctx, `ATTACH DATABASE ? AS parent_copy`, uri.String()); err != nil {
		return err
	}
	// Table creation and copying can precede their dependencies. Only rows
	// from the committed snapshot are loaded, and local writes enforce keys.
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := readCatalogVersion(tx.QueryRowContext(ctx, `PRAGMA parent_copy.user_version`)); err != nil {
		return fmt.Errorf("read parent catalog version: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT type, name, tbl_name, sql FROM parent_copy.sqlite_schema
		WHERE type IN ('table', 'index', 'view') AND sql IS NOT NULL
		ORDER BY CASE type WHEN 'table' THEN 0 WHEN 'view' THEN 1 ELSE 2 END, name`)
	if err != nil {
		return err
	}
	var definitions []string
	var tables []string
	for rows.Next() {
		var kind, name, table, definition string
		if err := rows.Scan(&kind, &name, &table, &definition); err != nil {
			rows.Close()
			return err
		}
		if slices.Contains(savedCatalogTables, table) || kind == "view" && (name == "current_scenes" || name == "scene_document_activations") {
			definitions = append(definitions, definition)
			if kind == "table" {
				tables = append(tables, name)
			}
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, definition := range definitions {
		if _, err := tx.ExecContext(ctx, definition); err != nil {
			return err
		}
	}
	for _, table := range tables {
		// The identifiers are from the production allowlist above.
		query := `INSERT INTO main.` + table + ` SELECT * FROM parent_copy.` + table
		switch table {
		case "mix_artifacts":
			query += ` WHERE stage <> 'preview'`
		}
		if _, err := tx.ExecContext(ctx, query+` ORDER BY rowid`); err != nil {
			return err
		}
	}
	catalog := &catalogTx{Tx: tx, ctx: ctx}
	if err := catalog.installCatalogSchema(); err != nil {
		return fmt.Errorf("initialize saved catalog: %w", err)
	}
	return tx.Commit()
}
