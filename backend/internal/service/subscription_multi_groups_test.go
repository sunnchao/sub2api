//go:build unit

package service

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/usersubscription"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func newMultiGroupServiceSQLiteClient(t *testing.T, dbName string) (*dbent.Client, *sql.DB) {
	t.Helper()
	client, db := newSubTemplateSQLiteClient(t, dbName)
	ddl := []string{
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
		`CREATE TABLE IF NOT EXISTS user_subscription_groups (
			subscription_id INTEGER NOT NULL REFERENCES user_subscriptions(id) ON DELETE CASCADE,
			group_id INTEGER NOT NULL REFERENCES groups(id),
			sort_order INT NOT NULL DEFAULT 0,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY (subscription_id, group_id)
		)`,
	}
	for _, stmt := range ddl {
		_, err := db.Exec(stmt)
		require.NoError(t, err)
	}
	return client, db
}

type multiGroupSQLiteUserSubRepo struct {
	*sqliteTestUserSubRepo
}

func (r *multiGroupSQLiteUserSubRepo) SetSubscriptionGroups(ctx context.Context, subID int64, rawGroupIDs []int64) error {
	c := entClientFromContext(ctx, r.client)
	if _, err := c.ExecContext(ctx, `DELETE FROM user_subscription_groups WHERE subscription_id = ?`, subID); err != nil {
		return err
	}
	ids := normalizeOrderedGroupIDs(0, rawGroupIDs)
	for i, gid := range ids {
		if _, err := c.ExecContext(ctx,
			`INSERT INTO user_subscription_groups (subscription_id, group_id, sort_order) VALUES (?, ?, ?)`,
			subID, gid, i,
		); err != nil {
			return err
		}
	}
	return nil
}

func (r *multiGroupSQLiteUserSubRepo) GetSubscriptionGroupIDs(ctx context.Context, subIDs []int64) (map[int64][]int64, error) {
	out := make(map[int64][]int64)
	if len(subIDs) == 0 {
		return out, nil
	}
	c := entClientFromContext(ctx, r.client)
	args := make([]any, len(subIDs))
	for i, id := range subIDs {
		args[i] = id
	}
	q := fmt.Sprintf(`SELECT subscription_id, group_id FROM user_subscription_groups WHERE subscription_id IN (%s) ORDER BY subscription_id ASC, sort_order ASC, group_id ASC`,
		extSQLInPlaceholders(c.Driver().Dialect(), 1, len(subIDs)))
	rows, err := c.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var subID, gid int64
		if err := rows.Scan(&subID, &gid); err != nil {
			return nil, err
		}
		out[subID] = append(out[subID], gid)
	}
	return out, rows.Err()
}

func (r *multiGroupSQLiteUserSubRepo) attachGroups(ctx context.Context, c *dbent.Client, sub *UserSubscription) {
	idsMap, err := r.GetSubscriptionGroupIDs(ctx, []int64{sub.ID})
	if err == nil && len(idsMap[sub.ID]) > 0 {
		sub.GroupIDs = idsMap[sub.ID]
	} else if sub.GroupID > 0 {
		sub.GroupIDs = []int64{sub.GroupID}
	}
}

func (r *multiGroupSQLiteUserSubRepo) GetByID(ctx context.Context, id int64) (*UserSubscription, error) {
	sub, err := r.sqliteTestUserSubRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	r.attachGroups(ctx, entClientFromContext(ctx, r.client), sub)
	return sub, nil
}

func (r *multiGroupSQLiteUserSubRepo) GetByIDForUpdate(ctx context.Context, id int64) (*UserSubscription, error) {
	return r.GetByID(ctx, id)
}

func (r *multiGroupSQLiteUserSubRepo) Update(ctx context.Context, sub *UserSubscription) error {
	c := entClientFromContext(ctx, r.client)
	_, err := c.UserSubscription.UpdateOneID(sub.ID).
		SetGroupID(sub.GroupID).
		SetExpiresAt(sub.ExpiresAt).
		SetStatus(sub.Status).
		SetNotes(sub.Notes).
		Save(ctx)
	return err
}

func (r *multiGroupSQLiteUserSubRepo) ListByUserID(ctx context.Context, userID int64) ([]UserSubscription, error) {
	c := entClientFromContext(ctx, r.client)
	rows, err := c.UserSubscription.Query().Where(usersubscription.UserIDEQ(userID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]UserSubscription, 0, len(rows))
	for _, m := range rows {
		s := r.toService(ctx, c, m)
		r.attachGroups(ctx, c, s)
		out = append(out, *s)
	}
	return out, nil
}

func (r *multiGroupSQLiteUserSubRepo) GetByUserIDAndGroupID(ctx context.Context, userID, groupID int64) (*UserSubscription, error) {
	subs, err := r.ListByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	var best *UserSubscription
	for i := range subs {
		found := false
		for _, gid := range subs[i].BoundGroupIDs() {
			if gid == groupID {
				found = true
				break
			}
		}
		if !found {
			continue
		}
		if best == nil || subs[i].ExpiresAt.After(best.ExpiresAt) || (subs[i].ExpiresAt.Equal(best.ExpiresAt) && subs[i].ID > best.ID) {
			cp := subs[i]
			best = &cp
		}
	}
	if best == nil {
		return nil, ErrSubscriptionNotFound
	}
	return best, nil
}

type recordingMultiGroupCache struct {
	BillingCache
	mu               sync.Mutex
	invalidatedPairs []string
	publishedKeys    []string
	invalidatedSubs  []int64
}

func (c *recordingMultiGroupCache) InvalidateSubscriptionCache(_ context.Context, userID, groupID int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.invalidatedPairs = append(c.invalidatedPairs, fmt.Sprintf("%d:%d", userID, groupID))
	return nil
}

func (c *recordingMultiGroupCache) PublishSubscriptionCacheInvalidation(_ context.Context, cacheKey string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.publishedKeys = append(c.publishedKeys, cacheKey)
	return nil
}

func (c *recordingMultiGroupCache) SubscribeSubscriptionCacheInvalidation(context.Context, func(string)) error {
	return nil
}

func (c *recordingMultiGroupCache) GetSubscriptionInstanceCache(context.Context, int64) (*SubscriptionCacheData, error) {
	return nil, nil
}

func (c *recordingMultiGroupCache) SetSubscriptionInstanceCache(context.Context, int64, *SubscriptionCacheData) error {
	return nil
}

func (c *recordingMultiGroupCache) UpdateSubscriptionInstanceUsage(context.Context, int64, float64) error {
	return nil
}

func (c *recordingMultiGroupCache) InvalidateSubscriptionInstanceCache(_ context.Context, subID int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.invalidatedSubs = append(c.invalidatedSubs, subID)
	return nil
}

func (c *recordingMultiGroupCache) snapshot() ([]string, []string, []int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.invalidatedPairs...), append([]string(nil), c.publishedKeys...), append([]int64(nil), c.invalidatedSubs...)
}

func TestSubscriptionMultiGroups_TemplateSnapshotAndListFilters(t *testing.T) {
	ctx := context.Background()
	client, _ := newMultiGroupServiceSQLiteClient(t, "multi_grp_tpl_snapshot")

	u, err := client.User.Create().
		SetEmail("snap@example.com").SetUsername("snap").SetPasswordHash("hash").
		SetRole(RoleUser).SetStatus(StatusActive).Save(ctx)
	require.NoError(t, err)

	g1, err := client.Group.Create().
		SetName("Claude Sub").SetPlatform(PlatformAnthropic).
		SetSubscriptionType(SubscriptionTypeSubscription).SetRateMultiplier(1.0).SetStatus(StatusActive).Save(ctx)
	require.NoError(t, err)

	g2, err := client.Group.Create().
		SetName("OpenAI Std").SetPlatform(PlatformOpenAI).
		SetSubscriptionType(SubscriptionTypeStandard).SetRateMultiplier(1.5).SetStatus(StatusActive).Save(ctx)
	require.NoError(t, err)

	g3, err := client.Group.Create().
		SetName("Gemini Std").SetPlatform(PlatformGemini).
		SetSubscriptionType(SubscriptionTypeStandard).SetRateMultiplier(0.8).SetStatus(StatusActive).Save(ctx)
	require.NoError(t, err)

	groupRepo := &sqliteTestGroupRepo{client: client}
	subRepo := &multiGroupSQLiteUserSubRepo{sqliteTestUserSubRepo: &sqliteTestUserSubRepo{client: client}}
	subSvc := NewSubscriptionService(groupRepo, subRepo, nil, client, &config.Config{RunMode: config.RunModeStandard})
	defer subSvc.Stop()

	d20 := 20.0
	tpl, err := subSvc.CreateTemplate(ctx, &CreateSubscriptionTemplateInput{
		Name:                "Cross-Platform Combo",
		GroupIDs:            []int64{g1.ID, g2.ID},
		DailyLimitUSD:       &d20,
		HourlyWindowHours:   5,
		DefaultValidityDays: 30,
	})
	require.NoError(t, err)
	require.Equal(t, g1.ID, tpl.GroupID)
	require.Equal(t, []int64{g1.ID, g2.ID}, tpl.GroupIDs)
	require.Len(t, tpl.Groups, 2)

	// Filtering templates by secondary group_id and secondary platform both hit.
	byGroup, err := subSvc.ListTemplates(ctx, SubscriptionTemplateListFilter{GroupID: &g2.ID})
	require.NoError(t, err)
	require.Len(t, byGroup, 1)
	require.Equal(t, tpl.ID, byGroup[0].ID)

	byPlatform, err := subSvc.ListTemplates(ctx, SubscriptionTemplateListFilter{Platform: PlatformOpenAI})
	require.NoError(t, err)
	require.Len(t, byPlatform, 1)
	require.Equal(t, tpl.ID, byPlatform[0].ID)

	// Assign template -> snapshots [g1, g2] into user_subscription_groups.
	issued1, _, err := subSvc.AssignByTemplate(ctx, &AssignTemplateSubscriptionInput{
		UserID: u.ID, TemplateID: tpl.ID, ValidityDays: 30, Mode: SubscriptionAssignModeStack,
	})
	require.NoError(t, err)
	require.Equal(t, []int64{g1.ID, g2.ID}, issued1.BoundGroupIDs())

	// Edit template to [g1, g3]: issued1 MUST retain snapshot [g1, g2]; new subscription gets [g1, g3].
	updatedTpl, err := subSvc.UpdateTemplate(ctx, tpl.ID, &UpdateSubscriptionTemplateInput{
		GroupIDs: []int64{g1.ID, g3.ID},
	})
	require.NoError(t, err)
	require.Equal(t, []int64{g1.ID, g3.ID}, updatedTpl.GroupIDs)

	reloadedIssued1, err := subRepo.GetByID(ctx, issued1.ID)
	require.NoError(t, err)
	require.Equal(t, []int64{g1.ID, g2.ID}, reloadedIssued1.BoundGroupIDs(), "editing template must not mutate issued subscription snapshot")

	issued2, _, err := subSvc.AssignByTemplate(ctx, &AssignTemplateSubscriptionInput{
		UserID: u.ID, TemplateID: tpl.ID, ValidityDays: 30, Mode: SubscriptionAssignModeStack,
	})
	require.NoError(t, err)
	require.Equal(t, []int64{g1.ID, g3.ID}, issued2.BoundGroupIDs())
}

func TestSubscriptionMultiGroups_DirectPlanValidationAndAdminUpdateCaches(t *testing.T) {
	ctx := context.Background()
	client, _ := newMultiGroupServiceSQLiteClient(t, "multi_grp_plan_and_admin_update")

	u, err := client.User.Create().
		SetEmail("plan@example.com").SetUsername("planuser").SetPasswordHash("hash").
		SetRole(RoleUser).SetStatus(StatusActive).Save(ctx)
	require.NoError(t, err)

	g1, err := client.Group.Create().
		SetName("Anthropic Sub").SetPlatform(PlatformAnthropic).
		SetSubscriptionType(SubscriptionTypeSubscription).SetRateMultiplier(1.0).SetStatus(StatusActive).Save(ctx)
	require.NoError(t, err)

	g2, err := client.Group.Create().
		SetName("OpenAI Std").SetPlatform(PlatformOpenAI).
		SetSubscriptionType(SubscriptionTypeStandard).SetRateMultiplier(1.2).SetStatus(StatusActive).Save(ctx)
	require.NoError(t, err)

	g3, err := client.Group.Create().
		SetName("Gemini Std").SetPlatform(PlatformGemini).
		SetSubscriptionType(SubscriptionTypeStandard).SetRateMultiplier(0.9).SetStatus(StatusActive).Save(ctx)
	require.NoError(t, err)

	gInactive, err := client.Group.Create().
		SetName("Disabled").SetPlatform(PlatformOpenAI).
		SetSubscriptionType(SubscriptionTypeStandard).SetRateMultiplier(1.0).SetStatus("inactive").Save(ctx)
	require.NoError(t, err)

	groupRepo := &sqliteTestGroupRepo{client: client}
	subRepo := &multiGroupSQLiteUserSubRepo{sqliteTestUserSubRepo: &sqliteTestUserSubRepo{client: client}}
	cache := &recordingMultiGroupCache{}
	billingCache := NewBillingCacheService(cache, nil, nil, nil, nil, nil, &config.Config{}, nil)
	subSvc := NewSubscriptionService(groupRepo, subRepo, billingCache, client, &config.Config{RunMode: config.RunModeStandard})
	defer subSvc.Stop()

	cfgSvc := NewPaymentConfigService(client, nil, nil)
	paySvc := &PaymentService{entClient: client, subscriptionSvc: subSvc, configService: cfgSvc, groupRepo: groupRepo}

	// Direct multi-group plan mixing subscription + standard groups succeeds.
	directPlan, err := cfgSvc.CreatePlan(ctx, CreatePlanRequest{
		GroupIDs:     []int64{g1.ID, g2.ID},
		Name:         "Direct Combo",
		Price:        39,
		ValidityDays: 30,
		ValidityUnit: "days",
		ForSale:      true,
	})
	require.NoError(t, err)
	require.Equal(t, g1.ID, directPlan.GroupID)
	idsMap := cfgSvc.GetPlanGroupIDsMap(ctx, []*dbent.SubscriptionPlan{directPlan}, nil)
	require.Equal(t, []int64{g1.ID, g2.ID}, idsMap[directPlan.ID])

	// Inactive secondary group rejects order validation.
	badPlan, err := cfgSvc.CreatePlan(ctx, CreatePlanRequest{
		GroupIDs:     []int64{g1.ID, g2.ID},
		Name:         "Will Become Inactive",
		Price:        19,
		ValidityDays: 30,
		ValidityUnit: "days",
		ForSale:      true,
	})
	require.NoError(t, err)
	require.NoError(t, client.Group.UpdateOneID(gInactive.ID).SetStatus("inactive").Exec(ctx))
	require.NoError(t, cfgSvc.setPlanGroupsBinding(ctx, badPlan.ID, []int64{g1.ID, gInactive.ID}))
	_, err = paySvc.validateSubOrder(ctx, CreateOrderRequest{UserID: u.ID, OrderType: "subscription", PlanID: badPlan.ID})
	require.Error(t, err)

	// Template-authoritative precedence: linking plan to template clears direct plan groups.
	tpl, err := subSvc.CreateTemplate(ctx, &CreateSubscriptionTemplateInput{
		Name: "Authoritative Tpl", GroupIDs: []int64{g2.ID, g3.ID}, HourlyWindowHours: 5, DefaultValidityDays: 30,
	})
	require.NoError(t, err)
	_, err = cfgSvc.UpdatePlan(ctx, badPlan.ID, UpdatePlanRequest{TemplateID: &tpl.ID})
	require.NoError(t, err)
	tplMap := cfgSvc.GetPlanTemplateMap(ctx, []*dbent.SubscriptionPlan{badPlan})
	require.Equal(t, []int64{g2.ID, g3.ID}, cfgSvc.GetPlanGroupIDsMap(ctx, []*dbent.SubscriptionPlan{badPlan}, tplMap)[badPlan.ID])
	require.Empty(t, cfgSvc.getPlanGroupIDs(ctx, &dbent.SubscriptionPlan{ID: badPlan.ID}))

	// Create matching direct subscription [g2, g1] (reordered) and mismatched subscriptions [g1] & [g1, g2, g3].
	matchSub, _, err := subSvc.AssignOrExtendSubscription(ctx, &AssignSubscriptionInput{
		UserID: u.ID, GroupIDs: []int64{g2.ID, g1.ID}, ValidityDays: 30,
	})
	require.NoError(t, err)
	subsetSub, _, err := subSvc.AssignOrExtendSubscription(ctx, &AssignSubscriptionInput{
		UserID: u.ID, GroupIDs: []int64{g1.ID}, ValidityDays: 5,
	})
	require.NoError(t, err)
	supersetSub, _, err := subSvc.AssignOrExtendSubscription(ctx, &AssignSubscriptionInput{
		UserID: u.ID, GroupIDs: []int64{g1.ID, g2.ID, g3.ID}, ValidityDays: 30,
	})
	require.NoError(t, err)

	// Exact set equality check for direct renewal target.
	_, err = paySvc.validateSubOrder(ctx, CreateOrderRequest{
		UserID: u.ID, OrderType: "subscription", PlanID: directPlan.ID, TargetSubscriptionID: &matchSub.ID,
	})
	require.NoError(t, err, "reordered exact group set must match")

	for name, targetID := range map[string]int64{"subset": subsetSub.ID, "superset": supersetSub.ID} {
		_, err = paySvc.validateSubOrder(ctx, CreateOrderRequest{
			UserID: u.ID, OrderType: "subscription", PlanID: directPlan.ID, TargetSubscriptionID: &targetID,
		})
		require.ErrorIs(t, err, ErrInvalidTargetSubscription, "case=%s must reject mismatched group set", name)
	}

	// Single-group assign [g1] still extends subsetSub [g1] even when newer [g1, g2, g3] exists!
	extended, reused, err := subSvc.AssignOrExtendSubscription(ctx, &AssignSubscriptionInput{
		UserID: u.ID, GroupID: g1.ID, ValidityDays: 10,
	})
	require.NoError(t, err)
	require.True(t, reused)
	require.Equal(t, subsetSub.ID, extended.ID)

	// AdminUpdateSubscriptionGroups replaces [g2, g1] -> [g2, g3] and invalidates union {g1, g2, g3} + instance cache.
	cache.invalidatedPairs = nil
	cache.publishedKeys = nil
	cache.invalidatedSubs = nil
	updatedSub, err := subSvc.AdminUpdateSubscriptionGroups(ctx, matchSub.ID, []int64{g2.ID, g3.ID})
	require.NoError(t, err)
	require.Equal(t, g2.ID, updatedSub.GroupID)
	require.Equal(t, []int64{g2.ID, g3.ID}, updatedSub.BoundGroupIDs())

	wantPairs := []string{
		fmt.Sprintf("%d:%d", u.ID, g2.ID),
		fmt.Sprintf("%d:%d", u.ID, g1.ID),
		fmt.Sprintf("%d:%d", u.ID, g3.ID),
	}
	require.ElementsMatch(t, wantPairs, cache.invalidatedPairs)
	require.Len(t, cache.publishedKeys, 3)
	require.Equal(t, []int64{matchSub.ID}, cache.invalidatedSubs)
}

func TestAPIKeyService_MultiGroupSubscriptionGrantsBindAndVisibility(t *testing.T) {
	now := time.Now().UTC()
	subs := &visibilitySubRepo{subscriptions: []UserSubscription{
		{
			ID:        501,
			UserID:    1,
			GroupID:   10,
			GroupIDs:  []int64{10, 20},
			Status:    SubscriptionStatusActive,
			ExpiresAt: now.Add(time.Hour),
		},
	}}
	gSub := Group{ID: 10, IsExclusive: true, SubscriptionType: SubscriptionTypeSubscription, Status: StatusActive}
	gStdExcl := Group{ID: 20, IsExclusive: true, SubscriptionType: SubscriptionTypeStandard, Status: StatusActive}
	gOther := Group{ID: 30, IsExclusive: true, SubscriptionType: SubscriptionTypeStandard, Status: StatusActive}

	svc := &APIKeyService{
		userRepo:    &visibilityUserRepo{user: &User{ID: 1, RestrictPublicGroups: true}},
		userSubRepo: subs,
		groupRepo:   &visibilityGroupRepo{groups: []Group{gSub, gStdExcl, gOther}},
	}

	available, err := svc.GetAvailableGroups(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, available, 2)
	require.ElementsMatch(t, []int64{10, 20}, []int64{available[0].ID, available[1].ID})

	visible, restricted, err := svc.GetUserGroupVisibility(context.Background(), 1)
	require.NoError(t, err)
	require.True(t, restricted)
	require.Equal(t, map[int64]struct{}{10: {}, 20: {}}, visible)
}

func TestRedeemService_InvalidatesAllMultiGroupCaches(t *testing.T) {
	cache := &recordingMultiGroupCache{}
	billingCache := NewBillingCacheService(cache, nil, nil, nil, nil, nil, &config.Config{}, nil)
	subSvc := NewSubscriptionService(nil, nil, billingCache, nil, nil)
	defer subSvc.Stop()
	svc := &RedeemService{
		subscriptionService: subSvc,
		billingCacheService: billingCache,
	}

	gid := int64(10)
	rc := &RedeemCode{
		Type:     RedeemTypeSubscription,
		GroupID:  &gid,
		GroupIDs: []int64{10, 20},
	}
	svc.invalidateRedeemCachesWithGroups(context.Background(), 7, rc, []int64{20, 30}, 99)

	require.Eventually(t, func() bool {
		pairs, keys, subs := cache.snapshot()
		return len(pairs) == 3 && len(keys) == 3 && len(subs) == 1
	}, 2*time.Second, 10*time.Millisecond)
	pairs, keys, subs := cache.snapshot()
	require.ElementsMatch(t, []string{"7:10", "7:20", "7:30"}, pairs)
	require.Len(t, keys, 3)
	require.Equal(t, []int64{99}, subs)
}
