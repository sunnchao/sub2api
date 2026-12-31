package repository

import (
	"context"
	"log/slog"
	"runtime"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

type capturedSlogRecord struct {
	Level   slog.Level
	Message string
	Attrs   map[string]any
}

type capturingSlogHandler struct {
	mu      *sync.Mutex
	records *[]capturedSlogRecord
	attrs   []slog.Attr
	groups  []string
}

func newCapturingSlogHandler() (*capturingSlogHandler, func() []capturedSlogRecord) {
	mu := &sync.Mutex{}
	records := make([]capturedSlogRecord, 0)
	handler := &capturingSlogHandler{
		mu:      mu,
		records: &records,
	}
	snapshot := func() []capturedSlogRecord {
		mu.Lock()
		defer mu.Unlock()
		out := make([]capturedSlogRecord, len(records))
		copy(out, records)
		return out
	}
	return handler, snapshot
}

func (h *capturingSlogHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *capturingSlogHandler) Handle(_ context.Context, r slog.Record) error {
	attrs := make(map[string]any, len(h.attrs)+r.NumAttrs())
	for _, a := range h.attrs {
		attrs[a.Key] = a.Value.Resolve().Any()
	}
	r.Attrs(func(a slog.Attr) bool {
		attrs[a.Key] = a.Value.Resolve().Any()
		return true
	})
	h.mu.Lock()
	*h.records = append(*h.records, capturedSlogRecord{
		Level:   r.Level,
		Message: r.Message,
		Attrs:   attrs,
	})
	h.mu.Unlock()
	return nil
}

func (h *capturingSlogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := *h
	next.attrs = append(append([]slog.Attr{}, h.attrs...), attrs...)
	return &next
}

func (h *capturingSlogHandler) WithGroup(name string) slog.Handler {
	next := *h
	next.groups = append(append([]string{}, h.groups...), name)
	return &next
}

func installTestSlogCapture(t *testing.T) func() []capturedSlogRecord {
	t.Helper()
	prev := slog.Default()
	handler, snapshot := newCapturingSlogHandler()
	slog.SetDefault(slog.New(handler))
	t.Cleanup(func() {
		slog.SetDefault(prev)
	})
	return snapshot
}

func findSlogRecord(records []capturedSlogRecord, message string) (capturedSlogRecord, bool) {
	for _, r := range records {
		if r.Message == message {
			return r, true
		}
	}
	return capturedSlogRecord{}, false
}

func countSlogRecords(records []capturedSlogRecord, message string) int {
	n := 0
	for _, r := range records {
		if r.Message == message {
			n++
		}
	}
	return n
}

func TestApplyMigrationsFS_BatchPreload_FullFirstRun(t *testing.T) {
	snapshot := installTestSlogCapture(t)
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	prepareMigrationsBootstrapExpectations(mock)
	mock.ExpectQuery("SELECT filename, checksum FROM schema_migrations").
		WillReturnRows(sqlmock.NewRows([]string{"filename", "checksum"}))

	mock.ExpectBegin()
	mock.ExpectExec("CREATE TABLE t1\\(id int\\)").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("INSERT INTO schema_migrations \\(filename, checksum\\) VALUES \\(\\$1, \\$2\\)").
		WithArgs("001_init.sql", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	mock.ExpectExec("CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_t1_id ON t1\\(id\\)").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("INSERT INTO schema_migrations \\(filename, checksum\\) VALUES \\(\\$1, \\$2\\)").
		WithArgs("002_idx_notx.sql", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))

	mock.ExpectExec("SELECT pg_advisory_unlock\\(\\$1\\)").
		WithArgs(migrationsAdvisoryLockID).
		WillReturnResult(sqlmock.NewResult(0, 1))

	fsys := fstest.MapFS{
		"001_init.sql":     &fstest.MapFile{Data: []byte("CREATE TABLE t1(id int);")},
		"002_idx_notx.sql": &fstest.MapFile{Data: []byte("CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_t1_id ON t1(id);")},
	}

	require.NoError(t, applyMigrationsFS(context.Background(), db, fsys))
	require.NoError(t, mock.ExpectationsWereMet())

	records := snapshot()
	connRec, ok := findSlogRecord(records, "database connection established")
	require.True(t, ok)
	require.Equal(t, slog.LevelInfo, connRec.Level)
	_, hasDuration := connRec.Attrs["duration_ms"]
	require.True(t, hasDuration)

	scanRec, ok := findSlogRecord(records, "database migrations scan completed")
	require.True(t, ok)
	require.Equal(t, int64(2), scanRec.Attrs["total_files"])
	require.Equal(t, int64(0), scanRec.Attrs["already_applied"])
	require.Equal(t, int64(2), scanRec.Attrs["pending"])
	_, hasScanDuration := scanRec.Attrs["scan_duration_ms"]
	require.True(t, hasScanDuration)

	require.Equal(t, 2, countSlogRecords(records, "applying database migration"))
	require.Equal(t, 2, countSlogRecords(records, "database migration applied"))
	var steps []string
	var modes []string
	for _, r := range records {
		if r.Message == "applying database migration" {
			stepVal, ok := r.Attrs["step"].(string)
			require.True(t, ok)
			modeVal, ok := r.Attrs["mode"].(string)
			require.True(t, ok)
			steps = append(steps, stepVal)
			modes = append(modes, modeVal)
		}
	}
	require.Equal(t, []string{"1/2", "2/2"}, steps)
	require.Equal(t, []string{"tx", "notx"}, modes)
}

func TestApplyMigrationsFS_BatchPreload_ZeroPendingReplay(t *testing.T) {
	snapshot := installTestSlogCapture(t)
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	sql1 := "CREATE TABLE t1(id int);"
	sql2 := "CREATE TABLE t2(id int);"
	sql3 := "CREATE TABLE t3(id int);"

	prepareMigrationsBootstrapExpectations(mock)
	mock.ExpectQuery("SELECT filename, checksum FROM schema_migrations").
		WillReturnRows(sqlmock.NewRows([]string{"filename", "checksum"}).
			AddRow("001.sql", migrationChecksum(sql1)).
			AddRow("002.sql", migrationChecksum(sql2)).
			AddRow("003.sql", migrationChecksum(sql3)))
	mock.ExpectExec("SELECT pg_advisory_unlock\\(\\$1\\)").
		WithArgs(migrationsAdvisoryLockID).
		WillReturnResult(sqlmock.NewResult(0, 1))

	fsys := fstest.MapFS{
		"001.sql": &fstest.MapFile{Data: []byte(sql1)},
		"002.sql": &fstest.MapFile{Data: []byte(sql2)},
		"003.sql": &fstest.MapFile{Data: []byte(sql3)},
	}

	require.NoError(t, applyMigrationsFS(context.Background(), db, fsys))
	require.NoError(t, mock.ExpectationsWereMet())

	records := snapshot()
	scanRec, ok := findSlogRecord(records, "database migrations scan completed")
	require.True(t, ok)
	require.Equal(t, int64(3), scanRec.Attrs["total_files"])
	require.Equal(t, int64(3), scanRec.Attrs["already_applied"])
	require.Equal(t, int64(0), scanRec.Attrs["pending"])
	require.Equal(t, 0, countSlogRecords(records, "applying database migration"))
	require.Equal(t, 0, countSlogRecords(records, "database migration applied"))
	// Ensure we do not spam one log line per skipped file.
	require.LessOrEqual(t, len(records), 2)
}

func TestApplyMigrationsFS_BatchPreload_PartialNew(t *testing.T) {
	snapshot := installTestSlogCapture(t)
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	alreadySQL := "CREATE TABLE t1(id int);"
	prepareMigrationsBootstrapExpectations(mock)
	mock.ExpectQuery("SELECT filename, checksum FROM schema_migrations").
		WillReturnRows(sqlmock.NewRows([]string{"filename", "checksum"}).
			AddRow("001_done.sql", migrationChecksum(alreadySQL)))

	mock.ExpectBegin()
	mock.ExpectExec("CREATE TABLE t2\\(id int\\)").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("INSERT INTO schema_migrations \\(filename, checksum\\) VALUES \\(\\$1, \\$2\\)").
		WithArgs("002_new.sql", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	mock.ExpectExec("CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_t2_id ON t2\\(id\\)").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("INSERT INTO schema_migrations \\(filename, checksum\\) VALUES \\(\\$1, \\$2\\)").
		WithArgs("003_idx_notx.sql", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))

	mock.ExpectExec("SELECT pg_advisory_unlock\\(\\$1\\)").
		WithArgs(migrationsAdvisoryLockID).
		WillReturnResult(sqlmock.NewResult(0, 1))

	fsys := fstest.MapFS{
		"001_done.sql":     &fstest.MapFile{Data: []byte(alreadySQL)},
		"002_new.sql":      &fstest.MapFile{Data: []byte("CREATE TABLE t2(id int);")},
		"003_idx_notx.sql": &fstest.MapFile{Data: []byte("CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_t2_id ON t2(id);")},
	}

	require.NoError(t, applyMigrationsFS(context.Background(), db, fsys))
	require.NoError(t, mock.ExpectationsWereMet())

	records := snapshot()
	scanRec, ok := findSlogRecord(records, "database migrations scan completed")
	require.True(t, ok)
	require.Equal(t, int64(3), scanRec.Attrs["total_files"])
	require.Equal(t, int64(1), scanRec.Attrs["already_applied"])
	require.Equal(t, int64(2), scanRec.Attrs["pending"])
	require.Equal(t, 2, countSlogRecords(records, "database migration applied"))
}

func TestApplyMigrationsFS_BatchPreload_MismatchStopsBeforePendingExecution(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	prepareMigrationsBootstrapExpectations(mock)
	mock.ExpectQuery("SELECT filename, checksum FROM schema_migrations").
		WillReturnRows(sqlmock.NewRows([]string{"filename", "checksum"}).
			AddRow("002_tampered.sql", "stored-checksum-mismatch"))
	mock.ExpectExec("SELECT pg_advisory_unlock\\(\\$1\\)").
		WithArgs(migrationsAdvisoryLockID).
		WillReturnResult(sqlmock.NewResult(0, 1))

	fsys := fstest.MapFS{
		"001_new.sql":      &fstest.MapFile{Data: []byte("CREATE TABLE should_not_run(id int);")},
		"002_tampered.sql": &fstest.MapFile{Data: []byte("CREATE TABLE t2(id int);")},
	}

	err = applyMigrationsFS(context.Background(), db, fsys)
	require.Error(t, err)
	require.Contains(t, err.Error(), "migration 002_tampered.sql checksum mismatch")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestApplyMigrationsFS_BatchPreload_CompatibleHistoricalChecksumAccepted(t *testing.T) {
	snapshot := installTestSlogCapture(t)

	name := "054_drop_legacy_cache_columns.sql"
	rule := migrationChecksumCompatibilityRules[name]
	var historicalDBChecksum string
	for c := range rule.acceptedDBChecksum {
		historicalDBChecksum = c
		break
	}
	require.NotEmpty(t, historicalDBChecksum)
	require.True(t, isMigrationChecksumCompatible(name, historicalDBChecksum, rule.fileChecksum))

	// Register a test-only compatibility rule so we can exercise applyMigrationsFS
	// end-to-end without duplicating the full 054 SQL file.
	const testName = "999_test_compat.sql"
	const testSQL = "SELECT 1;"
	testFileChecksum := migrationChecksum(testSQL)
	const testHistoricalDBChecksum = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	migrationChecksumCompatibilityRules[testName] = newMigrationChecksumCompatibilityRule(testFileChecksum, testHistoricalDBChecksum)
	t.Cleanup(func() {
		delete(migrationChecksumCompatibilityRules, testName)
	})

	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	prepareMigrationsBootstrapExpectations(mock)
	mock.ExpectQuery("SELECT filename, checksum FROM schema_migrations").
		WillReturnRows(sqlmock.NewRows([]string{"filename", "checksum"}).
			AddRow(testName, testHistoricalDBChecksum))
	mock.ExpectExec("SELECT pg_advisory_unlock\\(\\$1\\)").
		WithArgs(migrationsAdvisoryLockID).
		WillReturnResult(sqlmock.NewResult(0, 1))

	fsys := fstest.MapFS{
		testName: &fstest.MapFile{Data: []byte(testSQL)},
	}
	require.NoError(t, applyMigrationsFS(context.Background(), db, fsys))
	require.NoError(t, mock.ExpectationsWereMet())

	scanRec, ok := findSlogRecord(snapshot(), "database migrations scan completed")
	require.True(t, ok)
	require.Equal(t, int64(1), scanRec.Attrs["already_applied"])
	require.Equal(t, int64(0), scanRec.Attrs["pending"])
}

func TestApplyMigrationsFS_BatchPreload_NullAndEmptyChecksums(t *testing.T) {
	t.Run("unrelated_null_checksum_does_not_fail_load", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer func() { _ = db.Close() }()

		alreadySQL := "CREATE TABLE t1(id int);"
		prepareMigrationsBootstrapExpectations(mock)
		mock.ExpectQuery("SELECT filename, checksum FROM schema_migrations").
			WillReturnRows(sqlmock.NewRows([]string{"filename", "checksum"}).
				AddRow("000_legacy_removed.sql", nil).
				AddRow("001_done.sql", migrationChecksum(alreadySQL)))
		mock.ExpectExec("SELECT pg_advisory_unlock\\(\\$1\\)").
			WithArgs(migrationsAdvisoryLockID).
			WillReturnResult(sqlmock.NewResult(0, 1))

		fsys := fstest.MapFS{
			"001_done.sql": &fstest.MapFile{Data: []byte(alreadySQL)},
		}
		require.NoError(t, applyMigrationsFS(context.Background(), db, fsys))
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("matching_null_checksum_returns_mismatch_error", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer func() { _ = db.Close() }()

		prepareMigrationsBootstrapExpectations(mock)
		mock.ExpectQuery("SELECT filename, checksum FROM schema_migrations").
			WillReturnRows(sqlmock.NewRows([]string{"filename", "checksum"}).
				AddRow("001_null.sql", nil))
		mock.ExpectExec("SELECT pg_advisory_unlock\\(\\$1\\)").
			WithArgs(migrationsAdvisoryLockID).
			WillReturnResult(sqlmock.NewResult(0, 1))

		fsys := fstest.MapFS{
			"001_null.sql": &fstest.MapFile{Data: []byte("CREATE TABLE t1(id int);")},
		}
		err = applyMigrationsFS(context.Background(), db, fsys)
		require.Error(t, err)
		require.Contains(t, err.Error(), "migration 001_null.sql checksum mismatch (db= file=")
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("matching_empty_checksum_returns_mismatch_error", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer func() { _ = db.Close() }()

		prepareMigrationsBootstrapExpectations(mock)
		mock.ExpectQuery("SELECT filename, checksum FROM schema_migrations").
			WillReturnRows(sqlmock.NewRows([]string{"filename", "checksum"}).
				AddRow("001_empty.sql", ""))
		mock.ExpectExec("SELECT pg_advisory_unlock\\(\\$1\\)").
			WithArgs(migrationsAdvisoryLockID).
			WillReturnResult(sqlmock.NewResult(0, 1))

		fsys := fstest.MapFS{
			"001_empty.sql": &fstest.MapFile{Data: []byte("CREATE TABLE t1(id int);")},
		}
		err = applyMigrationsFS(context.Background(), db, fsys)
		require.Error(t, err)
		require.Contains(t, err.Error(), "migration 001_empty.sql checksum mismatch (db= file=")
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestPgAdvisoryLockWithOptions_LogsWaitAndAcquired(t *testing.T) {
	snapshot := installTestSlogCapture(t)
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	for i := 0; i < 6; i++ {
		mock.ExpectQuery("SELECT pg_try_advisory_lock\\(\\$1\\)").
			WithArgs(migrationsAdvisoryLockID).
			WillReturnRows(sqlmock.NewRows([]string{"pg_try_advisory_lock"}).AddRow(false))
	}
	mock.ExpectQuery("SELECT pg_try_advisory_lock\\(\\$1\\)").
		WithArgs(migrationsAdvisoryLockID).
		WillReturnRows(sqlmock.NewRows([]string{"pg_try_advisory_lock"}).AddRow(true))

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	err = pgAdvisoryLockWithOptions(ctx, db, 5*time.Millisecond, 12*time.Millisecond, 15*time.Millisecond)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	records := snapshot()
	waitRec, ok := findSlogRecord(records, "waiting for database migrations advisory lock")
	require.True(t, ok)
	require.Equal(t, slog.LevelInfo, waitRec.Level)
	_, hasWaited := waitRec.Attrs["waited_ms"]
	require.True(t, hasWaited)

	acqRec, ok := findSlogRecord(records, "database migrations advisory lock acquired")
	require.True(t, ok)
	require.Equal(t, slog.LevelInfo, acqRec.Level)
	_, hasAcqWaited := acqRec.Attrs["waited_ms"]
	require.True(t, hasAcqWaited)
}

func TestStartMigrationHeartbeat(t *testing.T) {
	t.Run("short_migration_emits_no_heartbeat", func(t *testing.T) {
		snapshot := installTestSlogCapture(t)
		stop := startMigrationHeartbeat(context.Background(), "001_fast.sql", "tx", "1/1", 100*time.Millisecond, 100*time.Millisecond)
		time.Sleep(10 * time.Millisecond)
		stop()
		stop() // idempotent
		require.Equal(t, 0, countSlogRecords(snapshot(), "database migration still running"))
	})

	t.Run("slow_migration_emits_heartbeats_and_stops_cleanly", func(t *testing.T) {
		snapshot := installTestSlogCapture(t)
		baseGoroutines := runtime.NumGoroutine()

		stop := startMigrationHeartbeat(context.Background(), "276_idx_notx.sql", "notx", "2/3", 15*time.Millisecond, 20*time.Millisecond)
		require.Eventually(t, func() bool {
			return countSlogRecords(snapshot(), "database migration still running") >= 2
		}, time.Second, 5*time.Millisecond)
		stop()

		countAtStop := countSlogRecords(snapshot(), "database migration still running")
		time.Sleep(40 * time.Millisecond)
		require.Equal(t, countAtStop, countSlogRecords(snapshot(), "database migration still running"))

		rec, ok := findSlogRecord(snapshot(), "database migration still running")
		require.True(t, ok)
		require.Equal(t, slog.LevelInfo, rec.Level)
		require.Equal(t, "276_idx_notx.sql", rec.Attrs["filename"])
		require.Equal(t, "notx", rec.Attrs["mode"])
		require.Equal(t, "2/3", rec.Attrs["step"])
		_, hasElapsed := rec.Attrs["elapsed_ms"]
		require.True(t, hasElapsed)

		require.LessOrEqual(t, runtime.NumGoroutine(), baseGoroutines+1)
	})

	t.Run("context_cancel_exits_and_stop_is_idempotent", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		baseGoroutines := runtime.NumGoroutine()
		stop := startMigrationHeartbeat(ctx, "001_cancel.sql", "tx", "1/1", 100*time.Millisecond, 100*time.Millisecond)
		cancel()
		stop()
		stop()
		require.LessOrEqual(t, runtime.NumGoroutine(), baseGoroutines+1)
	})

	t.Run("repeated_cycles_do_not_leak_goroutines", func(t *testing.T) {
		baseGoroutines := runtime.NumGoroutine()
		for i := 0; i < 20; i++ {
			stop := startMigrationHeartbeat(context.Background(), "001_loop.sql", "tx", "1/1", 50*time.Millisecond, 50*time.Millisecond)
			stop()
		}
		require.LessOrEqual(t, runtime.NumGoroutine(), baseGoroutines+1)
	})
}
