package service

import (
	"context"
	"errors"
	"sort"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// SkippedRemovedModel explains why a requested model was not removed.
type SkippedRemovedModel struct {
	ModelID string `json:"model_id"`
	Reason  string `json:"reason"`
}

// RemoveAccountExplicitModelsResult summarizes the repository-level atomic
// removal of explicit models from an account row.
type RemoveAccountExplicitModelsResult struct {
	RemovedModels      []string
	RemainingCount     int
	SkippedModels      []SkippedRemovedModel
	ExplicitSource     string
	ExplicitModels     []string
	ExplicitTotalCount int
	WildcardModels     []string
}

// ExplicitModelRemovalPlan describes the validated in-place JSONB update for
// RemoveAccountExplicitModels.
type ExplicitModelRemovalPlan struct {
	TargetColumn string // "credentials" or "extra"
	TargetField  string // "model_mapping" or "allowed_models"
	NextValue    any
	Changed      bool
	Result       *RemoveAccountExplicitModelsResult
}

// RemoveAccountModelsResult summarizes an atomic removal of explicit account models.
type RemoveAccountModelsResult struct {
	RemovedModels      []string              `json:"removed_models"`
	RemainingCount     int                   `json:"remaining_count"`
	SkippedModels      []SkippedRemovedModel `json:"skipped_models"`
	ExplicitSource     string                `json:"explicit_source"`
	ExplicitModels     []string              `json:"explicit_models"`
	ExplicitTotalCount int                   `json:"explicit_total_count"`
	WildcardModels     []string              `json:"wildcard_models"`
	UpdatedAccount     *Account              `json:"-"`
}

func parseStrictExplicitModelMapping(rawCredentials map[string]any) (mapping map[string]string, hasField bool, err error) {
	if rawCredentials == nil {
		return nil, false, nil
	}
	raw, exists := rawCredentials["model_mapping"]
	if !exists || raw == nil {
		return nil, false, nil
	}
	out := make(map[string]string)
	switch typed := raw.(type) {
	case map[string]string:
		for k, v := range typed {
			if strings.TrimSpace(k) == "" {
				return nil, true, infraerrors.BadRequest(
					"ACCOUNT_INVALID_MODEL_MAPPING",
					"Account model_mapping contains an empty model key and cannot be safely modified",
				)
			}
			if strings.TrimSpace(v) == "" {
				return nil, true, infraerrors.BadRequest(
					"ACCOUNT_INVALID_MODEL_MAPPING",
					"Account model_mapping contains an empty target value and cannot be safely modified",
				)
			}
			out[k] = v
		}
	case map[string]any:
		for k, v := range typed {
			if strings.TrimSpace(k) == "" {
				return nil, true, infraerrors.BadRequest(
					"ACCOUNT_INVALID_MODEL_MAPPING",
					"Account model_mapping contains an empty model key and cannot be safely modified",
				)
			}
			str, ok := v.(string)
			if !ok {
				return nil, true, infraerrors.BadRequest(
					"ACCOUNT_INVALID_MODEL_MAPPING",
					"Account model_mapping contains a non-string target value and cannot be safely modified",
				)
			}
			if strings.TrimSpace(str) == "" {
				return nil, true, infraerrors.BadRequest(
					"ACCOUNT_INVALID_MODEL_MAPPING",
					"Account model_mapping contains an empty target value and cannot be safely modified",
				)
			}
			out[k] = str
		}
	default:
		return nil, true, infraerrors.BadRequest(
			"ACCOUNT_INVALID_MODEL_MAPPING",
			"Account model_mapping has an invalid structure and cannot be safely modified",
		)
	}
	if len(out) == 0 {
		return nil, false, nil
	}
	return out, true, nil
}

func parseStrictExplicitAllowedModels(rawExtra map[string]any) (allowed []string, hasField bool, err error) {
	if rawExtra == nil {
		return nil, false, nil
	}
	raw, exists := rawExtra[OllamaCloudAllowedModelsExtraKey]
	if !exists || raw == nil {
		return nil, false, nil
	}

	var items []string
	switch typed := raw.(type) {
	case []string:
		items = make([]string, 0, len(typed))
		for _, item := range typed {
			trimmed := strings.TrimSpace(item)
			if trimmed == "" {
				return nil, true, infraerrors.BadRequest(
					"ACCOUNT_INVALID_ALLOWED_MODELS",
					"Account allowed_models contains a blank entry and cannot be safely modified",
				)
			}
			items = append(items, trimmed)
		}
	case []any:
		items = make([]string, 0, len(typed))
		for _, item := range typed {
			str, ok := item.(string)
			if !ok || strings.TrimSpace(str) == "" {
				return nil, true, infraerrors.BadRequest(
					"ACCOUNT_INVALID_ALLOWED_MODELS",
					"Account allowed_models contains an invalid or blank entry and cannot be safely modified",
				)
			}
			items = append(items, strings.TrimSpace(str))
		}
	default:
		return nil, true, infraerrors.BadRequest(
			"ACCOUNT_INVALID_ALLOWED_MODELS",
			"Account allowed_models has an invalid structure and cannot be safely modified",
		)
	}

	// Deduplicate preserving order so remaining_count / explicit_total_count
	// align identically between backend and frontend.
	deduped := NormalizeBatchTestModelIDs(items)
	if len(deduped) == 0 {
		return nil, false, nil
	}
	return deduped, true, nil
}

func splitExplicitAndWildcardKeys(keys []string) (exact []string, wildcards []string) {
	exact = make([]string, 0, len(keys))
	wildcards = make([]string, 0)
	for _, k := range keys {
		if strings.Contains(k, "*") {
			wildcards = append(wildcards, k)
		} else {
			exact = append(exact, k)
		}
	}
	sort.Strings(exact)
	sort.Strings(wildcards)
	return exact, wildcards
}

// ApplyExplicitModelRemoval computes the validated in-place update for removing
// exact model entries from credentials.model_mapping or extra.allowed_models.
// It is shared between the row-locked SQL repository implementation and
// unit-test repository doubles so validation semantics never drift.
func ApplyExplicitModelRemoval(
	platform string,
	rawCredentials map[string]any,
	rawExtra map[string]any,
	requested []string,
) (*ExplicitModelRemovalPlan, error) {
	normalized := NormalizeBatchTestModelIDs(requested)
	if len(normalized) == 0 {
		return nil, infraerrors.BadRequest("REMOVE_MODELS_REQUIRED", "model_ids must contain at least one non-empty model ID")
	}

	rawMapping, hasMapping, err := parseStrictExplicitModelMapping(rawCredentials)
	if err != nil {
		return nil, err
	}
	if hasMapping {
		toRemove := make(map[string]struct{}, len(normalized))
		removed := make([]string, 0, len(normalized))
		skipped := make([]SkippedRemovedModel, 0)

		for _, id := range normalized {
			if strings.Contains(id, "*") {
				skipped = append(skipped, SkippedRemovedModel{
					ModelID: id,
					Reason:  "wildcard_protected",
				})
				continue
			}
			if _, exists := rawMapping[id]; !exists {
				skipped = append(skipped, SkippedRemovedModel{
					ModelID: id,
					Reason:  "not_found",
				})
				continue
			}
			toRemove[id] = struct{}{}
			removed = append(removed, id)
		}

		remainingCount := len(rawMapping) - len(toRemove)
		if len(toRemove) > 0 && remainingCount == 0 {
			return nil, infraerrors.BadRequest(
				"ACCOUNT_MODEL_MAPPING_CANNOT_BE_EMPTY",
				"Cannot remove all explicit models because an empty model_mapping would expand the account to allow all models",
			)
		}

		nextMapping := make(map[string]any, remainingCount)
		remainingKeys := make([]string, 0, remainingCount)
		for k, v := range rawMapping {
			if _, drop := toRemove[k]; drop {
				continue
			}
			nextMapping[k] = v
			remainingKeys = append(remainingKeys, k)
		}
		exactModels, wildcardModels := splitExplicitAndWildcardKeys(remainingKeys)

		return &ExplicitModelRemovalPlan{
			TargetColumn: "credentials",
			TargetField:  "model_mapping",
			NextValue:    nextMapping,
			Changed:      len(toRemove) > 0,
			Result: &RemoveAccountExplicitModelsResult{
				RemovedModels:      removed,
				RemainingCount:     len(remainingKeys),
				SkippedModels:      skipped,
				ExplicitSource:     "model_mapping",
				ExplicitModels:     exactModels,
				ExplicitTotalCount: len(remainingKeys),
				WildcardModels:     wildcardModels,
			},
		}, nil
	}

	if platform == PlatformTypeSafe || platform == PlatformOllamaCloud {
		allowed, hasAllowed, allowedErr := parseStrictExplicitAllowedModels(rawExtra)
		if allowedErr != nil {
			return nil, allowedErr
		}
		if hasAllowed {
			allowedSet := make(map[string]struct{}, len(allowed))
			for _, m := range allowed {
				allowedSet[m] = struct{}{}
			}

			toRemove := make(map[string]struct{}, len(normalized))
			removed := make([]string, 0, len(normalized))
			skipped := make([]SkippedRemovedModel, 0)

			for _, id := range normalized {
				if strings.Contains(id, "*") {
					skipped = append(skipped, SkippedRemovedModel{
						ModelID: id,
						Reason:  "wildcard_protected",
					})
					continue
				}
				if _, exists := allowedSet[id]; !exists {
					skipped = append(skipped, SkippedRemovedModel{
						ModelID: id,
						Reason:  "not_found",
					})
					continue
				}
				toRemove[id] = struct{}{}
				removed = append(removed, id)
			}

			remaining := make([]string, 0, len(allowed))
			remainingAny := make([]any, 0, len(allowed))
			for _, m := range allowed {
				if _, drop := toRemove[m]; drop {
					continue
				}
				remaining = append(remaining, m)
				remainingAny = append(remainingAny, m)
			}

			if len(toRemove) > 0 && len(remaining) == 0 {
				return nil, infraerrors.BadRequest(
					"ACCOUNT_MODEL_MAPPING_CANNOT_BE_EMPTY",
					"Cannot remove all explicit models from allowed_models",
				)
			}

			exactModels, wildcardModels := splitExplicitAndWildcardKeys(remaining)

			return &ExplicitModelRemovalPlan{
				TargetColumn: "extra",
				TargetField:  OllamaCloudAllowedModelsExtraKey,
				NextValue:    remainingAny,
				Changed:      len(toRemove) > 0,
				Result: &RemoveAccountExplicitModelsResult{
					RemovedModels:      removed,
					RemainingCount:     len(remaining),
					SkippedModels:      skipped,
					ExplicitSource:     "allowed_models",
					ExplicitModels:     exactModels,
					ExplicitTotalCount: len(remaining),
					WildcardModels:     wildcardModels,
				},
			}, nil
		}
	}

	return nil, infraerrors.BadRequest(
		"ACCOUNT_NO_EXPLICIT_MODEL_MAPPING",
		"Account has no explicit model mapping configured; default models cannot be removed",
	)
}

// RemoveAccountModels atomically removes exact model keys from an account's
// explicit model_mapping (or extra.allowed_models for TypeSafe/OllamaCloud
// accounts without model_mapping) using a database row-locked transaction that
// updates only the target JSONB path without touching any other credentials or
// unrelated extra snapshots (such as upstream_billing_probe).
//
// Safety invariants:
//   - Wildcard entries (containing "*") are never removed.
//   - Removing the last entry is rejected so an account restricted to explicit
//     models cannot silently expand to allow-all or break save-time gates.
//   - Sensitive credentials (api_key, access_token, refresh_token, etc.) and
//     concurrent rotations are preserved intact.
func (s *AccountTestService) RemoveAccountModels(
	ctx context.Context,
	accountID int64,
	modelIDs []string,
) (*RemoveAccountModelsResult, error) {
	if s == nil || s.accountRepo == nil {
		return nil, infraerrors.ServiceUnavailable("ACCOUNT_TEST_SERVICE_UNAVAILABLE", "Account test service is unavailable")
	}

	normalized := NormalizeBatchTestModelIDs(modelIDs)
	if len(normalized) == 0 {
		return nil, infraerrors.BadRequest("REMOVE_MODELS_REQUIRED", "model_ids must contain at least one non-empty model ID")
	}

	repoResult, err := s.accountRepo.RemoveAccountExplicitModels(ctx, accountID, normalized)
	if err != nil {
		if errors.Is(err, ErrAccountNotFound) {
			return nil, infraerrors.NotFound("ACCOUNT_NOT_FOUND", "Account not found")
		}
		return nil, err
	}

	var updatedAccount *Account
	if latest, fetchErr := s.accountRepo.GetByID(ctx, accountID); fetchErr == nil && latest != nil {
		updatedAccount = latest
	}

	return &RemoveAccountModelsResult{
		RemovedModels:      repoResult.RemovedModels,
		RemainingCount:     repoResult.RemainingCount,
		SkippedModels:      repoResult.SkippedModels,
		ExplicitSource:     repoResult.ExplicitSource,
		ExplicitModels:     repoResult.ExplicitModels,
		ExplicitTotalCount: repoResult.ExplicitTotalCount,
		WildcardModels:     repoResult.WildcardModels,
		UpdatedAccount:     updatedAccount,
	}, nil
}
