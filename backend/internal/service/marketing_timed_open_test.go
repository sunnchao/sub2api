package service

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func makeTimedOpenSpec(mode string) TimedOpenCampaignSpec {
	now := time.Now().UTC()
	return TimedOpenCampaignSpec{
		Name:              "Test Timed Open",
		GroupID:           10,
		StartsAt:          now.Add(-24 * time.Hour),
		EndsAt:            now.Add(30 * 24 * time.Hour),
		Timezone:          "Asia/Shanghai",
		VisibilityMode:    TimedOpenVisibilityAdvancePreview,
		AllowPrebind:      boolPtr(true),
		PreviewAheadHours: 24,
		ScheduleMode:      mode,
		ManualRule: TimedOpenManualRule{
			DefaultWindows: []TimedOpenTimeRange{{Start: "10:00", End: "12:00"}, {Start: "14:00", End: "16:00"}},
		},
		RandomRule: TimedOpenRandomRule{
			AllowedStart:         "09:00",
			AllowedEnd:           "22:00",
			SegmentsMin:          1,
			SegmentsMax:          3,
			DurationMinMinutes:   30,
			DurationMaxMinutes:   90,
			TotalDailyMinutesCap: 180,
			MinGapMinutes:        30,
			StepMinutes:          15,
			ActiveWeekdays:       []int{1, 2, 3, 4, 5, 6, 0},
			GenerateAheadDays:    7,
		},
		Audience: TimedOpenAudienceRule{
			Mode:               TimedOpenAudienceModeAll,
			SubscriptionFilter: TimedOpenSubscriptionFilterAny,
		},
	}
}

// Case 1: Manual multi-segment + weekday override + weekday closed.
func TestTimedOpenManualAndWeekdayRules(t *testing.T) {
	spec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	// Saturday closed, Sunday special evening slot.
	spec.ManualRule.WeekdayRules = map[string][]TimedOpenTimeRange{
		"6": {},
		"0": {{Start: "20:00", End: "22:00"}},
	}
	loc, err := spec.Location()
	require.NoError(t, err)

	// 2027-01-04 is Monday, 2027-01-09 is Saturday, 2027-01-10 is Sunday.
	spec.StartsAt = time.Date(2027, 1, 1, 0, 0, 0, 0, loc).UTC()
	spec.EndsAt = time.Date(2027, 2, 1, 0, 0, 0, 0, loc).UTC()
	require.NoError(t, spec.Validate())

	mon, err := GenerateDailyWindows(spec, time.Date(2027, 1, 4, 0, 0, 0, 0, loc), nil)
	require.NoError(t, err)
	require.Equal(t, TimedOpenScheduleSourceManual, mon.Source)
	require.False(t, mon.IsClosed)
	require.Len(t, mon.Windows, 2)
	require.Equal(t, "10:00", mon.Windows[0].StartsAt.In(loc).Format("15:04"))
	require.Equal(t, "16:00", mon.Windows[1].EndsAt.In(loc).Format("15:04"))

	sat, err := GenerateDailyWindows(spec, time.Date(2027, 1, 9, 0, 0, 0, 0, loc), nil)
	require.NoError(t, err)
	require.Equal(t, TimedOpenScheduleSourceWeekdayRule, sat.Source)
	require.True(t, sat.IsClosed)
	require.Empty(t, sat.Windows)

	sun, err := GenerateDailyWindows(spec, time.Date(2027, 1, 10, 0, 0, 0, 0, loc), nil)
	require.NoError(t, err)
	require.Equal(t, TimedOpenScheduleSourceWeekdayRule, sun.Source)
	require.Len(t, sun.Windows, 1)
	require.Equal(t, "20:00", sun.Windows[0].StartsAt.In(loc).Format("15:04"))
	require.Equal(t, "22:00", sun.Windows[0].EndsAt.In(loc).Format("15:04"))
}

// Case 2: Cross-midnight window preserves continuous UTC range across midnight boundary.
func TestTimedOpenCrossMidnightWindow(t *testing.T) {
	spec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	spec.ManualRule.DefaultWindows = []TimedOpenTimeRange{{Start: "23:00", End: "02:00"}}
	loc, err := spec.Location()
	require.NoError(t, err)
	spec.StartsAt = time.Date(2027, 1, 1, 0, 0, 0, 0, loc).UTC()
	spec.EndsAt = time.Date(2027, 1, 10, 0, 0, 0, 0, loc).UTC()

	day := time.Date(2027, 1, 4, 0, 0, 0, 0, loc)
	prev, err := GenerateDailyWindows(spec, day, nil)
	require.NoError(t, err)
	require.Len(t, prev.Windows, 1)
	w := prev.Windows[0]
	require.Equal(t, "2027-01-04 23:00", w.StartsAt.In(loc).Format("2006-01-02 15:04"))
	require.Equal(t, "2027-01-05 02:00", w.EndsAt.In(loc).Format("2006-01-02 15:04"))
	require.Equal(t, 3*time.Hour, w.EndsAt.Sub(w.StartsAt))

	// Half-open [StartsAt, EndsAt) admission at 01:30 next day succeeds; at 02:00 rejects.
	cache := NewTimedOpenRuntimeCache(nil, nil)
	cache.ReplaceSnapshotForTest(map[int64]TimedOpenCampaignSpec{1: spec}, []TimedOpenWindowDTO{
		{ID: 101, CampaignID: 1, GroupID: 10, StartsAt: w.StartsAt, EndsAt: w.EndsAt, Status: TimedOpenWindowStatusScheduled},
	})
	user := &User{ID: 42, Status: StatusActive}
	resOpen := cache.EvaluateAccess(context.Background(), user, 10, time.Date(2027, 1, 5, 1, 30, 0, 0, loc).UTC(), nil)
	require.Equal(t, TimedOpenDecisionAllowed, resOpen.Decision)
	require.NotNil(t, resOpen.Grant)
	require.EqualValues(t, 101, resOpen.Grant.WindowID)

	resEnd := cache.EvaluateAccess(context.Background(), user, 10, time.Date(2027, 1, 5, 2, 0, 0, 0, loc).UTC(), nil)
	require.Equal(t, TimedOpenDecisionClosedWindow, resEnd.Decision)
}

// Case 3: Auto-random mathematical feasibility validation + 30-day seed invariants.
func TestTimedOpenRandomFeasibilityAndDistribution(t *testing.T) {
	// Impossible configuration: 3 segments * 60 min + 2 * 30 min gap = 240 min > 180 min range.
	bad := makeTimedOpenSpec(TimedOpenScheduleModeAutoRandom)
	bad.RandomRule.AllowedStart = "10:00"
	bad.RandomRule.AllowedEnd = "13:00"
	bad.RandomRule.SegmentsMin = 3
	bad.RandomRule.SegmentsMax = 3
	bad.RandomRule.DurationMinMinutes = 60
	bad.RandomRule.DurationMaxMinutes = 60
	bad.RandomRule.MinGapMinutes = 30
	require.Error(t, bad.Validate())

	// Impossible total daily minutes cap.
	badCap := makeTimedOpenSpec(TimedOpenScheduleModeAutoRandom)
	badCap.RandomRule.SegmentsMin = 2
	badCap.RandomRule.SegmentsMax = 2
	badCap.RandomRule.DurationMinMinutes = 60
	badCap.RandomRule.DurationMaxMinutes = 90
	badCap.RandomRule.TotalDailyMinutesCap = 90
	require.Error(t, badCap.Validate())

	// Valid 30-day determinism & invariant check.
	okSpec := makeTimedOpenSpec(TimedOpenScheduleModeAutoRandom)
	loc, err := okSpec.Location()
	require.NoError(t, err)
	okSpec.StartsAt = time.Date(2027, 1, 1, 0, 0, 0, 0, loc).UTC()
	okSpec.EndsAt = time.Date(2027, 3, 1, 0, 0, 0, 0, loc).UTC()
	require.NoError(t, okSpec.Validate())

	seed := int64(20261231)
	firstDay := time.Date(2027, 1, 4, 0, 0, 0, 0, loc)
	runA, err := GenerateDailyWindows(okSpec, firstDay, &seed)
	require.NoError(t, err)
	runB, err := GenerateDailyWindows(okSpec, firstDay, &seed)
	require.NoError(t, err)
	require.Equal(t, runA.Windows, runB.Windows)

	distinctPatterns := make(map[string]struct{})
	for i := 0; i < 30; i++ {
		d := firstDay.AddDate(0, 0, i)
		p, genErr := GenerateDailyWindows(okSpec, d, nil)
		require.NoError(t, genErr)
		require.NotNil(t, p.Seed)
		require.GreaterOrEqual(t, len(p.Windows), okSpec.RandomRule.SegmentsMin)
		require.LessOrEqual(t, len(p.Windows), okSpec.RandomRule.SegmentsMax)
		totalMin := 0
		key := ""
		for j, w := range p.Windows {
			dur := int(w.EndsAt.Sub(w.StartsAt).Minutes())
			require.GreaterOrEqual(t, dur, okSpec.RandomRule.DurationMinMinutes)
			require.LessOrEqual(t, dur, okSpec.RandomRule.DurationMaxMinutes)
			require.Zero(t, dur%okSpec.RandomRule.StepMinutes)
			require.Zero(t, w.StartsAt.In(loc).Minute()%okSpec.RandomRule.StepMinutes)
			totalMin += dur
			key += fmt.Sprintf("%s-%s;", w.StartsAt.In(loc).Format("15:04"), w.EndsAt.In(loc).Format("15:04"))
			if j > 0 {
				gap := int(w.StartsAt.Sub(p.Windows[j-1].EndsAt).Minutes())
				require.GreaterOrEqual(t, gap, okSpec.RandomRule.MinGapMinutes)
			}
		}
		require.LessOrEqual(t, totalMin, okSpec.RandomRule.TotalDailyMinutesCap)
		distinctPatterns[key] = struct{}{}
	}
	require.Greater(t, len(distinctPatterns), 10)
}

// Case 6: Blind-box mode hides future window times completely before opening, reveals end once open.
func TestTimedOpenBlindBoxHidesFutureTimes(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	spec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	spec.VisibilityMode = TimedOpenVisibilityBlindBox
	spec.AllowPrebind = boolPtr(true)
	cache := NewTimedOpenRuntimeCache(nil, nil)
	winStart := now.Add(2 * time.Hour)
	winEnd := now.Add(4 * time.Hour)
	cache.ReplaceSnapshotForTest(map[int64]TimedOpenCampaignSpec{7: spec}, []TimedOpenWindowDTO{
		{ID: 701, CampaignID: 7, GroupID: 10, StartsAt: winStart, EndsAt: winEnd, Status: TimedOpenWindowStatusScheduled},
	})
	user := &User{ID: 55, Status: StatusActive}

	before := cache.EvaluateAccess(context.Background(), user, 10, now, nil)
	require.Equal(t, TimedOpenDecisionClosedWindow, before.Decision)
	require.NotNil(t, before.Info)
	require.True(t, before.Info.BlindBox)
	require.Equal(t, TimedOpenStatusBlindBox, before.Info.Status)
	require.Nil(t, before.Info.CurrentWindowEndsAt)
	require.Nil(t, before.Info.NextWindowStartsAt)
	require.Nil(t, before.Info.NextWindowEndsAt)

	// Pre-bind allowed in blind-box mode before opening, still zero time leakage.
	bindInfo, ok := cache.EvaluateBindableGroup(context.Background(), user, 10, now, nil)
	require.True(t, ok)
	require.True(t, bindInfo.BlindBox)
	require.Nil(t, bindInfo.NextWindowStartsAt)
	require.Nil(t, bindInfo.NextWindowEndsAt)

	// Once open, CurrentWindowEndsAt is exposed.
	during := cache.EvaluateAccess(context.Background(), user, 10, winStart.Add(time.Minute), nil)
	require.Equal(t, TimedOpenDecisionAllowed, during.Decision)
	require.Equal(t, TimedOpenStatusOpen, during.Info.Status)
	require.NotNil(t, during.Info.CurrentWindowEndsAt)
	require.Equal(t, winEnd, *during.Info.CurrentWindowEndsAt)
	require.Nil(t, during.Info.NextWindowStartsAt)
}

// Case 7: Exact second-level [starts_at, ends_at) boundaries.
func TestTimedOpenExactSecondBoundaries(t *testing.T) {
	base := time.Date(2027, 1, 5, 10, 0, 0, 0, time.UTC)
	spec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	spec.StartsAt = base.Add(-time.Hour)
	spec.EndsAt = base.Add(24 * time.Hour)
	cache := NewTimedOpenRuntimeCache(nil, nil)
	cache.ReplaceSnapshotForTest(map[int64]TimedOpenCampaignSpec{1: spec}, []TimedOpenWindowDTO{
		{ID: 11, CampaignID: 1, GroupID: 10, StartsAt: base, EndsAt: base.Add(60 * time.Second), Status: TimedOpenWindowStatusScheduled},
	})
	user := &User{ID: 1, Status: StatusActive}

	require.Equal(t, TimedOpenDecisionClosedWindow, cache.EvaluateAccess(context.Background(), user, 10, base.Add(-time.Second), nil).Decision)
	require.Equal(t, TimedOpenDecisionAllowed, cache.EvaluateAccess(context.Background(), user, 10, base, nil).Decision)
	require.Equal(t, TimedOpenDecisionAllowed, cache.EvaluateAccess(context.Background(), user, 10, base.Add(59*time.Second), nil).Decision)
	require.Equal(t, TimedOpenDecisionClosedWindow, cache.EvaluateAccess(context.Background(), user, 10, base.Add(60*time.Second), nil).Decision)
}

// Case 9b / Rule 9: Published campaign before campaign.StartsAt blocks binding (prewarm only).
func TestTimedOpenPrewarmBlocksEarlyBinding(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	spec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	spec.StartsAt = now.Add(2 * time.Hour)
	spec.EndsAt = now.Add(24 * time.Hour)
	spec.PreviewAheadHours = 12
	cache := NewTimedOpenRuntimeCache(nil, nil)
	cache.ReplaceSnapshotForTest(map[int64]TimedOpenCampaignSpec{2: spec}, nil)

	user := &User{ID: 10, Status: StatusActive}
	info, bindable := cache.EvaluateBindableGroup(context.Background(), user, 10, now, nil)
	require.False(t, bindable)
	require.Nil(t, info)
}

// Case 10: High-concurrency cross-window evaluation with zero allocations/DB storms/errors.
func TestTimedOpenHighConcurrencyCrossWindowEvaluation(t *testing.T) {
	base := time.Date(2027, 1, 5, 10, 0, 0, 0, time.UTC)
	spec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	spec.StartsAt = base.Add(-time.Hour)
	spec.EndsAt = base.Add(24 * time.Hour)
	cache := NewTimedOpenRuntimeCache(nil, nil)
	cache.ReplaceSnapshotForTest(map[int64]TimedOpenCampaignSpec{1: spec}, []TimedOpenWindowDTO{
		{ID: 50, CampaignID: 1, GroupID: 10, StartsAt: base, EndsAt: base.Add(30 * time.Second), Status: TimedOpenWindowStatusScheduled},
	})
	user := &User{ID: 7, Status: StatusActive, CreatedAt: base.Add(-30 * 24 * time.Hour)}

	var allowed, closed atomic.Int64
	var wg sync.WaitGroup
	workers := 20
	perWorker := 200
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				ts := base.Add(time.Duration(i%60) * time.Second)
				res := cache.EvaluateAccess(context.Background(), user, 10, ts, nil)
				switch res.Decision {
				case TimedOpenDecisionAllowed:
					allowed.Add(1)
				case TimedOpenDecisionClosedWindow:
					closed.Add(1)
				default:
					t.Errorf("unexpected decision %v from worker %d", res.Decision, id)
				}
			}
		}(w)
	}
	wg.Wait()
	require.EqualValues(t, workers*perWorker, allowed.Load()+closed.Load())
	require.Greater(t, allowed.Load(), int64(0))
	require.Greater(t, closed.Load(), int64(0))
}

// Case 17 (unit): Audience filtering priority & zero-IO short-circuit checks.
func TestTimedOpenAudienceFilters(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	spec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	spec.Audience = TimedOpenAudienceRule{
		Mode:                         TimedOpenAudienceModeFiltered,
		IncludeRestrictedPublicUsers: false,
		WhitelistUserIDs:             []int64{200, 300},
		BlacklistUserIDs:             []int64{300},
		MinAccountAgeDays:            7,
		MinTotalRecharged:            10,
		MinBalance:                   5,
		AllowedSignupSources:         []string{"email", "linuxdo"},
		SubscriptionFilter:           TimedOpenSubscriptionFilterAny,
	}
	cache := NewTimedOpenRuntimeCache(nil, nil)
	cache.SetBalanceReader(func(_ context.Context, uid int64) (float64, error) {
		if uid == 400 {
			return 2, nil
		}
		return 20, nil
	})
	cache.ReplaceSnapshotForTest(map[int64]TimedOpenCampaignSpec{1: spec}, []TimedOpenWindowDTO{
		{ID: 1, CampaignID: 1, GroupID: 10, StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Hour), Status: TimedOpenWindowStatusScheduled},
	})

	// Blacklist beats whitelist.
	res := cache.EvaluateAccess(context.Background(), &User{ID: 300, CreatedAt: now.Add(-30 * 24 * time.Hour), TotalRecharged: 100, SignupSource: "email"}, 10, now, nil)
	require.Equal(t, TimedOpenDecisionDenied, res.Decision)
	require.Equal(t, "blacklisted", res.Reason)

	// Whitelist bypasses filtered rules.
	res = cache.EvaluateAccess(context.Background(), &User{ID: 200, RestrictPublicGroups: true, CreatedAt: now, TotalRecharged: 0, SignupSource: "other"}, 10, now, nil)
	require.Equal(t, TimedOpenDecisionAllowed, res.Decision)

	// Restricted public user denied when not explicitly included.
	res = cache.EvaluateAccess(context.Background(), &User{ID: 101, RestrictPublicGroups: true, CreatedAt: now.Add(-30 * 24 * time.Hour), TotalRecharged: 100, SignupSource: "email"}, 10, now, nil)
	require.Equal(t, TimedOpenDecisionDenied, res.Decision)
	require.Equal(t, "restricted_public_user", res.Reason)

	// Young account denied via zero-IO check.
	res = cache.EvaluateAccess(context.Background(), &User{ID: 102, CreatedAt: now.Add(-2 * 24 * time.Hour), TotalRecharged: 100, SignupSource: "email"}, 10, now, nil)
	require.Equal(t, TimedOpenDecisionDenied, res.Decision)
	require.Equal(t, "min_account_age_days", res.Reason)

	// Signup source mismatch denied.
	res = cache.EvaluateAccess(context.Background(), &User{ID: 103, CreatedAt: now.Add(-30 * 24 * time.Hour), TotalRecharged: 100, SignupSource: "github"}, 10, now, nil)
	require.Equal(t, TimedOpenDecisionDenied, res.Decision)
	require.Equal(t, "signup_source", res.Reason)

	// Cumulative recharge threshold denied.
	res = cache.EvaluateAccess(context.Background(), &User{ID: 104, CreatedAt: now.Add(-30 * 24 * time.Hour), TotalRecharged: 3, SignupSource: "linuxdo"}, 10, now, nil)
	require.Equal(t, TimedOpenDecisionDenied, res.Decision)
	require.Equal(t, "min_total_recharged", res.Reason)

	// Default balanceReader is consulted when caller passes nil readBalance.
	res = cache.EvaluateAccess(context.Background(), &User{ID: 400, Balance: 99, CreatedAt: now.Add(-30 * 24 * time.Hour), TotalRecharged: 100, SignupSource: "email"}, 10, now, nil)
	require.Equal(t, TimedOpenDecisionDenied, res.Decision)
	require.Equal(t, "min_balance", res.Reason)

	// Eligible user allowed.
	res = cache.EvaluateAccess(context.Background(), &User{ID: 500, CreatedAt: now.Add(-30 * 24 * time.Hour), TotalRecharged: 50, SignupSource: "Email"}, 10, now, nil)
	require.Equal(t, TimedOpenDecisionAllowed, res.Decision)
}

// Case 13: OpenAI ResponsesWebSocket per-turn recheck via IsGrantWindowActive.
func TestTimedOpenIsGrantWindowActiveForWSRecheck(t *testing.T) {
	base := time.Date(2027, 1, 5, 10, 0, 0, 0, time.UTC)
	spec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	spec.StartsAt = base.Add(-time.Hour)
	spec.EndsAt = base.Add(24 * time.Hour)
	cache := NewTimedOpenRuntimeCache(nil, nil)
	cache.ReplaceSnapshotForTest(map[int64]TimedOpenCampaignSpec{1: spec}, []TimedOpenWindowDTO{
		{ID: 88, CampaignID: 1, GroupID: 10, StartsAt: base, EndsAt: base.Add(5 * time.Minute), Status: TimedOpenWindowStatusScheduled},
	})
	grant := &TimedOpenGrant{CampaignID: 1, WindowID: 88, EndsAt: base.Add(5 * time.Minute)}

	require.True(t, cache.IsGrantWindowActive(grant, base.Add(time.Minute)))
	require.False(t, cache.IsGrantWindowActive(grant, base.Add(5*time.Minute)))
	require.False(t, cache.IsGrantWindowActive(grant, base.Add(6*time.Minute)))

	// Simulate emergency close / window cancellation reloaded into snapshot.
	cache.ReplaceSnapshotForTest(map[int64]TimedOpenCampaignSpec{1: spec}, []TimedOpenWindowDTO{
		{ID: 88, CampaignID: 1, GroupID: 10, StartsAt: base, EndsAt: base.Add(5 * time.Minute), Status: TimedOpenWindowStatusCancelled},
	})
	require.False(t, cache.IsGrantWindowActive(grant, base.Add(time.Minute)))
}

// Case 15: After campaign ends or window closes, existing bound groups can be retained, reordered, or unbound,
// while brand-new binds to that exclusive group are rejected.
func TestTimedOpenPostCloseKeyRetentionAndEdit(t *testing.T) {
	ctx := context.Background()
	user := &User{ID: 77, Status: StatusActive, AllowedGroups: []int64{}}
	groupRepo := &multiGroupGroupRepoStub{groups: map[int64]*Group{
		10: {ID: 10, Name: "VIP Timed", Platform: PlatformOpenAI, Status: StatusActive, IsExclusive: true, SubscriptionType: SubscriptionTypeStandard},
		20: {ID: 20, Name: "Public", Platform: PlatformOpenAI, Status: StatusActive, IsExclusive: false, SubscriptionType: SubscriptionTypeStandard},
	}}
	// Empty runtime cache simulates campaign ended.
	svc := &APIKeyService{groupRepo: groupRepo, timedOpen: NewTimedOpenRuntimeCache(nil, nil)}

	// Brand-new bind fails.
	_, err := svc.validateOrderedAPIKeyGroups(ctx, user, []int64{10}, nil)
	require.ErrorIs(t, err, ErrGroupNotAllowed)

	// Retaining & reordering an already-bound group succeeds.
	groups, err := svc.validateOrderedAPIKeyGroups(ctx, user, []int64{20, 10}, map[int64]bool{10: true, 20: true})
	require.NoError(t, err)
	require.Len(t, groups, 2)
	require.EqualValues(t, 20, groups[0].ID)
	require.EqualValues(t, 10, groups[1].ID)

	// Unbinding timed-open group down to public group succeeds.
	groups, err = svc.validateOrderedAPIKeyGroups(ctx, user, []int64{20}, map[int64]bool{10: true, 20: true})
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.EqualValues(t, 20, groups[0].ID)
}

func TestTimedOpenStep60And120DurationSupport(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)
	day := time.Date(2027, 1, 4, 0, 0, 0, 0, loc)

	makeRule := func(step, durMin, durMax, capMin int) TimedOpenCampaignSpec {
		s := makeTimedOpenSpec(TimedOpenScheduleModeAutoRandom)
		s.StartsAt = day.AddDate(0, 0, -1).UTC()
		s.EndsAt = day.AddDate(0, 0, 10).UTC()
		s.RandomRule.AllowedStart = "09:00"
		s.RandomRule.AllowedEnd = "22:00"
		s.RandomRule.SegmentsMin = 1
		s.RandomRule.SegmentsMax = 2
		s.RandomRule.DurationMinMinutes = durMin
		s.RandomRule.DurationMaxMinutes = durMax
		s.RandomRule.TotalDailyMinutesCap = capMin
		s.RandomRule.MinGapMinutes = 30
		s.RandomRule.StepMinutes = step
		return s
	}

	// 60-minute step with 60–120 min duration and 240 min cap.
	spec60 := makeRule(60, 60, 120, 240)
	require.NoError(t, spec60.Validate())
	seed := int64(42)
	prev60, err := GenerateDailyWindows(spec60, day, &seed)
	require.NoError(t, err)
	require.NotEmpty(t, prev60.Windows)
	for _, w := range prev60.Windows {
		dur := int(w.EndsAt.Sub(w.StartsAt).Minutes())
		require.GreaterOrEqual(t, dur, 60)
		require.LessOrEqual(t, dur, 120)
		require.Zero(t, dur%60)
	}

	// 120-minute step with 60–120 min duration and 240 min cap.
	spec120a := makeRule(120, 60, 120, 240)
	require.NoError(t, spec120a.Validate())
	prev120a, err := GenerateDailyWindows(spec120a, day, &seed)
	require.NoError(t, err)
	require.NotEmpty(t, prev120a.Windows)
	for _, w := range prev120a.Windows {
		dur := int(w.EndsAt.Sub(w.StartsAt).Minutes())
		require.Equal(t, 120, dur)
		require.Zero(t, dur%120)
	}

	// 120-minute step with 120–240 min duration and unlimited daily cap.
	spec120b := makeRule(120, 120, 240, 0)
	require.NoError(t, spec120b.Validate())
	prev120b, err := GenerateDailyWindows(spec120b, day, &seed)
	require.NoError(t, err)
	require.NotEmpty(t, prev120b.Windows)
	for _, w := range prev120b.Windows {
		dur := int(w.EndsAt.Sub(w.StartsAt).Minutes())
		require.GreaterOrEqual(t, dur, 120)
		require.LessOrEqual(t, dur, 240)
		require.Zero(t, dur%120)
	}

	// Legacy steps 15 and 30 continue to validate and generate cleanly.
	for _, legacyStep := range []int{15, 30} {
		legacy := makeRule(legacyStep, 30, 90, 180)
		require.NoError(t, legacy.Validate())
		prev, genErr := GenerateDailyWindows(legacy, day, &seed)
		require.NoError(t, genErr)
		require.NotEmpty(t, prev.Windows)
	}

	// Invalid step 45 rejected.
	invalidStep := makeRule(45, 60, 120, 240)
	require.Error(t, invalidStep.Validate())

	// Infeasible cap for step 120 with 2 segments (capSteps=1 < 2*1) rejected.
	invalidCap := makeRule(120, 60, 120, 180)
	require.Error(t, invalidCap.Validate())
}

func TestTimedOpenBuildStatusTodayEndedVsUpcoming(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)

	spec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	spec.StartsAt = time.Date(2026, 12, 31, 0, 0, 0, 0, loc).UTC()
	spec.EndsAt = time.Date(2027, 1, 7, 0, 0, 0, 0, loc).UTC()

	todayStart := time.Date(2026, 12, 31, 16, 27, 0, 0, loc).UTC()
	todayEnd := time.Date(2026, 12, 31, 17, 0, 0, 0, loc).UTC()
	tomorrowStart := time.Date(2027, 1, 1, 11, 0, 0, 0, loc).UTC()
	tomorrowEnd := time.Date(2027, 1, 1, 12, 0, 0, 0, loc).UTC()

	comp := compileTimedOpenCampaign(1, spec)
	comp.Windows = []timedOpenRuntimeWindow{
		{ID: 1, CampaignID: 1, GroupID: 10, StartsAt: todayStart, EndsAt: todayEnd},
		{ID: 2, CampaignID: 1, GroupID: 10, StartsAt: tomorrowStart, EndsAt: tomorrowEnd},
	}

	// At 17:20:41, today's 16:27-17:00 window has ended and next is tomorrow 11:00.
	nowAfterToday := time.Date(2026, 12, 31, 17, 20, 41, 0, loc).UTC()
	infoAfter := buildGroupTimedOpenInfo(comp, nowAfterToday, true)
	require.Equal(t, TimedOpenStatusClosedToday, infoAfter.Status)
	require.Nil(t, infoAfter.CurrentWindowEndsAt)
	require.NotNil(t, infoAfter.NextWindowStartsAt)
	require.Equal(t, tomorrowStart, *infoAfter.NextWindowStartsAt)
	require.NotNil(t, infoAfter.NextWindowEndsAt)
	require.Equal(t, tomorrowEnd, *infoAfter.NextWindowEndsAt)

	// At 15:00:00, today's 16:27-17:00 window is still upcoming today.
	nowBeforeToday := time.Date(2026, 12, 31, 15, 0, 0, 0, loc).UTC()
	infoBefore := buildGroupTimedOpenInfo(comp, nowBeforeToday, true)
	require.Equal(t, TimedOpenStatusUpcoming, infoBefore.Status)
	require.NotNil(t, infoBefore.NextWindowStartsAt)
	require.Equal(t, todayStart, *infoBefore.NextWindowStartsAt)

	// At 16:30:00, inside today's window -> open.
	nowDuring := time.Date(2026, 12, 31, 16, 30, 0, 0, loc).UTC()
	infoDuring := buildGroupTimedOpenInfo(comp, nowDuring, true)
	require.Equal(t, TimedOpenStatusOpen, infoDuring.Status)
	require.NotNil(t, infoDuring.CurrentWindowEndsAt)
	require.Equal(t, todayEnd, *infoDuring.CurrentWindowEndsAt)

	// Blind-box mode at 17:20:41 must NOT leak tomorrow's timestamp.
	blindSpec := spec
	blindSpec.VisibilityMode = TimedOpenVisibilityBlindBox
	blindComp := compileTimedOpenCampaign(2, blindSpec)
	blindComp.Windows = comp.Windows
	infoBlind := buildGroupTimedOpenInfo(blindComp, nowAfterToday, true)
	require.Equal(t, TimedOpenStatusBlindBox, infoBlind.Status)
	require.Nil(t, infoBlind.CurrentWindowEndsAt)
	require.Nil(t, infoBlind.NextWindowStartsAt)
	require.Nil(t, infoBlind.NextWindowEndsAt)
}
