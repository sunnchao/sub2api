//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPaymentHandler_DisplayGroupsInPlansAndCheckoutInfo(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	client, db := newPaymentMultiGroupHandlerTestClient(t, "payment_display_groups_handler")

	ddl := []string{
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
		_, err := db.Exec(stmt)
		require.NoError(t, err)
	}

	g1, err := client.Group.Create().
		SetName("Claude Sub").
		SetPlatform(service.PlatformAnthropic).
		SetSubscriptionType(service.SubscriptionTypeSubscription).
		SetRateMultiplier(1.0).
		SetStatus(service.StatusActive).
		Save(ctx)
	require.NoError(t, err)

	settingRepo := &paymentTermsHandlerSettingRepo{vals: map[string]string{}}
	cfgSvc := service.NewPaymentConfigService(client, settingRepo, nil)

	sort0 := 0
	sort1 := 1
	sort2 := 2
	dgHot, err := cfgSvc.CreatePlanDisplayGroup(ctx, service.CreatePlanDisplayGroupRequest{Name: "Hot", SortOrder: &sort0})
	require.NoError(t, err)
	dgClaude, err := cfgSvc.CreatePlanDisplayGroup(ctx, service.CreatePlanDisplayGroupRequest{Name: "Claude", SortOrder: &sort1})
	require.NoError(t, err)
	dgHidden, err := cfgSvc.CreatePlanDisplayGroup(ctx, service.CreatePlanDisplayGroupRequest{Name: "HiddenOnly", SortOrder: &sort2})
	require.NoError(t, err)

	_, err = cfgSvc.CreatePlan(ctx, service.CreatePlanRequest{
		GroupID:         g1.ID,
		GroupIDs:        []int64{g1.ID},
		DisplayGroupIDs: []int64{dgClaude.ID, dgHot.ID},
		Name:            "Pro Plan",
		Description:     "Multi tab plan",
		Price:           39,
		ValidityDays:    30,
		ValidityUnit:    "days",
		ForSale:         true,
		SortOrder:       1,
	})
	require.NoError(t, err)

	// Off-sale plan bound to dgHidden must NOT pollute checkout-info plan_display_groups.
	_, err = cfgSvc.CreatePlan(ctx, service.CreatePlanRequest{
		GroupID:         g1.ID,
		GroupIDs:        []int64{g1.ID},
		DisplayGroupIDs: []int64{dgHidden.ID},
		Name:            "Off-sale Plan",
		Description:     "Hidden",
		Price:           99,
		ValidityDays:    30,
		ValidityUnit:    "days",
		ForSale:         false,
		SortOrder:       2,
	})
	require.NoError(t, err)

	// Ungrouped for-sale plan should have empty arrays (not null).
	_, err = cfgSvc.CreatePlan(ctx, service.CreatePlanRequest{
		GroupID:      g1.ID,
		GroupIDs:     []int64{g1.ID},
		Name:         "Ungrouped Plan",
		Description:  "No tab",
		Price:        19,
		ValidityDays: 30,
		ValidityUnit: "days",
		ForSale:      true,
		SortOrder:    3,
	})
	require.NoError(t, err)

	h := NewPaymentHandler(nil, cfgSvc)

	t.Run("GetPlans", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/payment/plans", nil)
		h.GetPlans(c)
		require.Equal(t, http.StatusOK, rec.Code)

		var resp struct {
			Data []struct {
				Name            string                            `json:"name"`
				DisplayGroupIDs []int64                           `json:"display_group_ids"`
				DisplayGroups   []service.PlanDisplayGroupSummary `json:"display_groups"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.Len(t, resp.Data, 2)
		require.Equal(t, "Pro Plan", resp.Data[0].Name)
		require.Equal(t, []int64{dgHot.ID, dgClaude.ID}, resp.Data[0].DisplayGroupIDs)
		require.Len(t, resp.Data[0].DisplayGroups, 2)
		require.Equal(t, "Ungrouped Plan", resp.Data[1].Name)
		require.NotNil(t, resp.Data[1].DisplayGroupIDs)
		require.Empty(t, resp.Data[1].DisplayGroupIDs)
		require.NotNil(t, resp.Data[1].DisplayGroups)
		require.Empty(t, resp.Data[1].DisplayGroups)
	})

	t.Run("GetCheckoutInfo", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/payment/checkout-info", nil)
		h.GetCheckoutInfo(c)
		require.Equal(t, http.StatusOK, rec.Code)

		var resp struct {
			Data struct {
				PlanDisplayGroups []service.PlanDisplayGroupSummary `json:"plan_display_groups"`
				Plans             []struct {
					Name            string  `json:"name"`
					DisplayGroupIDs []int64 `json:"display_group_ids"`
				} `json:"plans"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.Len(t, resp.Data.PlanDisplayGroups, 2)
		require.Equal(t, []string{"Hot", "Claude"}, []string{
			resp.Data.PlanDisplayGroups[0].Name,
			resp.Data.PlanDisplayGroups[1].Name,
		})
		require.Len(t, resp.Data.Plans, 2)
		require.Equal(t, []int64{dgHot.ID, dgClaude.ID}, resp.Data.Plans[0].DisplayGroupIDs)
		require.Empty(t, resp.Data.Plans[1].DisplayGroupIDs)
	})
}
