package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/laravel-paas/backend/internal/services/billing/duitku"
	"github.com/laravel-paas/backend/internal/services/billing/gateway"
	"github.com/laravel-paas/shared/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func unconfirmedDuitku(db *gorm.DB) *gorm.DB {
	return db.Model(&models.Topup{}).Where("provider = ? AND status = ? AND provider_request_state = ? AND provider_transaction_id IS NULL", models.BillingProviderDuitku, models.TopupStatusPending, providerRequestCreating)
}

const (
	duitkuCheckoutTTL = duitku.ExpiryMinutes * time.Minute
	duitkuGrace       = 5 * time.Minute
)

func duitkuDeadline(t models.Topup) time.Time {
	if t.ExpiresAt != nil {
		return *t.ExpiresAt
	}
	// Invoices created before expires_at was stored all used a 60-minute period.
	return t.CreatedAt.Add(time.Hour)
}

func checkoutTimes(t models.Topup, now time.Time) (*time.Time, *time.Time) {
	if t.Provider != models.BillingProviderDuitku || (t.Status != models.TopupStatusPending && t.Status != models.TopupStatusExpired) {
		return nil, nil
	}
	deadline := duitkuDeadline(t)
	return &deadline, &now
}

// Expiry closes checkout only. No provider polling or terminal payment event:
// a verified late payment may still credit the wallet once.
func expireDuitkuCheckouts(db *gorm.DB, now time.Time, walletID uint) error {
	// New deadlines are stored in UTC. Legacy rows used GORM's local creation time.
	cutoff := now.UTC().Add(-duitkuGrace)
	candidates := db.Model(&models.Topup{}).Select("id").
		Where("provider = ? AND status = ?", models.BillingProviderDuitku, models.TopupStatusPending).
		Where("expires_at <= ? OR (expires_at IS NULL AND created_at <= ?)", cutoff, cutoff.Add(-time.Hour).Local())
	if walletID != 0 {
		candidates = candidates.Where("wallet_id = ?", walletID)
	}
	// The conditional UPDATE serializes concurrent sweeps with settlement.
	return db.Model(&models.Topup{}).Where("status = ? AND id IN (?)", models.TopupStatusPending, candidates.Order("id").Limit(100)).
		Updates(map[string]any{"status": models.TopupStatusExpired, "provider_request_state": providerRequestTerminal}).Error
}

func (s *TopupService) ProcessDuitkuWebhook(ctx context.Context, body []byte) error {
	if err := s.validatePaymentProcessing(ctx); err != nil {
		return err
	}
	if !s.cfg.DuitkuReady() || s.duitkuGateway == nil {
		return ErrTopupDisabled
	}
	event, err := s.duitkuGateway.VerifyCallback(body)
	if err != nil {
		return err
	}
	status, err := event.TopupStatus()
	if err != nil {
		return err
	}
	err = s.settleDuitku(ctx, event.OrderID, event.Reference, event.Amount, status, "callback")
	if !errors.Is(err, ErrTopupRecoveryRequired) {
		return err
	}
	// A callback may arrive before the create response, or after a network timeout.
	var topup models.Topup
	if err := s.db.WithContext(ctx).Where("provider = ? AND provider_order_id = ?", models.BillingProviderDuitku, event.OrderID).First(&topup).Error; err != nil {
		return err
	}
	return s.checkDuitku(ctx, topup, "callback", &event)
}

func (s *TopupService) checkDuitku(ctx context.Context, topup models.Topup, source string, callback *duitku.Callback) error {
	if s.duitkuGateway == nil {
		return ErrTopupDisabled
	}
	result, err := s.duitkuGateway.GetTransactionStatus(ctx, topup.ProviderOrderID)
	if err != nil {
		return err
	}
	if result.OrderID != topup.ProviderOrderID || result.Amount != topup.AmountMinor || !gateway.ValidOrderRef(result.Reference) {
		return ErrInvalidPaymentNotification
	}
	status, err := result.TopupStatus()
	if err != nil {
		return err
	}
	if callback != nil {
		signed, err := callback.TopupStatus()
		if err != nil || callback.Reference != result.Reference || (status != models.TopupStatusPending && status != signed) {
			return ErrInvalidPaymentNotification
		}
		// The status endpoint can lag behind a signed callback for the same reference.
		status = signed
	}
	if topup.ProviderTransactionID == nil {
		db := s.db.WithContext(ctx).Model(&models.Topup{}).Where("id = ? AND provider_transaction_id IS NULL", topup.ID)
		updates := map[string]any{"provider_transaction_id": result.Reference}
		if status == models.TopupStatusPending && topup.Status == models.TopupStatusPending {
			// Expiry can win during the inquiry. Keep the reference for late settlement only.
			updates["provider_payment_token"] = gorm.Expr("CASE WHEN status = ? THEN ? ELSE provider_payment_token END", models.TopupStatusPending, result.Reference)
			updates["provider_payment_url"] = gorm.Expr("CASE WHEN status = ? THEN ? ELSE provider_payment_url END", models.TopupStatusPending, duitku.CheckoutURL(result.Reference))
			updates["provider_request_state"] = gorm.Expr("CASE WHEN status = ? THEN ? ELSE provider_request_state END", models.TopupStatusPending, providerRequestReady)
		}
		if err := db.Where("provider_request_state = ? OR status = ?", providerRequestCreating, models.TopupStatusExpired).Updates(updates).Error; err != nil {
			return err
		}
	}
	return s.settleDuitku(ctx, result.OrderID, result.Reference, result.Amount, status, source)
}

// settleDuitku accepts only authenticated callback or server status results.
// Only development accepts Duitku sandbox events, including after a gateway switch.
func (s *TopupService) settleDuitku(ctx context.Context, orderID, reference string, amount int64, status models.TopupStatus, source string) error {
	if !gateway.ValidOrderRef(orderID) || len(orderID) > 50 || reference == "" || amount <= 0 {
		return ErrInvalidPaymentNotification
	}
	switch status {
	case models.TopupStatusPending, models.TopupStatusPaid, models.TopupStatusFailed:
	default:
		return ErrInvalidPaymentNotification
	}

	if !s.cfg.DuitkuReady() {
		return ErrTopupDisabled
	}
	var creditedUserID uint
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Follow the wallet-before-topup lock order used by other billing operations.
		lock := clause.Locking{Strength: "UPDATE"}
		var wallet models.Wallet
		walletID := tx.Model(&models.Topup{}).Select("wallet_id").
			Where("provider = ? AND provider_order_id = ?", models.BillingProviderDuitku, orderID)
		if err := tx.Clauses(lock).Where("id = (?)", walletID).First(&wallet).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrTopupNotFound
			}
			return fmt.Errorf("lock sandbox wallet: %w", err)
		}
		if !s.cfg.CanTopup(models.BillingProviderDuitku, wallet.UserID) {
			return ErrTopupDisabled
		}

		var topup models.Topup
		if err := tx.Clauses(lock).Where("wallet_id = ? AND provider = ? AND provider_order_id = ?",
			wallet.ID, models.BillingProviderDuitku, orderID).First(&topup).Error; err != nil {
			return fmt.Errorf("lock sandbox topup: %w", err)
		}
		if topup.Currency != models.BillingCurrencyIDR || topup.AmountMinor != amount || topup.Credits <= 0 {
			return ErrInvalidPaymentNotification
		}
		if topup.ProviderTransactionID == nil || *topup.ProviderTransactionID == "" {
			return ErrTopupRecoveryRequired
		}
		if *topup.ProviderTransactionID != reference {
			return ErrInvalidPaymentNotification
		}
		if status == models.TopupStatusPending || topup.Status == models.TopupStatusPaid || topup.Status == status {
			return nil
		}
		// A failure recorded before the deadline remains terminal.
		if topup.Status != models.TopupStatusPending && topup.Status != models.TopupStatusExpired {
			return ErrInvalidPaymentNotification
		}

		now := time.Now().UTC()
		payload, err := json.Marshal(map[string]any{"source": source, "reference": reference, "amount": amount, "status": status})
		if err != nil {
			return err
		}
		event := models.PaymentEvent{
			Provider: topup.Provider, ProviderOrderID: orderID, EventKey: topup.Provider + ":" + orderID,
			PayloadJSON: string(payload), ProcessedAt: &now,
		}
		if status == models.TopupStatusFailed {
			deadline := duitkuDeadline(topup)
			if topup.Status == models.TopupStatusExpired || !now.Before(deadline) {
				// A post-deadline failure can mean timeout. Audit it once without
				// consuming the settlement key reserved for a verified late payment.
				event.EventKey += ":timeout"
				if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "event_key"}}, DoNothing: true}).Create(&event).Error; err != nil {
					return fmt.Errorf("record Duitku timeout: %w", err)
				}
				if topup.Status == models.TopupStatusExpired || now.Before(deadline.Add(duitkuGrace)) {
					return nil
				}
				return tx.Model(&topup).Updates(map[string]any{"status": models.TopupStatusExpired, "provider_request_state": providerRequestTerminal}).Error
			}
		}
		if err := tx.Create(&event).Error; err != nil {
			return fmt.Errorf("record sandbox settlement: %w", err)
		}
		updates := map[string]any{"status": status, "provider_request_state": providerRequestTerminal}
		if status == models.TopupStatusPaid {
			if err := s.creditTopup(tx, wallet.UserID, topup); err != nil {
				return err
			}
			creditedUserID = wallet.UserID
			updates["paid_at"] = now
		}
		return tx.Model(&topup).Updates(updates).Error
	})
	if err == nil && creditedUserID != 0 {
		s.retryDueInvoices(ctx, creditedUserID)
	}
	return err
}
