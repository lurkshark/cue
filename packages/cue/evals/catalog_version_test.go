package evals_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

const catalogFile = ".cue/catalog.sqlite"

func Test_CUE_215_NextWaitsForCatalogAndSucceedsWhenReleased(t *testing.T) {
	root := t.TempDir()
	id := initProject(t, root)
	db := openCatalogFixture(t, root)
	conn := lockCatalog(t, db)
	const hold = 250 * time.Millisecond
	released := make(chan error, 1)
	time.AfterFunc(hold, func() {
		_, err := conn.ExecContext(context.Background(), "ROLLBACK")
		released <- err
	})
	start := time.Now()
	result := runCommand(t, "--project", root, "next")
	if elapsed := time.Since(start); elapsed < hold-50*time.Millisecond {
		t.Errorf("cue next returned after %v while the catalog was still locked", elapsed)
	}
	requireOK(t, <-released)
	assertIntake(t, result, id)
}

func Test_CUE_215_NextRefusesAfterCatalogWait(t *testing.T) {
	root := t.TempDir()
	id := initProject(t, root)
	db := openCatalogFixture(t, root)
	before := snapshotTree(t, root)
	conn := lockCatalog(t, db)

	start := time.Now()
	result := assertFailure(t, "CATALOG_BUSY", "--project", root, "next")
	elapsed := time.Since(start)
	const wait = 20 * time.Second
	if elapsed < wait-500*time.Millisecond || elapsed > wait+3*time.Second {
		t.Errorf("expected a 20-second wait for the catalog, got %v", elapsed)
	}
	if !regexp.MustCompile(`(?i)\b(?:retry|try again)\b`).MatchString(result.Error.Hint) {
		t.Errorf("catalog contention needs a hint to retry, got %s", result.body)
	}

	_, err := conn.ExecContext(t.Context(), "ROLLBACK")
	requireOK(t, err)
	assertTree(t, root, before)
	assertIntake(t, runCommand(t, "--project", root, "next"), id)
}

func Test_CUE_215_NextDistinguishesCatalogDamageAndAccessFailure(t *testing.T) {
	for _, name := range []string{"damaged file", "inaccessible path"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			initProject(t, root)
			path := filepath.Join(root, catalogFile)
			if name == "damaged file" {
				requireOK(t, os.WriteFile(path, []byte("not a SQLite catalog"), 0o600))
			} else {
				if err := os.Remove(path); !os.IsNotExist(err) {
					requireOK(t, err)
				}
				requireOK(t, os.Mkdir(path, 0o700))
			}
			before := snapshotTree(t, root)
			result := runCommand(t, "--project", root, "next")
			if result.status == 0 || result.Error.Code == "" || result.Error.Code == "CATALOG_BUSY" {
				t.Errorf("%s must fail with its own diagnostic, got status %d and %s", name, result.status, result.body)
			}
			assertTree(t, root, before)
		})
	}
}

func Test_CUE_224_ProjectMarkerFormatMismatch(t *testing.T) {
	for _, mismatch := range []string{"earlier release", "later format"} {
		t.Run(mismatch, func(t *testing.T) {
			outside := t.TempDir()
			root := filepath.Join(outside, "project")
			initProject(t, root)
			path := filepath.Join(root, projectMarker)
			data, err := os.ReadFile(path)
			requireOK(t, err)
			var marker map[string]json.RawMessage
			requireOK(t, json.Unmarshal(data, &marker))
			var current int
			requireOK(t, json.Unmarshal(marker["version"], &current))
			found := 1 // Earlier Cue releases wrote version 1 markers.
			if mismatch == "later format" {
				found = current + 1001
			}
			marker["version"] = json.RawMessage(fmt.Sprint(found))
			data, err = json.Marshal(marker)
			requireOK(t, err)
			requireOK(t, os.WriteFile(path, data, 0o600))
			assertFormatRefusal(t, root, found, current)
		})
	}
}

func Test_CUE_224_CatalogFormatMismatch(t *testing.T) {
	for _, mismatch := range []string{"older catalog", "newer catalog"} {
		t.Run(mismatch, func(t *testing.T) {
			root := t.TempDir()
			initProject(t, root)
			db := openCatalogFixture(t, root)
			var current int
			requireOK(t, db.QueryRow(`PRAGMA user_version`).Scan(&current))
			found := 0 // Unversioned catalogs were written before SQLite schema versions were recorded.
			if mismatch == "newer catalog" {
				found = current + 1001
			}
			_, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", found))
			requireOK(t, err)
			requireOK(t, db.Close())
			assertFormatRefusal(t, root, found, current)
		})
	}
}

func assertFormatRefusal(t *testing.T, root string, found, current int) {
	t.Helper()
	before := snapshotTree(t, root)
	assertDiagnostic := func(args ...string) {
		result := assertFailure(t, "PROJECT_FORMAT", args...)
		assertTree(t, root, before)
		if result.Error.Code != "PROJECT_FORMAT" {
			return
		}
		var diagnostic struct{ Error json.RawMessage }
		requireOK(t, json.Unmarshal(result.body, &diagnostic))
		for _, format := range []int{found, current} {
			if !regexp.MustCompile(fmt.Sprintf(`\b%d\b`, format)).Match(diagnostic.Error) {
				t.Errorf("format diagnostic must state format %d, got %s", format, result.body)
			}
		}
	}
	assertDiagnostic("--project", root, "next")
	t.Chdir(root)
	assertDiagnostic("next")
	for _, args := range [][]string{{"help"}, {"help", "next"}, {"next", "--help"}} {
		if result := runCommand(t, args...); result.status != 0 {
			t.Errorf("cue %q must return help for an unsupported project format, got %s", args, result.body)
		}
	}
	assertTree(t, root, before)
}

func openCatalogFixture(t *testing.T, root string) *sql.DB {
	t.Helper()
	path := filepath.Join(root, catalogFile)
	_, statErr := os.Stat(path)
	db, err := sql.Open("sqlite", path)
	requireOK(t, err)
	t.Cleanup(func() { _ = db.Close() })
	if os.IsNotExist(statErr) {
		// Marker-only projects from the baseline leave creation to the first writer.
		_, err = db.Exec(`PRAGMA user_version = 6`)
		requireOK(t, err)
	} else {
		requireOK(t, statErr)
	}
	var mode string
	requireOK(t, db.QueryRow(`PRAGMA journal_mode = DELETE`).Scan(&mode))
	if mode != "delete" {
		t.Fatalf("exclusive read lock fixture needs rollback-journal mode, got %q", mode)
	}
	return db
}

func lockCatalog(t *testing.T, db *sql.DB) *sql.Conn {
	t.Helper()
	conn, err := db.Conn(t.Context())
	requireOK(t, err)
	t.Cleanup(func() {
		_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		_ = conn.Close()
	})
	_, err = conn.ExecContext(t.Context(), "BEGIN EXCLUSIVE")
	requireOK(t, err)
	return conn
}
