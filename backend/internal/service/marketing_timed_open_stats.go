package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type TimedOpenWindowStatsDTO struct {
	WindowID           int64     `json:"window_id"`
	ScheduleDate       string    `json:"schedule_date"`
	StartsAt           time.Time `json:"starts_at"`
	EndsAt             time.Time `json:"ends_at"`
	Status             string    `json:"status"`
	GrantedRequests    int64     `json:"granted_requests"`
	GrantedUsers       int64     `json:"granted_users"`
	GrantedActualUSD   float64   `json:"granted_actual_usd"`
	GrantedOriginalUSD float64   `json:"granted_original_usd"`
	GrantedTokens      int64     `json:"granted_tokens"`
	BaselineRequests   int64     `json:"baseline_requests"`
	BaselineUsers      int64     `json:"baseline_users"`
	BaselineActualUSD  float64   `json:"baseline_actual_usd"`
}

type TimedOpenStatsSummaryDTO struct {
	CampaignID         int64   `json:"campaign_id"`
	CampaignName       string  `json:"campaign_name"`
	GroupID            int64   `json:"group_id"`
	GroupName          string  `json:"group_name"`
	GrantedRequests    int64   `json:"granted_requests"`
	GrantedUsers       int64   `json:"granted_users"`
	GrantedActualUSD   float64 `json:"granted_actual_usd"`
	GrantedOriginalUSD float64 `json:"granted_original_usd"`
	GrantedTokens      int64   `json:"granted_tokens"`
	BaselineRequests   int64   `json:"baseline_requests"`
	BaselineUsers      int64   `json:"baseline_users"`
	BaselineActualUSD  float64 `json:"baseline_actual_usd"`
}

type TimedOpenStatsResponse struct {
	Summary TimedOpenStatsSummaryDTO  `json:"summary"`
	Windows []TimedOpenWindowStatsDTO `json:"windows"`
}

// GetTimedOpenStats returns dual-track stats for a group_timed_open campaign:
//   - Granted (net incremental): usage_logs WHERE timed_open_campaign_id = campaignID
//   - Baseline (existing permanent/subscription users during the same windows):
//     usage_logs WHERE group_id = w.group_id AND timed_open_campaign_id IS NULL
func (m *MarketingService) GetTimedOpenStats(ctx context.Context, campaignID int64, fromDate, toDate string) (*TimedOpenStatsResponse, error) {
	if campaignID <= 0 {
		return nil, invalidTimedOpen("campaign_id is required")
	}
	var ctype string
	var rawSpec, rawPublished []byte
	if err := m.db.QueryRowContext(ctx,
		`SELECT campaign_type, spec, published FROM marketing_campaigns WHERE id = $1`, campaignID,
	).Scan(&ctype, &rawSpec, &rawPublished); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, invalidTimedOpen("Campaign not found")
		}
		return nil, err
	}
	if ctype != CampaignTypeGroupTimedOpen {
		return nil, invalidTimedOpen("Campaign is not group_timed_open")
	}
	var spec TimedOpenCampaignSpec
	payload := rawPublished
	if len(payload) == 0 || string(payload) == "null" {
		payload = rawSpec
	}
	if err := json.Unmarshal(payload, &spec); err != nil {
		return nil, fmt.Errorf("decode timed open spec: %w", err)
	}
	spec.Normalize()
	loc, err := spec.Location()
	if err != nil {
		loc = time.UTC
	}
	nowLocal := timedOpenCalendarDate(time.Now().In(loc))
	if strings.TrimSpace(fromDate) == "" {
		fromDate = nowLocal.AddDate(0, 0, -14).Format("2006-01-02")
	}
	if strings.TrimSpace(toDate) == "" {
		toDate = nowLocal.AddDate(0, 0, 1).Format("2006-01-02")
	}
	fromDay, err := time.Parse(time.DateOnly, strings.TrimSpace(fromDate))
	if err != nil {
		return nil, invalidTimedOpen("from must be YYYY-MM-DD")
	}
	toDay, err := time.Parse(time.DateOnly, strings.TrimSpace(toDate))
	if err != nil {
		return nil, invalidTimedOpen("to must be YYYY-MM-DD")
	}
	// Historical windows may have been published in a different timezone.
	// Keep the index bounds wide enough for UTC+14 through UTC-12 and an
	// overnight spill. The exact filter is the original schedule_date below.
	rangeStart := fromDay.Add(-14 * time.Hour)
	usageUpperBound := toDay.AddDate(0, 0, 2).Add(12 * time.Hour)

	var groupName string
	_ = m.db.QueryRowContext(ctx, `SELECT name FROM groups WHERE id = $1`, spec.GroupID).Scan(&groupName)

	resp := &TimedOpenStatsResponse{
		Summary: TimedOpenStatsSummaryDTO{
			CampaignID:   campaignID,
			CampaignName: spec.Name,
			GroupID:      spec.GroupID,
			GroupName:    groupName,
		},
		Windows: []TimedOpenWindowStatsDTO{},
	}

	// Net incremental summary aligned to the selected schedule_date range while
	// keeping the bounding created_at predicate to leverage idx_usage_logs_timed_open_campaign_created.
	if err := m.db.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COUNT(DISTINCT ul.user_id),
		       COALESCE(SUM(ul.actual_cost), 0),
		       COALESCE(SUM(ul.total_cost), 0),
		       COALESCE(SUM(ul.input_tokens + ul.output_tokens), 0)
		FROM usage_logs ul
		JOIN marketing_timed_open_windows w
		  ON w.campaign_id = ul.timed_open_campaign_id
		 AND w.id = ul.timed_open_window_id
		JOIN marketing_timed_open_schedules s
		  ON s.id = w.schedule_id
		WHERE ul.timed_open_campaign_id = $1
		  AND ul.created_at >= $2
		  AND ul.created_at < $3
		  AND s.schedule_date >= $4::date
		  AND s.schedule_date <= $5::date
	`, campaignID, rangeStart, usageUpperBound, fromDate, toDate).Scan(
		&resp.Summary.GrantedRequests,
		&resp.Summary.GrantedUsers,
		&resp.Summary.GrantedActualUSD,
		&resp.Summary.GrantedOriginalUSD,
		&resp.Summary.GrantedTokens,
	); err != nil {
		return nil, err
	}

	// Deduplicated baseline metrics across the same scheduled windows (no double counting when windows overlap).
	if err := m.db.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COUNT(DISTINCT ul.user_id),
		       COALESCE(SUM(ul.actual_cost), 0)
		FROM usage_logs ul
		WHERE ul.group_id = $1
		  AND ul.timed_open_campaign_id IS NULL
		  AND ul.created_at >= $2
		  AND ul.created_at < $3
		  AND EXISTS (
		      SELECT 1
		      FROM marketing_timed_open_windows w
		      JOIN marketing_timed_open_schedules s ON s.id = w.schedule_id
		      WHERE w.campaign_id = $4
		        AND s.schedule_date >= $5::date
		        AND s.schedule_date <= $6::date
		        AND ul.created_at >= w.starts_at
		        AND ul.created_at < w.ends_at
		  )
	`, spec.GroupID, rangeStart, usageUpperBound, campaignID, fromDate, toDate).Scan(
		&resp.Summary.BaselineRequests,
		&resp.Summary.BaselineUsers,
		&resp.Summary.BaselineActualUSD,
	); err != nil {
		return nil, err
	}

	// Per-window dual-track comparison.
	rows, err := m.db.QueryContext(ctx, `
		SELECT w.id,
		       s.schedule_date::text,
		       w.starts_at,
		       w.ends_at,
		       w.status,
		       COALESCE(g.req_cnt, 0),
		       COALESCE(g.usr_cnt, 0),
		       COALESCE(g.actual_usd, 0),
		       COALESCE(g.orig_usd, 0),
		       COALESCE(g.tokens, 0),
		       COALESCE(b.req_cnt, 0),
		       COALESCE(b.usr_cnt, 0),
		       COALESCE(b.actual_usd, 0)
		FROM marketing_timed_open_windows w
		JOIN marketing_timed_open_schedules s ON s.id = w.schedule_id
		LEFT JOIN LATERAL (
			SELECT COUNT(*) AS req_cnt,
			       COUNT(DISTINCT ul.user_id) AS usr_cnt,
			       SUM(ul.actual_cost) AS actual_usd,
			       SUM(ul.total_cost) AS orig_usd,
			       SUM(ul.input_tokens + ul.output_tokens) AS tokens
			FROM usage_logs ul
			WHERE ul.timed_open_campaign_id = w.campaign_id
			  AND ul.timed_open_window_id = w.id
		) g ON true
		LEFT JOIN LATERAL (
			SELECT COUNT(*) AS req_cnt,
			       COUNT(DISTINCT ul.user_id) AS usr_cnt,
			       SUM(ul.actual_cost) AS actual_usd
			FROM usage_logs ul
			WHERE ul.group_id = w.group_id
			  AND ul.timed_open_campaign_id IS NULL
			  AND ul.created_at >= w.starts_at
			  AND ul.created_at < w.ends_at
		) b ON true
		WHERE w.campaign_id = $1
		  AND s.schedule_date >= $2::date
		  AND s.schedule_date <= $3::date
		ORDER BY w.starts_at DESC, w.id DESC
		LIMIT 200
	`, campaignID, fromDate, toDate)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var w TimedOpenWindowStatsDTO
		if err := rows.Scan(
			&w.WindowID, &w.ScheduleDate, &w.StartsAt, &w.EndsAt, &w.Status,
			&w.GrantedRequests, &w.GrantedUsers, &w.GrantedActualUSD, &w.GrantedOriginalUSD, &w.GrantedTokens,
			&w.BaselineRequests, &w.BaselineUsers, &w.BaselineActualUSD,
		); err != nil {
			return nil, err
		}
		resp.Windows = append(resp.Windows, w)
	}
	return resp, rows.Err()
}

// UserTimedOpenItem represents a group_timed_open campaign card returned to end users.
// Strict blind-box guarantee: when blind_box && status != open, future times are nil.
type UserTimedOpenItem struct {
	CampaignID          int64                         `json:"campaign_id"`
	Name                string                        `json:"name"`
	Description         string                        `json:"description,omitempty"`
	GroupID             int64                         `json:"group_id"`
	GroupName           string                        `json:"group_name"`
	GroupPlatform       string                        `json:"group_platform"`
	RateMultiplier      float64                       `json:"rate_multiplier"`
	Timezone            string                        `json:"timezone"`
	VisibilityMode      string                        `json:"visibility_mode"`
	BlindBox            bool                          `json:"blind_box"`
	Status              string                        `json:"status"`
	StartsAt            time.Time                     `json:"starts_at"`
	EndsAt              time.Time                     `json:"ends_at"`
	AllowPrebind        bool                          `json:"allow_prebind"`
	CanBindNow          bool                          `json:"can_bind_now"`
	AlreadyPermanent    bool                          `json:"already_permanent"`
	Eligible            bool                          `json:"eligible"`
	IneligibleReason    string                        `json:"ineligible_reason,omitempty"`
	EligibilityChecks   []TimedOpenEligibilityCheck   `json:"eligibility_checks,omitempty"`
	CurrentWindowEndsAt *time.Time                    `json:"current_window_ends_at"`
	NextWindowStartsAt  *time.Time                    `json:"next_window_starts_at"`
	NextWindowEndsAt    *time.Time                    `json:"next_window_ends_at"`
	TodayWindows        []TimedOpenMaterializedWindow `json:"today_windows"`
	BoundKeyIDs         []int64                       `json:"bound_key_ids"`
	BoundKeyNames       []string                      `json:"bound_key_names"`
}

// ListUserTimedOpenCampaigns returns visible published group_timed_open campaigns for userID.
func (m *MarketingService) ListUserTimedOpenCampaigns(ctx context.Context, userID int64, readBalance BalanceLookupFunc) ([]UserTimedOpenItem, error) {
	if m == nil || m.timedOpen == nil || m.keys == nil || userID <= 0 {
		return []UserTimedOpenItem{}, nil
	}
	user, err := m.keys.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	permGroups, err := m.keys.GetPermanentAvailableGroups(ctx, userID)
	if err != nil {
		return nil, err
	}
	permSet := make(map[int64]bool, len(permGroups))
	for _, g := range permGroups {
		permSet[g.ID] = true
	}

	// Preload user's active API keys once to show already bound keys per campaign group.
	type keyRef struct {
		id       int64
		name     string
		groupIDs []int64
	}
	var userKeys []keyRef
	if allKeys, listErr := m.keys.apiKeyRepo.SearchAPIKeys(ctx, userID, "", 200); listErr == nil {
		for _, k := range allKeys {
			if k.Status == StatusAPIKeyDisabled {
				continue
			}
			userKeys = append(userKeys, keyRef{id: k.ID, name: k.Name, groupIDs: k.BoundGroupIDs()})
		}
	}

	snap := m.timedOpen.snapshot.Load()
	if snap == nil || len(snap.campaigns) == 0 {
		return []UserTimedOpenItem{}, nil
	}

	nowUTC := time.Now().UTC()
	groupNameCache := make(map[int64]string)
	resolveGroupNames := func(groupIDs []int64) []string {
		if len(groupIDs) == 0 {
			return nil
		}
		names := make([]string, 0, len(groupIDs))
		for _, gid := range groupIDs {
			if name, ok := groupNameCache[gid]; ok {
				names = append(names, name)
				continue
			}
			label := fmt.Sprintf("#%d", gid)
			if g, err := m.keys.groupRepo.GetByIDLite(ctx, gid); err == nil && g != nil && strings.TrimSpace(g.Name) != "" {
				label = strings.TrimSpace(g.Name)
			}
			groupNameCache[gid] = label
			names = append(names, label)
		}
		return names
	}

	out := make([]UserTimedOpenItem, 0, len(snap.campaigns))
	for _, comp := range snap.campaigns {
		// Show campaigns inside [StartsAt - preview_ahead_hours, EndsAt).
		previewStart := comp.Spec.StartsAt.UTC().Add(-time.Duration(comp.Spec.PreviewAheadHours) * time.Hour)
		if nowUTC.Before(previewStart) || !nowUTC.Before(comp.Spec.EndsAt.UTC()) {
			continue
		}
		// Blacklisted users do not see the campaign card in user-facing lists.
		if _, blocked := comp.Blacklist[user.ID]; blocked {
			continue
		}
		group, gErr := m.keys.groupRepo.GetByIDLite(ctx, comp.Spec.GroupID)
		if gErr != nil || group == nil || !group.IsActive() {
			continue
		}
		groupNameCache[group.ID] = group.Name

		eval := m.timedOpen.evaluateAudienceDetailed(ctx, user, comp, nowUTC, readBalance, resolveGroupNames)
		if eval.Blacklisted {
			continue
		}
		alreadyPermanent := permSet[group.ID]
		info := buildGroupTimedOpenInfo(comp, nowUTC, !alreadyPermanent)
		inCampaign := !nowUTC.Before(comp.Spec.StartsAt.UTC()) && nowUTC.Before(comp.Spec.EndsAt.UTC())
		canBind := alreadyPermanent
		if !canBind && eval.Eligible && inCampaign {
			if comp.Spec.PrebindAllowed() || info.Status == TimedOpenStatusOpen {
				canBind = true
			}
		}

		todayWins := make([]TimedOpenMaterializedWindow, 0)
		// Never expose scheduled future window times in blind_box mode.
		if !info.BlindBox {
			loc, locErr := comp.Spec.Location()
			if locErr != nil {
				loc = time.UTC
			}
			todayStr := nowUTC.In(loc).Format("2006-01-02")
			for _, w := range comp.Windows {
				wDate := w.StartsAt.In(loc).Format("2006-01-02")
				wEndDate := w.EndsAt.Add(-time.Nanosecond).In(loc).Format("2006-01-02")
				if wDate == todayStr || wEndDate == todayStr {
					todayWins = append(todayWins, TimedOpenMaterializedWindow{StartsAt: w.StartsAt, EndsAt: w.EndsAt})
				}
			}
		} else if info.Status == TimedOpenStatusOpen && info.CurrentWindowEndsAt != nil {
			if active, ok := activeWindowAt(comp, nowUTC); ok {
				todayWins = append(todayWins, TimedOpenMaterializedWindow{StartsAt: active.StartsAt, EndsAt: active.EndsAt})
			}
		}

		var boundIDs []int64
		var boundNames []string
		for _, k := range userKeys {
			for _, gid := range k.groupIDs {
				if gid == group.ID {
					boundIDs = append(boundIDs, k.id)
					boundNames = append(boundNames, k.name)
					break
				}
			}
		}
		if boundIDs == nil {
			boundIDs = []int64{}
		}
		if boundNames == nil {
			boundNames = []string{}
		}

		out = append(out, UserTimedOpenItem{
			CampaignID:          comp.ID,
			Name:                comp.Spec.Name,
			Description:         comp.Spec.Description,
			GroupID:             group.ID,
			GroupName:           group.Name,
			GroupPlatform:       group.Platform,
			RateMultiplier:      group.RateMultiplier,
			Timezone:            comp.Spec.Timezone,
			VisibilityMode:      comp.Spec.VisibilityMode,
			BlindBox:            info.BlindBox,
			Status:              info.Status,
			StartsAt:            comp.Spec.StartsAt,
			EndsAt:              comp.Spec.EndsAt,
			AllowPrebind:        comp.Spec.PrebindAllowed(),
			CanBindNow:          canBind,
			AlreadyPermanent:    alreadyPermanent,
			Eligible:            eval.Eligible,
			IneligibleReason:    eval.IneligibleReason,
			EligibilityChecks:   eval.Checks,
			CurrentWindowEndsAt: info.CurrentWindowEndsAt,
			NextWindowStartsAt:  info.NextWindowStartsAt,
			NextWindowEndsAt:    info.NextWindowEndsAt,
			TodayWindows:        todayWins,
			BoundKeyIDs:         boundIDs,
			BoundKeyNames:       boundNames,
		})
	}
	return out, nil
}
