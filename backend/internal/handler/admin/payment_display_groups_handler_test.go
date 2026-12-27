//go:build unit

package admin

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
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

func newAdminPaymentDisplayGroupsTestHandler(t *testing.T, dbName string) (*PaymentHandler, *dbent.Client) {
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
		`CREATE TABLE IF NOT EXISTS subscription_plan_groups (
			plan_id INTEGER NOT NULL REFERENCES subscription_plans(id) ON DELETE CASCADE,
			group_id INTEGER NOT NULL REFERENCES groups(id),
			sort_order INT NOT NULL DEFAULT 0,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY (plan_id, group_id)
		)`,
		`CREATE TABLE IF NOT EXISTS subscription_plan_display_groups (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name VARCHAR(64) NOT NULL,
			sort_order INT NOT NULL DEFAULT 0,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_subscription_plan_display_groups_name_lower
			ON subscription_plan_display_groups (LOWER(name))`,
		`CREATE TABLE IF NOT EXISTS subscription_plan_display_group_bindings (
			plan_id INTEGER NOT NULL REFERENCES subscription_plans(id) ON DELETE CASCADE,
			display_group_id INTEGER NOT NULL REFERENCES subscription_plan_display_groups(id) ON DELETE CASCADE,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY (plan_id, display_group_id)
		)`,
	}
	for _, stmt := range ddl {
		_, err = db.Exec(stmt)
		require.NoError(t, err)
	}

	cfgSvc := service.NewPaymentConfigService(client, nil, nil)
	return NewPaymentHandler(nil, cfgSvc), client
}

func TestAdminPaymentHandler_PlanDisplayGroupsRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	h, client := newAdminPaymentDisplayGroupsTestHandler(t, "admin_plan_display_groups")

	g1, err := client.Group.Create().
		SetName("Claude Sub").
		SetPlatform(service.PlatformAnthropic).
		SetSubscriptionType(service.SubscriptionTypeSubscription).
		SetRateMultiplier(1.0).
		SetStatus(service.StatusActive).
		Save(ctx)
	require.NoError(t, err)

	router := gin.New()
	adminGroup := router.Group("/api/v1/admin/payment")
	adminGroup.GET("/plans", h.ListPlans)
	adminGroup.POST("/plans", h.CreatePlan)
	adminGroup.GET("/plan-display-groups", h.ListPlanDisplayGroups)
	adminGroup.POST("/plan-display-groups", h.CreatePlanDisplayGroup)
	adminGroup.PUT("/plan-display-groups/reorder", h.ReorderPlanDisplayGroups)
	adminGroup.PUT("/plan-display-groups/:id", h.UpdatePlanDisplayGroup)
	adminGroup.DELETE("/plan-display-groups/:id", h.DeletePlanDisplayGroup)

	doJSON := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			require.NoError(t, json.NewEncoder(&buf).Encode(body))
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// Create two display groups
	rec := doJSON(http.MethodPost, "/api/v1/admin/payment/plan-display-groups", map[string]any{"name": "Claude"})
	require.Equal(t, http.StatusCreated, rec.Code)
	var dg1Resp struct {
		Data service.PlanDisplayGroup `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &dg1Resp))

	rec = doJSON(http.MethodPost, "/api/v1/admin/payment/plan-display-groups", map[string]any{"name": "Hot"})
	require.Equal(t, http.StatusCreated, rec.Code)
	var dg2Resp struct {
		Data service.PlanDisplayGroup `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &dg2Resp))

	// Create plan bound to both display groups
	rec = doJSON(http.MethodPost, "/api/v1/admin/payment/plans", map[string]any{
		"group_id":          g1.ID,
		"group_ids":         []int64{g1.ID},
		"display_group_ids": []int64{dg1Resp.Data.ID, dg2Resp.Data.ID},
		"name":              "Pro Plan",
		"description":       "Desc",
		"price":             29,
		"validity_days":     30,
		"validity_unit":     "days",
		"for_sale":          true,
	})
	require.Equal(t, http.StatusCreated, rec.Code)

	// Reorder so Hot comes before Claude
	rec = doJSON(http.MethodPut, "/api/v1/admin/payment/plan-display-groups/reorder", map[string]any{
		"ordered_ids": []int64{dg2Resp.Data.ID, dg1Resp.Data.ID},
	})
	require.Equal(t, http.StatusOK, rec.Code)

	// List plans reflects new order
	rec = doJSON(http.MethodGet, "/api/v1/admin/payment/plans", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	var plansResp struct {
		Data []AdminSubscriptionPlanResult `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &plansResp))
	require.Len(t, plansResp.Data, 1)
	require.Equal(t, []int64{dg2Resp.Data.ID, dg1Resp.Data.ID}, plansResp.Data[0].DisplayGroupIDs)
	require.Equal(t, []string{"Hot", "Claude"}, []string{
		plansResp.Data[0].DisplayGroups[0].Name,
		plansResp.Data[0].DisplayGroups[1].Name,
	})

	// Update group name
	rec = doJSON(http.MethodPut, "/api/v1/admin/payment/plan-display-groups/"+strconv.FormatInt(dg2Resp.Data.ID, 10), map[string]any{
		"name": "Featured",
	})
	require.Equal(t, http.StatusOK, rec.Code)

	// Delete group unbinds from plan cleanly
	rec = doJSON(http.MethodDelete, "/api/v1/admin/payment/plan-display-groups/"+strconv.FormatInt(dg2Resp.Data.ID, 10), nil)
	require.Equal(t, http.StatusOK, rec.Code)

	rec = doJSON(http.MethodGet, "/api/v1/admin/payment/plans", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &plansResp))
	require.Len(t, plansResp.Data, 1)
	require.Equal(t, []int64{dg1Resp.Data.ID}, plansResp.Data[0].DisplayGroupIDs)
}
