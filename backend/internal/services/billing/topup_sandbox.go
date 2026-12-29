package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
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

// Release the pending slot only after POP expiry plus a network margin.
// A late authenticated payment can still settle the original order.
func expireUnconfirmed(db *gorm.DB, now time.Time) error {
	return unconfirmedDuitku(db).Where("updated_at <= ?", now.Local().Add(-(duitku.ExpiryMinutes+5)*time.Minute)).Updates(map[string]any{"status": models.TopupStatusExpired, "provider_request_state": providerRequestTerminal}).Error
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
	err = s.settleDuitku(ctx, event.OrderID, event.Reference, event.Amount, status)
	if !errors.Is(err, ErrTopupRecoveryRequired) {
		return err
	}
	// A callback may arrive before the create response, or after a network timeout.
	var topup models.Topup
	if err := s.db.WithContext(ctx).Where("provider = ? AND provider_order_id = ?", models.BillingProviderDuitku, event.OrderID).First(&topup).Error; err != nil {
		return err
	}
	if err := s.checkDuitku(ctx, topup); err != nil {
		return err
	}
	// If status still lags behind the signed callback, use the now verified reference.
	return s.settleDuitku(ctx, event.OrderID, event.Reference, event.Amount, status)
}

func (s *TopupService) checkDuitku(ctx context.Context, topup models.Topup) error {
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
	if topup.ProviderTransactionID == nil {
		updates := map[string]any{"provider_transaction_id": result.Reference}
		if status == models.TopupStatusPending && topup.Status == models.TopupStatusPending {
			updates["provider_payment_token"] = result.Reference
			updates["provider_payment_url"] = "https://app-sandbox.duitku.com/redirect_checkout?reference=" + url.QueryEscape(result.Reference)
			updates["provider_request_state"] = providerRequestReady
		}
		if err := s.db.WithContext(ctx).Model(&models.Topup{}).Where("id = ? AND provider_transaction_id IS NULL AND (provider_request_state = ? OR status = ?)", topup.ID, providerRequestCreating, models.TopupStatusExpired).Updates(updates).Error; err != nil {
			return err
		}
	}
	return s.settleDuitku(ctx, result.OrderID, result.Reference, result.Amount, status)
}

// settleDuitku accepts only authenticated callback or server status results.
// Only development accepts Duitku sandbox events, including after a gateway switch.
func (s *TopupService) settleDuitku(ctx context.Context, orderID, reference string, amount int64, status models.TopupStatus) error {
	if !gateway.ValidOrderRef(orderID) || len(orderID) > 50 || reference == "" || amount <= 0 {
		return ErrInvalidPaymentNotification
	}
	switch status {
	case models.TopupStatusPending, models.TopupStatusPaid, models.TopupStatusFailed, models.TopupStatusExpired:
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
		if topup.Status != models.TopupStatusPending && !(topup.Status == models.TopupStatusExpired && status == models.TopupStatusPaid) {
			return ErrInvalidPaymentNotification
		}

		now := time.Now().UTC()
		payload, err := json.Marshal(map[string]any{"reference": reference, "amount": amount, "status": status})
		if err != nil {
			return err
		}
		event := models.PaymentEvent{
			Provider: topup.Provider, ProviderOrderID: orderID, EventKey: topup.Provider + ":" + orderID,
			PayloadJSON: string(payload), ProcessedAt: &now,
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
