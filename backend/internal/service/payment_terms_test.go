package service

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/enttest"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

type paymentTermsTestSettingRepo struct {
	vals map[string]string
}

func (r *paymentTermsTestSettingRepo) Get(_ context.Context, key string) (*Setting, error) {
	if v, ok := r.vals[key]; ok {
		return &Setting{Key: key, Value: v}, nil
	}
	return nil, ErrSettingNotFound
}

func (r *paymentTermsTestSettingRepo) GetValue(_ context.Context, key string) (string, error) {
	if v, ok := r.vals[key]; ok {
		return v, nil
	}
	return "", ErrSettingNotFound
}

func (r *paymentTermsTestSettingRepo) Set(_ context.Context, key, value string) error {
	if r.vals == nil {
		r.vals = map[string]string{}
	}
	r.vals[key] = value
	return nil
}

func (r *paymentTermsTestSettingRepo) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if v, ok := r.vals[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

func (r *paymentTermsTestSettingRepo) SetMultiple(_ context.Context, settings map[string]string) error {
	if r.vals == nil {
		r.vals = map[string]string{}
	}
	for k, v := range settings {
		r.vals[k] = v
	}
	return nil
}

func (r *paymentTermsTestSettingRepo) GetAll(_ context.Context) (map[string]string, error) {
	out := make(map[string]string, len(r.vals))
	for k, v := range r.vals {
		out[k] = v
	}
	return out, nil
}

func (r *paymentTermsTestSettingRepo) Delete(_ context.Context, key string) error {
	delete(r.vals, key)
	return nil
}

type paymentTermsTestUserRepo struct {
	UserRepository
	users map[int64]*User
}

func (r *paymentTermsTestUserRepo) GetByID(_ context.Context, id int64) (*User, error) {
	u, ok := r.users[id]
	if !ok {
		return nil, ErrUserNotFound
	}
	cp := *u
	return &cp, nil
}

type paymentTermsTestGroupRepo struct {
	GroupRepository
	groups map[int64]*Group
}

func (r *paymentTermsTestGroupRepo) GetByID(_ context.Context, id int64) (*Group, error) {
	g, ok := r.groups[id]
	if !ok {
		return nil, ErrGroupNotFound
	}
	cp := *g
	return &cp, nil
}

type paymentTermsMemoryRepo struct {
	records  map[int64]PaymentTermsConfirmation
	getCalls int
	getErr   error
	saveErr  error
}

func (r *paymentTermsMemoryRepo) GetConfirmedAt(_ context.Context, userID int64) (*time.Time, error) {
	r.getCalls++
	if r.getErr != nil {
		return nil, r.getErr
	}
	rec, ok := r.records[userID]
	if !ok {
		return nil, nil
	}
	ts := rec.ConfirmedAt.UTC()
	return &ts, nil
}

func (r *paymentTermsMemoryRepo) ConfirmOnce(_ context.Context, record PaymentTermsConfirmation) (time.Time, error) {
	if r.saveErr != nil {
		return time.Time{}, r.saveErr
	}
	if r.records == nil {
		r.records = map[int64]PaymentTermsConfirmation{}
	}
	if existing, ok := r.records[record.UserID]; ok {
		return existing.ConfirmedAt.UTC(), nil
	}
	r.records[record.UserID] = record
	return record.ConfirmedAt.UTC(), nil
}

func newPaymentTermsTestEntClient(t *testing.T, name string) *dbent.Client {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+name+"?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)
	drv := entsql.OpenDB(dialect.SQLite, db)
	client := enttest.NewClient(t, enttest.WithOptions(dbent.Driver(drv)))
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestPaymentConfigService_RechargeTermsRequiredToggle(t *testing.T) {
	ctx := context.Background()
	settingRepo := &paymentTermsTestSettingRepo{vals: map[string]string{}}
	cfgSvc := NewPaymentConfigService(nil, settingRepo, nil)

	// Default is false.
	cfg, err := cfgSvc.GetPaymentConfig(ctx)
	require.NoError(t, err)
	require.False(t, cfg.RechargeTermsRequired)

	// Enable switch.
	on := true
	require.NoError(t, cfgSvc.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{
		RechargeTermsRequired: &on,
	}))
	cfg, err = cfgSvc.GetPaymentConfig(ctx)
	require.NoError(t, err)
	require.True(t, cfg.RechargeTermsRequired)

	// Omitting field preserves existing value.
	require.NoError(t, cfgSvc.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{}))
	cfg, err = cfgSvc.GetPaymentConfig(ctx)
	require.NoError(t, err)
	require.True(t, cfg.RechargeTermsRequired)

	// Disable switch.
	off := false
	require.NoError(t, cfgSvc.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{
		RechargeTermsRequired: &off,
	}))
	cfg, err = cfgSvc.GetPaymentConfig(ctx)
	require.NoError(t, err)
	require.False(t, cfg.RechargeTermsRequired)
}

func TestPaymentService_SetPaymentTermsRepo_TypedNilSafe(t *testing.T) {
	svc := &PaymentService{}
	var typedNil *paymentTermsMemoryRepo
	svc.SetPaymentTermsRepo(typedNil)
	require.Nil(t, svc.paymentTermsRepo)

	_, err := svc.GetPaymentTermsConfirmedAt(context.Background(), 1)
	require.Error(t, err)
}

func TestPaymentService_ConfirmAndGetPaymentTerms(t *testing.T) {
	ctx := context.Background()
	userRepo := &paymentTermsTestUserRepo{
		users: map[int64]*User{
			10: {ID: 10, Email: "active@example.com", Status: StatusActive},
			11: {ID: 11, Email: "disabled@example.com", Status: StatusDisabled},
		},
	}
	termsRepo := &paymentTermsMemoryRepo{}
	svc := &PaymentService{userRepo: userRepo}
	svc.SetPaymentTermsRepo(termsRepo)

	// Unconfirmed returns nil.
	got, err := svc.GetPaymentTermsConfirmedAt(ctx, 10)
	require.NoError(t, err)
	require.Nil(t, got)

	// Active user confirms once; repeat call returns original timestamp.
	first, err := svc.ConfirmPaymentTerms(ctx, 10, "203.0.113.5", "TestBrowser/1.0")
	require.NoError(t, err)
	require.False(t, first.IsZero())
	require.Equal(t, "203.0.113.5", termsRepo.records[10].ClientIP)
	require.Equal(t, "TestBrowser/1.0", termsRepo.records[10].UserAgent)

	second, err := svc.ConfirmPaymentTerms(ctx, 10, "198.51.100.8", "OtherBrowser/2.0")
	require.NoError(t, err)
	require.True(t, second.Equal(first))

	got, err = svc.GetPaymentTermsConfirmedAt(ctx, 10)
	require.NoError(t, err)
	require.NotNil(t, got)
	require.True(t, got.Equal(first))

	// Inactive user rejected with USER_INACTIVE.
	_, err = svc.ConfirmPaymentTerms(ctx, 11, "203.0.113.5", "TestBrowser/1.0")
	require.Error(t, err)
	require.Equal(t, "USER_INACTIVE", infraerrors.Reason(err))
}

func TestPaymentService_CreateOrder_TermsGate(t *testing.T) {
	ctx := context.Background()
	client := newPaymentTermsTestEntClient(t, "payment_terms_gate_test")

	grp, err := client.Group.Create().
		SetName("Sub Group").
		SetPlatform(PlatformAnthropic).
		SetSubscriptionType(SubscriptionTypeStandard).
		SetRateMultiplier(1.0).
		SetStatus(StatusActive).
		Save(ctx)
	require.NoError(t, err)

	plan, err := client.SubscriptionPlan.Create().
		SetGroupID(grp.ID).
		SetName("Monthly Plan").
		SetDescription("desc").
		SetPrice(20).
		SetValidityDays(30).
		SetValidityUnit("day").
		SetForSale(true).
		Save(ctx)
	require.NoError(t, err)

	settingRepo := &paymentTermsTestSettingRepo{
		vals: map[string]string{
			SettingPaymentEnabled:        "true",
			SettingEnabledPaymentTypes:   payment.TypeAlipay,
			SettingRechargeTermsRequired: "true",
		},
	}
	cfgSvc := NewPaymentConfigService(client, settingRepo, nil)
	userRepo := &paymentTermsTestUserRepo{
		users: map[int64]*User{
			1: {ID: 1, Email: "buyer@example.com", Username: "buyer", Status: StatusActive, Balance: 50},
		},
	}
	groupRepo := &paymentTermsTestGroupRepo{
		groups: map[int64]*Group{
			grp.ID: {
				ID:               grp.ID,
				Name:             grp.Name,
				Platform:         grp.Platform,
				SubscriptionType: SubscriptionTypeSubscription,
				Status:           StatusActive,
			},
		},
	}
	termsRepo := &paymentTermsMemoryRepo{}
	lb := payment.ProvideDefaultLoadBalancer(client, nil)
	svc := NewPaymentService(client, payment.NewRegistry(), lb, nil, nil, cfgSvc, userRepo, groupRepo, nil)
	svc.SetPaymentTermsRepo(termsRepo)

	t.Run("rejects unconfirmed balance top-up with 403 RECHARGE_TERMS_NOT_CONFIRMED", func(t *testing.T) {
		_, err := svc.CreateOrder(ctx, CreateOrderRequest{
			UserID:      1,
			Amount:      10,
			PaymentType: payment.TypeAlipay,
			OrderType:   payment.OrderTypeBalance,
		})
		require.Error(t, err)
		require.Equal(t, 403, infraerrors.Code(err))
		require.Equal(t, ReasonRechargeTermsNotConfirmed, infraerrors.Reason(err))
	})

	t.Run("rejects unconfirmed online subscription with 403 RECHARGE_TERMS_NOT_CONFIRMED", func(t *testing.T) {
		_, err := svc.CreateOrder(ctx, CreateOrderRequest{
			UserID:      1,
			Amount:      20,
			PaymentType: payment.TypeAlipay,
			OrderType:   payment.OrderTypeSubscription,
			PlanID:      plan.ID,
		})
		require.Error(t, err)
		require.Equal(t, 403, infraerrors.Code(err))
		require.Equal(t, ReasonRechargeTermsNotConfirmed, infraerrors.Reason(err))
	})

	t.Run("rejects unconfirmed balance-paid subscription with 403 RECHARGE_TERMS_NOT_CONFIRMED", func(t *testing.T) {
		_, err := svc.CreateOrder(ctx, CreateOrderRequest{
			UserID:      1,
			Amount:      20,
			PaymentType: payment.TypeBalance,
			OrderType:   payment.OrderTypeSubscription,
			PlanID:      plan.ID,
		})
		require.Error(t, err)
		require.Equal(t, 403, infraerrors.Code(err))
		require.Equal(t, ReasonRechargeTermsNotConfirmed, infraerrors.Reason(err))
	})

	t.Run("fails closed when terms repo returns DB error", func(t *testing.T) {
		termsRepo.getErr = errors.New("db unavailable")
		defer func() { termsRepo.getErr = nil }()

		_, err := svc.CreateOrder(ctx, CreateOrderRequest{
			UserID:      1,
			Amount:      10,
			PaymentType: payment.TypeAlipay,
			OrderType:   payment.OrderTypeBalance,
		})
		require.Error(t, err)
		require.NotEqual(t, ReasonRechargeTermsNotConfirmed, infraerrors.Reason(err))
		require.Contains(t, err.Error(), "check payment terms confirmation")
	})

	t.Run("fails closed when terms repo is not injected", func(t *testing.T) {
		svcNoRepo := NewPaymentService(client, payment.NewRegistry(), nil, nil, nil, cfgSvc, userRepo, groupRepo, nil)
		_, err := svcNoRepo.CreateOrder(ctx, CreateOrderRequest{
			UserID:      1,
			Amount:      10,
			PaymentType: payment.TypeAlipay,
			OrderType:   payment.OrderTypeBalance,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "payment terms repository is not configured")
	})

	t.Run("disabled switch skips terms repo lookup completely", func(t *testing.T) {
		settingRepo.vals[SettingRechargeTermsRequired] = "false"
		defer func() { settingRepo.vals[SettingRechargeTermsRequired] = "true" }()
		beforeCalls := termsRepo.getCalls

		_, err := svc.CreateOrder(ctx, CreateOrderRequest{
			UserID:      1,
			Amount:      10,
			PaymentType: payment.TypeAlipay,
			OrderType:   payment.OrderTypeBalance,
		})
		// Proceeds past the terms gate (fails later only because no provider instance is seeded).
		require.Equal(t, beforeCalls, termsRepo.getCalls)
		require.NotEqual(t, ReasonRechargeTermsNotConfirmed, infraerrors.Reason(err))
	})

	t.Run("confirmed user passes terms gate", func(t *testing.T) {
		_, err := svc.ConfirmPaymentTerms(ctx, 1, "203.0.113.10", "Browser/1.0")
		require.NoError(t, err)

		_, err = svc.CreateOrder(ctx, CreateOrderRequest{
			UserID:      1,
			Amount:      10,
			PaymentType: payment.TypeAlipay,
			OrderType:   payment.OrderTypeBalance,
		})
		// Passes terms gate and fails only at downstream provider selection (no provider instance configured).
		require.NotEqual(t, ReasonRechargeTermsNotConfirmed, infraerrors.Reason(err))
	})
}
