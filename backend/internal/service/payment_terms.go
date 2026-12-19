package service

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	// ReasonRechargeTermsNotConfirmed is returned when pre-purchase recharge terms
	// confirmation is enabled and the user has not confirmed yet.
	ReasonRechargeTermsNotConfirmed = "RECHARGE_TERMS_NOT_CONFIRMED"
)

// PaymentTermsConfirmation stores a user's first confirmation of the pre-purchase
// recharge terms of service.
type PaymentTermsConfirmation struct {
	UserID      int64
	ConfirmedAt time.Time
	ClientIP    string
	UserAgent   string
}

// PaymentTermsRepository persists and queries per-user pre-purchase terms confirmations.
type PaymentTermsRepository interface {
	GetConfirmedAt(ctx context.Context, userID int64) (*time.Time, error)
	ConfirmOnce(ctx context.Context, record PaymentTermsConfirmation) (time.Time, error)
}

func normalizePaymentTermsRepo(repo PaymentTermsRepository) PaymentTermsRepository {
	if repo == nil {
		return nil
	}
	v := reflect.ValueOf(repo)
	if v.Kind() == reflect.Pointer && v.IsNil() {
		return nil
	}
	return repo
}

// SetPaymentTermsRepo injects the sidecar repository for pre-purchase terms confirmations.
func (s *PaymentService) SetPaymentTermsRepo(repo PaymentTermsRepository) {
	if s == nil {
		return
	}
	s.paymentTermsRepo = normalizePaymentTermsRepo(repo)
}

// GetPaymentTermsConfirmedAt returns the timestamp when userID confirmed the
// pre-purchase recharge terms, or nil if the user has not confirmed yet.
func (s *PaymentService) GetPaymentTermsConfirmedAt(ctx context.Context, userID int64) (*time.Time, error) {
	if userID <= 0 {
		return nil, infraerrors.BadRequest("INVALID_INPUT", "invalid user id")
	}
	if s == nil || s.paymentTermsRepo == nil {
		return nil, errors.New("payment terms repository is not configured")
	}
	return s.paymentTermsRepo.GetConfirmedAt(ctx, userID)
}

// ConfirmPaymentTerms records a user's pre-purchase terms confirmation idempotently.
// Repeated calls preserve and return the original confirmation timestamp.
func (s *PaymentService) ConfirmPaymentTerms(ctx context.Context, userID int64, clientIP, userAgent string) (time.Time, error) {
	if userID <= 0 {
		return time.Time{}, infraerrors.BadRequest("INVALID_INPUT", "invalid user id")
	}
	if s == nil || s.paymentTermsRepo == nil {
		return time.Time{}, errors.New("payment terms repository is not configured")
	}
	if s.userRepo != nil {
		user, err := s.userRepo.GetByID(ctx, userID)
		if err != nil {
			return time.Time{}, fmt.Errorf("get user: %w", err)
		}
		if user.Status != payment.EntityStatusActive {
			return time.Time{}, infraerrors.Forbidden("USER_INACTIVE", "user account is disabled")
		}
	}
	confirmedAt, err := s.paymentTermsRepo.ConfirmOnce(ctx, PaymentTermsConfirmation{
		UserID:      userID,
		ConfirmedAt: time.Now().UTC(),
		ClientIP:    strings.TrimSpace(clientIP),
		UserAgent:   strings.TrimSpace(userAgent),
	})
	if err != nil {
		return time.Time{}, fmt.Errorf("confirm payment terms: %w", err)
	}
	return confirmedAt.UTC(), nil
}

// ensurePaymentTermsConfirmed enforces the pre-purchase terms gate when enabled.
// It fails closed if the repository is unavailable or returns an error.
func (s *PaymentService) ensurePaymentTermsConfirmed(ctx context.Context, userID int64, cfg *PaymentConfig) error {
	if cfg == nil || !cfg.RechargeTermsRequired {
		return nil
	}
	confirmedAt, err := s.GetPaymentTermsConfirmedAt(ctx, userID)
	if err != nil {
		return fmt.Errorf("check payment terms confirmation: %w", err)
	}
	if confirmedAt == nil {
		return infraerrors.Forbidden(
			ReasonRechargeTermsNotConfirmed,
			"please read and confirm the recharge terms of service before purchasing",
		)
	}
	return nil
}
