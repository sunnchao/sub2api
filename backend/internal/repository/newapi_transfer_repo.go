package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *newAPIMigrationRepository) BeginTransfer(ctx context.Context, t *service.NewAPITransfer, ip string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = lockNewAPIConnection(ctx, tx, t.Version); err != nil {
		return err
	}
	req := t.Request
	raw, err := json.Marshal(t)
	if err != nil {
		return err
	}
	sub, err := strconv.ParseInt(req.Subject, 10, 64)
	if err != nil || sub <= 0 || !req.Confirmed || req.Key == "" || req.Target != strconv.FormatInt(t.UserID, 10) {
		return service.ErrNewAPIConflict
	}
	// User, identity and active grant must still match at reservation time. The
	// shared pending index serializes this path with legacy full-balance debits.
	result, err := tx.ExecContext(ctx, `INSERT INTO new_api_migration_records (
  transaction_id,client_id,config_version,transfer_request,direction,status,site_url,sub2api_user_id,sub2api_user_email,
  new_api_user_id,new_api_username,new_api_quota_before,new_api_quota_delta,new_api_quota_after,quota_per_unit,
  exchange_rate,sub2api_balance_before,sub2api_balance_delta,sub2api_balance_after,client_ip)
 SELECT $1,$2,$3,$4,'from_new_api','pending',$5::text,u.id,u.email,$6,LEFT($7,128),$8,$9,$8::bigint-$9::bigint,$10::numeric,$11::numeric,
  u.balance,$12::numeric,u.balance+$12::numeric,$13
 FROM users u JOIN auth_identities i ON i.user_id=u.id JOIN new_api_migration_grants g ON g.identity_id=i.id
 WHERE u.id=$14 AND u.status=$15 AND u.deleted_at IS NULL AND i.id=$16 AND i.provider_type='newapi' AND i.provider_key=$5
 AND i.provider_subject=$17 AND g.client_id=$2 AND g.config_version=$3 AND g.user_id=u.id AND g.expires_at>NOW()
 AND COALESCE((SELECT COALESCE((value::jsonb->>'exchange_rate')::numeric,1)=$11::numeric
    AND (COALESCE((value::jsonb->>'auto_detect_quota_per_unit')::boolean,true)
      OR (value::jsonb->>'quota_per_unit')::numeric=$10::numeric)
    FROM settings WHERE key=$18 FOR SHARE), $11::numeric=1)
 FOR SHARE OF u,i,g`, req.Key, t.ClientID, t.Version, string(raw), t.Issuer, sub, t.Username, t.Available, req.Quota, req.Unit.String(), t.ExchangeRate, t.Credit, ip, t.UserID, service.StatusActive, t.IdentityID, req.Subject, service.SettingKeyNewAPIMigrationConfig)
	if isUniqueConstraintViolation(err) {
		return service.ErrNewAPIPending
	}
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return service.ErrNewAPIConnectionChanged
	}
	return tx.Commit()
}

func (r *newAPIMigrationRepository) Transfer(ctx context.Context, userID int64, key string) (*service.NewAPITransfer, string, error) {
	var raw []byte
	var status string
	err := r.db.QueryRowContext(ctx, `SELECT transfer_request,status FROM new_api_migration_records WHERE transaction_id=$1 AND sub2api_user_id=$2`, key, userID).Scan(&raw, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", service.ErrNewAPIPending
	}
	if err != nil {
		return nil, "", err
	}
	var transfer service.NewAPITransfer
	if json.Unmarshal(raw, &transfer) != nil || transfer.UserID != userID || transfer.Request.Key != key {
		return nil, "", service.ErrNewAPIConflict
	}
	return &transfer, status, nil
}

func (r *newAPIMigrationRepository) PendingTransfer(ctx context.Context, userID int64, site, clientID, subject string) (string, error) {
	// The unsettled index locks the source account across clients. Keep the
	// owner's original key visible, but only reconcile under the original client.
	var key, originalClient, status string
	var hasRequest bool
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE(transaction_id,''), COALESCE(client_id,''), status, transfer_request IS NOT NULL
 FROM new_api_migration_records WHERE sub2api_user_id=$1 AND site_url=$2 AND new_api_user_id::text=$3
 AND direction='from_new_api' AND status IN ('pending','needs_manual_review')`, userID, site, subject).
		Scan(&key, &originalClient, &status, &hasRequest)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if key == "" || !hasRequest || originalClient != clientID || status == service.NewAPIMigrationStatusNeedsManualReview {
		return key, service.ErrNewAPIMigrationNeedsReview
	}
	return key, nil
}

func (r *newAPIMigrationRepository) FailTransfer(ctx context.Context, key, reason string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE new_api_migration_records
    SET status=CASE WHEN $2::text='idempotency_key_conflict' THEN 'needs_manual_review' ELSE 'failed' END,
    error_message=$2,updated_at=NOW() WHERE transaction_id=$1 AND status='pending'`, key, reason)
	return err
}

func (r *newAPIMigrationRepository) CompleteTransfer(ctx context.Context, userID int64, key string, receipt *service.NewAPIReceipt) (*service.NewAPIMigrationRecord, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var raw []byte
	var status string
	err = tx.QueryRowContext(ctx, `SELECT transfer_request,status FROM new_api_migration_records WHERE sub2api_user_id=$1 AND transaction_id=$2 FOR UPDATE`, userID, key).Scan(&raw, &status)
	if err != nil {
		return nil, err
	}
	if status != service.NewAPIMigrationStatusCompleted {
		var t service.NewAPITransfer
		if status != service.NewAPIMigrationStatusPending || json.Unmarshal(raw, &t) != nil || !t.Matches(receipt) || t.UserID != userID || t.Request.Key != key {
			return nil, service.ErrNewAPIPending
		}
		if err = creditNewAPITransfer(ctx, tx, &t, receipt); err != nil {
			return nil, err
		}
	}
	record, err := scanNewAPIMigrationRecord(tx.QueryRowContext(ctx, `SELECT `+newAPIMigrationSelectColumns+` FROM new_api_migration_records WHERE transaction_id=$1`, key))
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &record, nil
}

func creditNewAPITransfer(ctx context.Context, tx *sql.Tx, t *service.NewAPITransfer, receipt *service.NewAPIReceipt) error {
	code, err := service.GenerateRedeemCode()
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	notes := fmt.Sprintf("%s 额度迁移 (#%s / %s)", t.DisplayName, t.Request.Subject, receipt.MigrationID)
	// Keep accounting in NUMERIC throughout. A crash rolls back all three writes.
	result, err := tx.ExecContext(ctx, `WITH credit AS (
   UPDATE users SET balance=balance+$1::numeric,updated_at=NOW() WHERE id=$2 AND deleted_at IS NULL
   RETURNING id,balance
 ), history AS (
   INSERT INTO redeem_codes (code,type,value,status,used_by,used_at,notes,created_at)
   SELECT $3,$4,$1::numeric,$5,id,NOW(),$6,NOW() FROM credit RETURNING id
 ) UPDATE new_api_migration_records SET status='completed',new_api_quota_before=$7,new_api_quota_after=$8,
   sub2api_balance_before=credit.balance-$1::numeric,sub2api_balance_after=credit.balance,
   redeem_code_id=history.id,upstream_receipt=$9,completed_at=NOW(),updated_at=NOW()
 FROM credit,history WHERE transaction_id=$10 AND sub2api_user_id=$2 AND status='pending' AND sub2api_balance_delta=$1::numeric`,
		t.Credit, t.UserID, code, service.AdjustmentTypeAdminBalance, service.StatusUsed, notes, receipt.Before, receipt.After, string(encoded), t.Request.Key)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return service.ErrNewAPIPending
	}
	return nil
}
