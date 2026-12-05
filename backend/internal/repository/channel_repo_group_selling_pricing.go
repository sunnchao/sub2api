package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// --- 分组售价规则 ---

// batchLoadGroupSellingPricingRules 批量加载多个渠道的分组售价规则（含显式模型定价）
func (r *channelRepository) batchLoadGroupSellingPricingRules(ctx context.Context, channelIDs []int64) (map[int64][]service.GroupSellingPricingRule, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, channel_id, name, group_ids, sort_order, rate_multiplier, created_at, updated_at
		 FROM channel_group_selling_pricing_rules
		 WHERE channel_id = ANY($1)
		 ORDER BY channel_id, sort_order, id`,
		pq.Array(channelIDs),
	)
	if err != nil {
		return nil, fmt.Errorf("batch load group selling pricing rules: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var allRules []service.GroupSellingPricingRule
	var ruleIDs []int64
	for rows.Next() {
		var rule service.GroupSellingPricingRule
		if err := rows.Scan(
			&rule.ID, &rule.ChannelID, &rule.Name,
			pq.Array(&rule.GroupIDs),
			&rule.SortOrder, &rule.RateMultiplier,
			&rule.CreatedAt, &rule.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan group selling pricing rule: %w", err)
		}
		ruleIDs = append(ruleIDs, rule.ID)
		allRules = append(allRules, rule)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate group selling pricing rules: %w", err)
	}

	// 批量加载规则的显式模型定价（rate_multiplier 为 nil 时才有意义）
	pricingMap, err := r.batchLoadGroupSellingModelPricing(ctx, ruleIDs)
	if err != nil {
		return nil, err
	}

	result := make(map[int64][]service.GroupSellingPricingRule, len(channelIDs))
	for i := range allRules {
		allRules[i].Pricing = pricingMap[allRules[i].ID]
		result[allRules[i].ChannelID] = append(result[allRules[i].ChannelID], allRules[i])
	}
	return result, nil
}

// batchLoadGroupSellingModelPricing 批量加载分组售价规则的显式模型定价
func (r *channelRepository) batchLoadGroupSellingModelPricing(ctx context.Context, ruleIDs []int64) (map[int64][]service.ChannelModelPricing, error) {
	if len(ruleIDs) == 0 {
		return make(map[int64][]service.ChannelModelPricing), nil
	}
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, rule_id, platform, models, billing_mode,
		        rate_multiplier, input_price, output_price,
		        cache_write_price, cache_write_1h_price, cache_write_12h_price, cache_read_price,
		        fast_multiplier, flex_multiplier, ultrafast_multiplier,
		        reasoning_effort_multipliers,
		        image_input_price, image_output_price, image_cache_read_price,
		        audio_input_price, audio_output_price,
		        per_request_price, time_pricing, created_at, updated_at
		 FROM channel_group_selling_model_pricing
		 WHERE rule_id = ANY($1)
		 ORDER BY rule_id, id`,
		pq.Array(ruleIDs),
	)
	if err != nil {
		return nil, fmt.Errorf("batch load group selling model pricing: %w", err)
	}
	defer func() { _ = rows.Close() }()

	pricingMap := make(map[int64][]service.ChannelModelPricing, len(ruleIDs))
	var pricingIDs []int64
	for rows.Next() {
		var p service.ChannelModelPricing
		var ruleID int64
		var modelsJSON, reasoningEffortMultipliersJSON, timePricingJSON []byte
		if err := rows.Scan(
			&p.ID, &ruleID, &p.Platform, &modelsJSON, &p.BillingMode,
			&p.RateMultiplier, &p.InputPrice, &p.OutputPrice,
			&p.CacheWritePrice, &p.CacheWrite1hPrice, &p.CacheWrite12hPrice, &p.CacheReadPrice,
			&p.FastMultiplier, &p.FlexMultiplier, &p.UltrafastMultiplier,
			&reasoningEffortMultipliersJSON,
			&p.ImageInputPrice, &p.ImageOutputPrice, &p.ImageCacheReadPrice,
			&p.AudioInputPrice, &p.AudioOutputPrice,
			&p.PerRequestPrice, &timePricingJSON, &p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan group selling model pricing: %w", err)
		}
		if err := json.Unmarshal(modelsJSON, &p.Models); err != nil {
			p.Models = []string{}
		}
		multipliers, err := unmarshalReasoningEffortMultipliers(reasoningEffortMultipliersJSON)
		if err != nil {
			return nil, err
		}
		p.ReasoningEffortMultipliers = multipliers
		p.TimePricing, err = unmarshalChannelTimePricing(timePricingJSON)
		if err != nil {
			return nil, err
		}
		pricingIDs = append(pricingIDs, p.ID)
		pricingMap[ruleID] = append(pricingMap[ruleID], p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate group selling model pricing: %w", err)
	}
	if len(pricingIDs) > 0 {
		intervals, err := r.batchLoadGroupSellingIntervals(ctx, pricingIDs)
		if err != nil {
			return nil, err
		}
		for ruleID, pricing := range pricingMap {
			for i := range pricing {
				pricing[i].Intervals = intervals[pricing[i].ID]
			}
			pricingMap[ruleID] = pricing
		}
	}
	return pricingMap, nil
}

func (r *channelRepository) batchLoadGroupSellingIntervals(ctx context.Context, pricingIDs []int64) (map[int64][]service.PricingInterval, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, pricing_id, min_tokens, max_tokens, tier_label,
		        input_price, output_price, cache_write_price, cache_write_1h_price, cache_write_12h_price, cache_read_price,
		        image_input_price, image_output_price, image_cache_read_price, audio_input_price, audio_output_price,
		        input_multiplier, output_multiplier, cache_write_multiplier, cache_read_multiplier,
		        per_request_price, sort_order, created_at, updated_at
		 FROM channel_group_selling_pricing_intervals
		 WHERE pricing_id = ANY($1) ORDER BY pricing_id, sort_order, id`,
		pq.Array(pricingIDs),
	)
	if err != nil {
		return nil, fmt.Errorf("batch load group selling pricing intervals: %w", err)
	}
	defer func() { _ = rows.Close() }()

	intervals := make(map[int64][]service.PricingInterval, len(pricingIDs))
	for rows.Next() {
		var iv service.PricingInterval
		if err := rows.Scan(
			&iv.ID, &iv.PricingID, &iv.MinTokens, &iv.MaxTokens, &iv.TierLabel,
			&iv.InputPrice, &iv.OutputPrice, &iv.CacheWritePrice, &iv.CacheWrite1hPrice, &iv.CacheWrite12hPrice, &iv.CacheReadPrice,
			&iv.ImageInputPrice, &iv.ImageOutputPrice, &iv.ImageCacheReadPrice, &iv.AudioInputPrice, &iv.AudioOutputPrice,
			&iv.InputMultiplier, &iv.OutputMultiplier, &iv.CacheWriteMultiplier, &iv.CacheReadMultiplier,
			&iv.PerRequestPrice, &iv.SortOrder, &iv.CreatedAt, &iv.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan group selling pricing interval: %w", err)
		}
		intervals[iv.PricingID] = append(intervals[iv.PricingID], iv)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate group selling pricing intervals: %w", err)
	}
	return intervals, nil
}

// loadGroupSellingPricingRules 加载单个渠道的分组售价规则（供 GetByID 使用）
func (r *channelRepository) loadGroupSellingPricingRules(ctx context.Context, channelID int64) ([]service.GroupSellingPricingRule, error) {
	result, err := r.batchLoadGroupSellingPricingRules(ctx, []int64{channelID})
	if err != nil {
		return nil, err
	}
	return result[channelID], nil
}

// replaceGroupSellingPricingRulesTx 在事务中替换渠道的分组售价规则（删除旧的 + 插入新的）
func replaceGroupSellingPricingRulesTx(ctx context.Context, tx *sql.Tx, channelID int64, rules []service.GroupSellingPricingRule) error {
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM channel_group_selling_pricing_rules WHERE channel_id = $1`, channelID,
	); err != nil {
		return fmt.Errorf("delete old group selling pricing rules: %w", err)
	}
	for i := range rules {
		rules[i].ChannelID = channelID
		if err := createGroupSellingPricingRuleTx(ctx, tx, &rules[i]); err != nil {
			return fmt.Errorf("insert group selling pricing rule: %w", err)
		}
	}
	return nil
}

// createGroupSellingPricingRuleTx 在事务中创建单条分组售价规则及其显式模型定价
func createGroupSellingPricingRuleTx(ctx context.Context, tx *sql.Tx, rule *service.GroupSellingPricingRule) error {
	err := tx.QueryRowContext(ctx,
		`INSERT INTO channel_group_selling_pricing_rules
		 (channel_id, name, group_ids, sort_order, rate_multiplier)
		 VALUES ($1, $2, $3, $4, $5)
		 RETURNING id, created_at, updated_at`,
		rule.ChannelID, rule.Name, pq.Array(rule.GroupIDs), rule.SortOrder, rule.RateMultiplier,
	).Scan(&rule.ID, &rule.CreatedAt, &rule.UpdatedAt)
	if err != nil {
		return fmt.Errorf("insert group selling pricing rule: %w", err)
	}
	for j := range rule.Pricing {
		if err := createGroupSellingModelPricingTx(ctx, tx, rule.ID, &rule.Pricing[j]); err != nil {
			return err
		}
	}
	return nil
}

// createGroupSellingModelPricingTx 在事务中创建单条分组售价规则的显式模型定价
func createGroupSellingModelPricingTx(ctx context.Context, tx *sql.Tx, ruleID int64, pricing *service.ChannelModelPricing) error {
	modelsJSON, err := json.Marshal(pricing.Models)
	if err != nil {
		return fmt.Errorf("marshal models: %w", err)
	}
	reasoningEffortMultipliersJSON, err := marshalReasoningEffortMultipliers(pricing.ReasoningEffortMultipliers)
	if err != nil {
		return err
	}
	timePricingJSON, err := marshalChannelTimePricing(pricing.TimePricing)
	if err != nil {
		return err
	}
	billingMode := pricing.BillingMode
	if billingMode == "" {
		billingMode = service.BillingModeToken
	}
	err = tx.QueryRowContext(ctx,
		`INSERT INTO channel_group_selling_model_pricing
		 (rule_id, platform, models, billing_mode,
		  rate_multiplier, input_price, output_price,
		  cache_write_price, cache_write_1h_price, cache_write_12h_price, cache_read_price,
		  fast_multiplier, flex_multiplier, ultrafast_multiplier,
		  reasoning_effort_multipliers,
		  image_input_price, image_output_price, image_cache_read_price,
		  audio_input_price, audio_output_price,
		  per_request_price, time_pricing)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22)
		 RETURNING id, created_at, updated_at`,
		ruleID, pricing.Platform, modelsJSON, billingMode,
		pricing.RateMultiplier, pricing.InputPrice, pricing.OutputPrice,
		pricing.CacheWritePrice, pricing.CacheWrite1hPrice, pricing.CacheWrite12hPrice, pricing.CacheReadPrice,
		pricing.FastMultiplier, pricing.FlexMultiplier, pricing.UltrafastMultiplier,
		reasoningEffortMultipliersJSON,
		pricing.ImageInputPrice, pricing.ImageOutputPrice, pricing.ImageCacheReadPrice,
		pricing.AudioInputPrice, pricing.AudioOutputPrice,
		pricing.PerRequestPrice, timePricingJSON,
	).Scan(&pricing.ID, &pricing.CreatedAt, &pricing.UpdatedAt)
	if err != nil {
		return fmt.Errorf("insert group selling model pricing: %w", err)
	}
	for i := range pricing.Intervals {
		pricing.Intervals[i].PricingID = pricing.ID
		if err := createGroupSellingIntervalTx(ctx, tx, &pricing.Intervals[i]); err != nil {
			return err
		}
	}
	return nil
}

func createGroupSellingIntervalTx(ctx context.Context, tx *sql.Tx, iv *service.PricingInterval) error {
	return tx.QueryRowContext(ctx,
		`INSERT INTO channel_group_selling_pricing_intervals
		 (pricing_id, min_tokens, max_tokens, tier_label,
		  input_price, output_price, cache_write_price, cache_write_1h_price, cache_write_12h_price, cache_read_price,
		  image_input_price, image_output_price, image_cache_read_price, audio_input_price, audio_output_price,
		  input_multiplier, output_multiplier, cache_write_multiplier, cache_read_multiplier,
		  per_request_price, sort_order)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21)
		 RETURNING id, created_at, updated_at`,
		iv.PricingID, iv.MinTokens, iv.MaxTokens, iv.TierLabel,
		iv.InputPrice, iv.OutputPrice, iv.CacheWritePrice, iv.CacheWrite1hPrice, iv.CacheWrite12hPrice, iv.CacheReadPrice,
		iv.ImageInputPrice, iv.ImageOutputPrice, iv.ImageCacheReadPrice, iv.AudioInputPrice, iv.AudioOutputPrice,
		iv.InputMultiplier, iv.OutputMultiplier, iv.CacheWriteMultiplier, iv.CacheReadMultiplier,
		iv.PerRequestPrice, iv.SortOrder,
	).Scan(&iv.ID, &iv.CreatedAt, &iv.UpdatedAt)
}
