package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// TimedOpenCachePubSub broadcasts timed-open schedule/campaign changes across instances.
type TimedOpenCachePubSub interface {
	NotifyTimedOpenUpdate(ctx context.Context) error
	SubscribeTimedOpenUpdates(ctx context.Context, handler func()) error
}

// TimedOpenDecision summarizes runtime admission evaluation for (user, group, now).
type TimedOpenDecision int

const (
	TimedOpenDecisionDenied TimedOpenDecision = iota
	TimedOpenDecisionClosedWindow
	TimedOpenDecisionAllowed
)

type TimedOpenAccessResult struct {
	Decision TimedOpenDecision
	Grant    *TimedOpenGrant
	Info     *GroupTimedOpenInfo
	Reason   string
}

type timedOpenRuntimeWindow struct {
	ID         int64
	CampaignID int64
	GroupID    int64
	StartsAt   time.Time
	EndsAt     time.Time
}

type timedOpenCompiledCampaign struct {
	ID            int64
	Spec          TimedOpenCampaignSpec
	Whitelist     map[int64]struct{}
	Blacklist     map[int64]struct{}
	SignupSources map[string]struct{}
	SubGroupIDs   map[int64]struct{}
	Windows       []timedOpenRuntimeWindow
}

type timedOpenRuntimeSnapshot struct {
	loadedAt  time.Time
	campaigns []*timedOpenCompiledCampaign
	byGroup   map[int64][]*timedOpenCompiledCampaign
	windows   map[int64]timedOpenRuntimeWindow
}

type timedOpenBoolCacheEntry struct {
	value     bool
	expiresAt time.Time
}

// TimedOpenRuntimeCache keeps all active group_timed_open campaigns and
// materialized windows in memory via atomic.Pointer so gateway auth compares
// UTC timestamps at microsecond latency with zero DB churn on open/close ticks.
type TimedOpenRuntimeCache struct {
	db            *sql.DB
	pubsub        TimedOpenCachePubSub
	balanceReader BalanceLookupFunc
	snapshot      atomic.Pointer[timedOpenRuntimeSnapshot]

	reloadMu sync.Mutex
	// Short-lived process-local caches ONLY for optional heavy audience rules
	// (require_real_payment: 5m, subscription_filter: 15s).
	realPayCache sync.Map // userID -> timedOpenBoolCacheEntry
	subCache     sync.Map // subFilterCacheKey -> timedOpenBoolCacheEntry

	startOnce sync.Once
	stopOnce  sync.Once
	cancel    context.CancelFunc
	wg        sync.WaitGroup
}

func NewTimedOpenRuntimeCache(db *sql.DB, pubsub TimedOpenCachePubSub) *TimedOpenRuntimeCache {
	c := &TimedOpenRuntimeCache{
		db:     db,
		pubsub: pubsub,
	}
	c.snapshot.Store(&timedOpenRuntimeSnapshot{
		byGroup: map[int64][]*timedOpenCompiledCampaign{},
		windows: map[int64]timedOpenRuntimeWindow{},
	})
	return c
}

// SetBalanceReader installs a default cached balance lookup (e.g. billing cache
// including active expiring balance) used whenever a caller passes nil readBalance.
func (c *TimedOpenRuntimeCache) SetBalanceReader(fn BalanceLookupFunc) {
	if c == nil {
		return
	}
	c.balanceReader = fn
}

// Start performs an initial load, subscribes to Redis Pub/Sub invalidation,
// and runs a 15s safety poll so Redis outages degrade cleanly without downtime.
func (c *TimedOpenRuntimeCache) Start() {
	if c == nil || c.db == nil {
		return
	}
	c.startOnce.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		c.cancel = cancel

		loadCtx, loadCancel := context.WithTimeout(ctx, 10*time.Second)
		if err := c.Reload(loadCtx); err != nil {
			slog.Warn("timed_open.initial_reload_failed", "error", err)
		}
		loadCancel()

		if c.pubsub != nil {
			c.wg.Add(1)
			go func() {
				defer c.wg.Done()
				backoff := time.Second
				for {
					err := c.pubsub.SubscribeTimedOpenUpdates(ctx, func() {
						rctx, rcancel := context.WithTimeout(context.Background(), 10*time.Second)
						if rerr := c.Reload(rctx); rerr != nil {
							slog.Warn("timed_open.pubsub_reload_failed", "error", rerr)
						}
						rcancel()
					})
					if ctx.Err() != nil {
						return
					}
					slog.Warn("timed_open.pubsub_disconnected", "error", err, "retry_in", backoff)
					timer := time.NewTimer(backoff)
					select {
					case <-ctx.Done():
						timer.Stop()
						return
					case <-timer.C:
					}
					if backoff < 15*time.Second {
						backoff *= 2
						if backoff > 15*time.Second {
							backoff = 15 * time.Second
						}
					}
				}
			}()
		}

		c.wg.Add(1)
		go func() {
			defer c.wg.Done()
			ticker := time.NewTicker(15 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					rctx, rcancel := context.WithTimeout(context.Background(), 10*time.Second)
					if err := c.Reload(rctx); err != nil {
						slog.Warn("timed_open.poll_reload_failed", "error", err)
					}
					rcancel()
				}
			}
		}()
	})
}

func (c *TimedOpenRuntimeCache) Stop() {
	if c == nil {
		return
	}
	c.stopOnce.Do(func() {
		if c.cancel != nil {
			c.cancel()
		}
	})
	c.wg.Wait()
}

// NotifyChanged reloads the local snapshot immediately and publishes to peer instances.
func (c *TimedOpenRuntimeCache) NotifyChanged(ctx context.Context) {
	if c == nil {
		return
	}
	c.clearSubCache()
	reloadCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := c.Reload(reloadCtx); err != nil {
		slog.Warn("timed_open.local_reload_failed", "error", err)
	}
	cancel()
	if c.pubsub != nil {
		if err := c.pubsub.NotifyTimedOpenUpdate(ctx); err != nil {
			slog.Warn("timed_open.pubsub_notify_failed", "error", err)
		}
	}
}

// Reload fetches all published group_timed_open campaigns and active/nearby
// materialized windows and swaps the atomic snapshot pointer.
func (c *TimedOpenRuntimeCache) Reload(ctx context.Context) error {
	if c == nil {
		return nil
	}
	if c.db == nil {
		c.clearSubCache()
		return nil
	}
	c.reloadMu.Lock()
	defer c.reloadMu.Unlock()

	now := time.Now().UTC()
	rows, err := c.db.QueryContext(ctx, `
		SELECT id, published
		FROM marketing_campaigns
		WHERE campaign_type = $1 AND status = 'published' AND published IS NOT NULL
		ORDER BY id ASC
	`, CampaignTypeGroupTimedOpen)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()

	compiledByID := make(map[int64]*timedOpenCompiledCampaign)
	campaigns := make([]*timedOpenCompiledCampaign, 0)
	byGroup := make(map[int64][]*timedOpenCompiledCampaign)
	for rows.Next() {
		var id int64
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return err
		}
		var spec TimedOpenCampaignSpec
		if err := json.Unmarshal(raw, &spec); err != nil {
			slog.Warn("timed_open.decode_spec_failed", "campaign_id", id, "error", err)
			continue
		}
		spec.Normalize()
		// Keep campaigns that are active or within their preview_ahead_hours window,
		// and keep slightly past campaigns briefly? Drop once fully ended.
		if !spec.EndsAt.After(now) {
			continue
		}
		comp := compileTimedOpenCampaign(id, spec)
		compiledByID[id] = comp
		campaigns = append(campaigns, comp)
		byGroup[spec.GroupID] = append(byGroup[spec.GroupID], comp)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	windowsByID := make(map[int64]timedOpenRuntimeWindow)
	if len(compiledByID) > 0 {
		wRows, err := c.db.QueryContext(ctx, `
			SELECT w.id, w.campaign_id, w.group_id, w.starts_at, w.ends_at
			FROM marketing_timed_open_windows w
			JOIN marketing_timed_open_schedules s ON s.id = w.schedule_id
			WHERE w.status = 'scheduled'
				AND s.is_closed = false
				AND w.ends_at > $1
				AND w.starts_at < $2
			ORDER BY w.starts_at ASC, w.id ASC
		`, now.Add(-28*time.Hour), now.Add(8*24*time.Hour))
		if err != nil {
			return err
		}
		defer func() { _ = wRows.Close() }()
		for wRows.Next() {
			var w timedOpenRuntimeWindow
			if err := wRows.Scan(&w.ID, &w.CampaignID, &w.GroupID, &w.StartsAt, &w.EndsAt); err != nil {
				return err
			}
			comp, ok := compiledByID[w.CampaignID]
			if !ok || comp.Spec.GroupID != w.GroupID {
				continue
			}
			comp.Windows = append(comp.Windows, w)
			windowsByID[w.ID] = w
		}
		if err := wRows.Err(); err != nil {
			return err
		}
	}

	c.snapshot.Store(&timedOpenRuntimeSnapshot{
		loadedAt:  now,
		campaigns: campaigns,
		byGroup:   byGroup,
		windows:   windowsByID,
	})
	c.clearSubCache()
	return nil
}

// ReplaceSnapshotForTest lets unit tests inject deterministic in-memory state.
func (c *TimedOpenRuntimeCache) ReplaceSnapshotForTest(campaigns map[int64]TimedOpenCampaignSpec, windows []TimedOpenWindowDTO) {
	now := time.Now().UTC()
	compiledByID := make(map[int64]*timedOpenCompiledCampaign, len(campaigns))
	list := make([]*timedOpenCompiledCampaign, 0, len(campaigns))
	byGroup := make(map[int64][]*timedOpenCompiledCampaign)
	for id, spec := range campaigns {
		spec.Normalize()
		comp := compileTimedOpenCampaign(id, spec)
		compiledByID[id] = comp
		list = append(list, comp)
		byGroup[spec.GroupID] = append(byGroup[spec.GroupID], comp)
	}
	slices.SortFunc(list, func(a, b *timedOpenCompiledCampaign) int {
		return int(a.ID - b.ID)
	})
	byWinID := make(map[int64]timedOpenRuntimeWindow, len(windows))
	for _, w := range windows {
		if w.Status != "" && w.Status != TimedOpenWindowStatusScheduled {
			continue
		}
		comp, ok := compiledByID[w.CampaignID]
		if !ok {
			continue
		}
		rw := timedOpenRuntimeWindow{
			ID: w.ID, CampaignID: w.CampaignID, GroupID: w.GroupID,
			StartsAt: w.StartsAt.UTC(), EndsAt: w.EndsAt.UTC(),
		}
		comp.Windows = append(comp.Windows, rw)
		byWinID[rw.ID] = rw
	}
	for _, comp := range list {
		slices.SortFunc(comp.Windows, func(a, b timedOpenRuntimeWindow) int {
			return a.StartsAt.Compare(b.StartsAt)
		})
	}
	c.snapshot.Store(&timedOpenRuntimeSnapshot{
		loadedAt:  now,
		campaigns: list,
		byGroup:   byGroup,
		windows:   byWinID,
	})
	c.clearSubCache()
}

func compileTimedOpenCampaign(id int64, spec TimedOpenCampaignSpec) *timedOpenCompiledCampaign {
	comp := &timedOpenCompiledCampaign{
		ID:            id,
		Spec:          spec,
		Whitelist:     toIDSet(spec.Audience.WhitelistUserIDs),
		Blacklist:     toIDSet(spec.Audience.BlacklistUserIDs),
		SignupSources: toStringSet(spec.Audience.AllowedSignupSources),
		SubGroupIDs:   toIDSet(spec.Audience.SubscriptionGroupIDs),
	}
	return comp
}

func toIDSet(ids []int64) map[int64]struct{} {
	if len(ids) == 0 {
		return nil
	}
	s := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		s[id] = struct{}{}
	}
	return s
}

func toStringSet(values []string) map[string]struct{} {
	if len(values) == 0 {
		return nil
	}
	s := make(map[string]struct{}, len(values))
	for _, v := range values {
		s[v] = struct{}{}
	}
	return s
}

func (c *TimedOpenRuntimeCache) IsGrantWindowActive(grant *TimedOpenGrant, now time.Time) bool {
	if c == nil || grant == nil {
		return false
	}
	nowUTC := now.UTC()
	if !nowUTC.Before(grant.EndsAt.UTC()) {
		return false
	}
	snap := c.snapshot.Load()
	if snap == nil {
		return false
	}
	win, ok := snap.windows[grant.WindowID]
	if !ok || win.CampaignID != grant.CampaignID {
		return false
	}
	return !nowUTC.Before(win.StartsAt) && nowUTC.Before(win.EndsAt)
}

func (c *TimedOpenRuntimeCache) HasAnyCampaignForGroup(groupID int64, now time.Time) bool {
	if c == nil || groupID <= 0 {
		return false
	}
	snap := c.snapshot.Load()
	if snap == nil {
		return false
	}
	for _, comp := range snap.byGroup[groupID] {
		if comp.Spec.StartsAt.UTC().Compare(now.UTC()) <= 0 && now.UTC().Before(comp.Spec.EndsAt.UTC()) {
			return true
		}
	}
	return false
}

// BalanceLookupFunc lets middleware share its single per-request cached balance lookup.
type BalanceLookupFunc func(ctx context.Context, userID int64) (float64, error)

// EvaluateAccess checks runtime gateway admission for a user who lacks permanent
// and subscription access to groupID. It performs zero IO unless optional heavy
// audience filters (require_real_payment, min_balance, subscription_filter) are enabled.
func (c *TimedOpenRuntimeCache) EvaluateAccess(ctx context.Context, user *User, groupID int64, now time.Time, readBalance BalanceLookupFunc) TimedOpenAccessResult {
	if c == nil || user == nil || groupID <= 0 {
		return TimedOpenAccessResult{Decision: TimedOpenDecisionDenied}
	}
	snap := c.snapshot.Load()
	if snap == nil {
		return TimedOpenAccessResult{Decision: TimedOpenDecisionDenied}
	}
	candidates := snap.byGroup[groupID]
	if len(candidates) == 0 {
		return TimedOpenAccessResult{Decision: TimedOpenDecisionDenied}
	}

	nowUTC := now.UTC()
	var closedCandidate *timedOpenCompiledCampaign
	var closedInfo *GroupTimedOpenInfo
	var lastReason string

	for _, comp := range candidates {
		// Strictly enforce overall campaign [StartsAt, EndsAt).
		if nowUTC.Before(comp.Spec.StartsAt.UTC()) || !nowUTC.Before(comp.Spec.EndsAt.UTC()) {
			continue
		}
		ok, reason := c.matchAudience(ctx, user, comp, nowUTC, readBalance)
		if !ok {
			if lastReason == "" {
				lastReason = reason
			}
			continue
		}
		if win, active := activeWindowAt(comp, nowUTC); active {
			info := buildGroupTimedOpenInfo(comp, nowUTC, true)
			return TimedOpenAccessResult{
				Decision: TimedOpenDecisionAllowed,
				Grant: &TimedOpenGrant{
					CampaignID: comp.ID,
					WindowID:   win.ID,
					EndsAt:     win.EndsAt,
				},
				Info: info,
			}
		}
		if closedCandidate == nil {
			closedCandidate = comp
			closedInfo = buildGroupTimedOpenInfo(comp, nowUTC, true)
		}
	}

	if closedCandidate != nil {
		return TimedOpenAccessResult{
			Decision: TimedOpenDecisionClosedWindow,
			Info:     closedInfo,
		}
	}
	return TimedOpenAccessResult{
		Decision: TimedOpenDecisionDenied,
		Reason:   lastReason,
	}
}

// EvaluateBindableGroup returns timed-open metadata if the user can bind groupID
// via an active published campaign. Per confirmed product rules:
//   - Binding is allowed strictly inside [campaign.StartsAt, campaign.EndsAt).
//   - blind_box campaigns allow pre-binding while hiding future window times.
func (c *TimedOpenRuntimeCache) EvaluateBindableGroup(ctx context.Context, user *User, groupID int64, now time.Time, readBalance BalanceLookupFunc) (*GroupTimedOpenInfo, bool) {
	if c == nil || user == nil || groupID <= 0 {
		return nil, false
	}
	snap := c.snapshot.Load()
	if snap == nil {
		return nil, false
	}
	nowUTC := now.UTC()
	for _, comp := range snap.byGroup[groupID] {
		if nowUTC.Before(comp.Spec.StartsAt.UTC()) || !nowUTC.Before(comp.Spec.EndsAt.UTC()) {
			continue
		}
		if !comp.Spec.PrebindAllowed() {
			if _, active := activeWindowAt(comp, nowUTC); !active {
				continue
			}
		}
		ok, _ := c.matchAudience(ctx, user, comp, nowUTC, readBalance)
		if !ok {
			continue
		}
		return buildGroupTimedOpenInfo(comp, nowUTC, true), true
	}
	return nil, false
}

// ListBindableGroups returns map[groupID]*GroupTimedOpenInfo for all groups currently
// bindable via published timed-open campaigns for this user.
func (c *TimedOpenRuntimeCache) ListBindableGroups(ctx context.Context, user *User, now time.Time, readBalance BalanceLookupFunc) map[int64]*GroupTimedOpenInfo {
	out := make(map[int64]*GroupTimedOpenInfo)
	if c == nil || user == nil {
		return out
	}
	snap := c.snapshot.Load()
	if snap == nil {
		return out
	}
	nowUTC := now.UTC()
	for _, comp := range snap.campaigns {
		if nowUTC.Before(comp.Spec.StartsAt.UTC()) || !nowUTC.Before(comp.Spec.EndsAt.UTC()) {
			continue
		}
		if _, exists := out[comp.Spec.GroupID]; exists {
			continue
		}
		if !comp.Spec.PrebindAllowed() {
			if _, active := activeWindowAt(comp, nowUTC); !active {
				continue
			}
		}
		ok, _ := c.matchAudience(ctx, user, comp, nowUTC, readBalance)
		if !ok {
			continue
		}
		out[comp.Spec.GroupID] = buildGroupTimedOpenInfo(comp, nowUTC, true)
	}
	return out
}

func activeWindowAt(comp *timedOpenCompiledCampaign, nowUTC time.Time) (timedOpenRuntimeWindow, bool) {
	for _, w := range comp.Windows {
		if !nowUTC.Before(w.StartsAt) && nowUTC.Before(w.EndsAt) {
			return w, true
		}
	}
	return timedOpenRuntimeWindow{}, false
}

func nextWindowAfter(comp *timedOpenCompiledCampaign, nowUTC time.Time) (timedOpenRuntimeWindow, bool) {
	campaignEnd := comp.Spec.EndsAt.UTC()
	for _, w := range comp.Windows {
		if w.StartsAt.After(nowUTC) && w.StartsAt.Before(campaignEnd) {
			return w, true
		}
	}
	return timedOpenRuntimeWindow{}, false
}

func buildGroupTimedOpenInfo(comp *timedOpenCompiledCampaign, nowUTC time.Time, grantOnly bool) *GroupTimedOpenInfo {
	blind := comp.Spec.VisibilityMode == TimedOpenVisibilityBlindBox
	info := &GroupTimedOpenInfo{
		GrantOnly:    grantOnly,
		CampaignID:   comp.ID,
		CampaignName: comp.Spec.Name,
		BlindBox:     blind,
	}
	if nowUTC.Before(comp.Spec.StartsAt.UTC()) {
		info.Status = TimedOpenStatusPrewarm
		return info
	}
	if !nowUTC.Before(comp.Spec.EndsAt.UTC()) {
		info.Status = TimedOpenStatusEnded
		return info
	}
	if win, active := activeWindowAt(comp, nowUTC); active {
		end := win.EndsAt
		info.Status = TimedOpenStatusOpen
		info.CurrentWindowEndsAt = &end
		return info
	}
	if blind {
		info.Status = TimedOpenStatusBlindBox
		return info
	}
	if next, ok := nextWindowAfter(comp, nowUTC); ok {
		st := next.StartsAt
		en := next.EndsAt
		info.NextWindowStartsAt = &st
		info.NextWindowEndsAt = &en
		loc, err := comp.Spec.Location()
		if err != nil {
			loc = time.UTC
		}
		info.WindowLocation = loc
		if next.StartsAt.In(loc).Format("2006-01-02") == nowUTC.In(loc).Format("2006-01-02") {
			info.Status = TimedOpenStatusUpcoming
		} else {
			info.Status = TimedOpenStatusClosedToday
		}
		return info
	}
	info.Status = TimedOpenStatusClosedToday
	return info
}

func (c *TimedOpenRuntimeCache) matchAudience(ctx context.Context, user *User, comp *timedOpenCompiledCampaign, nowUTC time.Time, readBalance BalanceLookupFunc) (bool, string) {
	aud := comp.Spec.Audience
	// 1. Blacklist always wins.
	if _, blocked := comp.Blacklist[user.ID]; blocked {
		return false, "blacklisted"
	}
	// 2. Whitelist mode only allows explicitly listed users; in other modes whitelist grants bypass.
	_, whitelisted := comp.Whitelist[user.ID]
	if aud.Mode == TimedOpenAudienceModeWhitelist {
		if whitelisted {
			return true, ""
		}
		return false, "not_in_whitelist"
	}
	if whitelisted {
		return true, ""
	}
	// 3. Respect restrict_public_groups isolation unless explicitly enabled.
	if user.RestrictPublicGroups && !aud.IncludeRestrictedPublicUsers {
		return false, "restricted_public_user"
	}
	// Fast path: full-site open with no extra rules -> zero extra IO.
	if aud.Mode == TimedOpenAudienceModeAll {
		return true, ""
	}
	// 4. Zero-IO snapshot checks (account age, signup source, cumulative recharge).
	if aud.MinAccountAgeDays > 0 {
		minAge := time.Duration(aud.MinAccountAgeDays) * 24 * time.Hour
		if user.CreatedAt.IsZero() || nowUTC.Sub(user.CreatedAt.UTC()) < minAge {
			return false, "min_account_age_days"
		}
	}
	if len(comp.SignupSources) > 0 {
		src := normalizeSignupSource(user.SignupSource)
		if _, ok := comp.SignupSources[src]; !ok {
			return false, "signup_source"
		}
	}
	if aud.MinTotalRecharged > 0 && user.TotalRecharged < aud.MinTotalRecharged {
		return false, "min_total_recharged"
	}
	// 5. Optional cached DB check: real external payment (5m cache).
	if aud.RequireRealPayment {
		paid, err := c.hasRealPayment(ctx, user.ID, nowUTC)
		if err != nil {
			slog.Warn("timed_open.real_payment_lookup_failed", "user_id", user.ID, "error", err)
			return false, "require_real_payment"
		}
		if !paid {
			return false, "require_real_payment"
		}
	}
	// 6. Optional balance threshold (reuses per-request cached balance reader when available).
	if aud.MinBalance > 0 {
		bal := user.Balance
		lookup := readBalance
		if lookup == nil {
			lookup = c.balanceReader
		}
		if lookup != nil {
			resolved, err := lookup(ctx, user.ID)
			if err != nil {
				slog.Warn("timed_open.balance_lookup_failed", "user_id", user.ID, "error", err)
				return false, "min_balance"
			}
			bal = resolved
		}
		if bal < aud.MinBalance {
			return false, "min_balance"
		}
	}
	// 7. Optional subscription filter (15s cache).
	if aud.SubscriptionFilter == TimedOpenSubscriptionFilterHasActive || aud.SubscriptionFilter == TimedOpenSubscriptionFilterNoActive {
		hasSub, err := c.hasActiveSubscription(ctx, user.ID, comp.ID, aud.SubscriptionGroupIDs, nowUTC)
		if err != nil {
			slog.Warn("timed_open.subscription_lookup_failed", "user_id", user.ID, "error", err)
			return false, "subscription_filter"
		}
		if aud.SubscriptionFilter == TimedOpenSubscriptionFilterHasActive && !hasSub {
			return false, "subscription_required"
		}
		if aud.SubscriptionFilter == TimedOpenSubscriptionFilterNoActive && hasSub {
			return false, "subscription_excluded"
		}
	}
	return true, ""
}

type timedOpenAudienceEvaluation struct {
	Blacklisted      bool
	Eligible         bool
	IneligibleReason string
	Checks           []TimedOpenEligibilityCheck
}

type timedOpenGroupNameResolver func(groupIDs []int64) []string

// evaluateAudienceDetailed performs a non-short-circuiting evaluation of all
// applicable campaign audience rules for end-user display (ListUserTimedOpenCampaigns),
// keeping the gateway auth hot path (matchAudience) strictly short-circuiting.
func (c *TimedOpenRuntimeCache) evaluateAudienceDetailed(
	ctx context.Context,
	user *User,
	comp *timedOpenCompiledCampaign,
	nowUTC time.Time,
	readBalance BalanceLookupFunc,
	resolveGroupNames timedOpenGroupNameResolver,
) timedOpenAudienceEvaluation {
	aud := comp.Spec.Audience

	// 1. Blacklist always wins; user-facing list hides blacklisted campaigns.
	if _, blocked := comp.Blacklist[user.ID]; blocked {
		return timedOpenAudienceEvaluation{
			Blacklisted:      true,
			Eligible:         false,
			IneligibleReason: "blacklisted",
		}
	}

	// 2. Whitelist handling matches runtime semantics without exposing user IDs.
	_, whitelisted := comp.Whitelist[user.ID]
	if aud.Mode == TimedOpenAudienceModeWhitelist {
		if whitelisted {
			return timedOpenAudienceEvaluation{Eligible: true}
		}
		return timedOpenAudienceEvaluation{
			Eligible:         false,
			IneligibleReason: "not_in_whitelist",
			Checks: []TimedOpenEligibilityCheck{
				{Code: "not_in_whitelist", Passed: false},
			},
		}
	}
	if whitelisted {
		return timedOpenAudienceEvaluation{Eligible: true}
	}

	checks := make([]TimedOpenEligibilityCheck, 0, 7)

	// 3. Restricted public groups isolation (only added when it blocks the user).
	if user.RestrictPublicGroups && !aud.IncludeRestrictedPublicUsers {
		checks = append(checks, TimedOpenEligibilityCheck{
			Code:   "restricted_public_user",
			Passed: false,
		})
	}

	// 4. Filtered-mode rules: evaluate EVERY enabled condition without short-circuiting.
	if aud.Mode == TimedOpenAudienceModeFiltered {
		if aud.MinAccountAgeDays > 0 {
			reqDays := aud.MinAccountAgeDays
			curDays := 0
			passed := false
			if !user.CreatedAt.IsZero() {
				elapsed := nowUTC.Sub(user.CreatedAt.UTC())
				if elapsed > 0 {
					curDays = int(elapsed / (24 * time.Hour))
				}
				passed = elapsed >= time.Duration(reqDays)*24*time.Hour
			}
			checks = append(checks, TimedOpenEligibilityCheck{
				Code:         "min_account_age_days",
				Passed:       passed,
				RequiredDays: &reqDays,
				CurrentDays:  &curDays,
			})
		}

		if len(comp.SignupSources) > 0 {
			src := normalizeSignupSource(user.SignupSource)
			_, passed := comp.SignupSources[src]
			checks = append(checks, TimedOpenEligibilityCheck{
				Code:           "signup_source",
				Passed:         passed,
				AllowedSources: slices.Clone(aud.AllowedSignupSources),
				CurrentSource:  src,
			})
		}

		if aud.MinTotalRecharged > 0 {
			reqAmt := aud.MinTotalRecharged
			curAmt := user.TotalRecharged
			checks = append(checks, TimedOpenEligibilityCheck{
				Code:           "min_total_recharged",
				Passed:         curAmt >= reqAmt,
				RequiredAmount: &reqAmt,
				CurrentAmount:  &curAmt,
			})
		}

		if aud.RequireRealPayment {
			paid, err := c.hasRealPayment(ctx, user.ID, nowUTC)
			if err != nil {
				slog.Warn("timed_open.real_payment_lookup_failed", "user_id", user.ID, "error", err)
				paid = false
			}
			checks = append(checks, TimedOpenEligibilityCheck{
				Code:   "require_real_payment",
				Passed: paid,
			})
		}

		if aud.MinBalance > 0 {
			reqAmt := aud.MinBalance
			bal := user.Balance
			balKnown := true
			lookup := readBalance
			if lookup == nil {
				lookup = c.balanceReader
			}
			if lookup != nil {
				resolved, err := lookup(ctx, user.ID)
				if err != nil {
					slog.Warn("timed_open.balance_lookup_failed", "user_id", user.ID, "error", err)
					balKnown = false
				} else {
					bal = resolved
				}
			}
			chk := TimedOpenEligibilityCheck{
				Code:           "min_balance",
				Passed:         balKnown && bal >= reqAmt,
				RequiredAmount: &reqAmt,
			}
			if balKnown {
				curAmt := bal
				chk.CurrentAmount = &curAmt
			}
			checks = append(checks, chk)
		}

		if aud.SubscriptionFilter == TimedOpenSubscriptionFilterHasActive || aud.SubscriptionFilter == TimedOpenSubscriptionFilterNoActive {
			var groupNames []string
			if len(aud.SubscriptionGroupIDs) > 0 && resolveGroupNames != nil {
				groupNames = resolveGroupNames(aud.SubscriptionGroupIDs)
			}
			hasSub, err := c.hasActiveSubscription(ctx, user.ID, comp.ID, aud.SubscriptionGroupIDs, nowUTC)
			if err != nil {
				slog.Warn("timed_open.subscription_lookup_failed", "user_id", user.ID, "error", err)
				checks = append(checks, TimedOpenEligibilityCheck{
					Code:                   "subscription_filter",
					Passed:                 false,
					SubscriptionGroupNames: groupNames,
				})
			} else if aud.SubscriptionFilter == TimedOpenSubscriptionFilterHasActive {
				checks = append(checks, TimedOpenEligibilityCheck{
					Code:                   "subscription_required",
					Passed:                 hasSub,
					SubscriptionGroupNames: groupNames,
				})
			} else {
				checks = append(checks, TimedOpenEligibilityCheck{
					Code:                   "subscription_excluded",
					Passed:                 !hasSub,
					SubscriptionGroupNames: groupNames,
				})
			}
		}
	}

	eligible := true
	firstReason := ""
	for _, chk := range checks {
		if !chk.Passed {
			eligible = false
			if firstReason == "" {
				firstReason = chk.Code
			}
		}
	}

	if len(checks) == 0 {
		checks = nil
	}
	return timedOpenAudienceEvaluation{
		Eligible:         eligible,
		IneligibleReason: firstReason,
		Checks:           checks,
	}
}

func normalizeSignupSource(s string) string {
	out := ""
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch >= 'A' && ch <= 'Z' {
			ch += 'a' - 'A'
		}
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
			continue
		}
		out += string(ch)
	}
	return out
}

func (c *TimedOpenRuntimeCache) hasRealPayment(ctx context.Context, userID int64, now time.Time) (bool, error) {
	if v, ok := c.realPayCache.Load(userID); ok {
		if e, ok := v.(timedOpenBoolCacheEntry); ok && now.Before(e.expiresAt) {
			return e.value, nil
		}
	}
	if c.db == nil {
		return false, nil
	}
	// Preserve marketing_first_payments's balance-only first-recharge semantics for
	// token benefit packs while allowing timed-open real-payment checks to count
	// both completed external balance and subscription orders (indexed by user_id).
	var exists bool
	if err := c.db.QueryRowContext(ctx, `
		SELECT (
			EXISTS(SELECT 1 FROM marketing_first_payments WHERE user_id = $1)
			OR EXISTS(
				SELECT 1 FROM payment_orders
				WHERE user_id = $1
					AND order_type IN ('balance', 'subscription')
					AND status = 'COMPLETED'
					AND completed_at IS NOT NULL
					AND pay_amount > 0
					AND paid_at IS NOT NULL
					AND payment_type <> 'balance'
					AND trim(payment_trade_no) <> ''
					AND trim(out_trade_no) <> ''
			)
		)
	`, userID).Scan(&exists); err != nil {
		return false, err
	}
	c.realPayCache.Store(userID, timedOpenBoolCacheEntry{value: exists, expiresAt: now.Add(5 * time.Minute)})
	return exists, nil
}

// InvalidateRealPaymentCache evicts a single user's real-payment cache entry
// after payment fulfillment completes so eligibility updates immediately.
func (c *TimedOpenRuntimeCache) InvalidateRealPaymentCache(userID int64) {
	if c == nil || userID <= 0 {
		return
	}
	c.realPayCache.Delete(userID)
}

// InvalidateUserSubscriptionCache evicts cached subscription filter entries for userID.
func (c *TimedOpenRuntimeCache) InvalidateUserSubscriptionCache(userID int64) {
	if c == nil || userID <= 0 {
		return
	}
	c.subCache.Range(func(k, _ any) bool {
		if sk, ok := k.(timedOpenSubCacheKey); ok && sk.userID == userID {
			c.subCache.Delete(k)
		}
		return true
	})
}

type timedOpenSubCacheKey struct {
	userID      int64
	campaignID  int64
	groupIDsKey string
}

func canonicalSortedIDsKey(ids []int64) string {
	if len(ids) == 0 {
		return ""
	}
	sorted := slices.Clone(ids)
	slices.Sort(sorted)
	return pqInt64ArrayLiteral(sorted)
}

func (c *TimedOpenRuntimeCache) hasActiveSubscription(ctx context.Context, userID, campaignID int64, groupIDs []int64, now time.Time) (bool, error) {
	key := timedOpenSubCacheKey{
		userID:      userID,
		campaignID:  campaignID,
		groupIDsKey: canonicalSortedIDsKey(groupIDs),
	}
	if v, ok := c.subCache.Load(key); ok {
		if e, ok := v.(timedOpenBoolCacheEntry); ok && now.Before(e.expiresAt) {
			return e.value, nil
		}
	}
	if c.db == nil {
		return false, nil
	}
	var exists bool
	var err error
	if len(groupIDs) > 0 {
		err = c.db.QueryRowContext(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM user_subscriptions us
				WHERE us.user_id = $1
					AND us.deleted_at IS NULL
					AND us.status = 'active'
					AND us.expires_at > now()
					AND (
						us.group_id = ANY($2)
						OR EXISTS (
							SELECT 1 FROM user_subscription_groups usg
							WHERE usg.subscription_id = us.id
								AND usg.group_id = ANY($2)
						)
					)
			)
		`, userID, pqInt64ArrayLiteral(groupIDs)).Scan(&exists)
	} else {
		err = c.db.QueryRowContext(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM user_subscriptions us
				WHERE us.user_id = $1
					AND us.deleted_at IS NULL
					AND us.status = 'active'
					AND us.expires_at > now()
			)
		`, userID).Scan(&exists)
	}
	if err != nil {
		return false, err
	}
	c.subCache.Store(key, timedOpenBoolCacheEntry{value: exists, expiresAt: now.Add(15 * time.Second)})
	return exists, nil
}

func (c *TimedOpenRuntimeCache) clearSubCache() {
	if c == nil {
		return
	}
	c.subCache.Range(func(k, _ any) bool { c.subCache.Delete(k); return true })
}

// ClearAudienceCaches drops ephemeral audience caches (used by tests and admin actions).
func (c *TimedOpenRuntimeCache) ClearAudienceCaches() {
	if c == nil {
		return
	}
	c.realPayCache.Range(func(k, _ any) bool { c.realPayCache.Delete(k); return true })
	c.clearSubCache()
}
