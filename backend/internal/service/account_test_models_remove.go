package service

import (
	"context"
	"sort"
	"strings"
	"sync"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// SkippedRemovedModel explains why a requested model was not removed.
type SkippedRemovedModel struct {
	ModelID string `json:"model_id"`
	Reason  string `json:"reason"`
}

// RemoveAccountModelsResult summarizes an atomic removal of explicit account models.
type RemoveAccountModelsResult struct {
	RemovedModels      []string              `json:"removed_models"`
	RemainingCount     int                   `json:"remaining_count"`
	SkippedModels      []SkippedRemovedModel `json:"skipped_models"`
	ExplicitSource     string                `json:"explicit_source"`
	ExplicitModels     []string              `json:"explicit_models"`
	ExplicitTotalCount int                   `json:"explicit_total_count"`
	UpdatedAccount     *Account              `json:"-"`
}

func (s *AccountTestService) getRemoveModelsLock(accountID int64) *sync.Mutex {
	val, _ := s.removeModelsLocks.LoadOrStore(accountID, &sync.Mutex{})
	return val.(*sync.Mutex)
}

func extractRawExplicitModelMapping(account *Account) (map[string]string, bool) {
	if account == nil || account.Credentials == nil {
		return nil, false
	}
	raw, exists := account.Credentials["model_mapping"]
	if !exists || raw == nil {
		return nil, false
	}
	out := make(map[string]string)
	switch typed := raw.(type) {
	case map[string]string:
		for k, v := range typed {
			if strings.TrimSpace(k) != "" {
				out[k] = v
			}
		}
	case map[string]any:
		for k, v := range typed {
			if strings.TrimSpace(k) == "" {
				continue
			}
			if str, ok := v.(string); ok {
				out[k] = str
			}
		}
	default:
		return nil, false
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

func extractExplicitRemovableModelKeys(mapping map[string]string) []string {
	keys := make([]string, 0, len(mapping))
	for k := range mapping {
		if strings.Contains(k, "*") {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// RemoveAccountModels atomically removes exact model keys from an account's
// explicit model_mapping (or extra.allowed_models for TypeSafe/OllamaCloud
// accounts without model_mapping) without touching any other credentials.
//
// Safety invariants:
//   - Wildcard entries (containing "*") are never removed.
//   - Removing the last entry is rejected so an account restricted to explicit
//     models cannot silently expand to allow-all or break save-time gates.
//   - Sensitive credentials (api_key, access_token, refresh_token, etc.) are
//     preserved intact.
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

	mu := s.getRemoveModelsLock(accountID)
	mu.Lock()
	defer mu.Unlock()

	account, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil || account == nil {
		return nil, infraerrors.NotFound("ACCOUNT_NOT_FOUND", "Account not found")
	}

	if rawMapping, hasMapping := extractRawExplicitModelMapping(account); hasMapping {
		return s.removeFromExplicitModelMapping(ctx, account, rawMapping, normalized)
	}

	if account.IsTypeSafe() || account.IsOllamaCloud() {
		allowed := account.GetConfiguredAllowedModels()
		if len(allowed) > 0 {
			return s.removeFromExplicitAllowedModels(ctx, account, allowed, normalized)
		}
	}

	return nil, infraerrors.BadRequest(
		"ACCOUNT_NO_EXPLICIT_MODEL_MAPPING",
		"Account has no explicit model mapping configured; default models cannot be removed",
	)
}

func (s *AccountTestService) removeFromExplicitModelMapping(
	ctx context.Context,
	account *Account,
	rawMapping map[string]string,
	requested []string,
) (*RemoveAccountModelsResult, error) {
	toRemove := make(map[string]struct{}, len(requested))
	removed := make([]string, 0, len(requested))
	skipped := make([]SkippedRemovedModel, 0)

	for _, id := range requested {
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

	updatedAccount := cloneAccountForBatchTest(account)
	if len(toRemove) > 0 {
		newCreds := deepCopyAnyMap(account.Credentials)
		if newCreds == nil {
			newCreds = make(map[string]any)
		}
		newMapping := make(map[string]any, remainingCount)
		remainingStringMap := make(map[string]string, remainingCount)
		for k, v := range rawMapping {
			if _, drop := toRemove[k]; drop {
				continue
			}
			newMapping[k] = v
			remainingStringMap[k] = v
		}
		newCreds["model_mapping"] = newMapping

		if updater, ok := any(s.accountRepo).(accountCredentialsUpdater); ok {
			if err := updater.UpdateCredentials(ctx, account.ID, newCreds); err != nil {
				return nil, err
			}
			updatedAccount.Credentials = newCreds
			updatedAccount.preparedMapping = nil
			updatedAccount.modelMappingCache = nil
		} else {
			updatedAccount.Credentials = newCreds
			updatedAccount.preparedMapping = nil
			updatedAccount.modelMappingCache = nil
			if err := s.accountRepo.Update(ctx, updatedAccount); err != nil {
				return nil, err
			}
		}

		if latest, err := s.accountRepo.GetByID(ctx, account.ID); err == nil && latest != nil {
			updatedAccount = latest
		}
		rawMapping = remainingStringMap
	}

	return &RemoveAccountModelsResult{
		RemovedModels:      removed,
		RemainingCount:     len(rawMapping),
		SkippedModels:      skipped,
		ExplicitSource:     "model_mapping",
		ExplicitModels:     extractExplicitRemovableModelKeys(rawMapping),
		ExplicitTotalCount: len(rawMapping),
		UpdatedAccount:     updatedAccount,
	}, nil
}

func (s *AccountTestService) removeFromExplicitAllowedModels(
	ctx context.Context,
	account *Account,
	allowed []string,
	requested []string,
) (*RemoveAccountModelsResult, error) {
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, m := range allowed {
		allowedSet[m] = struct{}{}
	}

	toRemove := make(map[string]struct{}, len(requested))
	removed := make([]string, 0, len(requested))
	skipped := make([]SkippedRemovedModel, 0)

	for _, id := range requested {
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

	updatedAccount := cloneAccountForBatchTest(account)
	if len(toRemove) > 0 {
		if err := s.accountRepo.UpdateExtra(ctx, account.ID, map[string]any{
			OllamaCloudAllowedModelsExtraKey: remainingAny,
		}); err != nil {
			return nil, err
		}
		if updatedAccount.Extra == nil {
			updatedAccount.Extra = make(map[string]any)
		}
		updatedAccount.Extra[OllamaCloudAllowedModelsExtraKey] = remainingAny
		if latest, err := s.accountRepo.GetByID(ctx, account.ID); err == nil && latest != nil {
			updatedAccount = latest
		}
	}

	sortedRemaining := append([]string(nil), remaining...)
	sort.Strings(sortedRemaining)

	return &RemoveAccountModelsResult{
		RemovedModels:      removed,
		RemainingCount:     len(remaining),
		SkippedModels:      skipped,
		ExplicitSource:     "allowed_models",
		ExplicitModels:     sortedRemaining,
		ExplicitTotalCount: len(remaining),
		UpdatedAccount:     updatedAccount,
	}, nil
}
