//go:build unit

package service

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/enttest"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func newPlanDisplayGroupTestClient(t *testing.T, dbName string, withDisplayGroupTables bool) (*dbent.Client, *sql.DB) {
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
	if withDisplayGroupTables {
		ddl = append(ddl,
			`CREATE TABLE IF NOT EXISTS subscription_plan_display_groups (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				name VARCHAR(64) NOT NULL,
				sort_order INT NOT NULL DEFAULT 0,
				created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
				updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
			)`,
			`CREATE UNIQUE INDEX IF NOT EXISTS idx_subscription_plan_display_groups_name_lower
				ON subscription_plan_display_groups (LOWER(name))`,
			`CREATE INDEX IF NOT EXISTS idx_subscription_plan_display_groups_sort
				ON subscription_plan_display_groups (sort_order ASC, id ASC)`,
			`CREATE TABLE IF NOT EXISTS subscription_plan_display_group_bindings (
				plan_id INTEGER NOT NULL REFERENCES subscription_plans(id) ON DELETE CASCADE,
				display_group_id INTEGER NOT NULL REFERENCES subscription_plan_display_groups(id) ON DELETE CASCADE,
				created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
				PRIMARY KEY (plan_id, display_group_id)
			)`,
		)
	}
	for _, stmt := range ddl {
		_, err = db.Exec(stmt)
		require.NoError(t, err)
	}
	return client, db
}

func TestSubscriptionPlanDisplayGroups_CRUDValidationAndReorder(t *testing.T) {
	ctx := context.Background()
	client, _ := newPlanDisplayGroupTestClient(t, "plan_display_groups_crud", true)
	svc := NewPaymentConfigService(client, nil, nil)

	// Empty / whitespace / overly long names fail.
	_, err := svc.CreatePlanDisplayGroup(ctx, CreatePlanDisplayGroupRequest{Name: "   "})
	require.Error(t, err)
	require.Contains(t, err.Error(), "required")

	_, err = svc.CreatePlanDisplayGroup(ctx, CreatePlanDisplayGroupRequest{Name: strings.Repeat("a", 65)})
	require.Error(t, err)
	require.Contains(t, err.Error(), "64")

	// Create trims whitespace and auto-increments sort_order.
	g1, err := svc.CreatePlanDisplayGroup(ctx, CreatePlanDisplayGroupRequest{Name: "  Claude Plans  "})
	require.NoError(t, err)
	require.Equal(t, "Claude Plans", g1.Name)
	require.Equal(t, 0, g1.SortOrder)

	g2, err := svc.CreatePlanDisplayGroup(ctx, CreatePlanDisplayGroupRequest{Name: "Hot"})
	require.NoError(t, err)
	require.Equal(t, 1, g2.SortOrder)

	g3, err := svc.CreatePlanDisplayGroup(ctx, CreatePlanDisplayGroupRequest{Name: "Codex"})
	require.NoError(t, err)
	require.Equal(t, 2, g3.SortOrder)

	// Duplicate name (case-insensitive) fails when GetOrCreate is false.
	_, err = svc.CreatePlanDisplayGroup(ctx, CreatePlanDisplayGroupRequest{Name: "claude plans"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "already exists")

	// GetOrCreate returns the existing row idempotently.
	gotExisting, err := svc.CreatePlanDisplayGroup(ctx, CreatePlanDisplayGroupRequest{Name: "CLAUDE PLANS", GetOrCreate: true})
	require.NoError(t, err)
	require.Equal(t, g1.ID, gotExisting.ID)

	// Rename duplicate fails; valid rename succeeds.
	dupName := "HOT"
	_, err = svc.UpdatePlanDisplayGroup(ctx, g1.ID, UpdatePlanDisplayGroupRequest{Name: &dupName})
	require.Error(t, err)

	renamed := "Anthropic Claude"
	updated, err := svc.UpdatePlanDisplayGroup(ctx, g1.ID, UpdatePlanDisplayGroupRequest{Name: &renamed})
	require.NoError(t, err)
	require.Equal(t, "Anthropic Claude", updated.Name)

	// Reorder places Codex first, Hot second, Anthropic Claude third.
	reordered, err := svc.ReorderPlanDisplayGroups(ctx, []int64{g3.ID, g2.ID, g1.ID})
	require.NoError(t, err)
	require.Len(t, reordered, 3)
	require.Equal(t, []int64{g3.ID, g2.ID, g1.ID}, []int64{reordered[0].ID, reordered[1].ID, reordered[2].ID})
	require.Equal(t, []int{0, 1, 2}, []int{reordered[0].SortOrder, reordered[1].SortOrder, reordered[2].SortOrder})

	// Delete unknown ID fails.
	err = svc.DeletePlanDisplayGroup(ctx, 99999)
	require.Error(t, err)
}

func TestSubscriptionPlanDisplayGroups_MultiSelectBindingsPatchAndTemplate(t *testing.T) {
	ctx := context.Background()
	client, _ := newPlanDisplayGroupTestClient(t, "plan_display_groups_bindings", true)
	svc := NewPaymentConfigService(client, nil, nil)

	billingGroup, err := client.Group.Create().
		SetName("Claude Sub").
		SetPlatform(PlatformAnthropic).
		SetSubscriptionType(SubscriptionTypeSubscription).
		SetRateMultiplier(1.0).
		SetStatus(StatusActive).
		Save(ctx)
	require.NoError(t, err)

	tplStore := newEntSubscriptionTemplateStore(client)
	tpl := &SubscriptionTemplate{
		Name:                "Bundle Template",
		GroupID:             billingGroup.ID,
		GroupIDs:            []int64{billingGroup.ID},
		DefaultValidityDays: 30,
		Status:              SubscriptionTemplateStatusActive,
	}
	require.NoError(t, tplStore.Create(ctx, tpl))

	sortFirst := 0
	sortSecond := 1
	dgHot, err := svc.CreatePlanDisplayGroup(ctx, CreatePlanDisplayGroupRequest{Name: "Hot", SortOrder: &sortFirst})
	require.NoError(t, err)
	dgClaude, err := svc.CreatePlanDisplayGroup(ctx, CreatePlanDisplayGroupRequest{Name: "Claude", SortOrder: &sortSecond})
	require.NoError(t, err)

	// Direct-bound plan binds multiple display groups (including quick-created name).
	directPlan, err := svc.CreatePlan(ctx, CreatePlanRequest{
		GroupID:           billingGroup.ID,
		GroupIDs:          []int64{billingGroup.ID},
		DisplayGroupIDs:   []int64{dgClaude.ID, dgHot.ID, dgHot.ID},
		DisplayGroupNames: []string{"  Monthly  ", "hot"},
		Name:              "Direct Combo",
		Description:       "Direct plan",
		Price:             29,
		ValidityDays:      30,
		ValidityUnit:      "days",
		ForSale:           true,
	})
	require.NoError(t, err)

	// Template-bound plan also supports multi-select display groups independently of template billing groups.
	tplPlan, err := svc.CreatePlan(ctx, CreatePlanRequest{
		TemplateID:      &tpl.ID,
		DisplayGroupIDs: []int64{dgHot.ID, dgClaude.ID},
		Name:            "Template Plan",
		Description:     "Template plan",
		Price:           49,
		ValidityDays:    30,
		ValidityUnit:    "days",
		ForSale:         true,
	})
	require.NoError(t, err)

	// Groups map returns ordered display groups (sort_order ASC, id ASC).
	dgMap := svc.GetPlanDisplayGroupsMap(ctx, []*dbent.SubscriptionPlan{directPlan, tplPlan})
	require.Len(t, dgMap[directPlan.ID], 3)
	require.Equal(t, []string{"Hot", "Claude", "Monthly"}, []string{
		dgMap[directPlan.ID][0].Name,
		dgMap[directPlan.ID][1].Name,
		dgMap[directPlan.ID][2].Name,
	})
	require.Equal(t, []int64{dgHot.ID, dgClaude.ID}, ExtractDisplayGroupIDs(dgMap[tplPlan.ID]))

	// List counts match plan bindings.
	listed, err := svc.ListPlanDisplayGroups(ctx)
	require.NoError(t, err)
	require.Len(t, listed, 3)
	require.Equal(t, 2, listed[0].PlanCount) // Hot
	require.Equal(t, 2, listed[1].PlanCount) // Claude
	require.Equal(t, 1, listed[2].PlanCount) // Monthly

	// Patch update WITHOUT DisplayGroupIDs preserves existing bindings.
	newForSale := false
	_, err = svc.UpdatePlan(ctx, directPlan.ID, UpdatePlanRequest{ForSale: &newForSale})
	require.NoError(t, err)
	dgMap = svc.GetPlanDisplayGroupsMap(ctx, []*dbent.SubscriptionPlan{directPlan})
	require.Len(t, dgMap[directPlan.ID], 3)

	// Patch update with nonexistent display group ID fails without corrupting existing bindings.
	badIDs := []int64{99999}
	_, err = svc.UpdatePlan(ctx, directPlan.ID, UpdatePlanRequest{DisplayGroupIDs: &badIDs})
	require.Error(t, err)
	dgMap = svc.GetPlanDisplayGroupsMap(ctx, []*dbent.SubscriptionPlan{directPlan})
	require.Len(t, dgMap[directPlan.ID], 3)

	// Patch update with explicit empty slice clears bindings.
	emptyIDs := []int64{}
	_, err = svc.UpdatePlan(ctx, directPlan.ID, UpdatePlanRequest{DisplayGroupIDs: &emptyIDs})
	require.NoError(t, err)
	dgMap = svc.GetPlanDisplayGroupsMap(ctx, []*dbent.SubscriptionPlan{directPlan})
	require.Empty(t, dgMap[directPlan.ID])

	// Deleting a display group unbinds tplPlan without deleting tplPlan.
	require.NoError(t, svc.DeletePlanDisplayGroup(ctx, dgHot.ID))
	dgMap = svc.GetPlanDisplayGroupsMap(ctx, []*dbent.SubscriptionPlan{tplPlan})
	require.Equal(t, []int64{dgClaude.ID}, ExtractDisplayGroupIDs(dgMap[tplPlan.ID]))
	persistedPlan, err := svc.GetPlan(ctx, tplPlan.ID)
	require.NoError(t, err)
	require.Equal(t, tplPlan.ID, persistedPlan.ID)

	// CollectOrderedPlanDisplayGroups deduplicates and sorts.
	ordered := CollectOrderedPlanDisplayGroups(dgMap, []*dbent.SubscriptionPlan{directPlan, tplPlan})
	require.Len(t, ordered, 1)
	require.Equal(t, dgClaude.ID, ordered[0].ID)
}

func TestSubscriptionPlanDisplayGroups_MissingTablesGracefulDegrade(t *testing.T) {
	ctx := context.Background()
	client, _ := newPlanDisplayGroupTestClient(t, "plan_display_groups_missing", false)
	svc := NewPaymentConfigService(client, nil, nil)

	list, err := svc.ListPlanDisplayGroups(ctx)
	require.NoError(t, err)
	require.Empty(t, list)

	dgMap := svc.GetPlanDisplayGroupsMap(ctx, []*dbent.SubscriptionPlan{{ID: 1}})
	require.Empty(t, dgMap)
}
