package repository

import (
	"context"
	"crypto/hkdf"
	"crypto/sha256"
	"database/sql"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Keep using the existing AES key for installations with a stable TOTP key.
// Otherwise derive a domain-separated key from the persisted cluster secret
// initialized by ensureBootstrapSecrets before the repositories are wired.
func ProvideNewAPIMigrationEncryptor(cfg *config.Config, encryptor service.SecretEncryptor) (service.NewAPIMigrationEncryptor, error) {
	if cfg.Totp.EncryptionKeyConfigured {
		return service.NewAPIMigrationEncryptor{SecretEncryptor: encryptor}, nil
	}
	if len(cfg.JWT.Secret) < 32 {
		return service.NewAPIMigrationEncryptor{}, errors.New("missing bootstrap secret for migration credentials")
	}
	key, err := hkdf.Key(sha256.New, []byte(cfg.JWT.Secret), nil, "sub2api/newapi-migration/v1", 32)
	if err != nil {
		return service.NewAPIMigrationEncryptor{}, err
	}
	return service.NewAPIMigrationEncryptor{SecretEncryptor: &AESEncryptor{key: key}}, nil
}

var _ service.NewAPIConnectionStore = (*newAPIMigrationRepository)(nil)

func (r *newAPIMigrationRepository) SaveNewAPIConnection(ctx context.Context, version, raw string, retainGrants bool) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `INSERT INTO settings (key,value,updated_at) VALUES($1,$2,NOW())
 ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value, updated_at=NOW()
 WHERE settings.value::jsonb->>'version'=$3`, service.SettingKeyNewAPIConnection, raw, version)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return service.ErrNewAPIConnectionChanged
	}
	// A display name or identity switch change does not rotate balance grants.
	if retainGrants {
		_, err = tx.ExecContext(ctx, `UPDATE new_api_migration_grants SET config_version=$1::jsonb->>'version' WHERE config_version=$2`, raw, version)
	} else {
		_, err = tx.ExecContext(ctx, `DELETE FROM new_api_migration_grants`)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func lockNewAPIConnection(ctx context.Context, tx *sql.Tx, version string) error {
	var current string
	err := tx.QueryRowContext(ctx, `SELECT value::jsonb->>'version' FROM settings WHERE key=$1 FOR SHARE`, service.SettingKeyNewAPIConnection).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) && version == "" {
		return nil
	}
	if err != nil || current != version {
		return service.ErrNewAPIConnectionChanged
	}
	return nil
}

func (r *newAPIMigrationRepository) LinkedNewAPIAccount(ctx context.Context, conn service.NewAPIConnection, userID int64) (*service.NewAPIAccount, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT i.id,i.provider_subject,COALESCE(i.metadata->>'suggested_display_name',''),
 COALESCE(g.grant_ciphertext,''),g.expires_at
 FROM auth_identities i LEFT JOIN new_api_migration_grants g ON g.identity_id=i.id AND g.user_id=i.user_id
 AND g.client_id=$3 AND g.config_version=$4 AND g.expires_at>NOW()
 WHERE i.user_id=$1 AND i.provider_type='newapi' AND i.provider_key=$2 LIMIT 2`, userID, conn.IssuerURL, conn.ClientID, conn.Version)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var account *service.NewAPIAccount
	for rows.Next() {
		// Preserve historical multiple links, but never guess a source account.
		if account != nil {
			return nil, service.ErrNewAPIConflict
		}
		account = &service.NewAPIAccount{}
		var expires sql.NullTime
		if err := rows.Scan(&account.IdentityID, &account.Subject, &account.Username, &account.GrantCiphertext, &expires); err != nil {
			return nil, err
		}
		account.ExpiresAt = expires.Time
	}
	return account, rows.Err()
}

func (r *newAPIMigrationRepository) AuthorizeNewAPIAccount(ctx context.Context, conn service.NewAPIConnection, userID int64, account service.NewAPIAccount, link bool) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = lockNewAPIConnection(ctx, tx, conn.Version); err != nil {
		return err
	}
	var active int64
	if err = tx.QueryRowContext(ctx, `SELECT id FROM users WHERE id=$1 AND deleted_at IS NULL AND status=$2 FOR UPDATE`, userID, service.StatusActive).Scan(&active); err != nil {
		return service.ErrUserNotActive
	}
	var identityID int64
	var subject string
	err = tx.QueryRowContext(ctx, `SELECT id,provider_subject FROM auth_identities WHERE user_id=$1 AND provider_type='newapi' AND provider_key=$2 ORDER BY id LIMIT 1 FOR UPDATE`, userID, conn.IssuerURL).Scan(&identityID, &subject)
	if errors.Is(err, sql.ErrNoRows) && link && conn.LinkEnabled {
		err = tx.QueryRowContext(ctx, `INSERT INTO auth_identities (user_id,provider_type,provider_key,provider_subject,issuer,verified_at,metadata)
  VALUES ($1,'newapi',$2,$3,$2,NOW(),jsonb_build_object('issuer',$2::text,'suggested_display_name',$4::text)) RETURNING id`, userID, conn.IssuerURL, account.Subject, account.Username).Scan(&identityID)
		if isUniqueConstraintViolation(err) {
			return service.ErrNewAPIConflict
		}
	} else if errors.Is(err, sql.ErrNoRows) || (err == nil && (subject != account.Subject || link || identityID != account.IdentityID)) {
		return service.ErrNewAPIConflict
	}
	if err != nil {
		return err
	}
	if account.GrantCiphertext != "" {
		if !conn.MigrationEnabled || !account.ExpiresAt.After(time.Now()) {
			return service.ErrNewAPIAuthorization
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO new_api_migration_grants(identity_id,user_id,client_id,config_version,grant_ciphertext,expires_at)
  VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT(identity_id) DO UPDATE SET user_id=EXCLUDED.user_id,client_id=EXCLUDED.client_id,
  config_version=EXCLUDED.config_version,grant_ciphertext=EXCLUDED.grant_ciphertext,expires_at=EXCLUDED.expires_at WHERE new_api_migration_grants.grant_ciphertext=$7 OR new_api_migration_grants.expires_at<=NOW()`, identityID, userID, conn.ClientID, conn.Version, account.GrantCiphertext, account.ExpiresAt, account.PreviousCiphertext)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return service.ErrNewAPIConnectionChanged
		}
	}
	return tx.Commit()
}
