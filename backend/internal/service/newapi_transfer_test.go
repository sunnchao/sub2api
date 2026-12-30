package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewAPIAmounts(t *testing.T) {
	for _, test := range []struct {
		quota                   int64
		unit, rate, usd, credit string
	}{
		{5000000, "500000", "1", "10.000000", "10.000000"},
		{2, "3", "1.5", "0.666666", "1.000000"},
		{7, "3.5", "1.125", "2.000000", "2.250000"},
		{1, "1000000", "1", "0.000001", "0.000001"},
		{3, "2000000", "1", "0.000001", "0.000002"},
		{newAPIMaxQuota, "500000", "1", "18014398509.481982", "18014398509.481982"},
		{1, "500000", "0.1", "", ""}, {1, "1000001", "2", "", ""},
		{newAPIMaxQuota + 1, "500000", "1", "", ""}, {0, "1", "1", "", ""}, {-1, "1", "1", "", ""},
		{1, "0", "1", "", ""}, {1, "2", "0", "", ""}, {1, "1e12", "1", "", ""},
	} {
		usd, credit, err := newAPIAmounts(test.quota, test.unit, test.rate)
		if test.usd == "" {
			require.ErrorIs(t, err, ErrNewAPIAmount)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, test.usd, usd)
		require.Equal(t, test.credit, credit)
	}
}

func (r *chirouTestStore) BeginTransfer(_ context.Context, t *NewAPITransfer, _ string) error {
	if r.transfer != nil {
		return ErrNewAPIPending
	}
	r.transfer = t
	return nil
}
func (r *chirouTestStore) PendingTransfer(context.Context, int64, string, string, string) (string, error) {
	if r.transfer == nil || r.complete {
		return "", nil
	}
	return r.transfer.Request.Key, nil
}
func (r *chirouTestStore) Transfer(_ context.Context, uid int64, key string) (*NewAPITransfer, string, error) {
	if r.transfer == nil || r.transfer.UserID != uid || r.transfer.Request.Key != key {
		return nil, "", ErrNewAPIPending
	}
	if r.complete {
		return r.transfer, NewAPIMigrationStatusCompleted, nil
	}
	return r.transfer, NewAPIMigrationStatusPending, nil
}
func (r *chirouTestStore) FailTransfer(context.Context, string, string) error {
	r.failCalls++
	return nil
}
func (r *chirouTestStore) CompleteTransfer(_ context.Context, _ int64, _ string, receipt *NewAPIReceipt) (*NewAPIMigrationRecord, error) {
	if r.completeErr != nil {
		return nil, r.completeErr
	}
	if !r.complete && !r.transfer.Matches(receipt) {
		return nil, ErrNewAPIPending
	}
	r.complete = true
	return &NewAPIMigrationRecord{ID: 12, Status: NewAPIMigrationStatusCompleted}, nil
}

func TestNewAPITransferAmbiguousPostReauthorizedReadOnlyRecovery(t *testing.T) {
	svc, store := testChirou(t)
	ctx := t.Context()
	const origin = "http://localhost:4000"
	var posts atomic.Int32
	var committed atomic.Bool
	var debit NewAPIDebit
	mux := http.NewServeMux()
	issuer := httptest.NewServer(mux)
	defer issuer.Close()
	conn := storedNewAPIConnection{EncryptedSecret: "enc:client"}
	conn.IssuerURL, conn.RedirectURL, conn.ClientID = issuer.URL, origin+config.NewAPICallbackPath, "app"
	conn.Version, conn.MigrationEnabled, conn.AppID = "version", true, 7
	raw, err := json.Marshal(conn)
	require.NoError(t, err)
	store.settings.data[SettingKeyNewAPIConnection] = string(raw)
	store.account.GrantCiphertext = "enc:first"
	mux.HandleFunc(chirouAPIPath+"balance", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "42", r.URL.Query().Get("expected_sub"))
		if r.Header.Get("Authorization") == "Bearer renewed" {
			_ = json.NewEncoder(w).Encode(NewAPIBalance{Category: "balance", Issuer: issuer.URL, Subject: "42", Unit: "3", Scopes: []string{"balance:read"}})
			return
		}
		assert.Equal(t, "Bearer first", r.Header.Get("Authorization"))
		assert.Equal(t, "client", r.Header.Get("X-Chirou-Client-Secret"))
		_ = json.NewEncoder(w).Encode(NewAPIBalance{Category: "balance", Issuer: issuer.URL, Subject: "42", Available: 2, Minimum: 1, Maximum: 2, CanMigrate: true, Unit: "3", Scopes: []string{"balance:read", "balance:migrate"}})
	})
	mux.HandleFunc(chirouAPIPath+"balance/migrate", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&debit))
		assert.True(t, debit.Confirmed)
		assert.NotZero(t, debit.ConfirmedAt)
		assert.Equal(t, "0.666666", debit.USD)
		assert.Equal(t, "10", debit.Target)
		posts.Add(1)
		// A timeout may surface as an error from a proxy before the issuer commits.
		w.WriteHeader(http.StatusGatewayTimeout)
	})
	mux.HandleFunc(chirouAPIPath+"balance/migrations/", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, chirouAPIPath+"balance/migrations/"+debit.Key, r.URL.Path)
		if !committed.Load() {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"migration_not_found"}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer renewed" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"grant_revoked"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(NewAPIReceipt{AppID: 7, MigrationID: "migration", Key: debit.Key, Status: "succeeded", Issuer: issuer.URL, Subject: "42", Target: "10", Origin: origin, Quota: 2, USD: "0.666666", Unit: "3", Before: 2, After: 0})
	})
	quote, err := svc.QuoteNewAPI(ctx, 10, 2)
	require.NoError(t, err)
	require.Zero(t, posts.Load())
	store.settings.data[SettingKeyNewAPIMigrationConfig] = `{"exchange_rate":1.5}`
	_, err = svc.ConfirmNewAPI(ctx, *quote, "")
	require.ErrorIs(t, err, ErrNewAPIConnectionChanged)
	require.Zero(t, posts.Load())
	quote, err = svc.QuoteNewAPI(ctx, 10, 2)
	require.NoError(t, err)
	require.Equal(t, "1.000000", quote.Credit)
	_, err = svc.ConfirmNewAPI(ctx, *quote, "")
	require.ErrorIs(t, err, ErrNewAPIPending)
	require.Equal(t, debit, store.transfer.Request)
	require.False(t, store.complete)
	_, err = svc.QuoteNewAPI(ctx, 10, 2)
	require.ErrorIs(t, err, ErrNewAPIPending)
	committed.Store(true)
	_, err = svc.ReconcileNewAPI(ctx, 10, debit.Key)
	require.ErrorIs(t, err, ErrNewAPIAuthorization)
	require.False(t, store.complete)
	store.account.GrantCiphertext = "enc:renewed"
	info, err := svc.UserMigrationInfo(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, debit.Key, info.Pending)
	require.Equal(t, "ready", info.State)
	require.Zero(t, info.Balance.Available)
	for attempt := 0; attempt < 2; attempt++ {
		result, err := svc.ReconcileNewAPI(ctx, 10, debit.Key)
		require.NoError(t, err)
		require.Equal(t, int64(12), result.Record.ID)
	}
	_, err = svc.QuoteNewAPI(ctx, 10, 2)
	require.ErrorIs(t, err, ErrNewAPIAuthorization)
	require.Equal(t, int32(1), posts.Load())
}

func TestNewAPITransferLookupFailuresKeepOriginalReservation(t *testing.T) {
	for _, tc := range []struct {
		code, state string
		status      int
		want        error
	}{
		{"grant_revoked", "authorize", 401, ErrNewAPIAuthorization},
		{"grant_expired", "authorize", 401, ErrNewAPIAuthorization},
		{"insufficient_scope", "authorize", 403, ErrNewAPIAuthorization},
		{"app_config_changed", "authorize", 403, ErrNewAPIAuthorization},
		{"invalid_client", "review", 401, ErrNewAPIConnection},
		{"rate_limit_exceeded", "unavailable", 429, ErrNewAPIPending},
		{"migration_not_found", "unavailable", 404, ErrNewAPIPending},
	} {
		t.Run(tc.code, func(t *testing.T) {
			svc, store := testChirou(t)
			issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, http.MethodGet, r.Method)
				assert.Equal(t, "42", r.URL.Query().Get("expected_sub"))
				assert.Contains(t, []string{chirouAPIPath + "balance", chirouAPIPath + "balance/migrations/original"}, r.URL.Path)
				w.WriteHeader(tc.status)
				_ = json.NewEncoder(w).Encode(chirouError{Code: tc.code})
			}))
			defer issuer.Close()
			const origin = "http://localhost:4000"
			conn := storedNewAPIConnection{EncryptedSecret: "enc:client"}
			conn.IssuerURL, conn.RedirectURL, conn.ClientID = issuer.URL, origin+config.NewAPICallbackPath, "app"
			conn.Version, conn.MigrationEnabled, conn.AppID = "new-version", true, 7
			raw, err := json.Marshal(conn)
			require.NoError(t, err)
			store.settings.data[SettingKeyNewAPIConnection] = string(raw)
			store.account.GrantCiphertext = "enc:renewed"
			store.transfer = &NewAPITransfer{
				UserID: 10, AppID: 7, ClientID: "app", Issuer: issuer.URL, Origin: origin, Version: "old-version",
				Request: NewAPIDebit{Key: "original", Subject: "42", Target: "10", Quota: 2, Unit: "3", USD: "0.666666", Confirmed: true},
			}
			info, err := svc.UserMigrationInfo(t.Context(), 10)
			require.NoError(t, err)
			require.Equal(t, tc.state, info.State)
			require.Equal(t, "original", info.Pending)
			_, err = svc.ReconcileNewAPI(t.Context(), 10, info.Pending)
			require.ErrorIs(t, err, tc.want)
			require.False(t, store.complete)
		})
	}
}

func TestNewAPIValidateReceipt(t *testing.T) {
	transfer := NewAPITransfer{AppID: 1, Issuer: "source", Origin: "dest", Request: NewAPIDebit{Key: "key", Subject: "4", Target: "10", Quota: 7, Unit: "2", USD: "3.500000"}}
	original := NewAPIReceipt{AppID: 1, Issuer: "source", Origin: "dest", Key: "key", Subject: "4", Target: "10", Quota: 7, Unit: "2", USD: "3.500000", Status: "succeeded", MigrationID: "id", Before: 7, After: 0}
	require.True(t, transfer.Matches(&original))
	for _, change := range []func(*NewAPIReceipt){
		func(r *NewAPIReceipt) { r.AppID++ }, func(r *NewAPIReceipt) { r.Issuer = "another" }, func(r *NewAPIReceipt) { r.Subject = "2" },
		func(r *NewAPIReceipt) { r.Origin = "another" }, func(r *NewAPIReceipt) { r.Target = "9" }, func(r *NewAPIReceipt) { r.Key = "other" },
		func(r *NewAPIReceipt) { r.Quota++ }, func(r *NewAPIReceipt) { r.USD = "3.500001" }, func(r *NewAPIReceipt) { r.Unit = "2.1" },
		func(r *NewAPIReceipt) { r.After++ }, func(r *NewAPIReceipt) { r.Status = "failed" }, func(r *NewAPIReceipt) { r.MigrationID = "" },
	} {
		receipt := original
		change(&receipt)
		require.False(t, transfer.Matches(&receipt))
	}
	for _, status := range []int{404, 409, 500, 502, 504} {
		require.False(t, definitiveNewAPIRejection(&chirouError{Code: "invalid_amount", Status: status}))
	}
	require.True(t, definitiveNewAPIRejection(&chirouError{Code: "insufficient_balance", Status: 422}))
}

func TestNewAPIReceiptFullDebitRequiresExplicitZero(t *testing.T) {
	transfer := NewAPITransfer{
		UserID: 10, AppID: 1, Issuer: "source", Origin: "dest", ExchangeRate: "1.25", Credit: "3.086418",
		Request: NewAPIDebit{Key: "key", Subject: "4", Target: "10", Quota: 1234567, Unit: "500000", USD: "2.469134", Confirmed: true},
	}
	const fields = `{"app_id":1,"migration_id":"mig_1","idempotency_key":"key","status":"succeeded",
		"iss":"source","sub":"4","target_account_id":"10","target_origin":"dest",
		"amount_quota":1234567,"quota_per_unit_decimal":"500000","amount_usd":"2.469134","balance_before_quota":1234567`
	for _, test := range []struct {
		suffix string
		match  bool
	}{
		{`,"balance_after_quota":0}`, true},
		{`}`, false},
		{`,"balance_after_quota":null}`, false},
		{`,"balance_after_quota":"0"}`, false},
	} {
		var receipt NewAPIReceipt
		err := json.Unmarshal([]byte(fields+test.suffix), &receipt)
		require.Equal(t, test.match, err == nil && transfer.Matches(&receipt), test.suffix)
	}
}

func TestNewAPITransferSettleErrorHandling(t *testing.T) {
	setupFixture := func(t *testing.T) (*NewAPIMigrationService, *chirouTestStore, *httptest.Server, string) {
		t.Helper()
		svc, store := testChirou(t)
		const origin = "http://localhost:4000"
		var activeKey atomic.Value
		activeKey.Store("pending-key")
		mux := http.NewServeMux()
		issuer := httptest.NewServer(mux)
		t.Cleanup(issuer.Close)

		conn := storedNewAPIConnection{EncryptedSecret: "enc:client"}
		conn.IssuerURL, conn.RedirectURL, conn.ClientID = issuer.URL, origin+config.NewAPICallbackPath, "app"
		conn.Version, conn.MigrationEnabled, conn.AppID = "version", true, 7
		raw, err := json.Marshal(conn)
		require.NoError(t, err)
		store.settings.data[SettingKeyNewAPIConnection] = string(raw)
		store.account.GrantCiphertext = "enc:grant"

		makeReceipt := func(key string) NewAPIReceipt {
			return NewAPIReceipt{
				AppID: 7, MigrationID: "mig-settle", Key: key, Status: "succeeded",
				Issuer: issuer.URL, Subject: "42", Target: "10", Origin: origin,
				Quota: 2, USD: "0.666666", Unit: "3", Before: 2, After: 0,
			}
		}
		mux.HandleFunc(chirouAPIPath+"balance", func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(NewAPIBalance{
				Category: "balance", Issuer: issuer.URL, Subject: "42",
				Available: 2, Minimum: 1, Maximum: 2, CanMigrate: true,
				Unit: "3", Scopes: []string{"balance:read", "balance:migrate"},
			})
		})
		mux.HandleFunc(chirouAPIPath+"balance/migrate", func(w http.ResponseWriter, r *http.Request) {
			var debit NewAPIDebit
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&debit))
			activeKey.Store(debit.Key)
			_ = json.NewEncoder(w).Encode(makeReceipt(debit.Key))
		})
		mux.HandleFunc(chirouAPIPath+"balance/migrations/", func(w http.ResponseWriter, r *http.Request) {
			key := r.URL.Path[len(chirouAPIPath+"balance/migrations/"):]
			_ = json.NewEncoder(w).Encode(makeReceipt(key))
		})
		return svc, store, issuer, origin
	}

	t.Run("confirm returns 409 when CompleteTransfer returns ErrNewAPIPending", func(t *testing.T) {
		svc, store, _, _ := setupFixture(t)
		quote, err := svc.QuoteNewAPI(t.Context(), 10, 2)
		require.NoError(t, err)
		store.completeErr = ErrNewAPIPending

		_, err = svc.ConfirmNewAPI(t.Context(), *quote, "")
		require.ErrorIs(t, err, ErrNewAPIPending)
		require.Equal(t, http.StatusConflict, infraerrors.Code(err))
		require.False(t, store.complete)
		require.Zero(t, store.failCalls)
	})

	t.Run("reconcile returns 409 when CompleteTransfer returns ErrNewAPIPending", func(t *testing.T) {
		svc, store, issuer, origin := setupFixture(t)
		store.transfer = &NewAPITransfer{
			UserID: 10, AppID: 7, ClientID: "app", Issuer: issuer.URL, Origin: origin, Version: "version",
			Request: NewAPIDebit{Key: "pending-key", Subject: "42", Target: "10", Quota: 2, Unit: "3", USD: "0.666666", Confirmed: true},
		}
		store.completeErr = ErrNewAPIPending

		_, err := svc.ReconcileNewAPI(t.Context(), 10, "pending-key")
		require.ErrorIs(t, err, ErrNewAPIPending)
		require.Equal(t, http.StatusConflict, infraerrors.Code(err))
		require.False(t, store.complete)
		require.Zero(t, store.failCalls)
	})

	t.Run("confirm returns 500 internal error on db constraint error without failing reservation", func(t *testing.T) {
		svc, store, _, _ := setupFixture(t)
		quote, err := svc.QuoteNewAPI(t.Context(), 10, 2)
		require.NoError(t, err)
		dbErr := errors.New(`pq: null value in column "created_at" of relation "redeem_codes" violates not-null constraint`)
		store.completeErr = dbErr

		_, err = svc.ConfirmNewAPI(t.Context(), *quote, "")
		require.ErrorIs(t, err, ErrNewAPISettlementFailed)
		require.ErrorIs(t, err, dbErr)
		require.NotErrorIs(t, err, ErrNewAPIPending)
		require.True(t, infraerrors.IsInternalServer(err))
		statusCode, body := infraerrors.ToHTTP(err)
		require.Equal(t, http.StatusInternalServerError, statusCode)
		require.Equal(t, "NEWAPI_TRANSFER_SETTLEMENT_FAILED", body.Reason)
		require.NotContains(t, body.Message, "redeem_codes")
		require.NotContains(t, body.Message, "not-null constraint")
		require.False(t, store.complete)
		require.Zero(t, store.failCalls)
		require.NotNil(t, store.transfer)
	})

	t.Run("reconcile returns 500 on db connection error and succeeds on retry", func(t *testing.T) {
		svc, store, issuer, origin := setupFixture(t)
		store.transfer = &NewAPITransfer{
			UserID: 10, AppID: 7, ClientID: "app", Issuer: issuer.URL, Origin: origin, Version: "version",
			Request: NewAPIDebit{Key: "retry-key", Subject: "42", Target: "10", Quota: 2, Unit: "3", USD: "0.666666", Confirmed: true},
		}
		dbErr := errors.New("pq: connection reset by peer")
		store.completeErr = dbErr

		_, err := svc.ReconcileNewAPI(t.Context(), 10, "retry-key")
		require.ErrorIs(t, err, ErrNewAPISettlementFailed)
		require.ErrorIs(t, err, dbErr)
		require.NotErrorIs(t, err, ErrNewAPIPending)
		require.True(t, infraerrors.IsInternalServer(err))
		require.False(t, store.complete)
		require.Zero(t, store.failCalls)

		store.completeErr = nil
		result, err := svc.ReconcileNewAPI(t.Context(), 10, "retry-key")
		require.NoError(t, err)
		require.Equal(t, int64(12), result.Record.ID)
		require.True(t, store.complete)
	})
}
