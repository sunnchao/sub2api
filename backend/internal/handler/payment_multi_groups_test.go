//go:build unit

package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/enttest"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func newPaymentMultiGroupHandlerTestClient(t *testing.T, dbName string) (*dbent.Client, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+dbName+"?mode=memory&cache=shared&_fk=1")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	_, err = db.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)

	drv := entsql.OpenDB(dialect.SQLite, db)
	client := enttest.NewClient(t, enttest.WithOptions(dbent.Driver(drv)))
	t.Cleanup(func() { _ = client.Close() })

	ddl := []string{
		`CREATE TABLE IF NOT EXISTS subscription_templates (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name VARCHAR(100) NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			group_id INTEGER NOT NULL REFERENCES groups(id),
			daily_limit_usd REAL,
			weekly_limit_usd REAL,
			monthly_limit_usd REAL,
			hourly_limit_usd REAL,
			hourly_window_hours INT NOT NULL DEFAULT 5,
			default_validity_days INT NOT NULL DEFAULT 30,
			status VARCHAR(20) NOT NULL DEFAULT 'active',
			sort_order INT NOT NULL DEFAULT 0,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			deleted_at DATETIME
		)`,
		`CREATE TABLE IF NOT EXISTS subscription_plan_templates (
			plan_id INTEGER PRIMARY KEY REFERENCES subscription_plans(id) ON DELETE CASCADE,
			template_id INTEGER NOT NULL REFERENCES subscription_templates(id)
		)`,
		`CREATE TABLE IF NOT EXISTS subscription_template_groups (
			template_id INTEGER NOT NULL REFERENCES subscription_templates(id) ON DELETE CASCADE,
			group_id INTEGER NOT NULL REFERENCES groups(id),
			sort_order INT NOT NULL DEFAULT 0,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY (template_id, group_id)
		)`,
		`CREATE TABLE IF NOT EXISTS subscription_plan_groups (
			plan_id INTEGER NOT NULL REFERENCES subscription_plans(id) ON DELETE CASCADE,
			group_id INTEGER NOT NULL REFERENCES groups(id),
			sort_order INT NOT NULL DEFAULT 0,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY (plan_id, group_id)
		)`,
	}
	for _, stmt := range ddl {
		_, err = db.Exec(stmt)
		require.NoError(t, err)
	}
	return client, db
}

func TestPaymentHandler_MultiGroupPlansAndCheckoutInfoSafeLocalized(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	client, db := newPaymentMultiGroupHandlerTestClient(t, "payment_multi_group_handler")

	g1, err := client.Group.Create().
		SetName("Claude Sub").
		SetPlatform(service.PlatformAnthropic).
		SetSubscriptionType(service.SubscriptionTypeSubscription).
		SetRateMultiplier(1.0).
		SetStatus(service.StatusActive).
		SetI18n(service.GroupI18n{
			"zh": {Name: "Claude 订阅组"},
			"en": {Name: "Claude Subscription"},
		}).
		Save(ctx)
	require.NoError(t, err)

	g2, err := client.Group.Create().
		SetName("OpenAI Std").
		SetPlatform(service.PlatformOpenAI).
		SetSubscriptionType(service.SubscriptionTypeStandard).
		SetRateMultiplier(1.5).
		SetPeakRateEnabled(true).
		SetPeakStart("09:00").
		SetPeakEnd("18:00").
		SetPeakRateMultiplier(2.0).
		SetStatus(service.StatusActive).
		SetModelRouting(map[string][]int64{"gpt-4o": {1, 2}}).
		SetI18n(service.GroupI18n{
			"zh": {Name: "OpenAI 标准组"},
			"en": {Name: "OpenAI Standard"},
		}).
		Save(ctx)
	require.NoError(t, err)

	plan, err := client.SubscriptionPlan.Create().
		SetGroupID(g1.ID).
		SetName("Combo Plan").
		SetDescription("Multi-group combo").
		SetPrice(49).
		SetCurrency("USD").
		SetValidityDays(30).
		SetValidityUnit("days").
		SetFeatures("Feature A\nFeature B").
		SetForSale(true).
		SetSortOrder(1).
		Save(ctx)
	require.NoError(t, err)

	_, err = db.Exec(`INSERT INTO subscription_plan_groups (plan_id, group_id, sort_order) VALUES (?, ?, 0), (?, ?, 1)`, plan.ID, g1.ID, plan.ID, g2.ID)
	require.NoError(t, err)

	settingRepo := &paymentTermsHandlerSettingRepo{vals: map[string]string{}}
	cfgSvc := service.NewPaymentConfigService(client, settingRepo, nil)
	h := NewPaymentHandler(nil, cfgSvc)

	forbiddenKeys := []string{
		"model_routing",
		"model_pricing",
		"profit_control_enabled",
		"profit_min_margin",
		"profit_safety_buffer",
		"fallback_group_id",
		"account_count",
		"active_account_count",
		"force_openai_fast",
		"i18n",
	}

	assertSafePlanJSON := func(t *testing.T, planMap map[string]any) {
		t.Helper()
		require.Equal(t, float64(g1.ID), planMap["group_id"])
		require.Equal(t, []any{float64(g1.ID), float64(g2.ID)}, planMap["group_ids"])
		require.Equal(t, "Claude 订阅组", planMap["group_name"])
		require.Equal(t, "subscription", planMap["group_subscription_type"])
		require.Equal(t, "active", planMap["group_status"])

		groups, ok := planMap["groups"].([]any)
		require.True(t, ok)
		require.Len(t, groups, 2)

		first := groups[0].(map[string]any)
		second := groups[1].(map[string]any)
		require.Equal(t, "Claude 订阅组", first["name"])
		require.Equal(t, service.PlatformAnthropic, first["platform"])
		require.Equal(t, "OpenAI 标准组", second["name"])
		require.Equal(t, service.PlatformOpenAI, second["platform"])
		require.Equal(t, float64(1.5), second["rate_multiplier"])
		require.Equal(t, true, second["peak_rate_enabled"])
		require.Equal(t, float64(2.0), second["peak_rate_multiplier"])

		for _, key := range forbiddenKeys {
			require.NotContains(t, first, key)
			require.NotContains(t, second, key)
		}
	}

	t.Run("GetPlans", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/payment/plans", nil)
		c.Request.Header.Set("Accept-Language", "zh-CN")
		h.GetPlans(c)
		require.Equal(t, http.StatusOK, rec.Code)

		var resp struct {
			Data []map[string]any `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.Len(t, resp.Data, 1)
		assertSafePlanJSON(t, resp.Data[0])
	})

	t.Run("GetCheckoutInfo", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/payment/checkout-info", nil)
		c.Request.Header.Set("Accept-Language", "zh-CN")
		h.GetCheckoutInfo(c)
		require.Equal(t, http.StatusOK, rec.Code)

		var resp struct {
			Data struct {
				Plans []map[string]any `json:"plans"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.Len(t, resp.Data.Plans, 1)
		assertSafePlanJSON(t, resp.Data.Plans[0])
	})
}
