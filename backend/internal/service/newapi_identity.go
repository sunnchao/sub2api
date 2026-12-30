package service

import (
	"context"
	"net/http"
	"slices"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var (
	ErrNewAPIConflict      = infraerrors.Conflict("NEWAPI_IDENTITY_CONFLICT", "This account is already linked to another identity")
	ErrNewAPIAuthorization = infraerrors.Forbidden("NEWAPI_REAUTHORIZE", "Authorize the linked account again")
)

type NewAPIAccount struct {
	IdentityID         int64     `json:"-"`
	Subject            string    `json:"subject"`
	Username           string    `json:"username"`
	PreviousCiphertext string    `json:"-"`
	GrantCiphertext    string    `json:"-"`
	ExpiresAt          time.Time `json:"-"`
}

type NewAPIConnectionStore interface {
	BeginTransfer(ctx context.Context, transfer *NewAPITransfer, ip string) error
	Transfer(ctx context.Context, userID int64, key string) (*NewAPITransfer, string, error)
	PendingTransfer(ctx context.Context, userID int64, site, clientID, subject string) (string, error)
	CompleteTransfer(ctx context.Context, userID int64, key string, receipt *NewAPIReceipt) (*NewAPIMigrationRecord, error)
	FailTransfer(ctx context.Context, key, reason string) error
	SaveNewAPIConnection(ctx context.Context, version, raw string, retainGrants bool) error
	LinkedNewAPIAccount(ctx context.Context, conn NewAPIConnection, userID int64) (*NewAPIAccount, error)
	AuthorizeNewAPIAccount(ctx context.Context, conn NewAPIConnection, userID int64, account NewAPIAccount, link bool) error
}

func (s *NewAPIMigrationService) LinkedNewAPIAccount(ctx context.Context, conn NewAPIConnection, userID int64) (*NewAPIAccount, error) {
	return s.repo.LinkedNewAPIAccount(ctx, conn, userID)
}

// AcceptBalanceGrant checks the live token after reading the current grant. A
// compare-and-swap prevents an older callback from replacing a newer token.
func (s *NewAPIMigrationService) AcceptBalanceGrant(ctx context.Context, conn NewAPIConnection, userID int64, subject, token string) error {
	if token == "" || !conn.MigrationEnabled || s.encryptor == nil {
		return ErrNewAPIAuthorization
	}
	for attempt := 0; attempt < 2; attempt++ {
		account, err := s.LinkedNewAPIAccount(ctx, conn, userID)
		if err != nil {
			return err
		}
		if account == nil || account.Subject != subject {
			return ErrNewAPIConflict
		}
		var out struct {
			Category  string   `json:"grant_category"`
			Active    bool     `json:"active"`
			Issuer    string   `json:"iss"`
			Subject   string   `json:"sub"`
			Scopes    []string `json:"effective_scopes"`
			ExpiresAt int64    `json:"expires_at"`
		}
		if err = chirouRequest(ctx, conn, http.MethodPost, "grants/introspect", struct{}{}, &out, token); err != nil {
			return chirouRequestError(err)
		}
		if !out.Active || out.Category != "balance" || slices.Contains(out.Scopes, "login") || out.Issuer != conn.IssuerURL || out.Subject != subject || !slices.Contains(out.Scopes, "balance:read") || !slices.Contains(out.Scopes, "balance:migrate") {
			return ErrNewAPIAuthorization
		}
		account.ExpiresAt = time.Unix(out.ExpiresAt, 0)
		account.PreviousCiphertext = account.GrantCiphertext
		account.GrantCiphertext, err = s.encryptor.Encrypt(token)
		if err != nil {
			return ErrNewAPIAuthorization
		}
		err = s.repo.AuthorizeNewAPIAccount(ctx, conn, userID, *account, false)
		if err != ErrNewAPIConnectionChanged {
			return err
		}
	}
	return ErrNewAPIConnectionChanged
}

func (s *NewAPIMigrationService) LinkNewAPIAccount(ctx context.Context, conn NewAPIConnection, userID int64, subject, username string) error {
	if !conn.LinkEnabled {
		return ErrNewAPIConnectionChanged
	}
	return s.repo.AuthorizeNewAPIAccount(ctx, conn, userID, NewAPIAccount{Subject: subject, Username: username}, true)
}
