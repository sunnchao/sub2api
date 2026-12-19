package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"entgo.io/ent/dialect"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

const (
	paymentTermsClientIPMaxLen  = 64
	paymentTermsUserAgentMaxLen = 512
)

// PaymentTermsRepo implements service.PaymentTermsRepository over PostgreSQL (and SQLite for tests)
// using the zero-invasion sidecar table user_payment_terms_confirmations.
type PaymentTermsRepo struct {
	client *dbent.Client
	sqlDB  *sql.DB
}

// NewPaymentTermsRepository constructs a PaymentTermsRepo backed by Ent and/or *sql.DB.
func NewPaymentTermsRepository(client *dbent.Client, sqlDB *sql.DB) *PaymentTermsRepo {
	return &PaymentTermsRepo{
		client: client,
		sqlDB:  sqlDB,
	}
}

func (r *PaymentTermsRepo) executorFromContext(ctx context.Context) (sqlExecutor, string, error) {
	if r == nil {
		return nil, "", errors.New("payment terms repository is nil")
	}
	if tx := dbent.TxFromContext(ctx); tx != nil {
		c := tx.Client()
		return c, expiringSQLDialect(ctx, c), nil
	}
	if r.client != nil {
		return r.client, expiringSQLDialect(ctx, r.client), nil
	}
	if r.sqlDB != nil {
		return r.sqlDB, expiringSQLDialect(ctx, r.sqlDB), nil
	}
	return nil, "", errors.New("payment terms sql executor is not configured")
}

// GetConfirmedAt returns the user's persisted confirmation timestamp, or nil when not confirmed.
func (r *PaymentTermsRepo) GetConfirmedAt(ctx context.Context, userID int64) (*time.Time, error) {
	if userID <= 0 {
		return nil, errors.New("invalid user_id")
	}
	exec, d, err := r.executorFromContext(ctx)
	if err != nil {
		return nil, err
	}

	query := `SELECT confirmed_at FROM user_payment_terms_confirmations WHERE user_id = ?`
	if d == dialect.Postgres {
		query = `SELECT confirmed_at FROM user_payment_terms_confirmations WHERE user_id = $1`
	}

	rows, err := exec.QueryContext(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("query payment terms confirmation: %w", err)
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("iterate payment terms confirmation: %w", err)
		}
		return nil, nil
	}

	var ts flexTime
	if err := rows.Scan(&ts); err != nil {
		return nil, fmt.Errorf("scan payment terms confirmation: %w", err)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows payment terms confirmation: %w", err)
	}
	utc := ts.Time.UTC()
	return &utc, nil
}

// ConfirmOnce records a user's first confirmation idempotently and returns the canonical
// persisted confirmed_at timestamp without overwriting any prior confirmation record.
func (r *PaymentTermsRepo) ConfirmOnce(ctx context.Context, record service.PaymentTermsConfirmation) (time.Time, error) {
	if record.UserID <= 0 {
		return time.Time{}, errors.New("invalid user_id")
	}
	exec, d, err := r.executorFromContext(ctx)
	if err != nil {
		return time.Time{}, err
	}

	now := record.ConfirmedAt.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	clientIP := truncatePaymentTermsField(record.ClientIP, paymentTermsClientIPMaxLen)
	userAgent := truncatePaymentTermsField(record.UserAgent, paymentTermsUserAgentMaxLen)

	insertQuery := `
		INSERT INTO user_payment_terms_confirmations (user_id, confirmed_at, client_ip, user_agent, created_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (user_id) DO NOTHING`
	if d == dialect.Postgres {
		insertQuery = `
			INSERT INTO user_payment_terms_confirmations (user_id, confirmed_at, client_ip, user_agent, created_at)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (user_id) DO NOTHING`
	}

	if _, err := exec.ExecContext(ctx, insertQuery, record.UserID, now, clientIP, userAgent, now); err != nil {
		return time.Time{}, fmt.Errorf("insert payment terms confirmation: %w", err)
	}

	confirmedAt, err := r.GetConfirmedAt(ctx, record.UserID)
	if err != nil {
		return time.Time{}, err
	}
	if confirmedAt == nil {
		return time.Time{}, errors.New("payment terms confirmation missing after insert")
	}
	return confirmedAt.UTC(), nil
}

func truncatePaymentTermsField(raw string, maxRunes int) string {
	trimmed := strings.TrimSpace(raw)
	if maxRunes <= 0 || len(trimmed) <= maxRunes {
		return trimmed
	}
	runes := []rune(trimmed)
	if len(runes) <= maxRunes {
		return trimmed
	}
	return string(runes[:maxRunes])
}
