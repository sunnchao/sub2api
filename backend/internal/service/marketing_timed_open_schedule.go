package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"
)

type TimedOpenWindowDTO struct {
	ID         int64     `json:"id"`
	ScheduleID int64     `json:"schedule_id"`
	CampaignID int64     `json:"campaign_id"`
	GroupID    int64     `json:"group_id"`
	StartsAt   time.Time `json:"starts_at"`
	EndsAt     time.Time `json:"ends_at"`
	Status     string    `json:"status"`
}

type TimedOpenScheduleDTO struct {
	ID           int64                `json:"id"`
	CampaignID   int64                `json:"campaign_id"`
	ScheduleDate string               `json:"schedule_date"`
	Timezone     string               `json:"timezone"`
	Source       string               `json:"source"`
	Seed         *int64               `json:"seed,omitempty"`
	IsClosed     bool                 `json:"is_closed"`
	Locked       bool                 `json:"locked"`
	GeneratedAt  time.Time            `json:"generated_at"`
	UpdatedAt    time.Time            `json:"updated_at"`
	Windows      []TimedOpenWindowDTO `json:"windows"`
}

// loadPublishedTimedOpenSpec reads the published spec for a group_timed_open campaign.
func loadTimedOpenCampaignRow(ctx context.Context, tx *sql.Tx, campaignID int64, forUpdate bool) (status string, spec TimedOpenCampaignSpec, err error) {
	lockClause := ""
	if forUpdate {
		lockClause = " FOR UPDATE"
	}
	var ctype string
	var rawSpec, rawPublished []byte
	q := `SELECT campaign_type, status, spec, published FROM marketing_campaigns WHERE id = $1` + lockClause
	if scanErr := tx.QueryRowContext(ctx, q, campaignID).Scan(&ctype, &status, &rawSpec, &rawPublished); scanErr != nil {
		return "", TimedOpenCampaignSpec{}, scanErr
	}
	if ctype != CampaignTypeGroupTimedOpen {
		return "", TimedOpenCampaignSpec{}, invalidTimedOpen("Campaign is not of type group_timed_open")
	}
	payload := rawPublished
	if len(payload) == 0 || string(payload) == "null" {
		payload = rawSpec
	}
	if unmarshalErr := json.Unmarshal(payload, &spec); unmarshalErr != nil {
		return "", TimedOpenCampaignSpec{}, fmt.Errorf("decode timed open spec: %w", unmarshalErr)
	}
	spec.Normalize()
	return status, spec, nil
}

func scheduleAheadDays(spec TimedOpenCampaignSpec) int {
	if spec.ScheduleMode == TimedOpenScheduleModeAutoRandom {
		return spec.RandomRule.GenerateAheadDays
	}
	return 14
}

// All writers hold the campaign row FOR UPDATE. Publish passes the previous
// live rule (zero on first publication) to reconcile existing dates. Sweeps
// pass nil and only fill gaps.
func ensureTimedOpenSchedulesTx(ctx context.Context, tx *sql.Tx, campaignID int64, spec TimedOpenCampaignSpec, now time.Time, previous *TimedOpenCampaignSpec) (bool, error) {
	publish := previous != nil
	loc, err := spec.Location()
	if err != nil {
		return false, err
	}
	local := now.In(loc)
	today := timedOpenCalendarDate(local)
	yesterday := today.AddDate(0, 0, -1)
	ahead := scheduleAheadDays(spec)
	firstDate := yesterday.Format(time.DateOnly)
	lastDate := today.AddDate(0, 0, ahead).Format(time.DateOnly)
	if publish {
		// A change across the date line can shift the local date by two days.
		// Include the previous night in the old zone, even on a repair publish.
		firstDate = yesterday.AddDate(0, 0, -2).Format(time.DateOnly)
		// A shorter generation horizon must not leave older future rules live.
		lastDate = "infinity"
	}
	rows, err := readTimedOpenSchedules(ctx, tx, campaignID, firstDate, lastDate, false)
	if err != nil {
		return false, err
	}
	days := make(map[string]TimedOpenScheduleDTO, len(rows))
	for _, row := range rows {
		days[row.ScheduleDate] = row
	}
	firstCampaignDay := timedOpenCalendarDate(spec.StartsAt.In(loc))
	lastCampaignDay := timedOpenCalendarDate(spec.EndsAt.Add(-time.Nanosecond).In(loc))
	for offset := -1; offset <= ahead; offset++ {
		day := today.AddDate(0, 0, offset)
		if day.Before(firstCampaignDay) || day.After(lastCampaignDay) {
			continue
		}
		date := day.Format(time.DateOnly)
		if _, ok := days[date]; !ok {
			days[date] = TimedOpenScheduleDTO{CampaignID: campaignID, ScheduleDate: date}
		}
	}

	changed := false
	for date, row := range days {
		if row.Locked || (row.ID != 0 && !publish) {
			continue
		}
		day, err := time.Parse(time.DateOnly, date)
		if err != nil {
			return false, err
		}
		if publish && !day.Before(yesterday) && !day.After(today) && len(row.Windows) > 0 {
			if err := recoverLegacyTimedOpenClose(ctx, tx, *previous, &row, day, now); err != nil {
				return false, err
			}
		}
		if day.Before(today) {
			// Leave historical intervals intact. Only an unexpired overnight
			// interval from the old zone could still grant access this far back.
			row.Windows = slices.DeleteFunc(row.Windows, func(w TimedOpenWindowDTO) bool { return !w.EndsAt.After(now) })
			if day.Before(yesterday) && len(row.Windows) == 0 {
				continue
			}
		}
		// Replaying a stored seed applies the new constraints without rerolling
		// on repeated publishes, name changes or manual single-day regeneration.
		preview, err := GenerateDailyWindows(spec, day, row.Seed)
		if err != nil {
			return false, err
		}
		if day.Before(today) {
			preview.Windows = slices.DeleteFunc(preview.Windows, func(w TimedOpenMaterializedWindow) bool { return !w.EndsAt.After(now) })
			if len(row.Windows) == 0 && len(preview.Windows) == 0 {
				// A random draw may miss the remaining overnight range. Persist its
				// seed too, or each sweep could retry until it opens a window.
				if preview.Seed == nil || row.Seed != nil || !spec.RandomRule.canSpillInto(local) {
					continue
				}
			}
		}
		updated, err := syncTimedOpenDayTx(ctx, tx, row, preview, spec.GroupID)
		if err != nil {
			return false, err
		}
		changed = changed || updated
	}
	return changed, nil
}

// Before migration 280 a close shortened ends_at without recording the planned
// end. Recover it only for a still-live original interval with a matching audit
// timestamp. A stale shorter window without that audit must still be repaired.
func recoverLegacyTimedOpenClose(ctx context.Context, tx *sql.Tx, previous TimedOpenCampaignSpec, row *TimedOpenScheduleDTO, day, now time.Time) error {
	if previous.GroupID == 0 || (previous.ScheduleMode == TimedOpenScheduleModeAutoRandom && row.Seed == nil) {
		return nil
	}
	plan, err := GenerateDailyWindows(previous, day, row.Seed)
	if err != nil {
		// A legacy rule that cannot be replayed should not block a corrected draft.
		return nil
	}
	for i := range row.Windows {
		w := &row.Windows[i]
		if w.GroupID != previous.GroupID || w.EndsAt.After(now) {
			continue
		}
		match := slices.IndexFunc(plan.Windows, func(p TimedOpenMaterializedWindow) bool {
			return p.EndsAt.After(now) && p.StartsAt.Sub(w.StartsAt).Abs() < time.Microsecond
		})
		if match < 0 {
			continue
		}
		err := tx.QueryRowContext(ctx, `
			UPDATE marketing_timed_open_windows w SET scheduled_ends_at=$2
			WHERE w.id=$1 AND w.scheduled_ends_at IS NULL AND EXISTS (
				SELECT 1 FROM marketing_audit a
				WHERE a.target=w.campaign_id AND a.action='timed_open_emergency'
					AND a.after_value->>'mode'='close_now'
					AND (a.after_value->>'closed_at')::timestamptz
						BETWEEN w.ends_at - interval '1 microsecond' AND w.ends_at + interval '1 microsecond'
			) RETURNING scheduled_ends_at
		`, w.ID, plan.Windows[match].EndsAt).Scan(&w.EndsAt)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	return nil
}

func (r TimedOpenRandomRule) canSpillInto(local time.Time) bool {
	_, end, err := parseTimeRangeSpan(TimedOpenTimeRange{Start: r.AllowedStart, End: r.AllowedEnd})
	return err == nil && end > 1440+local.Hour()*60+local.Minute()
}

// Keep window IDs for unchanged intervals. Cancel replaced rows instead of
// deleting them because usage_logs and in-flight grants refer to their IDs.
func syncTimedOpenDayTx(ctx context.Context, tx *sql.Tx, row TimedOpenScheduleDTO, preview TimedOpenDayPreview, groupID int64) (bool, error) {
	pending := preview.Windows
	var cancelIDs []int64
	for _, w := range row.Windows {
		match := slices.IndexFunc(pending, func(next TimedOpenMaterializedWindow) bool {
			// PostgreSQL timestamptz stores microseconds; campaign bounds can carry nanoseconds.
			return w.GroupID == groupID && w.StartsAt.Sub(next.StartsAt).Abs() < time.Microsecond &&
				w.EndsAt.Sub(next.EndsAt).Abs() < time.Microsecond
		})
		if match < 0 {
			cancelIDs = append(cancelIDs, w.ID)
		} else {
			pending = slices.Delete(pending, match, match+1)
		}
	}
	if row.ID != 0 && len(cancelIDs) == 0 && len(pending) == 0 &&
		row.Source == preview.Source && row.Timezone == preview.Timezone &&
		row.IsClosed == preview.IsClosed && (row.Seed == nil) == (preview.Seed == nil) {
		return false, nil
	}
	var scheduleID int64
	err := tx.QueryRowContext(ctx, `
		INSERT INTO marketing_timed_open_schedules (campaign_id, schedule_date, timezone, source, seed, is_closed)
		VALUES ($1, $2::date, $3, $4, $5, $6)
		ON CONFLICT (campaign_id, schedule_date) DO UPDATE
		SET timezone = EXCLUDED.timezone, source = EXCLUDED.source, seed = EXCLUDED.seed,
			is_closed = EXCLUDED.is_closed, updated_at = now()
		RETURNING id
	`, row.CampaignID, row.ScheduleDate, preview.Timezone, preview.Source, preview.Seed, preview.IsClosed).Scan(&scheduleID)
	if err != nil {
		return false, err
	}
	if len(cancelIDs) > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE marketing_timed_open_windows
			SET status = 'cancelled', scheduled_ends_at = NULL WHERE id = ANY($1)`, pqInt64ArrayLiteral(cancelIDs)); err != nil {
			return false, err
		}
	}
	for _, w := range pending {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO marketing_timed_open_windows (schedule_id, campaign_id, group_id, starts_at, ends_at, status)
			VALUES ($1, $2, $3, $4, $5, 'scheduled')
		`, scheduleID, row.CampaignID, groupID, w.StartsAt, w.EndsAt); err != nil {
			return false, err
		}
	}
	return true, nil
}

// SweepTimedOpenSchedules materializes missing daily schedules for all published
// group_timed_open campaigns and broadcasts a cache refresh when anything changed.
func (m *MarketingService) SweepTimedOpenSchedules(ctx context.Context, now time.Time) (bool, error) {
	if m == nil || m.db == nil {
		return false, nil
	}
	rows, err := m.db.QueryContext(ctx, `
		SELECT id FROM marketing_campaigns
		WHERE campaign_type = $1 AND status = 'published' AND published IS NOT NULL
	`, CampaignTypeGroupTimedOpen)
	if err != nil {
		return false, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return false, err
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return false, err
	}
	if err := rows.Err(); err != nil {
		return false, err
	}

	changedAny := false
	for _, id := range ids {
		var changed bool
		err := benefitTx(ctx, m.db, func(tx *sql.Tx) error {
			// Read under the same lock as publish and overrides. Never fill a
			// missing date from a snapshot taken before a concurrent publish.
			var raw []byte
			err := tx.QueryRowContext(ctx, `SELECT published FROM marketing_campaigns
				WHERE id=$1 AND status='published' AND published IS NOT NULL FOR UPDATE SKIP LOCKED`, id).Scan(&raw)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			var spec TimedOpenCampaignSpec
			if err := json.Unmarshal(raw, &spec); err != nil {
				return err
			}
			if !spec.EndsAt.After(now) {
				return nil
			}
			spec.Normalize()
			changed, err = ensureTimedOpenSchedulesTx(ctx, tx, id, spec, now, nil)
			return err
		})
		if err != nil {
			slog.Warn("timed_open.sweep_campaign_failed", "campaign_id", id, "error", err)
			continue
		}
		if changed {
			changedAny = true
		}
	}
	if changedAny {
		m.notifyTimedOpenChanged(ctx)
	}
	return changedAny, nil
}

func (m *MarketingService) notifyTimedOpenChanged(ctx context.Context) {
	if m != nil && m.timedOpen != nil {
		m.timedOpen.NotifyChanged(ctx)
	}
}

// ListTimedOpenSchedules returns materialized schedules and windows for [fromDate, toDate].
func (m *MarketingService) ListTimedOpenSchedules(ctx context.Context, campaignID int64, fromDate, toDate string) ([]TimedOpenScheduleDTO, error) {
	if campaignID <= 0 {
		return nil, invalidTimedOpen("campaign_id is required")
	}
	var ctype, tz string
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
	_ = json.Unmarshal(payload, &spec)
	spec.Normalize()
	tz = spec.Timezone
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	nowLocal := timedOpenCalendarDate(time.Now().In(loc))
	if strings.TrimSpace(fromDate) == "" {
		fromDate = nowLocal.AddDate(0, 0, -1).Format("2006-01-02")
	}
	if strings.TrimSpace(toDate) == "" {
		toDate = nowLocal.AddDate(0, 0, 13).Format("2006-01-02")
	}
	return readTimedOpenSchedules(ctx, m.db, campaignID, fromDate, toDate, true)
}

func readTimedOpenSchedules(ctx context.Context, db benefitQuery, campaignID int64, fromDate, toDate string, includeCancelled bool) ([]TimedOpenScheduleDTO, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, campaign_id, schedule_date::text, timezone, source, seed, is_closed, locked, generated_at, updated_at
		FROM marketing_timed_open_schedules
		WHERE campaign_id = $1 AND schedule_date >= $2::date AND schedule_date <= $3::date
		ORDER BY schedule_date ASC
	`, campaignID, fromDate, toDate)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]TimedOpenScheduleDTO, 0)
	byID := make(map[int64]int)
	var ids []int64
	for rows.Next() {
		var item TimedOpenScheduleDTO
		var seed sql.NullInt64
		if err := rows.Scan(&item.ID, &item.CampaignID, &item.ScheduleDate, &item.Timezone, &item.Source, &seed, &item.IsClosed, &item.Locked, &item.GeneratedAt, &item.UpdatedAt); err != nil {
			return nil, err
		}
		if seed.Valid {
			v := seed.Int64
			item.Seed = &v
		}
		item.Windows = []TimedOpenWindowDTO{}
		byID[item.ID] = len(out)
		ids = append(ids, item.ID)
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return out, nil
	}

	// Reconciliation compares planned intervals, including emergency closures.
	// Admin history and runtime access always use the actual shortened end.
	wRows, err := db.QueryContext(ctx, `
		SELECT id, schedule_id, campaign_id, group_id, starts_at,
		       CASE WHEN $2 THEN ends_at ELSE COALESCE(scheduled_ends_at, ends_at) END, status
		FROM marketing_timed_open_windows
		WHERE schedule_id = ANY($1) AND ($2 OR status='scheduled' OR scheduled_ends_at IS NOT NULL)
		ORDER BY starts_at ASC, id ASC
	`, pqInt64ArrayLiteral(ids), includeCancelled)
	if err != nil {
		return nil, err
	}
	defer func() { _ = wRows.Close() }()
	for wRows.Next() {
		var w TimedOpenWindowDTO
		if err := wRows.Scan(&w.ID, &w.ScheduleID, &w.CampaignID, &w.GroupID, &w.StartsAt, &w.EndsAt, &w.Status); err != nil {
			return nil, err
		}
		if idx, ok := byID[w.ScheduleID]; ok {
			out[idx].Windows = append(out[idx].Windows, w)
		}
	}
	return out, wRows.Err()
}

// pqInt64ArrayLiteral formats an int64 slice as a PostgreSQL bigint[] literal
// so queries work identically across lib/pq and pgx without driver-specific wrappers.
func pqInt64ArrayLiteral(ids []int64) string {
	if len(ids) == 0 {
		return "{}"
	}
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return "{" + strings.Join(parts, ",") + "}"
}

// OverrideTimedOpenSchedule replaces a single local date schedule with explicit
// admin-supplied windows (or marks the date closed) and locks it against regeneration.
func (m *MarketingService) OverrideTimedOpenSchedule(ctx context.Context, actor, campaignID int64, scheduleDate string, isClosed bool, ranges []TimedOpenTimeRange, reason string) (*TimedOpenScheduleDTO, error) {
	if actor <= 0 {
		return nil, invalidTimedOpen("An administrator is required")
	}
	reason = marketingAuditReason(reason, "timed_open_override")
	scheduleDate = strings.TrimSpace(scheduleDate)
	if scheduleDate == "" {
		return nil, invalidTimedOpen("schedule_date is required")
	}
	if !isClosed {
		if len(ranges) == 0 {
			return nil, invalidTimedOpen("At least one window is required unless is_closed is true")
		}
		if err := validateTimeRanges(ranges); err != nil {
			return nil, err
		}
	}

	var result *TimedOpenScheduleDTO
	err := benefitTx(ctx, m.db, func(tx *sql.Tx) error {
		_, spec, err := loadTimedOpenCampaignRow(ctx, tx, campaignID, true)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return invalidTimedOpen("Campaign not found")
			}
			return err
		}
		loc, err := spec.Location()
		if err != nil {
			return err
		}
		day, err := time.Parse(time.DateOnly, scheduleDate)
		if err != nil {
			return invalidTimedOpen("schedule_date must be YYYY-MM-DD")
		}

		var before json.RawMessage
		_ = tx.QueryRowContext(ctx,
			`SELECT to_jsonb(s) FROM marketing_timed_open_schedules s WHERE campaign_id = $1 AND schedule_date = $2::date`,
			campaignID, scheduleDate,
		).Scan(&before)

		var scheduleID int64
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO marketing_timed_open_schedules
				(campaign_id, schedule_date, timezone, source, seed, is_closed, locked, updated_at)
			VALUES ($1, $2::date, $3, $4, NULL, $5, true, now())
			ON CONFLICT (campaign_id, schedule_date) DO UPDATE
				SET source = EXCLUDED.source,
					is_closed = EXCLUDED.is_closed,
					locked = true,
					timezone = EXCLUDED.timezone,
					updated_at = now()
			RETURNING id
		`, campaignID, scheduleDate, spec.Timezone, TimedOpenScheduleSourceOverride, isClosed).Scan(&scheduleID); err != nil {
			return err
		}

		// Preserve historical rows for usage_logs attribution; cancel instead of delete.
		if _, err := tx.ExecContext(ctx, `
			UPDATE marketing_timed_open_windows
			SET status = 'cancelled', scheduled_ends_at = NULL
			WHERE schedule_id = $1 AND (status = 'scheduled' OR scheduled_ends_at IS NOT NULL)
		`, scheduleID); err != nil {
			return err
		}

		windows := make([]TimedOpenWindowDTO, 0, len(ranges))
		if !isClosed {
			for _, r := range ranges {
				st, en, parseErr := parseTimeRangeSpan(r)
				if parseErr != nil {
					return parseErr
				}
				w := localWindowToUTC(day, loc, st, en)
				if !w.EndsAt.After(w.StartsAt) {
					return invalidTimedOpen("Window does not exist on the selected local date")
				}
				var winID int64
				if err := tx.QueryRowContext(ctx, `
					INSERT INTO marketing_timed_open_windows
						(schedule_id, campaign_id, group_id, starts_at, ends_at, status)
					VALUES ($1, $2, $3, $4, $5, 'scheduled')
					RETURNING id
				`, scheduleID, campaignID, spec.GroupID, w.StartsAt, w.EndsAt).Scan(&winID); err != nil {
					return err
				}
				windows = append(windows, TimedOpenWindowDTO{
					ID: winID, ScheduleID: scheduleID, CampaignID: campaignID, GroupID: spec.GroupID,
					StartsAt: w.StartsAt, EndsAt: w.EndsAt, Status: TimedOpenWindowStatusScheduled,
				})
			}
			slices.SortFunc(windows, func(a, b TimedOpenWindowDTO) int {
				return a.StartsAt.Compare(b.StartsAt)
			})
		}

		result = &TimedOpenScheduleDTO{
			ID: scheduleID, CampaignID: campaignID, ScheduleDate: scheduleDate, Timezone: spec.Timezone,
			Source: TimedOpenScheduleSourceOverride, IsClosed: isClosed, Locked: true,
			GeneratedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(), Windows: windows,
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO marketing_audit(actor,action,target,reason,before_value,after_value) VALUES($1,'timed_open_override',$2,$3,$4,$5)`,
			actor, campaignID, reason, nullableAuditJSON(before), benefitJSON(result),
		)
		return err
	})
	if err != nil {
		return nil, err
	}
	m.notifyTimedOpenChanged(ctx)
	return result, nil
}

// RegenerateTimedOpenSchedule creates a fresh random schedule for a single local date.
// By default it refuses to overwrite locked schedules or days that have already started.
func (m *MarketingService) RegenerateTimedOpenSchedule(ctx context.Context, actor, campaignID int64, scheduleDate string, force bool, reason string) (*TimedOpenScheduleDTO, error) {
	if actor <= 0 {
		return nil, invalidTimedOpen("An administrator is required")
	}
	reason = marketingAuditReason(reason, "timed_open_regenerate")
	scheduleDate = strings.TrimSpace(scheduleDate)
	if scheduleDate == "" {
		return nil, invalidTimedOpen("schedule_date is required")
	}

	var result *TimedOpenScheduleDTO
	now := time.Now().UTC()
	err := benefitTx(ctx, m.db, func(tx *sql.Tx) error {
		_, spec, err := loadTimedOpenCampaignRow(ctx, tx, campaignID, true)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return invalidTimedOpen("Campaign not found")
			}
			return err
		}
		if spec.ScheduleMode != TimedOpenScheduleModeAutoRandom {
			return invalidTimedOpen("Only auto_random campaigns support schedule regeneration")
		}
		day, err := time.Parse(time.DateOnly, scheduleDate)
		if err != nil {
			return invalidTimedOpen("schedule_date must be YYYY-MM-DD")
		}

		var existingID int64
		var locked bool
		var before json.RawMessage
		err = tx.QueryRowContext(ctx,
			`SELECT id, locked, to_jsonb(s) FROM marketing_timed_open_schedules s WHERE campaign_id = $1 AND schedule_date = $2::date FOR UPDATE`,
			campaignID, scheduleDate,
		).Scan(&existingID, &locked, &before)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if existingID > 0 {
			if locked && !force {
				return invalidTimedOpen("Schedule is locked by manual override; pass force=true to regenerate")
			}
			var started bool
			if err := tx.QueryRowContext(ctx,
				`SELECT EXISTS(SELECT 1 FROM marketing_timed_open_windows WHERE schedule_id = $1 AND status = 'scheduled' AND starts_at <= $2)`,
				existingID, now,
			).Scan(&started); err != nil {
				return err
			}
			if started && !force {
				return invalidTimedOpen("Schedule has already started; pass force=true to regenerate")
			}
		}

		preview, err := GenerateDailyWindows(spec, day, nil)
		if err != nil {
			return err
		}
		var seedArg any
		if preview.Seed != nil {
			seedArg = *preview.Seed
		}
		var scheduleID int64
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO marketing_timed_open_schedules
				(campaign_id, schedule_date, timezone, source, seed, is_closed, locked, updated_at)
			VALUES ($1, $2::date, $3, $4, $5, $6, false, now())
			ON CONFLICT (campaign_id, schedule_date) DO UPDATE
				SET source = EXCLUDED.source,
					seed = EXCLUDED.seed,
					is_closed = EXCLUDED.is_closed,
					locked = false,
					timezone = EXCLUDED.timezone,
					updated_at = now()
			RETURNING id
		`, campaignID, scheduleDate, spec.Timezone, preview.Source, seedArg, preview.IsClosed).Scan(&scheduleID); err != nil {
			return err
		}

		if _, err := tx.ExecContext(ctx,
			`UPDATE marketing_timed_open_windows SET status = 'cancelled', scheduled_ends_at = NULL
			 WHERE schedule_id = $1 AND (status = 'scheduled' OR scheduled_ends_at IS NOT NULL)`,
			scheduleID,
		); err != nil {
			return err
		}

		windows := make([]TimedOpenWindowDTO, 0, len(preview.Windows))
		for _, w := range preview.Windows {
			var winID int64
			if err := tx.QueryRowContext(ctx, `
				INSERT INTO marketing_timed_open_windows
					(schedule_id, campaign_id, group_id, starts_at, ends_at, status)
				VALUES ($1, $2, $3, $4, $5, 'scheduled')
				RETURNING id
			`, scheduleID, campaignID, spec.GroupID, w.StartsAt, w.EndsAt).Scan(&winID); err != nil {
				return err
			}
			windows = append(windows, TimedOpenWindowDTO{
				ID: winID, ScheduleID: scheduleID, CampaignID: campaignID, GroupID: spec.GroupID,
				StartsAt: w.StartsAt, EndsAt: w.EndsAt, Status: TimedOpenWindowStatusScheduled,
			})
		}

		result = &TimedOpenScheduleDTO{
			ID: scheduleID, CampaignID: campaignID, ScheduleDate: scheduleDate, Timezone: spec.Timezone,
			Source: preview.Source, Seed: preview.Seed, IsClosed: preview.IsClosed, Locked: false,
			GeneratedAt: now, UpdatedAt: now, Windows: windows,
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO marketing_audit(actor,action,target,reason,before_value,after_value) VALUES($1,'timed_open_regenerate',$2,$3,$4,$5)`,
			actor, campaignID, reason, nullableAuditJSON(before), benefitJSON(result),
		)
		return err
	})
	if err != nil {
		return nil, err
	}
	m.notifyTimedOpenChanged(ctx)
	return result, nil
}

// EmergencyToggleTimedOpen immediately opens a temporary window for durationMinutes
// or immediately terminates the currently active window(s).
func (m *MarketingService) EmergencyToggleTimedOpen(ctx context.Context, actor, campaignID int64, mode string, durationMinutes int, reason string) (map[string]any, error) {
	if actor <= 0 {
		return nil, invalidTimedOpen("An administrator is required")
	}
	mode = strings.TrimSpace(mode)
	if mode != "open_now" && mode != "close_now" {
		return nil, invalidTimedOpen("mode must be open_now or close_now")
	}
	reason = marketingAuditReason(reason, mode)
	if mode == "open_now" && (durationMinutes < 1 || durationMinutes > 720) {
		return nil, invalidTimedOpen("duration_minutes must be between 1 and 720")
	}

	now := time.Now().UTC()
	var out map[string]any
	err := benefitTx(ctx, m.db, func(tx *sql.Tx) error {
		status, spec, err := loadTimedOpenCampaignRow(ctx, tx, campaignID, true)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return invalidTimedOpen("Campaign not found")
			}
			return err
		}
		if mode == "open_now" {
			if status != "published" {
				return invalidTimedOpen("Campaign must be published to emergency-open")
			}
			if !spec.EndsAt.After(now) {
				return invalidTimedOpen("Campaign has ended")
			}
			endsAt := now.Add(time.Duration(durationMinutes) * time.Minute)
			if endsAt.After(spec.EndsAt.UTC()) {
				endsAt = spec.EndsAt.UTC()
			}
			if !endsAt.After(now) {
				return invalidTimedOpen("No remaining campaign time to open")
			}
			loc, err := spec.Location()
			if err != nil {
				return err
			}
			dateStr := now.In(loc).Format("2006-01-02")
			var scheduleID int64
			if err := tx.QueryRowContext(ctx, `
				INSERT INTO marketing_timed_open_schedules
					(campaign_id, schedule_date, timezone, source, is_closed, locked, updated_at)
				VALUES ($1, $2::date, $3, 'override', false, true, now())
				ON CONFLICT (campaign_id, schedule_date) DO UPDATE
					SET is_closed = false, locked = true, source = 'override', updated_at = now()
				RETURNING id
			`, campaignID, dateStr, spec.Timezone).Scan(&scheduleID); err != nil {
				return err
			}
			var winID int64
			if err := tx.QueryRowContext(ctx, `
				INSERT INTO marketing_timed_open_windows
					(schedule_id, campaign_id, group_id, starts_at, ends_at, status)
				VALUES ($1, $2, $3, $4, $5, 'scheduled')
				RETURNING id
			`, scheduleID, campaignID, spec.GroupID, now, endsAt).Scan(&winID); err != nil {
				return err
			}
			out = map[string]any{
				"mode": "open_now", "campaign_id": campaignID, "window_id": winID,
				"schedule_date": dateStr, "starts_at": now, "ends_at": endsAt,
			}
		} else {
			res, err := tx.ExecContext(ctx, `
				UPDATE marketing_timed_open_windows
				SET scheduled_ends_at = ends_at, ends_at = $2
				WHERE campaign_id = $1 AND status = 'scheduled' AND starts_at < $2 AND ends_at > $2
			`, campaignID, now)
			if err != nil {
				return err
			}
			closedCount, _ := res.RowsAffected()
			// Also cancel any active window whose start timestamp matches now exactly.
			cancelRes, err := tx.ExecContext(ctx, `
				UPDATE marketing_timed_open_windows
				SET scheduled_ends_at = ends_at, status = 'cancelled'
				WHERE campaign_id = $1 AND status = 'scheduled' AND starts_at = $2
			`, campaignID, now)
			if err != nil {
				return err
			}
			cancelledCount, _ := cancelRes.RowsAffected()
			out = map[string]any{
				"mode": "close_now", "campaign_id": campaignID,
				"closed_windows": closedCount, "cancelled_windows": cancelledCount, "closed_at": now,
			}
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO marketing_audit(actor,action,target,reason,before_value,after_value) VALUES($1,'timed_open_emergency',$2,$3,NULL,$4)`,
			actor, campaignID, reason, benefitJSON(out),
		)
		return err
	})
	if err != nil {
		return nil, err
	}
	m.notifyTimedOpenChanged(ctx)
	return out, nil
}

func nullableAuditJSON(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	return string(raw)
}
