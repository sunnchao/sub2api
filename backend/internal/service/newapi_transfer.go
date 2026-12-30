package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/oauth"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

var (
	ErrNewAPIAmount           = infraerrors.BadRequest("NEWAPI_AMOUNT_INVALID", "Select a valid amount")
	ErrNewAPIPending          = infraerrors.Conflict("NEWAPI_TRANSFER_PENDING", "Check the existing transaction before making another transfer")
	ErrNewAPISettlementFailed = infraerrors.InternalServer("NEWAPI_TRANSFER_SETTLEMENT_FAILED", "Failed to settle transfer")
	chirouUnitPattern         = regexp.MustCompile(`^[0-9]{1,16}(\.[0-9]{1,12})?$`)
)

const newAPIMaxQuota int64 = 9007199254740991

type NewAPIBalance struct {
	Category     string   `json:"grant_category"`
	Issuer       string   `json:"iss"`
	Subject      string   `json:"sub"`
	Username     string   `json:"preferred_username"`
	Available    int64    `json:"available_quota"`
	AvailableUSD string   `json:"available_usd"`
	Unit         string   `json:"quota_per_unit_decimal"`
	Minimum      int64    `json:"min_migrate_quota"`
	Maximum      int64    `json:"max_migrate_quota"`
	CanMigrate   bool     `json:"can_migrate"`
	Scopes       []string `json:"effective_scopes"`
}

type NewAPIDebit struct {
	Key         string      `json:"idempotency_key"`
	Subject     string      `json:"expected_sub"`
	Quota       int64       `json:"amount_quota"`
	Unit        json.Number `json:"expected_quota_per_unit"`
	USD         string      `json:"expected_amount_usd"`
	Confirmed   bool        `json:"user_confirmed"`
	Scope       string      `json:"confirmation_scope"`
	ConfirmedAt int64       `json:"confirmed_at"`
	Target      string      `json:"target_account_id"`
}

// The snapshot contains no credentials. Store it before the first remote write.
type NewAPITransfer struct {
	Request      NewAPIDebit
	UserID       int64
	IdentityID   int64
	Issuer       string
	Origin       string
	AppID        int64
	ClientID     string
	Version      string
	DisplayName  string
	Username     string
	Available    int64
	Credit       string
	ExchangeRate string
}

type NewAPIReceipt struct {
	AppID       int64  `json:"app_id"`
	MigrationID string `json:"migration_id"`
	Key         string `json:"idempotency_key"`
	Status      string `json:"status"`
	Issuer      string `json:"iss"`
	Subject     string `json:"sub"`
	Target      string `json:"target_account_id"`
	Origin      string `json:"target_origin"`
	Quota       int64  `json:"amount_quota"`
	USD         string `json:"amount_usd"`
	Unit        string `json:"quota_per_unit_decimal"`
	Before      int64  `json:"balance_before_quota"`
	After       int64  `json:"balance_after_quota"`
}

func (r *NewAPIReceipt) UnmarshalJSON(data []byte) error {
	// A full debit must explicitly report zero. Missing and null JSON fields
	// leave an int64 unchanged, so start outside the valid balance range.
	type receipt NewAPIReceipt
	decoded := receipt{After: -1}
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	if decoded.After < 0 {
		return errors.New("missing or invalid balance_after_quota")
	}
	*r = NewAPIReceipt(decoded)
	return nil
}

func (t *NewAPITransfer) Matches(receipt *NewAPIReceipt) bool {
	req := t.Request
	return receipt != nil && receipt.MigrationID != "" && receipt.Status == "succeeded" &&
		receipt.AppID == t.AppID && t.AppID > 0 && receipt.Key == req.Key && receipt.Issuer == t.Issuer &&
		receipt.Subject == req.Subject && receipt.Target == req.Target && receipt.Origin == t.Origin &&
		receipt.Quota == req.Quota && receipt.USD == req.USD && receipt.Unit == req.Unit.String() &&
		receipt.After >= 0 && receipt.Before >= receipt.After && receipt.Before-receipt.After == req.Quota
}

func newAPIAmounts(quota int64, unit, rate string) (string, string, error) {
	if quota < 1 || quota > newAPIMaxQuota || !chirouUnitPattern.MatchString(unit) || !chirouUnitPattern.MatchString(rate) {
		return "", "", ErrNewAPIAmount
	}
	divisor, err := decimal.NewFromString(unit)
	if err != nil || !divisor.IsPositive() {
		return "", "", ErrNewAPIAmount
	}
	multiplier, err := decimal.NewFromString(rate)
	if err != nil || !multiplier.IsPositive() {
		return "", "", ErrNewAPIAmount
	}
	amount := decimal.NewFromInt(quota)
	usd, _ := amount.QuoRem(divisor, 6)
	credit := amount.Mul(multiplier).DivRound(divisor, 6)
	if !usd.IsPositive() || !credit.IsPositive() || credit.GreaterThanOrEqual(decimal.NewFromInt(1_000_000_000_000)) {
		return "", "", ErrNewAPIAmount
	}
	return usd.StringFixed(6), credit.StringFixed(6), nil
}

func (s *NewAPIMigrationService) readNewAPIBalance(ctx context.Context, conn NewAPIConnection, account *NewAPIAccount, requireMigration bool) (*NewAPIBalance, string, error) {
	if account == nil || !conn.MigrationEnabled || conn.AppID <= 0 || account.GrantCiphertext == "" || s.encryptor == nil {
		return nil, "", ErrNewAPIAuthorization
	}
	token, err := s.encryptor.Decrypt(account.GrantCiphertext)
	if err != nil || token == "" {
		return nil, "", ErrNewAPIAuthorization
	}
	var balance NewAPIBalance
	if err := chirouRequest(ctx, conn, http.MethodGet, "balance?expected_sub="+url.QueryEscape(account.Subject), nil, &balance, token); err != nil {
		return nil, "", chirouRequestError(err)
	}
	if balance.Issuer != conn.IssuerURL || balance.Subject != account.Subject || !chirouUnitPattern.MatchString(balance.Unit) || balance.Available < 0 || balance.Available > newAPIMaxQuota {
		return nil, "", ErrNewAPIConflict
	}
	if balance.Category != "balance" || slices.Contains(balance.Scopes, "login") || !slices.Contains(balance.Scopes, "balance:read") ||
		(requireMigration && !slices.Contains(balance.Scopes, "balance:migrate")) {
		return nil, "", ErrNewAPIAuthorization
	}
	return &balance, token, nil
}

func (s *NewAPIMigrationService) UserMigrationInfo(ctx context.Context, userID int64) (*NewAPIMigrationUserInfo, error) {
	if s.settingRepo == nil {
		return s.GetUserInfo(ctx)
	}
	conn, err := s.ResolveNewAPIMigrationConnection(ctx)
	if err != nil {
		return nil, err
	}
	if conn.Version == "" && !conn.Enabled {
		return s.GetUserInfo(ctx)
	}
	rules, err := s.loadStoredConfig(ctx)
	if err != nil {
		return nil, err
	}
	info := &NewAPIMigrationUserInfo{
		OAuth: true, Enabled: conn.MigrationEnabled || conn.LinkEnabled,
		MigrateFromEnabled: conn.MigrationEnabled, LinkEnabled: conn.LinkEnabled,
		SiteName: conn.DisplayName, SiteURL: conn.IssuerURL,
		ExchangeRate: rules.ExchangeRate, QuotaPerUnit: rules.QuotaPerUnit,
	}
	if !info.Enabled {
		info.State = "disabled"
		return info, nil
	}
	info.Account, err = s.LinkedNewAPIAccount(ctx, conn, userID)
	if err != nil {
		return nil, err
	}
	if info.Account == nil {
		info.State = "unlinked"
		return info, nil
	}
	if !conn.MigrationEnabled {
		info.State = "linked"
		return info, nil
	}
	info.Pending, err = s.repo.PendingTransfer(ctx, userID, conn.IssuerURL, conn.ClientID, info.Account.Subject)
	if errors.Is(err, ErrNewAPIMigrationNeedsReview) {
		info.State = "review"
		return info, nil
	}
	if err != nil {
		return nil, err
	}
	// Checking an existing debit only requires balance:read. New quotes and
	// confirmations always require balance:migrate as well.
	balance, _, err := s.readNewAPIBalance(ctx, conn, info.Account, info.Pending == "")
	if err != nil {
		info.State = "unavailable"
		if errors.Is(err, ErrNewAPIAuthorization) {
			info.State = "authorize"
		} else if info.Pending != "" && errors.Is(err, ErrNewAPIConnection) {
			info.State = "review"
		}
		return info, nil
	}
	info.Balance = balance
	info.QuotaPerUnit, _ = strconv.ParseFloat(balance.Unit, 64)
	info.State = "ready"
	return info, nil
}

// Read the original JSON numbers without passing through the legacy float64
// view. Use the exact same snapshot for the preview, receipt and SQL credit.
func (s *NewAPIMigrationService) newAPIExchangeRate(ctx context.Context, unit string) (string, error) {
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyNewAPIMigrationConfig)
	if errors.Is(err, ErrSettingNotFound) || (err == nil && raw == "") {
		return "1", nil
	}
	if err != nil {
		return "", err
	}
	rules := struct {
		Auto bool        `json:"auto_detect_quota_per_unit"`
		Unit json.Number `json:"quota_per_unit"`
		Rate json.Number `json:"exchange_rate"`
	}{true, "500000", "1"}
	if json.Unmarshal([]byte(raw), &rules) != nil || !chirouUnitPattern.MatchString(rules.Rate.String()) {
		return "", ErrNewAPIConnectionChanged
	}
	if !rules.Auto {
		configured, err := decimal.NewFromString(rules.Unit.String())
		if err != nil || configured.String() != unit {
			return "", ErrNewAPIConnectionChanged
		}
	}
	return rules.Rate.String(), nil
}

func (s *NewAPIMigrationService) quoteNewAPI(ctx context.Context, userID, quota int64) (*NewAPITransfer, NewAPIConnection, string, error) {
	conn, err := s.ResolveNewAPIMigrationConnection(ctx)
	if err != nil || !conn.MigrationEnabled {
		return nil, conn, "", ErrNewAPIMigrationDisabled
	}
	account, err := s.LinkedNewAPIAccount(ctx, conn, userID)
	if err != nil {
		return nil, conn, "", err
	}
	balance, token, err := s.readNewAPIBalance(ctx, conn, account, true)
	if err != nil {
		return nil, conn, "", err
	}
	if !balance.CanMigrate || quota < balance.Minimum || quota > balance.Maximum || quota > balance.Available {
		return nil, conn, "", ErrNewAPIAmount
	}
	rate, err := s.newAPIExchangeRate(ctx, balance.Unit)
	if err != nil {
		return nil, conn, "", err
	}
	usd, credit, err := newAPIAmounts(quota, balance.Unit, rate)
	if err != nil {
		return nil, conn, "", err
	}
	if _, err = strconv.ParseInt(account.Subject, 10, 64); err != nil {
		return nil, conn, "", ErrNewAPIConflict
	}
	debit := NewAPIDebit{
		Subject: account.Subject, Quota: quota, Unit: json.Number(balance.Unit), USD: usd,
		Scope: "balance:migrate", Target: strconv.FormatInt(userID, 10),
	}
	transfer := &NewAPITransfer{
		Request: debit, UserID: userID, IdentityID: account.IdentityID, Issuer: conn.IssuerURL,
		Origin: conn.targetOrigin(), AppID: conn.AppID, ClientID: conn.ClientID, Version: conn.Version,
		DisplayName: conn.DisplayName, Username: balance.Username, Available: balance.Available,
		Credit: credit, ExchangeRate: rate,
	}
	return transfer, conn, token, nil
}

func (s *NewAPIMigrationService) QuoteNewAPI(ctx context.Context, userID, quota int64) (*NewAPITransfer, error) {
	transfer, _, _, err := s.quoteNewAPI(ctx, userID, quota)
	if err != nil {
		return nil, err
	}
	pending, err := s.repo.PendingTransfer(ctx, userID, transfer.Issuer, transfer.ClientID, transfer.Request.Subject)
	if err != nil {
		return nil, err
	}
	if pending != "" {
		return nil, ErrNewAPIPending
	}
	transfer.Request.Key, err = oauth.GenerateState()
	return transfer, err
}

func (s *NewAPIMigrationService) ConfirmNewAPI(ctx context.Context, quote NewAPITransfer, ip string) (*NewAPIMigrationExecuteResult, error) {
	transfer, conn, token, err := s.quoteNewAPI(ctx, quote.UserID, quote.Request.Quota)
	if err != nil {
		return nil, err
	}
	// The only volatile fields are the remaining balance and username.
	transfer.Request.Key = quote.Request.Key
	if transfer.IdentityID != quote.IdentityID || transfer.Version != quote.Version || transfer.Request != quote.Request ||
		transfer.Issuer != quote.Issuer || transfer.AppID != quote.AppID || transfer.ClientID != quote.ClientID ||
		transfer.Origin != quote.Origin || transfer.ExchangeRate != quote.ExchangeRate || transfer.Credit != quote.Credit {
		return nil, ErrNewAPIConnectionChanged
	}
	transfer.Request.Confirmed = true
	transfer.Request.ConfirmedAt = time.Now().Unix()
	if err = s.repo.BeginTransfer(ctx, transfer, ip); err != nil {
		return nil, err
	}
	finalize, cancel := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Second)
	defer cancel()
	var receipt NewAPIReceipt
	err = chirouRequest(finalize, conn, http.MethodPost, "balance/migrate", transfer.Request, &receipt, token)
	if err != nil {
		var failure *chirouError
		if errors.As(err, &failure) && definitiveNewAPIRejection(failure) {
			if failErr := s.repo.FailTransfer(finalize, transfer.Request.Key, failure.Code); failErr != nil {
				return nil, ErrNewAPIPending
			}
			return nil, chirouRequestError(err)
		}
		// A different fingerprint must never settle through a later lookup.
		if errors.As(err, &failure) && failure.Status == http.StatusConflict && failure.Code == "idempotency_key_conflict" {
			if failErr := s.repo.FailTransfer(finalize, transfer.Request.Key, failure.Code); failErr != nil {
				return nil, ErrNewAPIPending
			}
			return nil, ErrNewAPIMigrationNeedsReview
		}
		// A missing transaction can still be in flight. Never release it.
		return s.ReconcileNewAPI(finalize, transfer.UserID, transfer.Request.Key)
	}
	return s.settleNewAPI(finalize, transfer, &receipt)
}

func definitiveNewAPIRejection(f *chirouError) bool {
	if f.Status < 400 || f.Status >= 500 || f.Status == 404 || f.Status == 409 {
		return false
	}
	switch f.Code {
	case "invalid_amount", "quota_rate_changed", "insufficient_balance", "invalid_request", "invalid_client", "confirmation_required", "confirmation_expired", "permission_denied", "app_disabled", "subject_mismatch", "invalid_token", "grant_revoked", "grant_expired", "insufficient_scope", "user_disabled", "app_config_changed", "user_auth_invalidated":
		return true
	}
	return false
}

// Reconciliation is read-only at the issuer, even after a fresh grant. It may
// only finalize the original immutable transaction for the original account.
func (s *NewAPIMigrationService) ReconcileNewAPI(ctx context.Context, userID int64, key string) (*NewAPIMigrationExecuteResult, error) {
	transfer, status, err := s.repo.Transfer(ctx, userID, key)
	if err != nil {
		return nil, err
	}
	if status == NewAPIMigrationStatusCompleted {
		return s.settleNewAPI(ctx, transfer, nil)
	}
	if status == NewAPIMigrationStatusNeedsManualReview {
		return nil, ErrNewAPIMigrationNeedsReview
	}
	if status != NewAPIMigrationStatusPending {
		return nil, ErrNewAPIConnectionChanged
	}
	conn, err := s.ResolveNewAPIMigrationConnection(ctx)
	if err != nil || !conn.MigrationEnabled || conn.IssuerURL != transfer.Issuer || conn.AppID != transfer.AppID ||
		conn.ClientID != transfer.ClientID || conn.targetOrigin() != transfer.Origin {
		return nil, ErrNewAPIConnectionChanged
	}
	account, err := s.LinkedNewAPIAccount(ctx, conn, userID)
	if err != nil || account == nil || account.Subject != transfer.Request.Subject || account.GrantCiphertext == "" || s.encryptor == nil {
		return nil, ErrNewAPIAuthorization
	}
	token, err := s.encryptor.Decrypt(account.GrantCiphertext)
	if err != nil || token == "" {
		return nil, ErrNewAPIAuthorization
	}
	var receipt NewAPIReceipt
	path := "balance/migrations/" + url.PathEscape(key) + "?expected_sub=" + url.QueryEscape(account.Subject)
	if err = chirouRequest(ctx, conn, http.MethodGet, path, nil, &receipt, token); err != nil {
		cause := chirouRequestError(err)
		if errors.Is(cause, ErrNewAPIAuthorization) || errors.Is(cause, ErrNewAPIConnection) {
			return nil, cause
		}
		return nil, ErrNewAPIPending
	}
	return s.settleNewAPI(ctx, transfer, &receipt)
}

func (s *NewAPIMigrationService) settleNewAPI(ctx context.Context, transfer *NewAPITransfer, receipt *NewAPIReceipt) (*NewAPIMigrationExecuteResult, error) {
	if receipt != nil && !transfer.Matches(receipt) {
		return nil, ErrNewAPIPending
	}
	record, err := s.repo.CompleteTransfer(ctx, transfer.UserID, transfer.Request.Key, receipt)
	if err != nil {
		if errors.Is(err, ErrNewAPIPending) {
			return nil, ErrNewAPIPending
		}
		logger.L().Error("new-api transfer settlement failed",
			zap.Int64("user_id", transfer.UserID),
			zap.String("transaction_id", transfer.Request.Key),
			zap.Error(err),
		)
		return nil, ErrNewAPISettlementFailed.WithCause(err)
	}
	s.invalidateNewAPIBalance(transfer.UserID)
	record.ClientIP = ""
	return &NewAPIMigrationExecuteResult{Record: record, NewBalance: record.Sub2APIBalanceAfter}, nil
}
