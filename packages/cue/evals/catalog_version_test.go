package evals_test

import (
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"testing"
	"time"
)

func Test_CUE_222_NewCatalogRecordsItsVersion(t *testing.T) {
	root := t.TempDir()
	initial := initProject(t, root)
	initVersion := 0
	if _, err := os.Stat(catalogVersionPath(root)); !os.IsNotExist(err) {
		requireOK(t, err)
		initVersion = readCatalogVersion(t, root)
		if initVersion <= 0 {
			t.Errorf("init created a catalog with user_version %d, want a positive version", initVersion)
		}
	}
	input := filepath.Join(t.TempDir(), "story.txt")
	writeStory(t, input, "The radio operator waited for the tide report.\n")
	importStory(t, initial, input, "tide-report", "--project", root)
	if got := readCatalogVersion(t, root); got <= 0 || initVersion > 0 && got != initVersion {
		t.Errorf("new source catalog has user_version %d, want the current positive version", got)
	}
}

func Test_CUE_222_SavedCatalogRecordsItsVersionBeforeFirstOpen(t *testing.T) {
	parent := newStagePerformance(t)
	current := readCatalogVersion(t, parent.root)
	const name = "catalog-copy"
	result := parent.call(t, "run", "--save", name, saveScript(t, saveNoChanges))
	if result.status != 0 {
		t.Fatalf("save failed: %s", result.body)
	}
	child := filepath.Join(parent.root, "revisions", name)
	if got := readCatalogVersion(t, child); got <= 0 || got != current {
		t.Errorf("saved catalog has user_version %d, want the same positive version as the parent (%d)", got, current)
	}
}

func Test_CUE_223_UpgradePreservesSourcesRecordingsAndSpending(t *testing.T) {
	t.Run("source only", func(t *testing.T) {
		root, id, ref := catalogSourceProject(t)
		checkCatalogUpgrade(t, root, id, newQuoteHost(t, root),
			[]string{"recording_takes", "raw_recordings", "review_observations"},
			[]string{"show", ref}, []string{"status"})
	})
	t.Run("recordings and hearing history", func(t *testing.T) {
		f := newStagePerformance(t)
		reportRepairHeard(t, f, reviewObservation{
			f.take.Ref, f.take.Digest, "raw", 20, 55, "agent", "The reply begins clearly.",
		})
		checkCatalogUpgrade(t, f.root, f.current, newQuoteHost(t, f.root),
			[]string{"spend_budget", "program_deliveries"},
			[]string{"show", f.take.Ref}, []string{"history", f.take.Ref}, []string{"check", "01"})
	})
	t.Run("spending ledger with a retained delivery and outstanding hold", func(t *testing.T) {
		host, id, job := catalogSpendingProject(t)
		checkCatalogUpgrade(t, host.root, id, host,
			[]string{"spend_manual_charges", "spend_unusable_costs", "program_deliveries"},
			[]string{"budget"}, []string{"jobs"}, []string{"show", job.Ref}, []string{"show", job.Take})
	})
}

func Test_CUE_223_ConcurrentFirstCommandsCanBothOpen(t *testing.T) {
	root, id, ref := catalogSourceProject(t)
	host := newQuoteHost(t, root)
	current := readCatalogVersion(t, root)
	makeUnversionedCatalog(t, root, "recording_takes", "raw_recordings")
	lock := openDeliveryCatalog(t, root)
	release := holdCatalogWriteLock(t, lock)
	commands := [][]string{{"status"}, {"show", ref}}
	results := make([]commandResult, len(commands))
	var calls sync.WaitGroup
	started := make(chan struct{}, len(commands))
	for i, args := range commands {
		calls.Go(func() {
			started <- struct{}{}
			results[i] = host.playback.reopen(t, root, host.at, args...)
		})
	}
	for range commands {
		<-started
	}
	// Let both processes contend for the writer before either can upgrade.
	time.Sleep(100 * time.Millisecond)
	release()
	calls.Wait()
	for _, result := range results {
		assertProjectResult(t, result, id)
	}
	assertUpgradedCatalog(t, root, current, "recording_takes", "raw_recordings")
}

func Test_CUE_223_SchemaAndVersionCommitTogether(t *testing.T) {
	root, id, ref := catalogSourceProject(t)
	host := newQuoteHost(t, root)
	current := readCatalogVersion(t, root)
	missing := []string{"recording_takes", "raw_recordings", "review_observations"}
	makeUnversionedCatalog(t, root, missing...)
	db := catalogVersionDB(t, root)
	var mode string
	requireOK(t, db.QueryRow(`PRAGMA journal_mode = WAL`).Scan(&mode))
	if mode != "wal" {
		t.Fatalf("cannot observe upgrade commits in journal mode %q", mode)
	}
	var busy, frames, checkpointed int
	requireOK(t, db.QueryRow(`PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &frames, &checkpointed))
	if busy != 0 || frames != 0 || checkpointed != 0 {
		t.Fatalf("could not start with an empty WAL: busy=%d, frames=%d, checkpointed=%d", busy, frames, checkpointed)
	}

	// Pin the legacy snapshot so checkpoints cannot erase the upgrade's commit records.
	reader, err := db.Begin()
	requireOK(t, err)
	defer reader.Rollback()
	var version int
	requireOK(t, reader.QueryRow(`PRAGMA user_version`).Scan(&version))
	if version != 0 {
		t.Fatalf("legacy fixture has user_version %d, want zero", version)
	}
	assertProjectResult(t, host.playback.reopen(t, root, host.at, "show", ref), id)
	if commits := catalogWALCommits(t, root); commits != 1 {
		t.Errorf("first read committed %d catalog write transactions, want one for the schema and version", commits)
	}
	assertUpgradedCatalog(t, root, current, missing...)
}

func catalogWALCommits(t *testing.T, root string) int {
	t.Helper()
	wal, err := os.ReadFile(catalogVersionPath(root) + "-wal")
	if os.IsNotExist(err) || err == nil && len(wal) == 0 {
		return 0
	}
	requireOK(t, err)
	const walHeader, frameHeader = 32, 24
	if len(wal) < walHeader {
		t.Fatalf("truncated SQLite WAL header (%d bytes)", len(wal))
	}
	pageSize := int(binary.BigEndian.Uint32(wal[8:12]))
	if pageSize < 512 || pageSize > 65536 || pageSize&(pageSize-1) != 0 {
		t.Fatalf("invalid SQLite WAL page size %d", pageSize)
	}
	commits := 0
	for offset := walHeader; offset+frameHeader+pageSize <= len(wal); offset += frameHeader + pageSize {
		// Only a commit frame stores the resulting database size in pages.
		if binary.BigEndian.Uint32(wal[offset+4:offset+8]) != 0 {
			commits++
		}
	}
	return commits
}

func Test_CUE_223_BlockedUpgradeRollsBackAndCanRetry(t *testing.T) {
	root, id, ref := catalogSourceProject(t)
	host := newQuoteHost(t, root)
	current := readCatalogVersion(t, root)
	missing := []string{"recording_takes", "raw_recordings", "review_observations"}
	makeUnversionedCatalog(t, root, missing...)
	db := openDeliveryCatalog(t, root)
	var mode string
	requireOK(t, db.QueryRow(`PRAGMA journal_mode = DELETE`).Scan(&mode))
	if mode != "delete" {
		t.Fatalf("expected rollback-journal mode, got %q", mode)
	}
	before := snapshotTree(t, root)
	reader, err := db.Begin()
	requireOK(t, err)
	defer reader.Rollback()
	// A read transaction in rollback-journal mode lets a writer stage changes
	// but bars it from committing until the reader releases its shared lock.
	var version int
	requireOK(t, reader.QueryRow(`SELECT user_version FROM pragma_user_version, sqlite_schema LIMIT 1`).Scan(&version))
	if version != 0 {
		t.Fatalf("legacy fixture has user_version %d, want zero", version)
	}
	blocked := host.playback.reopen(t, root, host.at, "show", ref)
	assertPlaybackFailure(t, blocked, "CATALOG_BUSY", `(?i)\bretry\b`)
	requireOK(t, reader.Rollback())
	assertTree(t, root, before)
	assertProjectResult(t, host.playback.reopen(t, root, host.at, "show", ref), id)
	assertUpgradedCatalog(t, root, current, missing...)
}

func Test_CUE_224_NewerCatalogRefusesReadsWritesAndProviderCalls(t *testing.T) {
	host, id, job := catalogSpendingProject(t)
	quote := readQuoteInspection(t, id, host.call(t, "", "cast", "01", "open", castingDirection))
	grant := grantOpenRouterQuote(t, host, id, quote, host.at.Add(30*time.Minute))
	order := reservationOrder{quote, grant}
	current := readCatalogVersion(t, host.root)
	future := current + 1001
	setCatalogVersion(t, host.root, future)
	external := t.TempDir()
	output := filepath.Join(external, "take.wav")
	story := filepath.Join(external, "new-source.txt")
	writeStory(t, story, "A new report arrived after midnight.\n")
	transport := &saveSpendTransport{}
	for _, args := range [][]string{
		order.args(),
		{"sync-cost", job.Ref},
		{"next"},
		{"status", "--expect", id.Project, id.Revision},
		{"show", job.Ref},
		{"listen", job.Take, "--out", output},
		{"import", "source", story, "--id", "midnight"},
		{"run", "--save", "refused-copy", "-"},
		{"storage"},
		{"api", "libraries"},
		{"strategies"},
		{"budget", "--set", "0"},
	} {
		t.Run(args[0], func(t *testing.T) {
			before := snapshotTree(t, host.root)
			result := callOpenRouter(t, host, quoteEvalOpenRouterKey, transport, saveNoChanges, args...)
			assertNewerCatalogFailure(t, result, current, future)
			assertTree(t, host.root, before)
			if args[0] == "listen" {
				assertPlaybackFileAbsent(t, output)
			}
		})
	}
	before := snapshotTree(t, host.root)
	// An unqualified invocation must enforce the same guard via discovery.
	assertNewerCatalogFailure(t, host.playback.reopen(t, host.root, host.at, "status"), current, future)
	for _, args := range [][]string{{"--help"}, {"help", "submit"}, {"submit", "--help"}} {
		want := host.playback.reopen(t, external, host.at, args...)
		got := callOpenRouter(t, host, quoteEvalOpenRouterKey, transport, "", args...)
		assertEquivalentWorkflowResults(t, want, got)
	}
	assertTree(t, host.root, before)
	if calls := transport.calls.Load(); calls != 0 {
		t.Errorf("commands on the newer catalog contacted a provider %d times", calls)
	}
}

func catalogSourceProject(t *testing.T) (string, projectIdentity, string) {
	t.Helper()
	root := t.TempDir()
	initial := initProject(t, root)
	input := filepath.Join(t.TempDir(), "report.txt")
	writeStory(t, input, "The tide report reached shore.\r\nThe café was still open.\n")
	story := importStory(t, initial, input, "tide-report", "--project", root)
	requireOK(t, os.Remove(input))
	return root, story.projectIdentity, story.Ref
}

func catalogSpendingProject(t *testing.T) (*quoteHost, projectIdentity, submitJobView) {
	t.Helper()
	relay := openRouterRelay(t)
	f, host := newSpendScene(t)
	quote := host.issuePerformance(t, f.current)
	grant := grantOpenRouterQuote(t, host, f.current, quote, host.at.Add(30*time.Minute))
	const remoteID = "catalog-eval-generation"
	result := submitSettlementFixture(t, host, reservationOrder{quote, grant}, func() (*http.Response, error) {
		return openRouterAudioResponse(relay, remoteID), nil
	})
	assertInterviewSuccess(t, result, f.current.Project)
	job := readSubmitJob(t, result, result.projectIdentity)
	if job.Status != "ready" || job.Ref == "" || job.Take == "" {
		t.Fatalf("fixture needs a ready job with a playable take, got %s", result.body)
	}
	assertSpendBudget(t, host.call(t, "", "budget"), result.projectIdentity, spendBudget{
		limit: spendFunds, held: grant.ReserveMicros, available: spendFunds - grant.ReserveMicros, pending: 1,
	})
	return host, result.projectIdentity, job
}

func checkCatalogUpgrade(t *testing.T, root string, id projectIdentity, host *quoteHost, missing []string, commands ...[]string) {
	t.Helper()
	current := readCatalogVersion(t, root)
	before := make([]commandResult, len(commands))
	for i, args := range commands {
		before[i] = host.call(t, "", args...)
		assertProjectResult(t, before[i], id)
	}
	makeUnversionedCatalog(t, root, missing...)
	files := snapshotTree(t, root)
	for i, args := range commands {
		got := host.playback.reopen(t, root, host.at, append([]string{"--project", root}, args...)...)
		assertProjectResult(t, got, id)
		assertEquivalentWorkflowResults(t, before[i], got)
		if i == 0 {
			assertUpgradedCatalog(t, root, current, missing...)
		}
	}
	// The catalog can change on disk. Compare every other project file as it was.
	files[catalogVersionPath(root)] = snapshotTree(t, root)[catalogVersionPath(root)]
	assertTree(t, root, files)
}

func catalogVersionPath(root string) string { return filepath.Join(root, ".cue", "catalog.sqlite") }

func catalogVersionDB(t *testing.T, root string) *sql.DB {
	t.Helper()
	// A missing file is an eval failure. The fixture must never create the catalog.
	_, err := os.Stat(catalogVersionPath(root))
	requireOK(t, err)
	return openDeliveryCatalog(t, root)
}

func readCatalogVersion(t *testing.T, root string) int {
	t.Helper()
	db := catalogVersionDB(t, root)
	defer db.Close()
	var version int
	requireOK(t, db.QueryRow(`PRAGMA user_version`).Scan(&version))
	return version
}

func setCatalogVersion(t *testing.T, root string, version int) {
	t.Helper()
	db := catalogVersionDB(t, root)
	defer db.Close()
	_, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", version))
	requireOK(t, err)
}

func makeUnversionedCatalog(t *testing.T, root string, missing ...string) {
	t.Helper()
	db := catalogVersionDB(t, root)
	defer db.Close()
	for _, table := range missing {
		if catalogHasTable(t, db, table) {
			var records int
			requireOK(t, db.QueryRow(`SELECT count(*) FROM `+table).Scan(&records))
			if records != 0 {
				t.Fatalf("the legacy fixture would lose %d existing %s records", records, table)
			}
			_, err := db.Exec(`DROP TABLE ` + table)
			requireOK(t, err)
		}
	}
	setCatalogVersion(t, root, 0)
}

func assertUpgradedCatalog(t *testing.T, root string, current int, restored ...string) {
	t.Helper()
	if got := readCatalogVersion(t, root); got <= 0 || got != current {
		t.Errorf("first open left user_version %d, want current positive version %d", got, current)
	}
	db := catalogVersionDB(t, root)
	defer db.Close()
	for _, name := range restored {
		if !catalogHasTable(t, db, name) {
			t.Errorf("the upgraded catalog is missing table %s", name)
		}
	}
}

func catalogHasTable(t *testing.T, db *sql.DB, name string) bool {
	t.Helper()
	var exists bool
	requireOK(t, db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = ?)`, name).Scan(&exists))
	return exists
}

func assertNewerCatalogFailure(t *testing.T, result commandResult, current, future int) {
	t.Helper()
	if result.status == 0 || result.Error.Code != "CATALOG_TOO_NEW" {
		t.Errorf("expected CATALOG_TOO_NEW, got status %d and %s", result.status, result.body)
		return
	}
	var diagnostic struct{ Error json.RawMessage }
	requireOK(t, json.Unmarshal(result.body, &diagnostic))
	for _, version := range []int{future, current} {
		if pattern := regexp.MustCompile(fmt.Sprintf(`\b%d\b`, version)); !pattern.Match(diagnostic.Error) {
			t.Errorf("diagnostic must state version %d: %s", version, diagnostic.Error)
		}
	}
	assertWorkflowGuidance(t, diagnostic.Error, `(?i)\b(update|upgrade|install)\b.{0,40}\bCue\b|\bnewer (version of )?Cue\b`)
}
