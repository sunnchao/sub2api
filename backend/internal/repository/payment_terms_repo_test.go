package repository

import (
	"context"
	"database/sql"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func setupPaymentTermsTestSQLiteDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:payment_terms_test?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	ddl := `
		PRAGMA foreign_keys = ON;
		DROP TABLE IF EXISTS user_payment_terms_confirmations;
		DROP TABLE IF EXISTS users;
		CREATE TABLE users (
			id INTEGER PRIMARY KEY
		);
		CREATE TABLE user_payment_terms_confirmations (
			id           INTEGER PRIMARY KEY AUTOINCREMENT,
			user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			confirmed_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			client_ip    TEXT NOT NULL DEFAULT '',
			user_agent   TEXT NOT NULL DEFAULT '',
			created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
		CREATE UNIQUE INDEX idx_user_payment_terms_confirmations_user_id
			ON user_payment_terms_confirmations (user_id);
	`
	_, err = db.Exec(ddl)
	require.NoError(t, err)
	return db
}

func TestPaymentTermsRepo_GetAndConfirmOnce_SQLite(t *testing.T) {
	db := setupPaymentTermsTestSQLiteDB(t)
	_, err := db.Exec(`INSERT INTO users (id) VALUES (101), (102)`)
	require.NoError(t, err)

	repo := NewPaymentTermsRepository(nil, db)
	ctx := context.Background()

	// Unconfirmed user returns nil without error.
	got, err := repo.GetConfirmedAt(ctx, 101)
	require.NoError(t, err)
	require.Nil(t, got)

	// First confirmation stores timestamp, IP, and User-Agent.
	firstTime := time.Date(2026, 12, 19, 2, 54, 58, 0, time.UTC)
	confirmedAt, err := repo.ConfirmOnce(ctx, service.PaymentTermsConfirmation{
		UserID:      101,
		ConfirmedAt: firstTime,
		ClientIP:    " 203.0.113.10 ",
		UserAgent:   " Mozilla/5.0 TestAgent ",
	})
	require.NoError(t, err)
	require.True(t, confirmedAt.Equal(firstTime), "expected %v, got %v", firstTime, confirmedAt)

	got, err = repo.GetConfirmedAt(ctx, 101)
	require.NoError(t, err)
	require.NotNil(t, got)
	require.True(t, got.Equal(firstTime))

	// Repeated confirmation is idempotent and preserves the first timestamp, IP, and UA.
	secondTime := firstTime.Add(2 * time.Hour)
	confirmedAgain, err := repo.ConfirmOnce(ctx, service.PaymentTermsConfirmation{
		UserID:      101,
		ConfirmedAt: secondTime,
		ClientIP:    "198.51.100.99",
		UserAgent:   "SecondAgent",
	})
	require.NoError(t, err)
	require.True(t, confirmedAgain.Equal(firstTime))

	var savedIP, savedUA string
	err = db.QueryRow(`SELECT client_ip, user_agent FROM user_payment_terms_confirmations WHERE user_id = ?`, 101).Scan(&savedIP, &savedUA)
	require.NoError(t, err)
	require.Equal(t, "203.0.113.10", savedIP)
	require.Equal(t, "Mozilla/5.0 TestAgent", savedUA)

	// Unconfirmed sibling user remains unaffected.
	other, err := repo.GetConfirmedAt(ctx, 102)
	require.NoError(t, err)
	require.Nil(t, other)
}

func TestPaymentTermsRepo_TruncatesLongFields(t *testing.T) {
	db := setupPaymentTermsTestSQLiteDB(t)
	_, err := db.Exec(`INSERT INTO users (id) VALUES (201)`)
	require.NoError(t, err)

	repo := NewPaymentTermsRepository(nil, db)
	longIP := strings.Repeat("a", 90)
	longUA := strings.Repeat("测", 600)

	_, err = repo.ConfirmOnce(context.Background(), service.PaymentTermsConfirmation{
		UserID:      201,
		ConfirmedAt: time.Date(2026, 12, 19, 3, 0, 0, 0, time.UTC),
		ClientIP:    longIP,
		UserAgent:   longUA,
	})
	require.NoError(t, err)

	var savedIP, savedUA string
	err = db.QueryRow(`SELECT client_ip, user_agent FROM user_payment_terms_confirmations WHERE user_id = ?`, 201).Scan(&savedIP, &savedUA)
	require.NoError(t, err)
	require.Len(t, []rune(savedIP), paymentTermsClientIPMaxLen)
	require.Len(t, []rune(savedUA), paymentTermsUserAgentMaxLen)
}

func TestPaymentTermsRepo_ConcurrentConfirmOnce(t *testing.T) {
	db := setupPaymentTermsTestSQLiteDB(t)
	db.SetMaxOpenConns(1)
	_, err := db.Exec(`INSERT INTO users (id) VALUES (301)`)
	require.NoError(t, err)

	repo := NewPaymentTermsRepository(nil, db)
	base := time.Date(2026, 12, 19, 4, 0, 0, 0, time.UTC)

	const workers = 6
	results := make([]time.Time, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx], errs[idx] = repo.ConfirmOnce(context.Background(), service.PaymentTermsConfirmation{
				UserID:      301,
				ConfirmedAt: base.Add(time.Duration(idx) * time.Second),
				ClientIP:    "203.0.113.1",
				UserAgent:   "ConcurrentAgent",
			})
		}(i)
	}
	wg.Wait()

	for i := 0; i < workers; i++ {
		require.NoError(t, errs[i])
		require.True(t, results[i].Equal(results[0]), "all callers must see the same canonical timestamp")
	}
}

func TestPaymentTermsRepo_PostgresDialectSQLMock(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	repo := NewPaymentTermsRepository(nil, db)
	now := time.Date(2026, 12, 19, 5, 10, 11, 0, time.UTC)

	mock.ExpectExec(regexp.QuoteMeta(
		`INSERT INTO user_payment_terms_confirmations (user_id, confirmed_at, client_ip, user_agent, created_at) VALUES ($1, $2, $3, $4, $5) ON CONFLICT (user_id) DO NOTHING`,
	)).WithArgs(int64(401), now, "198.51.100.7", "UA-PG", now).WillReturnResult(sqlmock.NewResult(1, 1))

	mock.ExpectQuery(regexp.QuoteMeta(
		`SELECT confirmed_at FROM user_payment_terms_confirmations WHERE user_id = $1`,
	)).WithArgs(int64(401)).WillReturnRows(sqlmock.NewRows([]string{"confirmed_at"}).AddRow(now))

	got, err := repo.ConfirmOnce(context.Background(), service.PaymentTermsConfirmation{
		UserID:      401,
		ConfirmedAt: now,
		ClientIP:    "198.51.100.7",
		UserAgent:   "UA-PG",
	})
	require.NoError(t, err)
	require.True(t, got.Equal(now))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPaymentTermsRepo_ErrorGuards(t *testing.T) {
	var nilRepo *PaymentTermsRepo
	_, err := nilRepo.GetConfirmedAt(context.Background(), 1)
	require.Error(t, err)
	_, err = nilRepo.ConfirmOnce(context.Background(), service.PaymentTermsConfirmation{UserID: 1})
	require.Error(t, err)

	emptyRepo := NewPaymentTermsRepository(nil, nil)
	_, err = emptyRepo.GetConfirmedAt(context.Background(), 1)
	require.Error(t, err)
	_, err = emptyRepo.GetConfirmedAt(context.Background(), 0)
	require.Error(t, err)
	_, err = emptyRepo.ConfirmOnce(context.Background(), service.PaymentTermsConfirmation{UserID: 0})
	require.Error(t, err)
}
