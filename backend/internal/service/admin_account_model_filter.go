package service

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/Wei-Shaw/sub2api/internal/pkg/gemini"
	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/typesafe"
	"github.com/Wei-Shaw/sub2api/internal/pkg/xai"
)

const accountModelFilterMaxLength = 100

// PlatformModelCatalogReader is the narrow pricing-catalog dependency used by
// the account model filter. PricingService implements it in production; tests
// can provide a small fake without constructing a full pricing service.
type PlatformModelCatalogReader interface {
	ListModelNamesForPlatform(platform domain.PlatformSpec) []string
}

// accountModelFilterOrderedLister is implemented by the production repository.
// The option avoids widening AccountRepository just for the model-filter
// pagination path, which needs every candidate in the existing SQL sort order
// before pagination.
type accountModelFilterOrderedLister interface {
	ListAllWithFiltersOrdered(
		ctx context.Context,
		params pagination.PaginationParams,
		platform, accountType, status, search string,
		groupID int64,
		privacyMode string,
	) ([]Account, error)
}

func normalizeAccountModelFilter(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > accountModelFilterMaxLength {
		value = value[:accountModelFilterMaxLength]
	}
	return value
}

// accountMatchesModelFilter reports whether the account can statically serve
// the requested model search. It deliberately ignores live/transient state:
// status, rate limits, overload and per-model cooldowns are handled elsewhere.
func accountMatchesModelFilter(account *Account, query string, catalog PlatformModelCatalogReader) bool {
	query = normalizeAccountModelFilter(query)
	if query == "" {
		return true
	}
	if account == nil {
		return false
	}

	mapping, explicit := configuredAccountModelMapping(account)
	if account.IsOpenAIPassthroughEnabled() {
		if account.IsOpenAIPassthroughModelFilterEnabled() {
			mapping = account.GetModelMapping()
			explicit = true
		} else {
			mapping = nil
			explicit = false
		}
	}

	queryVariants := accountModelQueryVariants(account.Platform, query)
	if explicit {
		return modelMappingMatchesQuery(mapping, queryVariants, account.Platform)
	}

	candidates := accountDefaultModelCandidates(account, catalog)
	if modelCandidatesMatchQuery(candidates, queryVariants) {
		return true
	}

	if account.IsOpenAI() {
		for _, variant := range queryVariants {
			if isOpenAIFamilyModelName(variant) && openAIModelQueryServable(account, variant) {
				return true
			}
		}
	}
	return false
}

func configuredAccountModelMapping(account *Account) (map[string]string, bool) {
	if account == nil || account.Credentials == nil {
		return nil, false
	}
	raw, ok := account.Credentials["model_mapping"]
	if !ok || stringMappingFromRaw(raw) == nil {
		return nil, false
	}
	return account.GetModelMapping(), true
}

func accountModelQueryVariants(platform, query string) []string {
	seen := make(map[string]struct{}, 8)
	variants := make([]string, 0, 8)
	add := func(value string) {
		value = strings.ToLower(strings.TrimSpace(value))
		if value == "" {
			return
		}
		if _, exists := seen[value]; exists {
			return
		}
		seen[value] = struct{}{}
		variants = append(variants, value)
	}

	add(query)
	claudeNormalized := normalizeClaudeCodeLongContextModel(query)
	add(claudeNormalized)
	add(normalizeRequestedModelForLookup(platform, claudeNormalized))

	for _, value := range append([]string(nil), variants...) {
		if index := strings.LastIndex(value, "/"); index >= 0 && index+1 < len(value) {
			add(value[index+1:])
		}
		add(strings.TrimPrefix(value, "models/"))
	}
	return variants
}

func modelMappingMatchesQuery(mapping map[string]string, queryVariants []string, platform string) bool {
	for rawKey := range mapping {
		key := strings.TrimSpace(rawKey)
		if key == "" {
			continue
		}
		keyVariants := accountModelQueryVariants(platform, key)
		if len(keyVariants) == 0 {
			continue
		}
		for _, keyVariant := range keyVariants {
			for _, query := range queryVariants {
				if strings.Contains(keyVariant, query) {
					return true
				}
				if strings.Contains(query, "*") && wildcardMatchFold(query, keyVariant) {
					return true
				}
				if !strings.Contains(keyVariant, "*") {
					continue
				}
				if wildcardMatchFold(keyVariant, query) {
					return true
				}
				if strings.HasSuffix(keyVariant, "*") {
					prefix := strings.TrimSuffix(keyVariant, "*")
					if strings.Contains(prefix, query) || strings.Contains(query, prefix) {
						return true
					}
					if wildcardMatchFold(keyVariant, prefix+query) {
						return true
					}
				}
			}
		}
	}
	return false
}

func modelCandidatesMatchQuery(candidates, queryVariants []string) bool {
	for _, candidate := range candidates {
		candidate = strings.ToLower(strings.TrimSpace(candidate))
		if candidate == "" {
			continue
		}
		for _, query := range queryVariants {
			if query == "" {
				continue
			}
			if strings.Contains(candidate, query) {
				return true
			}
			if strings.Contains(query, "*") && wildcardMatchFold(query, candidate) {
				return true
			}
		}
	}
	return false
}

func accountDefaultModelCandidates(account *Account, catalog PlatformModelCatalogReader) []string {
	if account == nil {
		return nil
	}

	candidates := make([]string, 0, 32)
	seen := make(map[string]struct{}, 32)
	add := func(values ...string) {
		for _, value := range values {
			value = strings.TrimSpace(value)
			if value == "" {
				continue
			}
			value = strings.TrimPrefix(value, "models/")
			if _, exists := seen[value]; exists {
				continue
			}
			seen[value] = struct{}{}
			candidates = append(candidates, value)
		}
	}
	addCatalog := func(platformID string) {
		spec, ok := domain.LookupPlatform(platformID)
		if !ok || spec.LiteLLMProvider == "" || catalog == nil {
			return
		}
		add(catalog.ListModelNamesForPlatform(spec)...)
	}

	switch account.Platform {
	case PlatformAnthropic:
		if account.Type == AccountTypeBedrock {
			modelIDs := make([]string, 0, len(claude.DefaultModels)+len(domain.DefaultBedrockModelMapping))
			for _, model := range claude.DefaultModels {
				modelIDs = append(modelIDs, model.ID)
			}
			for modelID := range domain.DefaultBedrockModelMapping {
				modelIDs = append(modelIDs, modelID)
			}
			if catalog != nil {
				if spec, ok := domain.LookupPlatform(PlatformAnthropic); ok {
					modelIDs = append(modelIDs, catalog.ListModelNamesForPlatform(spec)...)
				}
			}
			for _, modelID := range modelIDs {
				resolved, ok := ResolveBedrockModelID(account, modelID)
				if !ok {
					continue
				}
				add(modelID, resolved)
			}
			return candidates
		}
		for _, model := range claude.DefaultModels {
			add(model.ID)
		}
		addCatalog(PlatformAnthropic)

	case PlatformOpenAI:
		for _, model := range openai.DefaultModels {
			add(model.ID)
		}
		addCatalog(PlatformOpenAI)
		if account.IsOpenAIOAuthLike() || account.IsShadow() {
			filtered := candidates[:0]
			for _, candidate := range candidates {
				if isRetiredOpenAISubscriptionModel(account, candidate) {
					continue
				}
				if !isOpenAIOAuthServableModel(candidate) {
					continue
				}
				filtered = append(filtered, candidate)
			}
			candidates = filtered
		}

	case PlatformGemini:
		if account.IsGeminiGoogleOne() {
			for _, model := range geminicli.GoogleOneModels {
				add(model.ID)
			}
			for key := range account.GetModelMapping() {
				add(key)
			}
			return candidates
		}
		for _, model := range geminicli.DefaultModels {
			add(model.ID)
		}
		for _, model := range gemini.DefaultModels() {
			add(model.Name)
		}
		addCatalog(PlatformGemini)

	case PlatformAntigravity:
		for key := range domain.DefaultAntigravityModelMapping {
			add(key)
		}
		for _, model := range antigravity.DefaultModels() {
			add(model.ID)
		}

	case PlatformGrok:
		for key := range xai.DefaultModelMapping() {
			add(key)
		}
		for _, model := range xai.DefaultModels() {
			add(model.ID)
		}
		addCatalog(PlatformGrok)

	case PlatformDeepseek:
		add(deepseekServableModels...)

	case PlatformOpenCodeGo:
		add(DefaultOpenCodeGoModelIDs()...)
		addCatalog(PlatformOpenCodeGo)

	case PlatformTypeSafe:
		add(typesafe.JevLatestModel)

	default:
		spec, ok := domain.LookupPlatform(account.Platform)
		if !ok || spec.LiteLLMProvider == "" || catalog == nil {
			return candidates
		}
		add(catalog.ListModelNamesForPlatform(spec)...)
	}
	return candidates
}

func isOpenAIFamilyModelName(model string) bool {
	model = strings.ToLower(strings.TrimSpace(model))
	if model == "" {
		return false
	}
	for _, prefix := range []string{"gpt-", "chatgpt-", "codex-"} {
		if strings.HasPrefix(model, prefix) && len(model) > len(prefix) {
			return true
		}
	}
	if len(model) >= 2 && model[0] == 'o' && model[1] >= '1' && model[1] <= '9' {
		return len(model) == 2 || model[2] == '-'
	}
	return false
}

func openAIModelQueryServable(account *Account, model string) bool {
	if account == nil {
		return false
	}
	if account.IsOpenAIOAuthLike() || account.IsShadow() {
		if isRetiredOpenAISubscriptionModel(account, model) {
			return false
		}
		return isOpenAIOAuthServableModel(model)
	}
	return true
}

func wildcardMatchFold(pattern, value string) bool {
	pattern = strings.ToLower(strings.TrimSpace(pattern))
	value = strings.ToLower(strings.TrimSpace(value))
	if pattern == "" {
		return false
	}
	if !strings.Contains(pattern, "*") {
		return pattern == value
	}

	parts := strings.Split(pattern, "*")
	if parts[0] != "" {
		if !strings.HasPrefix(value, parts[0]) {
			return false
		}
		value = value[len(parts[0]):]
	}
	for index := 1; index < len(parts); index++ {
		part := parts[index]
		if part == "" {
			continue
		}
		if index == len(parts)-1 && !strings.HasSuffix(pattern, "*") {
			return strings.HasSuffix(value, part)
		}
		position := strings.Index(value, part)
		if position < 0 {
			return false
		}
		value = value[position+len(part):]
	}
	return true
}

func (s *adminServiceImpl) listAccountsForModelFilter(
	ctx context.Context,
	params pagination.PaginationParams,
	platform, accountType, status, search, model string,
	groupID int64,
	privacyMode string,
) ([]Account, int64, error) {
	var (
		accounts []Account
		err      error
	)
	if ordered, ok := s.accountRepo.(accountModelFilterOrderedLister); ok {
		accounts, err = ordered.ListAllWithFiltersOrdered(ctx, params, platform, accountType, status, search, groupID, privacyMode)
	} else {
		accounts, err = s.accountRepo.ListAllWithFilters(ctx, platform, accountType, status, search, groupID, privacyMode)
		if err == nil {
			sortAccountsForModelFilter(accounts, params)
		}
	}
	if err != nil {
		return nil, 0, err
	}

	matched := make([]Account, 0, len(accounts))
	for index := range accounts {
		if accountMatchesModelFilter(&accounts[index], model, s.platformModelCatalog) {
			matched = append(matched, accounts[index])
		}
	}

	total := int64(len(matched))
	offset := params.Offset()
	if offset >= len(matched) {
		return []Account{}, total, nil
	}
	end := offset + params.Limit()
	if end > len(matched) {
		end = len(matched)
	}
	return matched[offset:end], total, nil
}

func (s *adminServiceImpl) filterAccountsByModelFilter(accounts []Account, model string) []Account {
	if normalizeAccountModelFilter(model) == "" {
		return accounts
	}
	matched := make([]Account, 0, len(accounts))
	for index := range accounts {
		if accountMatchesModelFilter(&accounts[index], model, s.platformModelCatalog) {
			matched = append(matched, accounts[index])
		}
	}
	return matched
}

// sortAccountsForModelFilter is the fallback for repositories/test doubles
// that only implement ListAllWithFilters. Production uses the SQL-ordered
// repository method so JSONB billing-rate ordering stays identical.
func sortAccountsForModelFilter(accounts []Account, params pagination.PaginationParams) {
	sortBy := strings.ToLower(strings.TrimSpace(params.SortBy))
	descending := params.NormalizedSortOrder(pagination.SortOrderAsc) == pagination.SortOrderDesc
	less := func(left, right Account) bool {
		switch sortBy {
		case "id":
			return left.ID < right.ID
		case "status":
			return left.Status < right.Status
		case "schedulable":
			return !left.Schedulable && right.Schedulable
		case "priority":
			return left.Priority < right.Priority
		case "rate_multiplier":
			return accountRateMultiplier(left) < accountRateMultiplier(right)
		case "last_used_at":
			return timeBefore(left.LastUsedAt, right.LastUsedAt)
		case "created_at":
			return left.CreatedAt.Before(right.CreatedAt)
		case "expires_at":
			return timeBefore(left.ExpiresAt, right.ExpiresAt)
		case "upstream_billing_rate":
			return accountUpstreamBillingRate(left) < accountUpstreamBillingRate(right)
		default:
			return strings.ToLower(left.Name) < strings.ToLower(right.Name)
		}
	}
	sort.SliceStable(accounts, func(i, j int) bool {
		if less(accounts[i], accounts[j]) {
			return !descending
		}
		if less(accounts[j], accounts[i]) {
			return descending
		}
		if descending {
			return accounts[i].ID > accounts[j].ID
		}
		return accounts[i].ID < accounts[j].ID
	})
}

func accountRateMultiplier(account Account) float64 {
	if account.RateMultiplier == nil {
		return 1
	}
	return *account.RateMultiplier
}

func timeBefore(left, right *time.Time) bool {
	if left == nil {
		return false
	}
	if right == nil {
		return true
	}
	return left.Before(*right)
}

func accountUpstreamBillingRate(account Account) float64 {
	snapshot, ok := account.Extra[UpstreamBillingProbeExtraKey].(map[string]any)
	if !ok {
		return 0
	}
	data, ok := snapshot["data"].(map[string]any)
	if !ok {
		return 0
	}
	for _, key := range []string{"resolved_rate_multiplier", "effective_rate_multiplier"} {
		switch value := data[key].(type) {
		case float64:
			return value
		case json.Number:
			if parsed, err := value.Float64(); err == nil {
				return parsed
			}
		}
	}
	return 0
}
