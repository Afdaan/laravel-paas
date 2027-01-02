// ===========================================
// Topup Service Orchestrator
// ===========================================
package billing

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"time"

	"github.com/laravel-paas/backend/internal/services/billing/duitku"
	"github.com/laravel-paas/backend/internal/services/billing/gateway"
	"github.com/laravel-paas/backend/internal/services/billing/midtrans"
	"github.com/laravel-paas/backend/internal/services/billing/telegram"
	"github.com/laravel-paas/shared/config"
	"github.com/laravel-paas/shared/models"
	"github.com/laravel-paas/shared/services/setting"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type MidtransPaymentRequest = midtrans.PaymentRequest
type MidtransPaymentResponse = midtrans.PaymentResponse
type MidtransNotification = midtrans.Notification
type MidtransGateway = midtrans.Gateway
type MidtransClient = midtrans.Client

func NewMidtransClient(cfg *config.Config) *midtrans.Client {
	return midtrans.NewClient(cfg)
}

func topupStatusFromNotification(statusCode, transactionStatus, fraudStatus string) (models.TopupStatus, error) {
	status, err := midtrans.StatusFromNotification(statusCode, transactionStatus, fraudStatus)
	if err != nil {
		return "", ErrInvalidPaymentNotification
	}
	return status, nil
}

func validMidtransSignature(notification midtrans.Notification, serverKey string) bool {
	return midtrans.ValidSignature(notification, serverKey)
}

var (
	ErrTopupDisabled              = errors.New("topups are disabled")
	ErrInvalidTopupInput          = errors.New("invalid topup input")
	ErrTopupIdempotencyConflict   = errors.New("topup idempotency key conflict")
	ErrTopupNotFound              = errors.New("topup not found")
	ErrTopupModeChanged           = errors.New("payment mode changed")
	ErrTopupRecoveryRequired      = errors.New("topup checkout recovery required")
	ErrTopupPendingLimitExceeded  = errors.New("maximum pending topups reached")
	ErrInvalidPaymentNotification = gateway.ErrInvalidPaymentNotification
	ErrTopupRejected              = duitku.ErrRejected
	ErrPaymentProvider            = gateway.ErrPaymentProvider
)

const (
	MaxPendingTopupsPerWallet  = 5
	midtransRequestTimeout     = 10 * time.Second
	topupRequestTimeout        = midtransRequestTimeout + 2*time.Second
	paymentRequestWaitInterval = 25 * time.Millisecond
	invoiceRetryTimeout        = time.Second

	providerRequestPending  = "pending"
	providerRequestCreating = "creating"
	providerRequestReady    = "ready"
	providerRequestTerminal = "terminal"
)

type TopupInput struct {
	Sandbox     *bool `json:"sandbox,omitempty"`
	PackageID   uint  `json:"topup_package_id"`
	AmountMinor int64 `json:"amount,omitempty"` // custom topup; ignored when PackageID > 0
}

type TopupView struct {
	Sandbox      bool               `json:"sandbox,omitempty"`
	ID           uint               `json:"id"`
	Credits      int64              `json:"credits"`
	AmountMinor  int64              `json:"amount_minor"`
	Currency     string             `json:"currency"`
	Status       models.TopupStatus `json:"status"`
	PaymentToken string             `json:"payment_token,omitempty"`
	PaymentURL   string             `json:"payment_url,omitempty"`
	ExpiresAt    *time.Time         `json:"expires_at,omitempty"`
	ServerTime   *time.Time         `json:"server_time,omitempty"`
}

type TopupService struct {
	db               *gorm.DB
	wallets          *WalletService
	cfg              *config.Config
	gateway          MidtransGateway
	duitkuGateway    duitku.Gateway
	telegramNotifier *telegram.Client
	settingService   *setting.SettingService
	billingProfile   *BillingProfileService
}

func NewTopupService(db *gorm.DB, wallets *WalletService, cfg *config.Config, gateway MidtransGateway, duitkuGateway ...duitku.Gateway) *TopupService {
	if wallets == nil {
		wallets = NewWalletService(db)
	}
	if gateway == nil {
		gateway = NewMidtransClient(cfg)
	}
	var client duitku.Gateway
	if len(duitkuGateway) > 0 {
		client = duitkuGateway[0]
	} else if cfg != nil {
		client = duitku.NewClient(cfg.DuitkuMerchantCode, cfg.DuitkuAPIKey)
	}
	return &TopupService{
		db:               db,
		wallets:          wallets,
		cfg:              cfg,
		gateway:          gateway,
		duitkuGateway:    client,
		telegramNotifier: telegram.NewClient(cfg),
		billingProfile:   NewBillingProfileService(db),
	}
}

func (s *TopupService) SetTelegramNotifier(notifier *telegram.Client) {
	s.telegramNotifier = notifier
}

func (s *TopupService) SetSettingService(settingService *setting.SettingService) {
	s.settingService = settingService
}

func (s *TopupService) midtransProvider() string {
	if s.cfg != nil && s.cfg.AppEnv == "production" {
		return models.BillingProviderMidtrans
	}
	return models.BillingProviderMidtransSandbox
}

func (s *TopupService) activeProvider(ctx context.Context) (string, error) {
	val, found, err := s.settingService.GetUncached(ctx, models.SettingDefaultPaymentProvider)
	if err != nil {
		return "", fmt.Errorf("%w: failed to query payment provider setting: %w", ErrPaymentProvider, err)
	}
	provider := models.NormalizePaymentProvider(val)
	if !found || provider == models.BillingProviderDisabled {
		return "", ErrTopupDisabled
	}
	if provider == "" {
		return "", ErrPaymentProvider
	}
	return provider, nil
}

func (s *TopupService) Create(ctx context.Context, userID uint, clientKey string, input TopupInput) (TopupView, error) {
	if ctx == nil {
		return TopupView{}, fmt.Errorf("%w: context is required", ErrInvalidTopupInput)
	}
	ctx, cancel := withTopupRequestDeadline(ctx)
	defer cancel()

	provider, err := s.activeProvider(ctx)
	if err != nil {
		return TopupView{}, err
	}
	if input.Sandbox != nil && *input.Sandbox != models.SandboxProvider(provider) {
		return TopupView{}, ErrTopupModeChanged
	}
	if err := s.validateCreate(ctx, userID, clientKey, input, provider); err != nil {
		return TopupView{}, err
	}

	wallet, err := s.wallets.GetOrCreateWallet(ctx, userID)
	if err != nil {
		return TopupView{}, err
	}

	var topup models.Topup
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var lockedWallet models.Wallet
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND user_id = ?", wallet.ID, userID).First(&lockedWallet).Error; err != nil {
			return fmt.Errorf("lock wallet for topup creation: %w", err)
		}

		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("wallet_id = ? AND client_idempotency_key = ?", wallet.ID, clientKey).First(&topup).Error; err == nil {
			if topup.Provider != provider || !topupIdempotencyMatch(topup, input) {
				return ErrTopupIdempotencyConflict
			}
			return nil
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("lock existing topup: %w", err)
		}

		if provider == models.BillingProviderDuitku {
			if err := expireDuitkuCheckouts(tx, time.Now(), wallet.ID); err != nil {
				return err
			}
		}
		var pendingCount int64
		if err := tx.Model(&models.Topup{}).Where("wallet_id = ? AND status = ? AND provider = ?", wallet.ID, models.TopupStatusPending, provider).Count(&pendingCount).Error; err != nil {
			return fmt.Errorf("count pending topups: %w", err)
		}
		if pendingCount >= MaxPendingTopupsPerWallet {
			return ErrTopupPendingLimitExceeded
		}

		orderID, err := generateTopupProviderOrderID()
		if err != nil {
			return err
		}

		if input.PackageID > 0 {
			var topupPackage models.TopupPackage
			if err := tx.Where("id = ? AND is_active = ?", input.PackageID, true).First(&topupPackage).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrInvalidTopupInput
				}
				return fmt.Errorf("load active topup package: %w", err)
			}

			topup = models.Topup{
				WalletID:             wallet.ID,
				TopupPackageID:       &topupPackage.ID,
				ClientIdempotencyKey: clientKey,
				Provider:             provider,
				ProviderOrderID:      orderID,
				ProviderRequestState: providerRequestPending,
				AmountMinor:          topupPackage.AmountMinor,
				Currency:             topupPackage.Currency,
				Credits:              topupPackage.Credits,
				Status:               models.TopupStatusPending,
			}
		} else {
			ratePerCredit := int64(1000)
			var basePackage models.TopupPackage
			if err := tx.Where("currency = ? AND is_active = ? AND credits > 0 AND amount_minor > 0", models.BillingCurrencyIDR, true).Order("credits ASC").First(&basePackage).Error; err == nil && basePackage.Credits > 0 {
				rate := basePackage.AmountMinor / basePackage.Credits
				if rate > 0 {
					ratePerCredit = rate
				}
			}
			topup = models.Topup{
				WalletID:             wallet.ID,
				ClientIdempotencyKey: clientKey,
				Provider:             provider,
				ProviderOrderID:      orderID,
				ProviderRequestState: providerRequestPending,
				AmountMinor:          input.AmountMinor,
				Currency:             models.BillingCurrencyIDR,
				Credits:              input.AmountMinor / ratePerCredit,
				Status:               models.TopupStatusPending,
			}
		}

		if provider == models.BillingProviderDuitku && (topup.Currency != models.BillingCurrencyIDR || topup.Credits <= 0) {
			return ErrInvalidTopupInput
		}
		if provider == models.BillingProviderDuitku {
			topup.CreatedAt = time.Now().UTC()
			deadline := topup.CreatedAt.Add(duitkuCheckoutTTL)
			topup.ExpiresAt = &deadline
		}
		result := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "wallet_id"}, {Name: "client_idempotency_key"}},
			DoNothing: true,
		}).Create(&topup)
		if result.Error != nil {
			return fmt.Errorf("create pending topup: %w", result.Error)
		}
		if result.RowsAffected == 0 {
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("wallet_id = ? AND client_idempotency_key = ?", wallet.ID, clientKey).First(&topup).Error; err != nil {
				return fmt.Errorf("lock concurrent topup replay: %w", err)
			}
			if topup.Provider != provider || !topupIdempotencyMatch(topup, input) {
				return ErrTopupIdempotencyConflict
			}
		}
		return nil
	})
	if err != nil {
		return TopupView{}, err
	}
	if err := s.ensurePaymentRequest(ctx, &topup); err != nil {
		return TopupView{}, err
	}
	return topupView(topup), nil
}

func (s *TopupService) Reconcile(ctx context.Context, userID, topupID uint) (TopupView, error) {
	if err := s.validatePaymentProcessing(ctx); err != nil {
		return TopupView{}, err
	}
	if userID == 0 || topupID == 0 {
		return TopupView{}, ErrInvalidTopupInput
	}

	var topup models.Topup
	err := s.db.WithContext(ctx).
		Joins("JOIN wallets ON wallets.id = topups.wallet_id").
		Where("topups.id = ? AND wallets.user_id = ?", topupID, userID).
		First(&topup).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return TopupView{}, ErrTopupNotFound
	}
	if err != nil {
		return TopupView{}, fmt.Errorf("load topup for reconciliation: %w", err)
	}

	return s.reconcileTopupRecord(ctx, userID, topup, "manual")
}

func (s *TopupService) ReconcileByProviderOrderID(ctx context.Context, userID uint, providerOrderID string) (TopupView, error) {
	if err := s.validatePaymentProcessing(ctx); err != nil {
		return TopupView{}, err
	}
	if userID == 0 || !gateway.ValidOrderRef(providerOrderID) {
		return TopupView{}, ErrInvalidTopupInput
	}

	var topup models.Topup
	err := s.db.WithContext(ctx).
		Joins("JOIN wallets ON wallets.id = topups.wallet_id").
		Where("topups.provider_order_id = ? AND wallets.user_id = ?", providerOrderID, userID).
		First(&topup).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return TopupView{}, ErrTopupNotFound
	}
	if err != nil {
		return TopupView{}, fmt.Errorf("load topup for reconciliation: %w", err)
	}

	return s.reconcileTopupRecord(ctx, userID, topup, "return")
}

func (s *TopupService) reconcileTopupRecord(ctx context.Context, userID uint, topup models.Topup, source string) (TopupView, error) {
	if topup.Provider == models.BillingProviderDuitku {
		if !s.cfg.CanTopup(models.BillingProviderDuitku, userID) {
			return TopupView{}, ErrTopupDisabled
		}
		if isTerminalTopupStatus(topup.Status) && topup.Status != models.TopupStatusExpired {
			return topupView(topup), nil
		}
		if err := s.checkDuitku(ctx, topup, source, nil); err != nil {
			return TopupView{}, err
		}
	} else if topup.Provider != s.midtransProvider() || !s.cfg.CanTopup(topup.Provider, userID) {
		return TopupView{}, ErrTopupDisabled
	} else if s.gateway != nil {
		notification, err := s.gateway.GetTransactionStatus(ctx, topup.ProviderOrderID)
		if err != nil {
			return TopupView{}, err
		}
		if err := s.ProcessReconciledNotification(ctx, notification); err != nil {
			return TopupView{}, err
		}
	}
	if err := s.db.WithContext(ctx).First(&topup, topup.ID).Error; err != nil {
		return TopupView{}, fmt.Errorf("reload reconciled topup: %w", err)
	}
	if topup.Provider == s.midtransProvider() && topup.Status == models.TopupStatusPending && topup.ProviderRequestState == providerRequestCreating && topup.ProviderPaymentToken == "" {
		if err := s.recoverPaymentRequest(ctx, &topup); err != nil {
			return TopupView{}, err
		}
		if err := s.db.WithContext(ctx).First(&topup, topup.ID).Error; err != nil {
			return TopupView{}, fmt.Errorf("reload recovered topup: %w", err)
		}
	}
	if topup.Provider == s.midtransProvider() && topup.Status == models.TopupStatusPending && topup.ProviderRequestState == providerRequestCreating && topup.ProviderPaymentToken == "" {
		return TopupView{}, ErrTopupRecoveryRequired
	}
	return topupView(topup), nil
}

func (s *TopupService) validateCreate(ctx context.Context, userID uint, clientKey string, input TopupInput, provider string) error {
	if err := s.validatePaymentProcessing(ctx); err != nil {
		return err
	}
	switch provider {
	case models.BillingProviderDuitku:
		if !s.cfg.CanTopup(models.BillingProviderDuitku, userID) || s.duitkuGateway == nil {
			return ErrTopupDisabled
		}
	case models.BillingProviderMidtrans, models.BillingProviderMidtransSandbox:
		if s.gateway == nil || !s.cfg.PaymentReady(provider) {
			return fmt.Errorf("%w: Midtrans provider not configured", ErrPaymentProvider)
		}
		if !s.cfg.CanTopup(provider, userID) {
			return ErrTopupDisabled
		}
	default:
		return fmt.Errorf("%w: unsupported payment provider %q", ErrPaymentProvider, provider)
	}
	if userID == 0 || clientKey == "" || len(clientKey) > 255 || strings.TrimSpace(clientKey) != clientKey {
		return ErrInvalidTopupInput
	}
	if input.PackageID == 0 && input.AmountMinor == 0 {
		return ErrInvalidTopupInput
	}
	if input.PackageID == 0 {
		if input.AmountMinor < 10_000 || input.AmountMinor > 10_000_000 || input.AmountMinor%1000 != 0 {
			return ErrInvalidTopupInput
		}
	}
	if s.billingProfile == nil {
		return ErrBillingProfileRequired
	}
	if err := s.billingProfile.RequireComplete(ctx, userID); err != nil {
		if errors.Is(err, ErrBillingProfileRequired) {
			return ErrBillingProfileRequired
		}
		return fmt.Errorf("validate billing profile: %w", err)
	}
	return nil
}

func (s *TopupService) validatePaymentProcessing(ctx context.Context) error {
	if ctx == nil {
		return fmt.Errorf("%w: context is required", ErrInvalidTopupInput)
	}
	if s.cfg != nil && !s.cfg.BillingEnabled {
		return ErrTopupDisabled
	}
	return nil
}
