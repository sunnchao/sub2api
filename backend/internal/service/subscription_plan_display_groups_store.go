package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"entgo.io/ent/dialect"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const maxPlanDisplayGroupNameLen = 64

// PlanDisplayGroup represents a storefront display group (checkout tab category)
// decoupled from underlying billing channel groups.
type PlanDisplayGroup struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	SortOrder int       `json:"sort_order"`
	PlanCount int       `json:"plan_count"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// PlanDisplayGroupSummary is the lightweight ordered display group payload embedded
// on subscription plans and checkout responses.
type PlanDisplayGroupSummary struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	SortOrder int    `json:"sort_order"`
}

// CreatePlanDisplayGroupRequest creates a new display group (or returns the existing
// case-insensitive match when GetOrCreate is true).
type CreatePlanDisplayGroupRequest struct {
	Name        string `json:"name"`
	SortOrder   *int   `json:"sort_order"`
	GetOrCreate bool   `json:"get_or_create"`
}

// UpdatePlanDisplayGroupRequest updates a display group's name and/or sort order.
type UpdatePlanDisplayGroupRequest struct {
	Name      *string `json:"name"`
	SortOrder *int    `json:"sort_order"`
}

// ReorderPlanDisplayGroupsRequest updates display group ordering based on ordered IDs.
type ReorderPlanDisplayGroupsRequest struct {
	OrderedIDs []int64 `json:"ordered_ids"`
}

// PlanDisplayGroupsRepository is an optional extension interface implemented by
// entSubscriptionExtStore to manage storefront display groups and multi-select bindings.
type PlanDisplayGroupsRepository interface {
	ListPlanDisplayGroups(ctx context.Context) ([]PlanDisplayGroup, error)
	GetPlanDisplayGroupByID(ctx context.Context, id int64) (*PlanDisplayGroup, error)
	GetPlanDisplayGroupsByIDs(ctx context.Context, ids []int64) (map[int64]PlanDisplayGroupSummary, error)
	CreatePlanDisplayGroup(ctx context.Context, req CreatePlanDisplayGroupRequest) (*PlanDisplayGroup, error)
	UpdatePlanDisplayGroup(ctx context.Context, id int64, req UpdatePlanDisplayGroupRequest) (*PlanDisplayGroup, error)
	ReorderPlanDisplayGroups(ctx context.Context, orderedIDs []int64) ([]PlanDisplayGroup, error)
	DeletePlanDisplayGroup(ctx context.Context, id int64) error
	SetPlanDisplayGroups(ctx context.Context, planID int64, displayGroupIDs []int64) error
	ClearPlanDisplayGroups(ctx context.Context, planID int64) error
	GetPlanDisplayGroupsMap(ctx context.Context, planIDs []int64) (map[int64][]PlanDisplayGroupSummary, error)
}

func normalizePlanDisplayGroupName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", infraerrors.BadRequest("PLAN_DISPLAY_GROUP_NAME_REQUIRED", "display group name is required")
	}
	if utf8.RuneCountInString(name) > maxPlanDisplayGroupNameLen {
		return "", infraerrors.BadRequest("PLAN_DISPLAY_GROUP_NAME_TOO_LONG", "display group name must be at most 64 characters")
	}
	return name, nil
}

// ExtractDisplayGroupIDs returns ordered display group IDs (non-nil empty slice when empty).
func ExtractDisplayGroupIDs(groups []PlanDisplayGroupSummary) []int64 {
	if len(groups) == 0 {
		return []int64{}
	}
	ids := make([]int64, 0, len(groups))
	for _, g := range groups {
		if g.ID > 0 {
			ids = append(ids, g.ID)
		}
	}
	return ids
}

// CollectOrderedPlanDisplayGroups returns the deduplicated set of display groups
// referenced by the given plans, sorted by (sort_order ASC, id ASC).
func CollectOrderedPlanDisplayGroups(
	planDisplayGroups map[int64][]PlanDisplayGroupSummary,
	plans []*dbent.SubscriptionPlan,
) []PlanDisplayGroupSummary {
	seen := make(map[int64]struct{})
	out := make([]PlanDisplayGroupSummary, 0)
	for _, p := range plans {
		if p == nil || p.ID <= 0 {
			continue
		}
		for _, g := range planDisplayGroups[p.ID] {
			if g.ID <= 0 {
				continue
			}
			if _, ok := seen[g.ID]; ok {
				continue
			}
			seen[g.ID] = struct{}{}
			out = append(out, g)
		}
	}
	slices.SortFunc(out, func(a, b PlanDisplayGroupSummary) int {
		if a.SortOrder != b.SortOrder {
			if a.SortOrder < b.SortOrder {
				return -1
			}
			return 1
		}
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	return out
}

func (r *entSubscriptionExtStore) ListPlanDisplayGroups(ctx context.Context) ([]PlanDisplayGroup, error) {
	client := entClientFromContext(ctx, r.client)
	d := client.Driver().Dialect()
	query := `
		SELECT g.id, g.name, g.sort_order, COUNT(b.plan_id) AS plan_count, g.created_at, g.updated_at
		FROM subscription_plan_display_groups g
		LEFT JOIN subscription_plan_display_group_bindings b ON b.display_group_id = g.id
		GROUP BY g.id, g.name, g.sort_order, g.created_at, g.updated_at
		ORDER BY g.sort_order ASC, g.id ASC`
	rows, err := client.QueryContext(ctx, query)
	if err != nil {
		if isMissingExtTableErr(err, d) {
			return []PlanDisplayGroup{}, nil
		}
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]PlanDisplayGroup, 0)
	for rows.Next() {
		var g PlanDisplayGroup
		if scanErr := rows.Scan(&g.ID, &g.Name, &g.SortOrder, &g.PlanCount, &g.CreatedAt, &g.UpdatedAt); scanErr != nil {
			return nil, scanErr
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (r *entSubscriptionExtStore) GetPlanDisplayGroupByID(ctx context.Context, id int64) (*PlanDisplayGroup, error) {
	client := entClientFromContext(ctx, r.client)
	d := client.Driver().Dialect()
	query := fmt.Sprintf(`
		SELECT g.id, g.name, g.sort_order, COUNT(b.plan_id) AS plan_count, g.created_at, g.updated_at
		FROM subscription_plan_display_groups g
		LEFT JOIN subscription_plan_display_group_bindings b ON b.display_group_id = g.id
		WHERE g.id = %s
		GROUP BY g.id, g.name, g.sort_order, g.created_at, g.updated_at`,
		extSQLPlaceholder(d, 1))
	rows, err := client.QueryContext(ctx, query, id)
	if err != nil {
		if isMissingExtTableErr(err, d) {
			return nil, infraerrors.NotFound("PLAN_DISPLAY_GROUP_NOT_FOUND", "display group not found")
		}
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, infraerrors.NotFound("PLAN_DISPLAY_GROUP_NOT_FOUND", "display group not found")
	}
	var g PlanDisplayGroup
	if scanErr := rows.Scan(&g.ID, &g.Name, &g.SortOrder, &g.PlanCount, &g.CreatedAt, &g.UpdatedAt); scanErr != nil {
		return nil, scanErr
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return &g, nil
}

func (r *entSubscriptionExtStore) getPlanDisplayGroupByLowerName(ctx context.Context, name string, excludeID int64) (*PlanDisplayGroup, error) {
	client := entClientFromContext(ctx, r.client)
	d := client.Driver().Dialect()
	args := []any{strings.ToLower(name)}
	where := fmt.Sprintf(`LOWER(g.name) = %s`, extSQLPlaceholder(d, 1))
	if excludeID > 0 {
		where += fmt.Sprintf(` AND g.id <> %s`, extSQLPlaceholder(d, 2))
		args = append(args, excludeID)
	}
	query := fmt.Sprintf(`
		SELECT g.id, g.name, g.sort_order, COUNT(b.plan_id) AS plan_count, g.created_at, g.updated_at
		FROM subscription_plan_display_groups g
		LEFT JOIN subscription_plan_display_group_bindings b ON b.display_group_id = g.id
		WHERE %s
		GROUP BY g.id, g.name, g.sort_order, g.created_at, g.updated_at
		LIMIT 1`, where)
	rows, err := client.QueryContext(ctx, query, args...)
	if err != nil {
		if isMissingExtTableErr(err, d) {
			return nil, nil
		}
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var g PlanDisplayGroup
	if scanErr := rows.Scan(&g.ID, &g.Name, &g.SortOrder, &g.PlanCount, &g.CreatedAt, &g.UpdatedAt); scanErr != nil {
		return nil, scanErr
	}
	return &g, rows.Err()
}

func (r *entSubscriptionExtStore) GetPlanDisplayGroupsByIDs(ctx context.Context, ids []int64) (map[int64]PlanDisplayGroupSummary, error) {
	out := make(map[int64]PlanDisplayGroupSummary)
	uniqueIDs := normalizeOrderedGroupIDs(0, ids)
	if len(uniqueIDs) == 0 {
		return out, nil
	}
	client := entClientFromContext(ctx, r.client)
	d := client.Driver().Dialect()
	args := make([]any, len(uniqueIDs))
	for i, id := range uniqueIDs {
		args[i] = id
	}
	query := fmt.Sprintf(`
		SELECT id, name, sort_order
		FROM subscription_plan_display_groups
		WHERE id IN (%s)`,
		extSQLInPlaceholders(d, 1, len(uniqueIDs)))
	rows, err := client.QueryContext(ctx, query, args...)
	if err != nil {
		if isMissingExtTableErr(err, d) {
			return out, nil
		}
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var s PlanDisplayGroupSummary
		if scanErr := rows.Scan(&s.ID, &s.Name, &s.SortOrder); scanErr != nil {
			return nil, scanErr
		}
		out[s.ID] = s
	}
	return out, rows.Err()
}

func (r *entSubscriptionExtStore) CreatePlanDisplayGroup(ctx context.Context, req CreatePlanDisplayGroupRequest) (*PlanDisplayGroup, error) {
	name, err := normalizePlanDisplayGroupName(req.Name)
	if err != nil {
		return nil, err
	}
	existing, err := r.getPlanDisplayGroupByLowerName(ctx, name, 0)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		if req.GetOrCreate {
			return existing, nil
		}
		return nil, infraerrors.Conflict("PLAN_DISPLAY_GROUP_EXISTS", "display group name already exists")
	}

	client := entClientFromContext(ctx, r.client)
	d := client.Driver().Dialect()
	sortOrder := 0
	if req.SortOrder != nil {
		sortOrder = *req.SortOrder
	} else {
		rows, qErr := client.QueryContext(ctx, `SELECT COALESCE(MAX(sort_order), -1) + 1 FROM subscription_plan_display_groups`)
		if qErr != nil {
			return nil, qErr
		}
		if rows.Next() {
			if scanErr := rows.Scan(&sortOrder); scanErr != nil {
				_ = rows.Close()
				return nil, scanErr
			}
		}
		if rErr := rows.Err(); rErr != nil {
			_ = rows.Close()
			return nil, rErr
		}
		_ = rows.Close()
	}

	now := time.Now().UTC()
	var created PlanDisplayGroup
	created.Name = name
	created.SortOrder = sortOrder
	created.PlanCount = 0

	if d == dialect.Postgres {
		query := `
			INSERT INTO subscription_plan_display_groups (name, sort_order, created_at, updated_at)
			VALUES ($1, $2, $3, $4)
			RETURNING id, created_at, updated_at`
		rows, insErr := client.QueryContext(ctx, query, name, sortOrder, now, now)
		if insErr != nil {
			if isUniqueConstraintError(insErr) {
				if req.GetOrCreate {
					if retry, rErr := r.getPlanDisplayGroupByLowerName(ctx, name, 0); rErr == nil && retry != nil {
						return retry, nil
					}
				}
				return nil, infraerrors.Conflict("PLAN_DISPLAY_GROUP_EXISTS", "display group name already exists")
			}
			return nil, insErr
		}
		if rows.Next() {
			if scanErr := rows.Scan(&created.ID, &created.CreatedAt, &created.UpdatedAt); scanErr != nil {
				_ = rows.Close()
				return nil, scanErr
			}
		}
		if rErr := rows.Err(); rErr != nil {
			_ = rows.Close()
			return nil, rErr
		}
		_ = rows.Close()
		return &created, nil
	}

	res, insErr := client.ExecContext(ctx,
		`INSERT INTO subscription_plan_display_groups (name, sort_order, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		name, sortOrder, now, now,
	)
	if insErr != nil {
		if isUniqueConstraintError(insErr) {
			if req.GetOrCreate {
				if retry, rErr := r.getPlanDisplayGroupByLowerName(ctx, name, 0); rErr == nil && retry != nil {
					return retry, nil
				}
			}
			return nil, infraerrors.Conflict("PLAN_DISPLAY_GROUP_EXISTS", "display group name already exists")
		}
		return nil, insErr
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	created.ID = id
	created.CreatedAt = now
	created.UpdatedAt = now
	return &created, nil
}

func (r *entSubscriptionExtStore) UpdatePlanDisplayGroup(ctx context.Context, id int64, req UpdatePlanDisplayGroupRequest) (*PlanDisplayGroup, error) {
	if id <= 0 {
		return nil, infraerrors.BadRequest("PLAN_DISPLAY_GROUP_INVALID", "invalid display group id")
	}
	existing, err := r.GetPlanDisplayGroupByID(ctx, id)
	if err != nil {
		return nil, err
	}
	nextName := existing.Name
	if req.Name != nil {
		normalized, nErr := normalizePlanDisplayGroupName(*req.Name)
		if nErr != nil {
			return nil, nErr
		}
		dup, dErr := r.getPlanDisplayGroupByLowerName(ctx, normalized, id)
		if dErr != nil {
			return nil, dErr
		}
		if dup != nil {
			return nil, infraerrors.Conflict("PLAN_DISPLAY_GROUP_EXISTS", "display group name already exists")
		}
		nextName = normalized
	}
	nextSortOrder := existing.SortOrder
	if req.SortOrder != nil {
		nextSortOrder = *req.SortOrder
	}

	client := entClientFromContext(ctx, r.client)
	d := client.Driver().Dialect()
	now := time.Now().UTC()
	query := fmt.Sprintf(`
		UPDATE subscription_plan_display_groups
		SET name = %s, sort_order = %s, updated_at = %s
		WHERE id = %s`,
		extSQLPlaceholder(d, 1), extSQLPlaceholder(d, 2), extSQLPlaceholder(d, 3), extSQLPlaceholder(d, 4))
	if _, err := client.ExecContext(ctx, query, nextName, nextSortOrder, now, id); err != nil {
		if isUniqueConstraintError(err) {
			return nil, infraerrors.Conflict("PLAN_DISPLAY_GROUP_EXISTS", "display group name already exists")
		}
		return nil, err
	}
	return r.GetPlanDisplayGroupByID(ctx, id)
}

func (r *entSubscriptionExtStore) ReorderPlanDisplayGroups(ctx context.Context, orderedIDs []int64) ([]PlanDisplayGroup, error) {
	if len(orderedIDs) == 0 {
		return nil, infraerrors.BadRequest("PLAN_DISPLAY_GROUP_INVALID", "ordered_ids must not be empty")
	}
	seen := make(map[int64]struct{}, len(orderedIDs))
	dedup := make([]int64, 0, len(orderedIDs))
	for _, id := range orderedIDs {
		if id <= 0 {
			return nil, infraerrors.BadRequest("PLAN_DISPLAY_GROUP_INVALID", "invalid display group id")
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		dedup = append(dedup, id)
	}
	if len(dedup) == 0 {
		return nil, infraerrors.BadRequest("PLAN_DISPLAY_GROUP_INVALID", "ordered_ids must not be empty")
	}

	current, err := r.ListPlanDisplayGroups(ctx)
	if err != nil {
		return nil, err
	}
	exists := make(map[int64]struct{}, len(current))
	for _, g := range current {
		exists[g.ID] = struct{}{}
	}
	for _, id := range dedup {
		if _, ok := exists[id]; !ok {
			return nil, infraerrors.NotFound("PLAN_DISPLAY_GROUP_NOT_FOUND", "display group not found")
		}
	}

	finalOrder := make([]int64, 0, len(current))
	finalOrder = append(finalOrder, dedup...)
	for _, g := range current {
		if _, ok := seen[g.ID]; ok {
			continue
		}
		finalOrder = append(finalOrder, g.ID)
	}

	client := entClientFromContext(ctx, r.client)
	d := client.Driver().Dialect()
	now := time.Now().UTC()
	updateQuery := fmt.Sprintf(`
		UPDATE subscription_plan_display_groups
		SET sort_order = %s, updated_at = %s
		WHERE id = %s`,
		extSQLPlaceholder(d, 1), extSQLPlaceholder(d, 2), extSQLPlaceholder(d, 3))
	for idx, id := range finalOrder {
		if _, err := client.ExecContext(ctx, updateQuery, idx, now, id); err != nil {
			return nil, err
		}
	}
	return r.ListPlanDisplayGroups(ctx)
}

func (r *entSubscriptionExtStore) DeletePlanDisplayGroup(ctx context.Context, id int64) error {
	if id <= 0 {
		return infraerrors.BadRequest("PLAN_DISPLAY_GROUP_INVALID", "invalid display group id")
	}
	client := entClientFromContext(ctx, r.client)
	d := client.Driver().Dialect()
	// Explicitly clear bindings for SQLite setups where PRAGMA foreign_keys may be off.
	delBindings := fmt.Sprintf(`DELETE FROM subscription_plan_display_group_bindings WHERE display_group_id = %s`, extSQLPlaceholder(d, 1))
	if _, err := client.ExecContext(ctx, delBindings, id); err != nil && !isMissingExtTableErr(err, d) {
		return err
	}
	delGroup := fmt.Sprintf(`DELETE FROM subscription_plan_display_groups WHERE id = %s`, extSQLPlaceholder(d, 1))
	res, err := client.ExecContext(ctx, delGroup, id)
	if err != nil {
		if isMissingExtTableErr(err, d) {
			return infraerrors.NotFound("PLAN_DISPLAY_GROUP_NOT_FOUND", "display group not found")
		}
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return infraerrors.NotFound("PLAN_DISPLAY_GROUP_NOT_FOUND", "display group not found")
	}
	return nil
}

func (r *entSubscriptionExtStore) SetPlanDisplayGroups(ctx context.Context, planID int64, rawGroupIDs []int64) error {
	if planID <= 0 {
		return nil
	}
	client := entClientFromContext(ctx, r.client)
	d := client.Driver().Dialect()
	groupIDs := normalizeOrderedGroupIDs(0, rawGroupIDs)
	delQuery := fmt.Sprintf(`DELETE FROM subscription_plan_display_group_bindings WHERE plan_id = %s`, extSQLPlaceholder(d, 1))
	if _, err := client.ExecContext(ctx, delQuery, planID); err != nil {
		if isMissingExtTableErr(err, d) {
			return nil
		}
		return err
	}
	if len(groupIDs) == 0 {
		return nil
	}
	now := time.Now().UTC()
	values := make([]string, 0, len(groupIDs))
	args := make([]any, 0, len(groupIDs)*3)
	for _, gid := range groupIDs {
		base := len(args)
		values = append(values, fmt.Sprintf("(%s, %s, %s)",
			extSQLPlaceholder(d, base+1),
			extSQLPlaceholder(d, base+2),
			extSQLPlaceholder(d, base+3),
		))
		args = append(args, planID, gid, now)
	}
	insertQuery := `INSERT INTO subscription_plan_display_group_bindings (plan_id, display_group_id, created_at) VALUES ` +
		strings.Join(values, ", ") +
		` ON CONFLICT (plan_id, display_group_id) DO NOTHING`
	_, err := client.ExecContext(ctx, insertQuery, args...)
	if isMissingExtTableErr(err, d) {
		return nil
	}
	return err
}

func (r *entSubscriptionExtStore) ClearPlanDisplayGroups(ctx context.Context, planID int64) error {
	if planID <= 0 {
		return nil
	}
	client := entClientFromContext(ctx, r.client)
	d := client.Driver().Dialect()
	query := fmt.Sprintf(`DELETE FROM subscription_plan_display_group_bindings WHERE plan_id = %s`, extSQLPlaceholder(d, 1))
	_, err := client.ExecContext(ctx, query, planID)
	if isMissingExtTableErr(err, d) {
		return nil
	}
	return err
}

func (r *entSubscriptionExtStore) GetPlanDisplayGroupsMap(ctx context.Context, planIDs []int64) (map[int64][]PlanDisplayGroupSummary, error) {
	out := make(map[int64][]PlanDisplayGroupSummary)
	uniquePlanIDs := normalizeOrderedGroupIDs(0, planIDs)
	if len(uniquePlanIDs) == 0 {
		return out, nil
	}
	client := entClientFromContext(ctx, r.client)
	d := client.Driver().Dialect()
	args := make([]any, len(uniquePlanIDs))
	for i, id := range uniquePlanIDs {
		args[i] = id
	}
	query := fmt.Sprintf(`
		SELECT b.plan_id, g.id, g.name, g.sort_order
		FROM subscription_plan_display_group_bindings b
		JOIN subscription_plan_display_groups g ON g.id = b.display_group_id
		WHERE b.plan_id IN (%s)
		ORDER BY b.plan_id ASC, g.sort_order ASC, g.id ASC`,
		extSQLInPlaceholders(d, 1, len(uniquePlanIDs)))
	rows, err := client.QueryContext(ctx, query, args...)
	if err != nil {
		if isMissingExtTableErr(err, d) {
			return out, nil
		}
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var planID int64
		var g PlanDisplayGroupSummary
		if scanErr := rows.Scan(&planID, &g.ID, &g.Name, &g.SortOrder); scanErr != nil {
			return nil, scanErr
		}
		out[planID] = append(out[planID], g)
	}
	return out, rows.Err()
}

func (s *PaymentConfigService) planDisplayGroupsRepo() PlanDisplayGroupsRepository {
	if s == nil || s.entClient == nil {
		return nil
	}
	repo, _ := newEntSubscriptionExtStore(s.entClient).(PlanDisplayGroupsRepository)
	return repo
}

// ListPlanDisplayGroups returns all storefront display groups ordered by (sort_order ASC, id ASC).
func (s *PaymentConfigService) ListPlanDisplayGroups(ctx context.Context) ([]PlanDisplayGroup, error) {
	repo := s.planDisplayGroupsRepo()
	if repo == nil {
		return []PlanDisplayGroup{}, nil
	}
	return repo.ListPlanDisplayGroups(ctx)
}

// CreatePlanDisplayGroup creates a display group (or returns the existing match when GetOrCreate is set).
func (s *PaymentConfigService) CreatePlanDisplayGroup(ctx context.Context, req CreatePlanDisplayGroupRequest) (*PlanDisplayGroup, error) {
	repo := s.planDisplayGroupsRepo()
	if repo == nil {
		return nil, infraerrors.BadRequest("PLAN_DISPLAY_GROUP_UNAVAILABLE", "display group storage unavailable")
	}
	return repo.CreatePlanDisplayGroup(ctx, req)
}

// UpdatePlanDisplayGroup updates a display group's name and/or sort order.
func (s *PaymentConfigService) UpdatePlanDisplayGroup(ctx context.Context, id int64, req UpdatePlanDisplayGroupRequest) (*PlanDisplayGroup, error) {
	repo := s.planDisplayGroupsRepo()
	if repo == nil {
		return nil, infraerrors.NotFound("PLAN_DISPLAY_GROUP_NOT_FOUND", "display group not found")
	}
	return repo.UpdatePlanDisplayGroup(ctx, id, req)
}

// ReorderPlanDisplayGroups reorders display groups according to orderedIDs.
func (s *PaymentConfigService) ReorderPlanDisplayGroups(ctx context.Context, orderedIDs []int64) ([]PlanDisplayGroup, error) {
	repo := s.planDisplayGroupsRepo()
	if repo == nil {
		return []PlanDisplayGroup{}, nil
	}
	return repo.ReorderPlanDisplayGroups(ctx, orderedIDs)
}

// DeletePlanDisplayGroup deletes a display group and unbinds it from all plans without deleting plans.
func (s *PaymentConfigService) DeletePlanDisplayGroup(ctx context.Context, id int64) error {
	repo := s.planDisplayGroupsRepo()
	if repo == nil {
		return infraerrors.NotFound("PLAN_DISPLAY_GROUP_NOT_FOUND", "display group not found")
	}
	return repo.DeletePlanDisplayGroup(ctx, id)
}

// GetPlanDisplayGroupsMap resolves ordered storefront display groups per plan ID.
func (s *PaymentConfigService) GetPlanDisplayGroupsMap(ctx context.Context, plans []*dbent.SubscriptionPlan) map[int64][]PlanDisplayGroupSummary {
	out := make(map[int64][]PlanDisplayGroupSummary, len(plans))
	repo := s.planDisplayGroupsRepo()
	if repo == nil || len(plans) == 0 {
		return out
	}
	planIDs := make([]int64, 0, len(plans))
	for _, p := range plans {
		if p != nil && p.ID > 0 {
			planIDs = append(planIDs, p.ID)
		}
	}
	if len(planIDs) == 0 {
		return out
	}
	m, err := repo.GetPlanDisplayGroupsMap(ctx, planIDs)
	if err != nil {
		return out
	}
	return m
}

func (s *PaymentConfigService) resolveAndValidatePlanDisplayGroups(
	ctx context.Context,
	rawIDs []int64,
	rawNames []string,
) ([]int64, error) {
	repo := s.planDisplayGroupsRepo()
	if len(rawIDs) == 0 && len(rawNames) == 0 {
		return []int64{}, nil
	}
	if repo == nil {
		return nil, infraerrors.BadRequest("PLAN_DISPLAY_GROUP_UNAVAILABLE", "display group storage unavailable")
	}

	seen := make(map[int64]struct{}, len(rawIDs)+len(rawNames))
	resolved := make([]int64, 0, len(rawIDs)+len(rawNames))
	idsToValidate := make([]int64, 0, len(rawIDs))
	for _, id := range rawIDs {
		if id <= 0 {
			return nil, infraerrors.BadRequest("PLAN_DISPLAY_GROUP_INVALID", "invalid display group id")
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		idsToValidate = append(idsToValidate, id)
		resolved = append(resolved, id)
	}
	if len(idsToValidate) > 0 {
		found, err := repo.GetPlanDisplayGroupsByIDs(ctx, idsToValidate)
		if err != nil {
			return nil, err
		}
		for _, id := range idsToValidate {
			if _, ok := found[id]; !ok {
				return nil, infraerrors.NotFound("PLAN_DISPLAY_GROUP_NOT_FOUND", "display group not found")
			}
		}
	}

	seenNames := make(map[string]struct{}, len(rawNames))
	for _, rawName := range rawNames {
		trimmed := strings.TrimSpace(rawName)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if _, ok := seenNames[key]; ok {
			continue
		}
		seenNames[key] = struct{}{}
		group, err := repo.CreatePlanDisplayGroup(ctx, CreatePlanDisplayGroupRequest{
			Name:        trimmed,
			GetOrCreate: true,
		})
		if err != nil {
			return nil, err
		}
		if _, ok := seen[group.ID]; !ok {
			seen[group.ID] = struct{}{}
			resolved = append(resolved, group.ID)
		}
	}
	return resolved, nil
}

func (s *PaymentConfigService) setPlanDisplayGroupsBinding(ctx context.Context, planID int64, displayGroupIDs []int64) error {
	repo := s.planDisplayGroupsRepo()
	if repo == nil {
		return nil
	}
	return repo.SetPlanDisplayGroups(ctx, planID, displayGroupIDs)
}

func (s *PaymentConfigService) clearPlanDisplayGroupsBinding(ctx context.Context, planID int64) error {
	repo := s.planDisplayGroupsRepo()
	if repo == nil {
		return nil
	}
	return repo.ClearPlanDisplayGroups(ctx, planID)
}

var _ PlanDisplayGroupsRepository = (*entSubscriptionExtStore)(nil)
