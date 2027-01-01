package middleware

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// ContextKeyActiveSubscriptions stores all active subscriptions (in FEFO order) loaded for
// the authenticated API key's group(s), used by /v1/usage multi-subscription aggregation.
const ContextKeyActiveSubscriptions ContextKey = "active_subscriptions"

// GetActiveSubscriptionsFromContext returns all active subscriptions stored in gin.Context.
func GetActiveSubscriptionsFromContext(c *gin.Context) ([]service.UserSubscription, bool) {
	if c == nil {
		return nil, false
	}
	val, exists := c.Get(string(ContextKeyActiveSubscriptions))
	if !exists {
		return nil, false
	}
	subs, ok := val.([]service.UserSubscription)
	return subs, ok && len(subs) > 0
}

func hasActiveSubscriptionForGroup(ctx context.Context, subscriptionService *service.SubscriptionService, userID, groupID int64) bool {
	if subscriptionService == nil || !subscriptionService.SupportsMultiSubscription() || userID <= 0 || groupID <= 0 {
		return false
	}
	subs, err := subscriptionService.ListActiveSubscriptions(ctx, userID, groupID)
	return err == nil && len(subs) > 0
}

// expandGroupCandidates expands a single bound group into one or more ordered billing candidates:
//   - Active subscriptions for (user, group) in FEFO order (expires_at ASC, created_at ASC, id ASC).
//   - For standard groups, appends a trailing balance candidate ({Group: group, Subscription: nil})
//     when balance meets the auth threshold (or skipBilling/simpleMode is active).
//   - For subscription-type groups, NEVER appends a balance fallback candidate when subscriptionService != nil.
func expandGroupCandidates(
	ctx context.Context,
	apiKey *service.APIKey,
	group *service.Group,
	timedOpen *service.TimedOpenRuntimeCache,
	subscriptionService *service.SubscriptionService,
	cfg *config.Config,
	skipBilling bool,
	billingInfoRequest bool,
) ([]GroupCandidate, []service.UserSubscription, *multiGroupAuthError) {
	if group == nil || strings.EqualFold(group.Status, "deleted") {
		return nil, nil, &multiGroupAuthError{
			Status:       http.StatusForbidden,
			Code:         "GROUP_DELETED",
			Message:      "API Key 所属分组已删除",
			Ingress:      IngressRejectGroupDeleted,
			HasIngress:   true,
			OpsReason:    service.OpsClientBusinessLimitedReasonAPIKeyGroupUnavailable,
			HasOpsReason: true,
		}
	}
	if !group.IsActive() {
		return nil, nil, &multiGroupAuthError{
			Status:       http.StatusForbidden,
			Code:         "GROUP_DISABLED",
			Message:      "API Key 所属分组已停用",
			Ingress:      IngressRejectGroupDisabled,
			HasIngress:   true,
			OpsReason:    service.OpsClientBusinessLimitedReasonAPIKeyGroupUnavailable,
			HasOpsReason: true,
		}
	}

	simpleMode := cfg != nil && cfg.RunMode == config.RunModeSimple

	var activeSubs []service.UserSubscription
	var subLookupErr error
	shouldQuerySubs := subscriptionService != nil && apiKey != nil && apiKey.User != nil && !simpleMode && !billingInfoRequest &&
		(group.IsSubscriptionType() || subscriptionService.SupportsMultiSubscription())
	if shouldQuerySubs {
		subs, err := subscriptionService.ListActiveSubscriptions(ctx, apiKey.User.ID, group.ID)
		if err != nil {
			subLookupErr = err
		} else if len(subs) > 0 {
			activeSubs = subs
		}
	}

	// Exclusive group authorization: active subscription automatically grants access even on
	// is_exclusive standard groups. Otherwise evaluate published group_timed_open campaigns.
	var timedOpenGrant *service.TimedOpenGrant
	if len(activeSubs) == 0 && !group.IsSubscriptionType() && apiKey != nil && apiKey.User != nil &&
		!apiKey.User.CanBindGroup(group.ID, group.IsExclusive) {
		if timedOpen != nil {
			res := timedOpen.EvaluateAccess(ctx, apiKey.User, group.ID, time.Now().UTC(), func(lctx context.Context, uid int64) (float64, error) {
				bal, ok, err := resolveAPIKeyAuthUserBalance(lctx, uid, nil)
				if err != nil {
					return 0, err
				}
				if !ok {
					return apiKey.User.Balance, nil
				}
				return bal, nil
			})
			switch res.Decision {
			case service.TimedOpenDecisionAllowed:
				timedOpenGrant = res.Grant
			case service.TimedOpenDecisionClosedWindow:
				if !skipBilling {
					return nil, nil, timedOpenClosedAuthError(res.Info)
				}
			default:
				if skipBilling && timedOpen.HasAnyCampaignForGroup(group.ID, time.Now().UTC()) {
					// Keep read-only /v1/usage & billing info accessible during active campaign.
				} else {
					return nil, nil, &multiGroupAuthError{
						Status:       http.StatusForbidden,
						Code:         "GROUP_NOT_ALLOWED",
						Message:      "API Key 所属专属分组不再允许当前用户使用",
						Ingress:      IngressRejectGroupNotAllowed,
						HasIngress:   true,
						OpsReason:    service.OpsClientBusinessLimitedReasonAPIKeyGroupUnavailable,
						HasOpsReason: true,
					}
				}
			}
		} else {
			return nil, nil, &multiGroupAuthError{
				Status:       http.StatusForbidden,
				Code:         "GROUP_NOT_ALLOWED",
				Message:      "API Key 所属专属分组不再允许当前用户使用",
				Ingress:      IngressRejectGroupNotAllowed,
				HasIngress:   true,
				OpsReason:    service.OpsClientBusinessLimitedReasonAPIKeyGroupUnavailable,
				HasOpsReason: true,
			}
		}
	}

	hasBenefit := service.HasBenefitGroup(ctx, group.ID)
	if (hasBenefit || apiKey.BenefitOnly()) && subLookupErr != nil {
		return nil, nil, &multiGroupAuthError{Status: http.StatusServiceUnavailable, Code: "BENEFIT_UNAVAILABLE", Message: "Subscription eligibility unavailable"}
	}
	if apiKey.BenefitOnly() && !skipBilling && !hasBenefit {
		return nil, activeSubs, &multiGroupAuthError{Status: 429, Code: "BENEFIT_BUDGET", Message: "No usable token pack in this group"}
	}
	if simpleMode || skipBilling {
		cand := GroupCandidate{Group: group, TimedOpenGrant: timedOpenGrant}
		if !simpleMode && !billingInfoRequest && len(activeSubs) > 0 {
			first := activeSubs[0]
			cand.Subscription = &first
		}
		return []GroupCandidate{cand}, activeSubs, nil
	}

	var (
		candidates []GroupCandidate
		firstErr   *multiGroupAuthError
	)
	recordErr := func(err *multiGroupAuthError) {
		if firstErr == nil && err != nil {
			firstErr = err
		}
	}

	if subscriptionService != nil && len(activeSubs) > 0 {
		for i := range activeSubs {
			sub := activeSubs[i]
			needsMaintenance, validateErr := subscriptionService.ValidateAndCheckLimits(&sub, group)
			if needsMaintenance {
				refreshed, maintenanceErr := subscriptionService.EnsureWindowMaintenance(ctx, &sub)
				if maintenanceErr != nil {
					recordErr(&multiGroupAuthError{
						Status:  http.StatusInternalServerError,
						Code:    "SUBSCRIPTION_MAINTENANCE_FAILED",
						Message: "Failed to maintain subscription usage windows",
					})
					continue
				}
				sub = *refreshed
				_, validateErr = subscriptionService.ValidateAndCheckLimits(&sub, group)
			}
			if validateErr != nil {
				code := "SUBSCRIPTION_INVALID"
				status := http.StatusForbidden
				if isSubscriptionQuotaLimitError(validateErr) {
					code = "USAGE_LIMIT_EXCEEDED"
					status = http.StatusTooManyRequests
				}
				recordErr(&multiGroupAuthError{
					Status:  status,
					Code:    code,
					Message: validateErr.Error(),
				})
				continue
			}
			subCopy := sub
			candidates = append(candidates, GroupCandidate{Group: group, Subscription: &subCopy})
		}
	}

	if hasBenefit && (!group.IsSubscriptionType() || len(activeSubs) > 0) && (apiKey.BenefitOnly() || len(candidates) == 0) {
		return []GroupCandidate{{Group: group, TimedOpenGrant: timedOpenGrant}}, activeSubs, nil
	}
	if group.IsSubscriptionType() {
		if subscriptionService == nil {
			// Legacy fallback when subscriptionService is not injected.
			if apiKey != nil && apiKey.User != nil {
				insufficient, balErr := checkAPIKeyAuthBalance(ctx, apiKey, cfg, nil)
				if balErr != nil {
					recordErr(&multiGroupAuthError{
						Status:  http.StatusServiceUnavailable,
						Code:    "BILLING_SERVICE_ERROR",
						Message: "Billing service temporarily unavailable. Please retry later.",
					})
					return nil, activeSubs, firstErr
				}
				if insufficient {
					recordErr(&multiGroupAuthError{
						Status:  http.StatusForbidden,
						Code:    "INSUFFICIENT_BALANCE",
						Message: "Insufficient account balance",
					})
					return nil, activeSubs, firstErr
				}
			}
			candidates = append(candidates, GroupCandidate{Group: group})
			return candidates, activeSubs, nil
		}
		if len(activeSubs) == 0 || subLookupErr != nil {
			recordErr(&multiGroupAuthError{
				Status:  http.StatusForbidden,
				Code:    "SUBSCRIPTION_NOT_FOUND",
				Message: "No active subscription found for this group",
			})
		}
		return candidates, activeSubs, firstErr
	}

	// Standard group: if balance meets threshold, append trailing balance fallback candidate.
	// If balance is insufficient and an active subscription already hit quota (429), firstErr
	// remains 429 USAGE_LIMIT_EXCEEDED rather than overwriting with 403 INSUFFICIENT_BALANCE.
	if apiKey != nil && apiKey.User != nil {
		insufficient, balErr := checkAPIKeyAuthBalance(ctx, apiKey, cfg, nil)
		if balErr != nil {
			recordErr(&multiGroupAuthError{
				Status:  http.StatusServiceUnavailable,
				Code:    "BILLING_SERVICE_ERROR",
				Message: "Billing service temporarily unavailable. Please retry later.",
			})
		} else if insufficient {
			recordErr(&multiGroupAuthError{
				Status:  http.StatusForbidden,
				Code:    "INSUFFICIENT_BALANCE",
				Message: "Insufficient account balance",
			})
		} else {
			candidates = append(candidates, GroupCandidate{Group: group, TimedOpenGrant: timedOpenGrant})
		}
	} else {
		candidates = append(candidates, GroupCandidate{Group: group, TimedOpenGrant: timedOpenGrant})
	}

	return candidates, activeSubs, firstErr
}

func timedOpenClosedAuthError(info *service.GroupTimedOpenInfo) *multiGroupAuthError {
	msg := "该分组当前不在限时开放时段内"
	if info != nil && info.BlindBox {
		msg = "该分组今日将随机限时开放，当前尚未开放，敬请期待"
	} else if info != nil && info.NextWindowStartsAt != nil && info.NextWindowEndsAt != nil {
		loc := info.WindowLocation
		if loc == nil {
			loc = timezone.Location()
		}
		st := info.NextWindowStartsAt.In(loc).Format("15:04")
		en := info.NextWindowEndsAt.In(loc).Format("15:04")
		msg = fmt.Sprintf("该分组当前不在限时开放时段内，下次开放：%s–%s（%s）", st, en, loc)
	}
	return &multiGroupAuthError{
		Status:       http.StatusForbidden,
		Code:         "GROUP_TIMED_OPEN_CLOSED",
		Message:      msg,
		Ingress:      IngressRejectGroupTimedOpenClosed,
		HasIngress:   true,
		OpsReason:    service.OpsClientBusinessLimitedReasonAPIKeyGroupUnavailable,
		HasOpsReason: true,
	}
}

func isSubscriptionQuotaLimitError(err error) bool {
	return errors.Is(err, service.ErrDailyLimitExceeded) ||
		errors.Is(err, service.ErrWeeklyLimitExceeded) ||
		errors.Is(err, service.ErrMonthlyLimitExceeded) ||
		errors.Is(err, service.ErrHourlyLimitExceeded)
}

func abortWithMultiGroupAuthError(c *gin.Context, mgErr *multiGroupAuthError, isGoogle bool) {
	if mgErr == nil {
		return
	}
	if mgErr.HasOpsReason {
		service.MarkOpsClientBusinessLimited(c, mgErr.OpsReason)
	}
	if mgErr.HasIngress {
		MarkIngressRejected(c, mgErr.Ingress)
	}
	if isGoogle {
		abortWithGoogleError(c, mgErr.Status, mgErr.Message)
		return
	}
	AbortWithError(c, mgErr.Status, mgErr.Code, mgErr.Message)
}
