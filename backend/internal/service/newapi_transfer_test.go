package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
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
func (r *chirouTestStore) Transfer(_ context.Context, uid int64, key string) (*NewAPITransfer, string, error) {
	if r.transfer == nil || r.transfer.UserID != uid || r.transfer.Request.Key != key {
		return nil, "", ErrNewAPIPending
	}
	if r.complete {
		return r.transfer, NewAPIMigrationStatusCompleted, nil
	}
	return r.transfer, NewAPIMigrationStatusPending, nil
}
func (r *chirouTestStore) CompleteTransfer(_ context.Context, _ int64, _ string, receipt *NewAPIReceipt) (*NewAPIMigrationRecord, error) {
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
	committed.Store(true)
	_, err = svc.ReconcileNewAPI(ctx, 10, debit.Key)
	require.ErrorIs(t, err, ErrNewAPIAuthorization)
	require.False(t, store.complete)
	store.account.GrantCiphertext = "enc:renewed"
	for attempt := 0; attempt < 2; attempt++ {
		result, err := svc.ReconcileNewAPI(ctx, 10, debit.Key)
		require.NoError(t, err)
		require.Equal(t, int64(12), result.Record.ID)
	}
	require.Equal(t, int32(1), posts.Load())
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
