package handler

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/enttest"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

type paymentTermsHandlerSettingRepo struct {
	vals map[string]string
}

func (r *paymentTermsHandlerSettingRepo) Get(_ context.Context, key string) (*service.Setting, error) {
	if v, ok := r.vals[key]; ok {
		return &service.Setting{Key: key, Value: v}, nil
	}
	return nil, service.ErrSettingNotFound
}

func (r *paymentTermsHandlerSettingRepo) GetValue(_ context.Context, key string) (string, error) {
	if v, ok := r.vals[key]; ok {
		return v, nil
	}
	return "", service.ErrSettingNotFound
}

func (r *paymentTermsHandlerSettingRepo) Set(_ context.Context, key, value string) error {
	r.vals[key] = value
	return nil
}

func (r *paymentTermsHandlerSettingRepo) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if v, ok := r.vals[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

func (r *paymentTermsHandlerSettingRepo) SetMultiple(_ context.Context, settings map[string]string) error {
	for k, v := range settings {
		r.vals[k] = v
	}
	return nil
}

func (r *paymentTermsHandlerSettingRepo) GetAll(_ context.Context) (map[string]string, error) {
	out := make(map[string]string, len(r.vals))
	for k, v := range r.vals {
		out[k] = v
	}
	return out, nil
}

func (r *paymentTermsHandlerSettingRepo) Delete(_ context.Context, key string) error {
	delete(r.vals, key)
	return nil
}

type paymentTermsHandlerUserRepo struct {
	service.UserRepository
	users map[int64]*service.User
}

func (r *paymentTermsHandlerUserRepo) GetByID(_ context.Context, id int64) (*service.User, error) {
	u, ok := r.users[id]
	if !ok {
		return nil, service.ErrUserNotFound
	}
	cp := *u
	return &cp, nil
}

type paymentTermsHandlerRepoStub struct {
	records map[int64]service.PaymentTermsConfirmation
}

func (r *paymentTermsHandlerRepoStub) GetConfirmedAt(_ context.Context, userID int64) (*time.Time, error) {
	rec, ok := r.records[userID]
	if !ok {
		return nil, nil
	}
	ts := rec.ConfirmedAt.UTC()
	return &ts, nil
}

func (r *paymentTermsHandlerRepoStub) ConfirmOnce(_ context.Context, record service.PaymentTermsConfirmation) (time.Time, error) {
	if r.records == nil {
		r.records = map[int64]service.PaymentTermsConfirmation{}
	}
	if existing, ok := r.records[record.UserID]; ok {
		return existing.ConfirmedAt.UTC(), nil
	}
	r.records[record.UserID] = record
	return record.ConfirmedAt.UTC(), nil
}

func setupPaymentTermsHandlerFixture(t *testing.T, termsRequired bool) (*PaymentHandler, *paymentTermsHandlerSettingRepo, *sql.DB, int64) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	db, err := sql.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)

	drv := entsql.OpenDB(dialect.SQLite, db)
	client := enttest.NewClient(t, enttest.WithOptions(dbent.Driver(drv)))
	t.Cleanup(func() { _ = client.Close() })

	u, err := client.User.Create().
		SetEmail("terms-user@example.com").
		SetPasswordHash("hash").
		SetUsername("terms-user").
		Save(context.Background())
	require.NoError(t, err)

	reqVal := "false"
	if termsRequired {
		reqVal = "true"
	}
	settingRepo := &paymentTermsHandlerSettingRepo{
		vals: map[string]string{
			service.SettingPaymentEnabled:        "true",
			service.SettingEnabledPaymentTypes:   payment.TypeAlipay,
			service.SettingRechargeTermsRequired: reqVal,
		},
	}
	cfgSvc := service.NewPaymentConfigService(client, settingRepo, nil)
	userRepo := &paymentTermsHandlerUserRepo{
		users: map[int64]*service.User{
			u.ID: {ID: u.ID, Email: u.Email, Username: u.Username, Status: service.StatusActive},
		},
	}
	paySvc := service.NewPaymentService(client, payment.NewRegistry(), nil, nil, nil, cfgSvc, userRepo, nil, nil)
	paySvc.SetPaymentTermsRepo(&paymentTermsHandlerRepoStub{})

	return NewPaymentHandler(paySvc, cfgSvc), settingRepo, db, u.ID
}

func TestPaymentHandler_TermsLifecycleAndOrderGate(t *testing.T) {
	h, settingRepo, _, userID := setupPaymentTermsHandlerFixture(t, false)

	// 1. Switch OFF: checkout-info returns recharge_terms_required=false and omits confirmed_at.
	{
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/payment/checkout-info", nil)
		c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: userID})
		h.GetCheckoutInfo(c)

		require.Equal(t, http.StatusOK, rec.Code)
		var resp struct {
			Code int `json:"code"`
			Data struct {
				RechargeTermsRequired    bool   `json:"recharge_terms_required"`
				RechargeTermsConfirmedAt string `json:"recharge_terms_confirmed_at"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.False(t, resp.Data.RechargeTermsRequired)
		require.Empty(t, resp.Data.RechargeTermsConfirmedAt)
	}

	// 2. Enable switch: checkout-info reports required=true, unconfirmed.
	settingRepo.vals[service.SettingRechargeTermsRequired] = "true"
	{
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/payment/checkout-info", nil)
		c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: userID})
		h.GetCheckoutInfo(c)

		require.Equal(t, http.StatusOK, rec.Code)
		var resp struct {
			Data struct {
				RechargeTermsRequired    bool   `json:"recharge_terms_required"`
				RechargeTermsConfirmedAt string `json:"recharge_terms_confirmed_at"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.True(t, resp.Data.RechargeTermsRequired)
		require.Empty(t, resp.Data.RechargeTermsConfirmedAt)
	}

	// 3. CreateOrder while unconfirmed returns 403 RECHARGE_TERMS_NOT_CONFIRMED.
	{
		body, _ := json.Marshal(map[string]any{
			"amount":       10,
			"payment_type": payment.TypeAlipay,
			"order_type":   payment.OrderTypeBalance,
		})
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/payment/orders", bytes.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: userID})
		h.CreateOrder(c)

		require.Equal(t, http.StatusForbidden, rec.Code)
		require.Contains(t, rec.Body.String(), service.ReasonRechargeTermsNotConfirmed)
	}

	// 4. ConfirmPaymentTerms without auth returns 401.
	{
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/payment/terms/confirm", nil)
		h.ConfirmPaymentTerms(c)
		require.Equal(t, http.StatusUnauthorized, rec.Code)
	}

	// 5. ConfirmPaymentTerms with auth persists and returns RFC3339 timestamp; second call is idempotent.
	var firstConfirmedAt string
	for i := 0; i < 2; i++ {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/payment/terms/confirm", nil)
		c.Request.Header.Set("User-Agent", "Mozilla/5.0 Sub2APITest")
		c.Request.RemoteAddr = "203.0.113.42:54321"
		c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: userID})
		h.ConfirmPaymentTerms(c)

		require.Equal(t, http.StatusOK, rec.Code)
		var resp struct {
			Data struct {
				Confirmed   bool   `json:"confirmed"`
				ConfirmedAt string `json:"confirmed_at"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.True(t, resp.Data.Confirmed)
		_, parseErr := time.Parse(time.RFC3339, resp.Data.ConfirmedAt)
		require.NoError(t, parseErr)
		if i == 0 {
			firstConfirmedAt = resp.Data.ConfirmedAt
		} else {
			require.Equal(t, firstConfirmedAt, resp.Data.ConfirmedAt)
		}
	}

	// 6. checkout-info now returns confirmed_at matching the persisted value.
	{
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/payment/checkout-info", nil)
		c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: userID})
		h.GetCheckoutInfo(c)

		require.Equal(t, http.StatusOK, rec.Code)
		var resp struct {
			Data struct {
				RechargeTermsRequired    bool   `json:"recharge_terms_required"`
				RechargeTermsConfirmedAt string `json:"recharge_terms_confirmed_at"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.True(t, resp.Data.RechargeTermsRequired)
		require.Equal(t, firstConfirmedAt, resp.Data.RechargeTermsConfirmedAt)
	}
}
