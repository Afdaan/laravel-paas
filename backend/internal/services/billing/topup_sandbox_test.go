package billing

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/laravel-paas/backend/internal/services/billing/duitku"
	"github.com/laravel-paas/shared/models"
	"gorm.io/gorm"
)

func duitkuSettlementFixture(t *testing.T) (*TopupService, models.Wallet, models.Topup) {
	t.Helper()
	db, user, s, _ := topupServiceFixture(t)
	s.cfg.AppEnv = "development"
	s.cfg.FrontendURL = "https://example.com"
	s.cfg.DuitkuMerchantCode = "test"
	s.cfg.DuitkuAPIKey = "test"
	setTestProvider(t, s.db, models.BillingProviderDuitku)
	wallet := models.Wallet{UserID: user.ID, BalanceCredits: 123}
	if err := db.Create(&wallet).Error; err != nil {
		t.Fatal(err)
	}
	ref := "DTEST"
	order := models.Topup{
		WalletID: wallet.ID, ClientIdempotencyKey: "client", Provider: models.BillingProviderDuitku,
		ProviderOrderID: "topup-example", ProviderTransactionID: &ref, ProviderRequestState: providerRequestReady,
		Currency: models.BillingCurrencyIDR, AmountMinor: 10000, Credits: 25000, Status: models.TopupStatusPending,
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	return s, wallet, order
}

func TestAdminDisablesNewTopupsWithoutBlockingSettlement(t *testing.T) {
	s, wallet, order := duitkuSettlementFixture(t)
	if err := s.db.AutoMigrate(&models.BillingAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	catalog := NewCatalogService(s.db, s.cfg)
	change := func(provider string) {
		t.Helper()
		const reason = "Change checkout availability"
		if err := catalog.UpdateDefaultPaymentProvider(ctx, catalogAudit("switch-"+provider, reason), UpdatePaymentProviderInput{Provider: provider, Reason: reason}); err != nil {
			t.Fatal(err)
		}
	}
	change(models.BillingProviderDisabled)
	if _, err := s.Create(ctx, wallet.UserID, "blocked", TopupInput{AmountMinor: 10000}); !errors.Is(err, ErrTopupDisabled) {
		t.Fatalf("checkout while disabled: %v", err)
	}
	if view, err := catalog.GetWalletView(ctx, wallet.UserID); err != nil || view.TopupEnabled {
		t.Fatalf("disabled wallet: %v %v", view.TopupEnabled, err)
	}
	if err := s.settleDuitku(ctx, order.ProviderOrderID, *order.ProviderTransactionID, order.AmountMinor, models.TopupStatusPaid, "callback"); err != nil {
		t.Fatal(err)
	}
	assertTopupState(t, s.db, wallet.UserID, order.ID, models.TopupStatusPaid, wallet.BalanceCredits+order.Credits, 1)
	change(models.BillingProviderDuitku)
	if view, err := catalog.GetWalletView(ctx, wallet.UserID); err != nil || !view.TopupEnabled {
		t.Fatalf("reactivated wallet: %v %v", view.TopupEnabled, err)
	}
}

func TestDuitkuSettlementSpendableAndIdempotent(t *testing.T) {
	s, wallet, order := duitkuSettlementFixture(t)
	for _, status := range []models.TopupStatus{models.TopupStatusPending, models.TopupStatusPaid, models.TopupStatusPaid, models.TopupStatusFailed, models.TopupStatusPending} {
		if err := s.settleDuitku(context.Background(), order.ProviderOrderID, *order.ProviderTransactionID, order.AmountMinor, status, "callback"); err != nil {
			t.Fatal(err)
		}
	}
	assertTopupState(t, s.db, wallet.UserID, order.ID, models.TopupStatusPaid, wallet.BalanceCredits+order.Credits, 1)
	spec := models.BillableSpec{Type: models.BillableTypeProject, Name: "Dev", Slug: "dev", MonthlyCredits: order.Credits, Version: 1, IsActive: true}
	if err := s.db.Create(&spec).Error; err != nil {
		t.Fatal(err)
	}
	invoices := NewInvoiceService(s.db, s.wallets)
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		return invoices.ChargeInitialResourceTx(tx, wallet.UserID, models.BillableTypeProject, 101, spec.ID, time.Now())
	}); err != nil {
		t.Fatal(err)
	}
	var invoice models.Invoice
	if err := s.db.First(&invoice).Error; err != nil || invoice.Status != models.InvoiceStatusPaid || invoice.TotalCredits != order.Credits {
		t.Fatalf("invoice=%+v err=%v", invoice, err)
	}
	assertTopupState(t, s.db, wallet.UserID, order.ID, models.TopupStatusPaid, wallet.BalanceCredits, 2)
	if err := s.db.First(&order, order.ID).Error; err != nil || order.PaidAt == nil || order.ProviderRequestState != providerRequestTerminal {
		t.Fatalf("paid_at=%v provider_request_state=%s err=%v", order.PaidAt, order.ProviderRequestState, err)
	}
	var events []models.PaymentEvent
	if err := s.db.Find(&events).Error; err != nil || len(events) != 1 || events[0].ProcessedAt == nil {
		t.Fatalf("events=%v err=%v", events, err)
	}
}

func TestDuitkuSettlementRejectsMismatchAndRollsBack(t *testing.T) {
	s, wallet, order := duitkuSettlementFixture(t)
	ctx := context.Background()
	settle := func() error {
		return s.settleDuitku(ctx, order.ProviderOrderID, *order.ProviderTransactionID, order.AmountMinor, models.TopupStatusPaid, "callback")
	}
	for _, tc := range []struct {
		ref    string
		amount int64
		status models.TopupStatus
	}{
		{"wrong", order.AmountMinor, models.TopupStatusPaid},
		{*order.ProviderTransactionID, order.AmountMinor + 1, models.TopupStatusPaid},
		{*order.ProviderTransactionID, order.AmountMinor, models.TopupStatusRefunded},
	} {
		if err := s.settleDuitku(ctx, order.ProviderOrderID, tc.ref, tc.amount, tc.status, "callback"); !errors.Is(err, ErrInvalidPaymentNotification) {
			t.Fatalf("mismatch %+v: %v", tc, err)
		}
	}
	s.cfg.AppEnv = "production"
	if err := settle(); !errors.Is(err, ErrTopupDisabled) {
		t.Fatalf("production sandbox settlement: %v", err)
	}
	s.cfg.AppEnv = "development"
	if err := s.db.Model(&wallet).Update("balance_credits", int64(math.MaxInt64)).Error; err != nil {
		t.Fatal(err)
	}
	if err := settle(); !errors.Is(err, ErrBalanceOverflow) {
		t.Fatalf("overflow: %v", err)
	}
	assertTopupState(t, s.db, wallet.UserID, order.ID, models.TopupStatusPending, math.MaxInt64, 0)
	var count int64
	if err := s.db.Model(&models.PaymentEvent{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("rolled back events=%d err=%v", count, err)
	}
}

func TestDuitkuSettlementDoesNotReopenFailedOrder(t *testing.T) {
	s, wallet, order := duitkuSettlementFixture(t)
	settle := func(status models.TopupStatus) error {
		return s.settleDuitku(context.Background(), order.ProviderOrderID, *order.ProviderTransactionID, order.AmountMinor, status, "callback")
	}
	if err := settle(models.TopupStatusFailed); err != nil {
		t.Fatal(err)
	}
	if err := settle(models.TopupStatusPaid); !errors.Is(err, ErrInvalidPaymentNotification) {
		t.Fatalf("conflicting late success: %v", err)
	}
	assertTopupState(t, s.db, wallet.UserID, order.ID, models.TopupStatusFailed, wallet.BalanceCredits, 0)

}

type sandboxCheckout struct {
	duitku.Gateway
	calls      int
	invoiceErr error
	status     duitku.Status
}

func (g *sandboxCheckout) CreateInvoice(_ context.Context, order string, amount int64, email, callback, redirect string) (duitku.Invoice, error) {
	g.calls++
	if amount != 10000 || email == "" || callback != "https://example.com/api/webhooks/duitku" || redirect != "https://example.com/billing?payment_return=duitku&topup_ref="+order {
		return duitku.Invoice{}, errors.New("unexpected invoice request")
	}
	g.status = duitku.Status{OrderID: order, Reference: "Dref", StatusCode: "01", Amount: amount}
	return duitku.Invoice{Reference: "Dref", PaymentURL: "https://app-sandbox.duitku.com/redirect_checkout?reference=Dref"}, g.invoiceErr
}
func (g *sandboxCheckout) GetTransactionStatus(context.Context, string) (duitku.Status, error) {
	return g.status, nil
}

func TestDuitkuCallbackBeforeCreateRequiresMatchingStatus(t *testing.T) {
	ctx := context.Background()
	s, w, order := duitkuSettlementFixture(t)
	if err := s.db.Model(&order).Updates(map[string]any{"provider_transaction_id": nil, "provider_request_state": providerRequestCreating}).Error; err != nil {
		t.Fatal(err)
	}
	order.ProviderTransactionID = nil
	g := &sandboxCheckout{status: duitku.Status{OrderID: order.ProviderOrderID, Amount: order.AmountMinor, Reference: "DNEW", StatusCode: "00"}}
	s.duitkuGateway = g
	callback := duitku.Callback{OrderID: order.ProviderOrderID, Amount: order.AmountMinor, Reference: "DOTHER", ResultCode: "00"}
	check := func() error { return s.checkDuitku(ctx, order, "callback", &callback) }
	if err := check(); !errors.Is(err, ErrInvalidPaymentNotification) {
		t.Fatal("conflicting reference accepted", err)
	}
	callback.Reference = g.status.Reference
	g.status.StatusCode = "02"
	if err := check(); !errors.Is(err, ErrInvalidPaymentNotification) {
		t.Fatal("conflicting status accepted", err)
	}
	assertTopupState(t, s.db, w.UserID, order.ID, models.TopupStatusPending, w.BalanceCredits, 0)
	g.status.StatusCode = "01"
	if err := check(); err != nil {
		t.Fatal(err)
	}
	assertTopupState(t, s.db, w.UserID, order.ID, models.TopupStatusPaid, w.BalanceCredits+order.Credits, 1)
}

func TestDuitkuOrderIsolationAndRecovery(t *testing.T) {
	ctx := context.Background()
	s, w, _ := duitkuSettlementFixture(t)
	g := &sandboxCheckout{}
	s.duitkuGateway = g
	input := TopupInput{AmountMinor: 10000}
	s.cfg.AppEnv = "production"
	if _, err := s.Create(ctx, w.UserID, "blocked", input); !errors.Is(err, ErrTopupDisabled) || g.calls != 0 {
		t.Fatal(err, g.calls)
	}
	s.cfg.AppEnv = "development"
	// An open sandbox dialog cannot silently become a real checkout.
	setTestProvider(t, s.db, models.BillingProviderMidtrans)
	sandbox := true
	if _, err := s.Create(ctx, w.UserID, "stale", TopupInput{AmountMinor: 10000, Sandbox: &sandbox}); !errors.Is(err, ErrTopupModeChanged) {
		t.Fatalf("stale checkout: %v", err)
	}
	setTestProvider(t, s.db, models.BillingProviderDuitku)
	for i := 0; i < 2; i++ {
		v, err := s.Create(ctx, w.UserID, "same", input)
		if err != nil || !v.Sandbox || v.PaymentURL == "" || v.PaymentToken != "" || g.calls != 1 {
			t.Fatalf("checkout: %+v %v calls=%d", v, err, g.calls)
		}
	}
	g.invoiceErr = context.DeadlineExceeded
	if _, err := s.Create(ctx, w.UserID, "timeout", input); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout: %v", err)
	}
	if err := s.RecoverStaleTopups(ctx, time.Now().Add(time.Hour)); err != nil || g.calls != 2 {
		t.Fatalf("duplicate invoice after timeout: calls=%d err=%v", g.calls, err)
	}
	ref := g.status.OrderID
	v, err := s.ReconcileByProviderOrderID(ctx, w.UserID, ref)
	if err != nil || v.Status != models.TopupStatusPending || v.PaymentURL == "" {
		t.Fatalf("status 01: %+v %v", v, err)
	}
	g.status.StatusCode = "00"
	g.status.Amount++
	if _, err := s.Reconcile(ctx, w.UserID, v.ID); !errors.Is(err, ErrInvalidPaymentNotification) {
		t.Fatalf("amount mismatch: %v", err)
	}
	g.status.Amount--
	v, err = s.Reconcile(ctx, w.UserID, v.ID)
	if err != nil || v.Status != models.TopupStatusPaid || g.calls != 2 {
		t.Fatalf("recovery: %+v %v calls=%d", v, err, g.calls)
	}
}

func TestDuitkuFailedAndUnknownInvoice(t *testing.T) {
	ctx := context.Background()
	s, w, _ := duitkuSettlementFixture(t)
	g := &sandboxCheckout{invoiceErr: duitku.ErrRejected}
	s.duitkuGateway = g
	create := func(key string) (TopupView, error) {
		return s.Create(ctx, w.UserID, key, TopupInput{AmountMinor: 10000})
	}
	for i := 0; i < 5; i++ {
		if _, err := create(fmt.Sprint(i)); !errors.Is(err, ErrTopupRejected) {
			t.Fatal(err)
		}
	}
	g.invoiceErr = nil
	if v, err := create("ok"); err != nil || v.PaymentURL == "" {
		t.Fatal(v, err)
	}
	g.invoiceErr = context.DeadlineExceeded
	if _, err := create("lost"); !errors.Is(err, ErrTopupRecoveryRequired) {
		t.Fatal(err)
	}
	saved := g.status
	g.status = duitku.Status{}
	v, err := create("lost")
	if err != nil || v.Status != models.TopupStatusPending || v.PaymentURL != "" || g.calls != 7 {
		t.Fatal(v, err, g.calls)
	}
	if _, err = s.Reconcile(ctx, w.UserID, v.ID); err == nil {
		t.Fatal("missing provider record must stay unverified")
	}
	if err = s.RecoverStaleTopups(ctx, time.Now().Add(70*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if v, err = create("lost"); err != nil || v.Status != models.TopupStatusExpired || g.calls != 7 {
		t.Fatal(v, err, g.calls)
	}
	g.status = saved
	g.status.StatusCode = "00"
	for i := 0; i < 2; i++ {
		if v, err = s.Reconcile(ctx, w.UserID, v.ID); err != nil || v.Status != models.TopupStatusPaid {
			t.Fatal(v, err)
		}
	}
	var after models.Wallet
	if err = s.db.First(&after, w.ID).Error; err != nil || after.BalanceCredits != w.BalanceCredits+v.Credits {
		t.Fatal(after, err)
	}
}

func TestMidtransSandboxCreditAndRefund(t *testing.T) {
	db, user, s, g := topupServiceFixture(t)
	ctx := context.Background()
	s.cfg.MidtransServerKey = "SB-server-key"
	s.cfg.AppEnv = "development"
	setTestProvider(t, s.db, models.BillingProviderMidtransSandbox)
	g.createResponseSet = true
	g.createResponse = MidtransPaymentResponse{Token: "token", RedirectURL: "https://app.sandbox.midtrans.com/snap/v2/vtweb/token"}
	v, err := s.Create(ctx, user.ID, "test", TopupInput{PackageID: 1})
	if err != nil || !v.Sandbox || v.PaymentURL == "" {
		t.Fatal(v, err)
	}
	var order models.Topup
	if err = db.First(&order, v.ID).Error; err != nil {
		t.Fatal(err)
	}
	setTestProvider(t, s.db, models.BillingProviderDuitku)
	paid := signSandbox(signedNotification(order.ProviderOrderID, "settlement", "accept", "transaction-1"))
	s.cfg.AppEnv = "production"
	if err := s.ProcessNotification(ctx, paid); !errors.Is(err, ErrTopupDisabled) {
		t.Fatalf("production accepted sandbox callback: %v", err)
	}
	s.cfg.AppEnv = "development"
	for i := 0; i < 2; i++ {
		if err = s.ProcessNotification(ctx, paid); err != nil {
			t.Fatal(err)
		}
	}
	assertTopupState(t, db, user.ID, v.ID, models.TopupStatusPaid, v.Credits, 1)
	refund := signSandbox(signedNotification(order.ProviderOrderID, "refund", "", "transaction-1"))
	g.status = refund
	if err = s.ProcessNotification(ctx, refund); err != nil {
		t.Fatal(err)
	}
	assertTopupState(t, db, user.ID, v.ID, models.TopupStatusRefunded, 0, 2)
}

func TestAdminTopupModes(t *testing.T) {
	s, w, order := duitkuSettlementFixture(t)
	for _, provider := range []string{models.BillingProviderMidtransSandbox, models.BillingProviderMidtrans} {
		order.ID = 0
		order.Provider = provider
		order.ClientIdempotencyKey = provider
		order.ProviderOrderID = provider
		order.Status = models.TopupStatusPaid
		if err := s.db.Create(&order).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := NewCatalogService(s.db, s.cfg)
	for mode, want := range map[string]int{"sandbox": 2, "production": 1, "": 3} {
		list, err := svc.ListAdminTopups(context.Background(), 1, 10, ListAdminTopupsFilter{Mode: mode})
		if err != nil || len(list.Data) != want {
			t.Fatal(mode, list, err)
		}
		for _, v := range list.Data {
			if v.UserID != w.UserID || mode != "" && v.Sandbox != (mode == "sandbox") {
				t.Fatal(mode, v)
			}
		}
	}
}

func TestDuitkuCreateReleasesStaleSlotsBeforeScheduler(t *testing.T) {
	ctx := context.Background()
	s, w, order := duitkuSettlementFixture(t)
	g := &sandboxCheckout{}
	s.duitkuGateway = g
	input := TopupInput{AmountMinor: 10000}
	for i := 1; i < MaxPendingTopupsPerWallet; i++ {
		if _, err := s.Create(ctx, w.UserID, fmt.Sprint(i), input); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.db.Model(&order).Update("expires_at", time.Now().UTC().Add(-6*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, w.UserID, "new", input); err != nil {
		t.Fatal(err)
	}
	assertTopupState(t, s.db, w.UserID, order.ID, models.TopupStatusExpired, w.BalanceCredits, 0)
	g.status = duitku.Status{OrderID: order.ProviderOrderID, Reference: *order.ProviderTransactionID, Amount: order.AmountMinor, StatusCode: "02"}
	if view, err := s.Reconcile(ctx, w.UserID, order.ID); err != nil || view.Status != models.TopupStatusFailed {
		t.Fatal(view, err)
	}
	if err := s.settleDuitku(ctx, order.ProviderOrderID, *order.ProviderTransactionID, order.AmountMinor, models.TopupStatusPaid, "callback"); !errors.Is(err, ErrInvalidPaymentNotification) {
		t.Fatalf("paid after cancellation: %v", err)
	}
	assertTopupState(t, s.db, w.UserID, order.ID, models.TopupStatusFailed, w.BalanceCredits, 0)
}

func TestDuitkuDeadlineAndLateSettlement(t *testing.T) {
	ctx := context.Background()
	s, w, legacy := duitkuSettlementFixture(t)
	g := &sandboxCheckout{}
	s.duitkuGateway = g
	var first models.Topup
	for i := 1; i < MaxPendingTopupsPerWallet; i++ {
		v, err := s.Create(ctx, w.UserID, fmt.Sprintf("slot-%d", i), TopupInput{AmountMinor: 10000})
		if err != nil || v.ExpiresAt == nil || v.ServerTime == nil {
			t.Fatal(v, err)
		}
		if i == 1 {
			if err := s.db.First(&first, v.ID).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := s.Create(ctx, w.UserID, "extra", TopupInput{AmountMinor: 10000}); !errors.Is(err, ErrTopupPendingLimitExceeded) {
		t.Fatal(err)
	}
	if first.ExpiresAt == nil || !first.ExpiresAt.Equal(first.CreatedAt.Add(time.Hour)) {
		t.Fatal("wrong deadline")
	}
	if err := s.db.Model(&first).UpdateColumn("updated_at", first.CreatedAt.Add(64*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	restarted := NewTopupService(s.db, s.wallets, s.cfg, nil, g)
	for _, minute := range []int{59, 60, 64, 65} {
		now := first.CreatedAt.Add(time.Duration(minute) * time.Minute)
		if err := restarted.RecoverStaleTopups(ctx, now); err != nil {
			t.Fatal(err)
		}
		var row models.Topup
		if err := s.db.First(&row, first.ID).Error; err != nil {
			t.Fatal(err)
		}
		view := topupViewAt(row, now)
		if (view.PaymentURL != "") != (minute < 60) || (view.Status == models.TopupStatusExpired) != (minute >= 65) {
			t.Fatalf("minute %d: %+v", minute, view)
		}
	}
	if err := restarted.RecoverStaleTopups(ctx, first.CreatedAt.Add(66*time.Minute)); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := s.db.Model(&models.Topup{}).Where("status = ?", models.TopupStatusExpired).Count(&count).Error; err != nil || count != MaxPendingTopupsPerWallet {
		t.Fatalf("expired=%d err=%v", count, err)
	}
	if _, err := s.Create(ctx, w.UserID, "extra", TopupInput{AmountMinor: 10000}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := s.settleDuitku(ctx, legacy.ProviderOrderID, *legacy.ProviderTransactionID, legacy.AmountMinor, models.TopupStatusPaid, "callback"); err != nil {
			t.Fatal(err)
		}
	}
	if err := restarted.RecoverStaleTopups(ctx, time.Now().Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	assertTopupState(t, s.db, w.UserID, legacy.ID, models.TopupStatusPaid, w.BalanceCredits+legacy.Credits, 1)
}

func TestDuitkuPendingRecoveryAfterExpiry(t *testing.T) {
	s, w, order := duitkuSettlementFixture(t)
	order.ProviderTransactionID = nil
	order.ProviderRequestState = providerRequestCreating
	if err := s.db.Save(&order).Error; err != nil {
		t.Fatal(err)
	}
	// The sweep wins while the provider inquiry still holds a pending snapshot.
	if err := expireDuitkuCheckouts(s.db, order.CreatedAt.Add(66*time.Minute), w.ID); err != nil {
		t.Fatal(err)
	}
	g := &sandboxCheckout{status: duitku.Status{OrderID: order.ProviderOrderID, Reference: "DNEW", Amount: order.AmountMinor, StatusCode: "01"}}
	s.duitkuGateway = g
	ctx := context.Background()
	if err := s.checkDuitku(ctx, order, "manual", nil); err != nil {
		t.Fatal(err)
	}
	var row models.Topup
	if err := s.db.First(&row, order.ID).Error; err != nil {
		t.Fatal(err)
	}
	if row.Status != models.TopupStatusExpired || row.ProviderRequestState != providerRequestTerminal || row.ProviderPaymentURL != "" || row.ProviderPaymentToken != "" {
		t.Fatal("pending inquiry restored expired checkout")
	}
	if err := s.settleDuitku(ctx, order.ProviderOrderID, g.status.Reference, order.AmountMinor, models.TopupStatusPaid, "callback"); err != nil {
		t.Fatal(err)
	}
	assertTopupState(t, s.db, w.UserID, order.ID, models.TopupStatusPaid, w.BalanceCredits+order.Credits, 1)
}
