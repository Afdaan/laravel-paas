package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/laravel-paas/shared/apperr"
	"github.com/laravel-paas/shared/config"
	"github.com/laravel-paas/shared/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrCatalogServiceUnavailable = errors.New("billing catalog service unavailable")
	ErrInvalidCatalogInput       = errors.New("invalid billing catalog input")
	ErrWalletNotFound            = errors.New("wallet not found")
)

const (
	maxBillableCPUMillicores  = 128000
	maxBillableMemoryMB       = 262144
	maxBillableStorageGB      = 65536
	maxBillableMonthlyCredits = 1000000000
	maxConnectionLimit        = 1000000
	maxBackupRetentionDays    = 3650
	maxTopupPackageCredits    = 1000000000
	maxTopupPackageAmount     = 1000000000
	maxTopupPackageSortOrder  = 10000
	maxBillingAuditReason     = 500
	maxAdminCollectionPage    = 1000000
	maxAdminCollectionLimit   = 100
)

type BillableSpecInput struct {
	Type                models.BillableType `json:"type"`
	Name                string              `json:"name"`
	Slug                string              `json:"slug"`
	CPUMillicores       int                 `json:"cpu_millicores"`
	MemoryMB            int                 `json:"memory_mb"`
	StorageGB           int                 `json:"storage_gb,omitempty"`
	MonthlyCredits      int64               `json:"monthly_credits"`
	ConnectionLimit     *int                `json:"connection_limit,omitempty"`
	BackupRetentionDays *int                `json:"backup_retention_days,omitempty"`
	BadgeText           string              `json:"badge_text,omitempty"`
	Reason              string              `json:"reason"`
}

type TopupPackageInput struct {
	Credits int64 `json:"credits"`
	// Currency defaults to IDR when empty so existing admin clients keep working.
	Currency    string `json:"currency,omitempty"`
	AmountMinor int64  `json:"amount_minor"`
	SortOrder   int    `json:"sort_order"`
	Reason      string `json:"reason"`
}

// TopupPackageUpdateInput reuses the same numeric fields plus reason.
// The backend creates a new version and deactivates the old package.
type TopupPackageUpdateInput struct {
	Credits     int64  `json:"credits"`
	AmountMinor int64  `json:"amount_minor"`
	SortOrder   int    `json:"sort_order"`
	Reason      string `json:"reason"`
}

type WalletCreditAdjustmentInput struct {
	UserID  uint   `json:"user_id,omitempty"`
	Credits int64  `json:"credits"`
	Reason  string `json:"reason"`
}

type AuditContext struct {
	ActorUserID     uint
	EffectiveUserID uint
	ActorRole       string
	SourceIP        string
	Reason          string
	RequestID       string
}

type CatalogSpec struct {
	ID                  uint                `json:"id"`
	Type                models.BillableType `json:"type"`
	Name                string              `json:"name"`
	Slug                string              `json:"slug"`
	CPUMillicores       int                 `json:"cpu_millicores"`
	MemoryMB            int                 `json:"memory_mb"`
	StorageGB           int                 `json:"storage_gb"`
	MonthlyCredits      int64               `json:"monthly_credits"`
	ConnectionLimit     *int                `json:"connection_limit,omitempty"`
	BackupRetentionDays *int                `json:"backup_retention_days,omitempty"`
	BadgeText           string              `json:"badge_text,omitempty"`
}

type CatalogPackage struct {
	ID          uint   `json:"id"`
	Credits     int64  `json:"credits"`
	Currency    string `json:"currency"`
	AmountMinor int64  `json:"amount_minor"`
	SortOrder   int    `json:"sort_order"`
}

type Catalog struct {
	Specs    []CatalogSpec    `json:"specs"`
	Packages []CatalogPackage `json:"packages"`
}

type AdminCatalogSpec struct {
	ID                  uint                `json:"id"`
	Version             int                 `json:"version"`
	IsActive            bool                `json:"is_active"`
	Type                models.BillableType `json:"type"`
	Name                string              `json:"name"`
	Slug                string              `json:"slug"`
	CPUMillicores       int                 `json:"cpu_millicores"`
	MemoryMB            int                 `json:"memory_mb"`
	StorageGB           int                 `json:"storage_gb"`
	MonthlyCredits      int64               `json:"monthly_credits"`
	ConnectionLimit     *int                `json:"connection_limit,omitempty"`
	BackupRetentionDays *int                `json:"backup_retention_days,omitempty"`
	BadgeText           string              `json:"badge_text,omitempty"`
}

type AdminCatalogPackage struct {
	ID          uint   `json:"id"`
	Version     int    `json:"version"`
	IsActive    bool   `json:"is_active"`
	Credits     int64  `json:"credits"`
	Currency    string `json:"currency"`
	AmountMinor int64  `json:"amount_minor"`
	SortOrder   int    `json:"sort_order"`
}

type AdminCatalog struct {
	Specs    []AdminCatalogSpec    `json:"specs"`
	Packages []AdminCatalogPackage `json:"packages"`
}

type WalletLedgerEntryView struct {
	Type          models.WalletLedgerEntryType `json:"type"`
	AmountCredits int64                        `json:"amount_credits"`
	BalanceAfter  int64                        `json:"balance_after"`
	CreatedAt     string                       `json:"created_at"`
}

type WalletView struct {
	TopupEnabled   bool                    `json:"topup_enabled"`
	Sandbox        bool                    `json:"sandbox"`
	BalanceCredits int64                   `json:"balance_credits"`
	LedgerEntries  []WalletLedgerEntryView `json:"ledger_entries"`
}

type InvoiceItemView struct {
	ID                 uint                `json:"id"`
	BillableResourceID uint                `json:"billable_resource_id"`
	ResourceType       models.BillableType `json:"resource_type"`
	ResourceName       string              `json:"resource_name"`
	SpecID             uint                `json:"spec_id"`
	SpecName           string              `json:"spec_name"`
	Description        string              `json:"description"`
	Credits            int64               `json:"credits"`
}

type InvoiceView struct {
	ID                     uint                 `json:"id"`
	InvoiceNumber          string               `json:"invoice_number"`
	BillingProfileSnapshot string               `json:"billing_profile_snapshot,omitempty"`
	PeriodStart            time.Time            `json:"period_start"`
	PeriodEnd              time.Time            `json:"period_end"`
	TotalCredits           int64                `json:"total_credits"`
	Status                 models.InvoiceStatus `json:"status"`
	DueAt                  *time.Time           `json:"due_at,omitempty"`
	PaidAt                 *time.Time           `json:"paid_at,omitempty"`
	CreatedAt              time.Time            `json:"created_at"`
	Items                  []InvoiceItemView    `json:"items"`
}

type TopupHistoryView struct {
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
	PaidAt       *time.Time         `json:"paid_at,omitempty"`
	CreatedAt    time.Time          `json:"created_at"`
}

type BillableResourceView struct {
	ResourceID            uint                          `json:"resource_id"`
	ResourceType          models.BillableType           `json:"resource_type"`
	ResourceName          string                        `json:"resource_name"`
	SpecName              string                        `json:"spec_name"`
	CPUMillicores         int                           `json:"cpu_millicores,omitempty"`
	MemoryMB              int                           `json:"memory_mb,omitempty"`
	StorageGB             int                           `json:"storage_gb,omitempty"`
	Engine                string                        `json:"engine,omitempty"`
	MonthlyCredits        int64                         `json:"monthly_credits"`
	Status                models.BillableResourceStatus `json:"status"`
	AutoRenew             bool                          `json:"auto_renew"`
	CurrentPeriodStart    time.Time                     `json:"current_period_start"`
	NextInvoiceAt         time.Time                     `json:"next_invoice_at"`
	PaymentDuePeriodStart *time.Time                    `json:"payment_due_period_start,omitempty"`
	PaymentDuePeriodEnd   *time.Time                    `json:"payment_due_period_end,omitempty"`
	PaymentDueCredits     *int64                        `json:"payment_due_credits,omitempty"`
	PaymentDueInvoiceID   *uint                         `json:"payment_due_invoice_id,omitempty"`
	PaymentDueItemID      *uint                         `json:"payment_due_item_id,omitempty"`
}

type OwnBillingOverview struct {
	Wallet                  WalletView             `json:"wallet"`
	Invoices                []InvoiceView          `json:"invoices"`
	Topups                  []TopupHistoryView     `json:"topups"`
	Resources               []BillableResourceView `json:"resources"`
	UpcomingRequiredCredits int64                  `json:"upcoming_required_credits"`
	TotalInvoicedCredits    int64                  `json:"total_invoiced_credits"`
}

// AdminCollection is a bounded, sanitized billing history page.
type AdminCollection[T any] struct {
	Data  []T   `json:"data"`
	Page  int   `json:"page"`
	Limit int   `json:"limit"`
	Total int64 `json:"total"`
}

type AdminWalletView struct {
	UserID         uint        `json:"user_id"`
	UserName       string      `json:"user_name"`
	UserEmail      string      `json:"user_email"`
	UserRole       models.Role `json:"user_role"`
	BalanceCredits int64       `json:"balance_credits"`
	UpdatedAt      time.Time   `json:"updated_at"`
}

type AdminInvoiceView struct {
	UserID    uint        `json:"user_id"`
	UserName  string      `json:"user_name"`
	UserEmail string      `json:"user_email"`
	UserRole  models.Role `json:"user_role"`
	InvoiceView
}

type AdminTopupView struct {
	UserID    uint        `json:"user_id"`
	UserName  string      `json:"user_name"`
	UserEmail string      `json:"user_email"`
	UserRole  models.Role `json:"user_role"`
	TopupHistoryView
}

type CatalogService struct {
	db      *gorm.DB
	wallets *WalletService
	cfg     *config.Config
}

func NewCatalogService(db *gorm.DB, cfg ...*config.Config) *CatalogService {
	var c *config.Config
	if len(cfg) > 0 {
		c = cfg[0]
	}
	return &CatalogService{db: db, cfg: c}
}

func NewCatalogServiceWithWallets(db *gorm.DB, wallets *WalletService, cfg ...*config.Config) *CatalogService {
	var c *config.Config
	if len(cfg) > 0 {
		c = cfg[0]
	}
	return &CatalogService{db: db, wallets: wallets, cfg: c}
}

func (s *CatalogService) ListActive(ctx context.Context) (Catalog, error) {
	specs, packages, err := s.listModels(ctx, true)
	if err != nil {
		return Catalog{}, err
	}
	return catalogFromModels(specs, packages), nil
}

func (s *CatalogService) ListAll(ctx context.Context) (AdminCatalog, error) {
	specs, packages, err := s.listModels(ctx, false)
	if err != nil {
		return AdminCatalog{}, err
	}
	return adminCatalogFromModels(specs, packages), nil
}

func (s *CatalogService) GetOwnBillingOverview(ctx context.Context, userID uint) (OwnBillingOverview, error) {
	if err := s.validateContext(ctx); err != nil {
		return OwnBillingOverview{}, err
	}
	if userID == 0 {
		return OwnBillingOverview{}, ErrInvalidCatalogInput
	}

	overview := OwnBillingOverview{
		Wallet:    WalletView{LedgerEntries: []WalletLedgerEntryView{}},
		Invoices:  []InvoiceView{},
		Topups:    []TopupHistoryView{},
		Resources: []BillableResourceView{},
	}
	if wallet, err := s.GetWalletView(ctx, userID); err == nil {
		overview.Wallet = wallet
	} else if !errors.Is(err, ErrWalletNotFound) {
		return OwnBillingOverview{}, err
	}

	var invoices []models.Invoice
	if err := s.db.WithContext(ctx).Where("user_id = ?", userID).Order("period_start DESC, id DESC").Limit(50).Find(&invoices).Error; err != nil {
		return OwnBillingOverview{}, fmt.Errorf("list own invoices: %w", err)
	}
	invoiceIDs := make([]uint, 0, len(invoices))
	for _, invoice := range invoices {
		invoiceIDs = append(invoiceIDs, invoice.ID)
	}
	itemsMap, err := s.listInvoiceItemsForInvoices(ctx, invoiceIDs)
	if err != nil {
		return OwnBillingOverview{}, err
	}
	for _, invoice := range invoices {
		items := itemsMap[invoice.ID]
		if items == nil {
			items = []InvoiceItemView{}
		}
		invNum := invoice.InvoiceNumber
		if invNum == "" {
			invNum = fmt.Sprintf("INV-%04d%02d-%04d", invoice.PeriodStart.Year(), invoice.PeriodStart.Month(), invoice.ID)
		}
		overview.Invoices = append(overview.Invoices, InvoiceView{
			ID:                     invoice.ID,
			InvoiceNumber:          invNum,
			BillingProfileSnapshot: invoice.BillingProfileSnapshot,
			PeriodStart:            invoice.PeriodStart,
			PeriodEnd:              invoice.PeriodEnd,
			TotalCredits:           invoice.TotalCredits,
			Status:                 invoice.Status,
			DueAt:                  invoice.DueAt,
			PaidAt:                 invoice.PaidAt,
			CreatedAt:              invoice.CreatedAt,
			Items:                  items,
		})
	}

	var topups []models.Topup
	if err := s.db.WithContext(ctx).Joins("JOIN wallets ON wallets.id = topups.wallet_id").Where("wallets.user_id = ?", userID).Order("topups.created_at DESC, topups.id DESC").Limit(50).Find(&topups).Error; err != nil {
		return OwnBillingOverview{}, fmt.Errorf("list own topups: %w", err)
	}
	for _, topup := range topups {
		view := s.userTopupHistoryView(userID, topup)
		overview.Topups = append(overview.Topups, view)
	}
	resources, err := s.listOwnBillableResources(ctx, userID)
	if err != nil {
		return OwnBillingOverview{}, err
	}
	overview.Resources = resources
	if err := s.db.WithContext(ctx).Model(&models.BillableResource{}).
		Joins("JOIN billable_specs ON billable_specs.id = billable_resources.spec_id").
		Where("billable_resources.user_id = ? AND billable_resources.billing_status = ? AND billable_resources.auto_renew = ?", userID, models.BillableResourceStatusActive, true).
		Where(`
			(billable_resources.type = ? AND EXISTS (SELECT 1 FROM projects WHERE projects.id = billable_resources.resource_id AND projects.status <> ?))
			OR (billable_resources.type = ? AND EXISTS (SELECT 1 FROM database_instances WHERE database_instances.id = billable_resources.resource_id AND database_instances.status <> ?))
		`, models.BillableTypeProject, models.StatusDeleting, models.BillableTypeDatabase, models.DBStatusDeleted).
		Select("COALESCE(SUM(billable_specs.monthly_credits), 0)").
		Scan(&overview.UpcomingRequiredCredits).Error; err != nil {
		return OwnBillingOverview{}, fmt.Errorf("sum upcoming billing requirement: %w", err)
	}
	if err := s.db.WithContext(ctx).Model(&models.Invoice{}).
		Where("user_id = ?", userID).
		Select("COALESCE(SUM(total_credits), 0)").
		Scan(&overview.TotalInvoicedCredits).Error; err != nil {
		return OwnBillingOverview{}, fmt.Errorf("aggregate total invoiced credits: %w", err)
	}
	return overview, nil
}

func (s *CatalogService) listOwnBillableResources(ctx context.Context, userID uint) ([]BillableResourceView, error) {
	// Clean up any orphaned billable resources for this user whose target project or database no longer exists
	_ = s.db.WithContext(ctx).Model(&models.BillableResource{}).
		Where("user_id = ? AND billing_status <> ?", userID, models.BillableResourceStatusDeleted).
		Where(`
			(type = ? AND NOT EXISTS (SELECT 1 FROM projects WHERE projects.id = billable_resources.resource_id AND projects.status <> ?))
			OR (type = ? AND NOT EXISTS (SELECT 1 FROM database_instances WHERE database_instances.id = billable_resources.resource_id AND database_instances.status <> ?))
		`, models.BillableTypeProject, models.StatusDeleting, models.BillableTypeDatabase, models.DBStatusDeleted).
		Update("billing_status", models.BillableResourceStatusDeleted).Error

	var resources []models.BillableResource
	if err := s.db.WithContext(ctx).
		Preload("Spec").
		Where("billable_resources.user_id = ? AND billable_resources.billing_status <> ?", userID, models.BillableResourceStatusDeleted).
		Where(`
			(billable_resources.type = ? AND EXISTS (SELECT 1 FROM projects WHERE projects.id = billable_resources.resource_id AND projects.status <> ?))
			OR (billable_resources.type = ? AND EXISTS (SELECT 1 FROM database_instances WHERE database_instances.id = billable_resources.resource_id AND database_instances.status <> ?))
		`, models.BillableTypeProject, models.StatusDeleting, models.BillableTypeDatabase, models.DBStatusDeleted).
		Order("billable_resources.next_invoice_at ASC, billable_resources.id ASC").
		Find(&resources).Error; err != nil {
		return nil, fmt.Errorf("list own billable resources: %w", err)
	}

	projectIDs := make([]uint, 0, len(resources))
	databaseIDs := make([]uint, 0, len(resources))
	for _, resource := range resources {
		switch resource.Type {
		case models.BillableTypeProject:
			projectIDs = append(projectIDs, resource.ResourceID)
		case models.BillableTypeDatabase:
			databaseIDs = append(databaseIDs, resource.ResourceID)
		}
	}

	projectNames := make(map[uint]string, len(projectIDs))
	if len(projectIDs) > 0 {
		var projects []models.Project
		if err := s.db.WithContext(ctx).Select("id, name").Where("id IN ?", projectIDs).Find(&projects).Error; err != nil {
			return nil, fmt.Errorf("list own billable projects: %w", err)
		}
		for _, project := range projects {
			projectNames[project.ID] = project.Name
		}
	}

	databaseNames := make(map[uint]string, len(databaseIDs))
	databaseEngines := make(map[uint]string, len(databaseIDs))
	if len(databaseIDs) > 0 {
		type dbInfo struct {
			ID     uint
			Name   string
			Engine string
		}
		var databases []dbInfo
		if err := s.db.WithContext(ctx).Model(&models.DatabaseInstance{}).Select("id, name, engine").Where("id IN ?", databaseIDs).Find(&databases).Error; err != nil {
			return nil, fmt.Errorf("list own billable databases: %w", err)
		}
		for _, database := range databases {
			databaseNames[database.ID] = database.Name
			databaseEngines[database.ID] = database.Engine
		}
	}
	paymentDuePeriods, err := s.listPaymentDuePeriods(ctx, resources)
	if err != nil {
		return nil, err
	}

	views := make([]BillableResourceView, 0, len(resources))
	orphanedIDs := make([]uint, 0)
	for _, resource := range resources {
		resourceName := databaseNames[resource.ResourceID]
		if resource.Type == models.BillableTypeProject {
			resourceName = projectNames[resource.ResourceID]
		}
		if resourceName == "" {
			orphanedIDs = append(orphanedIDs, resource.ID)
			continue
		}
		view := BillableResourceView{
			ResourceID:         resource.ResourceID,
			ResourceType:       resource.Type,
			ResourceName:       resourceName,
			SpecName:           resource.Spec.Name,
			CPUMillicores:      resource.Spec.CPUMillicores,
			MemoryMB:           resource.Spec.MemoryMB,
			StorageGB:          resource.Spec.StorageGB,
			Engine:             databaseEngines[resource.ResourceID],
			MonthlyCredits:     resource.Spec.MonthlyCredits,
			Status:             resource.BillingStatus,
			AutoRenew:          resource.AutoRenew,
			CurrentPeriodStart: resource.CurrentPeriodStart,
			NextInvoiceAt:      resource.NextInvoiceAt,
		}
		if period, ok := paymentDuePeriods[resource.ID]; ok {
			view.PaymentDuePeriodStart = &period.Start
			view.PaymentDuePeriodEnd = &period.End
			view.PaymentDueCredits = &period.Credits
			view.PaymentDueInvoiceID = &period.InvoiceID
			view.PaymentDueItemID = &period.ItemID
		}
		views = append(views, view)
	}

	if len(orphanedIDs) > 0 {
		_ = s.db.WithContext(ctx).Model(&models.BillableResource{}).
			Where("id IN ?", orphanedIDs).
			Update("billing_status", models.BillableResourceStatusDeleted).Error
	}

	return views, nil
}

type paymentDuePeriod struct {
	InvoiceID uint
	ItemID    uint
	Start     time.Time
	End       time.Time
	Credits   int64
}

func (s *CatalogService) listPaymentDuePeriods(ctx context.Context, resources []models.BillableResource) (map[uint]paymentDuePeriod, error) {
	periods := make(map[uint]paymentDuePeriod)
	resourceIDs := make([]uint, 0, len(resources))
	for _, resource := range resources {
		if resource.BillingStatus == models.BillableResourceStatusPaymentDue || resource.BillingStatus == models.BillableResourceStatusSuspended {
			resourceIDs = append(resourceIDs, resource.ID)
		}
	}
	if len(resourceIDs) == 0 {
		return periods, nil
	}
	if !s.db.Migrator().HasTable(&models.InvoiceItem{}) {
		return periods, nil
	}

	type paymentDuePeriodRow struct {
		BillableResourceID uint
		InvoiceID          uint
		ItemID             uint
		PeriodStart        time.Time
		PeriodEnd          time.Time
		PaymentDueCredits  int64
	}
	var rows []paymentDuePeriodRow
	if err := s.db.WithContext(ctx).Table("invoice_items").
		Select("invoice_items.billable_resource_id, invoices.id AS invoice_id, invoice_items.id AS item_id, invoices.period_start, invoices.period_end, invoice_items.credits AS payment_due_credits").
		Joins("JOIN invoices ON invoices.id = invoice_items.invoice_id").
		Where("invoice_items.billable_resource_id IN ? AND invoices.status = ?", resourceIDs, models.InvoiceStatusPaymentDue).
		Order("invoices.period_start ASC, invoices.id ASC").
		Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("list payment-due resource periods: %w", err)
	}
	for _, row := range rows {
		if _, exists := periods[row.BillableResourceID]; !exists {
			periods[row.BillableResourceID] = paymentDuePeriod{InvoiceID: row.InvoiceID, ItemID: row.ItemID, Start: row.PeriodStart, End: row.PeriodEnd, Credits: row.PaymentDueCredits}
		}
	}
	return periods, nil
}

func (s *CatalogService) listModels(ctx context.Context, activeOnly bool) ([]models.BillableSpec, []models.TopupPackage, error) {
	if err := s.validateContext(ctx); err != nil {
		return nil, nil, err
	}
	db := s.db.WithContext(ctx)
	if activeOnly {
		db = db.Where("is_active = ?", true)
	}
	var specs []models.BillableSpec
	if err := db.Order("type ASC, name ASC, version DESC").Find(&specs).Error; err != nil {
		return nil, nil, fmt.Errorf("list billable specs: %w", err)
	}
	db = s.db.WithContext(ctx)
	if activeOnly {
		db = db.Where("is_active = ?", true)
	}
	var packages []models.TopupPackage
	if err := db.Order("sort_order ASC, credits ASC, version DESC").Find(&packages).Error; err != nil {
		return nil, nil, fmt.Errorf("list topup packages: %w", err)
	}
	return specs, packages, nil
}

func (s *CatalogService) CreateBillableSpec(ctx context.Context, audit AuditContext, input BillableSpecInput) (CatalogSpec, error) {
	if err := s.validateContext(ctx); err != nil {
		return CatalogSpec{}, err
	}
	if err := validateBillableSpecInput(audit, input); err != nil {
		return CatalogSpec{}, err
	}

	var created models.BillableSpec
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockCatalogIdentity(tx, fmt.Sprintf("spec:%s:%s", input.Type, input.Slug)); err != nil {
			return err
		}

		var previous models.BillableSpec
		previousFound := true
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("type = ? AND slug = ? AND is_active = ?", input.Type, input.Slug, true).First(&previous).Error; err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return fmt.Errorf("lock active billable spec: %w", err)
			}
			previousFound = false
		}

		var latestVersion int
		if err := tx.Model(&models.BillableSpec{}).Where("type = ? AND slug = ?", input.Type, input.Slug).Select("COALESCE(MAX(version), 0)").Scan(&latestVersion).Error; err != nil {
			return fmt.Errorf("find billable spec version: %w", err)
		}
		if previousFound {
			if err := tx.Model(&previous).Update("is_active", false).Error; err != nil {
				return fmt.Errorf("deactivate billable spec: %w", err)
			}
		}

		created = models.BillableSpec{
			Type:                input.Type,
			Name:                input.Name,
			Slug:                input.Slug,
			CPUMillicores:       input.CPUMillicores,
			MemoryMB:            input.MemoryMB,
			StorageGB:           input.StorageGB,
			MonthlyCredits:      input.MonthlyCredits,
			ConnectionLimit:     input.ConnectionLimit,
			BackupRetentionDays: input.BackupRetentionDays,
			BadgeText:           strings.TrimSpace(input.BadgeText),
			Version:             latestVersion + 1,
			IsActive:            true,
		}
		if err := tx.Create(&created).Error; err != nil {
			return fmt.Errorf("create billable spec: %w", err)
		}
		event := "billable_spec.created"
		var before any
		if previousFound {
			event = "billable_spec.repriced"
			before = previous
		}
		return createAuditEvent(tx, audit, event, "billable_spec", created.ID, before, created)
	})
	if err != nil {
		return CatalogSpec{}, err
	}
	return catalogSpecFromModel(created), nil
}

func (s *CatalogService) CreateTopupPackage(ctx context.Context, audit AuditContext, input TopupPackageInput) (CatalogPackage, error) {
	if err := s.validateContext(ctx); err != nil {
		return CatalogPackage{}, err
	}
	if input.Currency == "" {
		input.Currency = models.BillingCurrencyIDR
	}
	if err := validateTopupPackageInput(audit, input); err != nil {
		return CatalogPackage{}, err
	}

	var created models.TopupPackage
	var previous *models.TopupPackage
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		created, previous, err = s.createTopupPackageVersion(tx, input.Currency, input.Credits, input.AmountMinor, input.SortOrder)
		if err != nil {
			return err
		}
		event := "topup_package.created"
		if previous != nil {
			event = "topup_package.repriced"
		}
		return createAuditEvent(tx, audit, event, "topup_package", created.ID, previous, created)
	})
	if err != nil {
		return CatalogPackage{}, err
	}

	return catalogPackageFromModel(created), nil
}

// UpdateTopupPackage edits an active package by creating a new version and
// deactivating the old one. The credits identity must stay the same.
func (s *CatalogService) UpdateTopupPackage(ctx context.Context, audit AuditContext, id uint, input TopupPackageUpdateInput) (CatalogPackage, error) {
	if err := s.validateContext(ctx); err != nil {
		return CatalogPackage{}, err
	}
	if err := validateTopupPackageUpdateInput(audit, input); err != nil {
		return CatalogPackage{}, err
	}

	var current models.TopupPackage
	if err := s.db.WithContext(ctx).Where("id = ?", id).First(&current).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return CatalogPackage{}, apperr.ErrNotFound
		}
		return CatalogPackage{}, fmt.Errorf("load topup package: %w", err)
	}
	if !current.IsActive {
		return CatalogPackage{}, ErrInvalidCatalogInput
	}

	credits := current.Credits
	if input.Credits > 0 {
		credits = input.Credits
	}

	var created models.TopupPackage
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		created, _, err = s.createTopupPackageVersion(tx, current.Currency, credits, input.AmountMinor, input.SortOrder)
		if err != nil {
			return err
		}
		if current.Credits != credits && current.IsActive {
			if err := tx.Model(&current).Update("is_active", false).Error; err != nil {
				return fmt.Errorf("deactivate topup package: %w", err)
			}
		}
		return createAuditEvent(tx, audit, "topup_package.repriced", "topup_package", created.ID, &current, created)
	})
	if err != nil {
		return CatalogPackage{}, err
	}

	return catalogPackageFromModel(created), nil
}

func (s *CatalogService) createTopupPackageVersion(tx *gorm.DB, currency string, credits, amountMinor int64, sortOrder int) (models.TopupPackage, *models.TopupPackage, error) {
	if err := lockCatalogIdentity(tx, fmt.Sprintf("package:%s:%d", currency, credits)); err != nil {
		return models.TopupPackage{}, nil, err
	}

	var previous models.TopupPackage
	previousFound := true
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("currency = ? AND credits = ? AND is_active = ?", currency, credits, true).First(&previous).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return models.TopupPackage{}, nil, fmt.Errorf("lock active topup package: %w", err)
		}
		previousFound = false
	}

	var latestVersion int
	if err := tx.Model(&models.TopupPackage{}).Where("currency = ? AND credits = ?", currency, credits).Select("COALESCE(MAX(version), 0)").Scan(&latestVersion).Error; err != nil {
		return models.TopupPackage{}, nil, fmt.Errorf("find topup package version: %w", err)
	}
	if previousFound {
		if err := tx.Model(&previous).Update("is_active", false).Error; err != nil {
			return models.TopupPackage{}, nil, fmt.Errorf("deactivate topup package: %w", err)
		}
	}

	created := models.TopupPackage{
		Currency:    currency,
		Credits:     credits,
		AmountMinor: amountMinor,
		Version:     latestVersion + 1,
		IsActive:    true,
		SortOrder:   sortOrder,
	}
	if err := tx.Create(&created).Error; err != nil {
		return models.TopupPackage{}, nil, fmt.Errorf("create topup package: %w", err)
	}
	var previousPtr *models.TopupPackage
	if previousFound {
		previousPtr = &previous
	}
	return created, previousPtr, nil
}

type UpdatePaymentProviderInput struct {
	Provider string `json:"provider"`
	Reason   string `json:"reason"`
}

func (s *CatalogService) UpdateDefaultPaymentProvider(ctx context.Context, audit AuditContext, input UpdatePaymentProviderInput) error {
	if err := s.validateContext(ctx); err != nil {
		return err
	}
	input.Provider = strings.ToLower(strings.TrimSpace(input.Provider))
	input.Reason = strings.TrimSpace(input.Reason)
	audit.Reason = strings.TrimSpace(audit.Reason)
	if !validAuditContext(audit) {
		return ErrInvalidCatalogInput
	}
	if input.Provider != models.BillingProviderDisabled && (s.cfg == nil || !s.cfg.BillingEnabled || !s.cfg.PaymentReady(input.Provider)) {
		return fmt.Errorf("%w: payment gateway or mode unavailable", ErrInvalidCatalogInput)
	}

	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Ensure the setting row exists so FOR UPDATE serializes concurrent first writes
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "setting_key"}},
			DoNothing: true,
		}).Create(&models.Setting{
			Key:   models.SettingDefaultPaymentProvider,
			Value: "",
		}).Error; err != nil {
			return fmt.Errorf("ensure payment provider setting row: %w", err)
		}

		var setting models.Setting
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("setting_key = ?", models.SettingDefaultPaymentProvider).First(&setting).Error; err != nil {
			return fmt.Errorf("lock payment provider setting: %w", err)
		}

		oldValue := setting.Value
		if oldValue == input.Provider {
			return nil
		}

		if err := tx.Model(&setting).Update("value", input.Provider).Error; err != nil {
			return fmt.Errorf("update payment provider setting: %w", err)
		}

		if err := createAuditEvent(tx, audit, "update_payment_provider", "setting", 0, map[string]string{"provider": oldValue}, map[string]string{"provider": input.Provider}); err != nil {
			return fmt.Errorf("audit payment provider update: %w", err)
		}
		return nil
	})
}

// AdjustWalletCredits applies a manual credit adjustment to a user wallet.
// Positive credits adds balance; negative debits balance (cannot overdraw).
func (s *CatalogService) AdjustWalletCredits(ctx context.Context, audit AuditContext, userID uint, idempotencyKey string, input WalletCreditAdjustmentInput) (WalletView, error) {
	if err := s.validateContext(ctx); err != nil {
		return WalletView{}, err
	}
	if userID == 0 || idempotencyKey == "" {
		return WalletView{}, ErrInvalidCatalogInput
	}
	input.Reason = strings.TrimSpace(input.Reason)
	audit.Reason = strings.TrimSpace(audit.Reason)
	if !validAuditContext(audit) {
		return WalletView{}, ErrInvalidCatalogInput
	}
	if err := validateWalletCreditAdjustmentInput(input); err != nil {
		return WalletView{}, err
	}
	if s.wallets == nil {
		return WalletView{}, ErrCatalogServiceUnavailable
	}

	actorUserID := audit.ActorUserID
	mutation := LedgerMutation{
		UserID:         userID,
		EntryType:      models.WalletLedgerEntryAdjustment,
		AmountCredits:  input.Credits,
		IdempotencyKey: fmt.Sprintf("admin:adjustment:%s", idempotencyKey),
		ReferenceType:  "admin_adjustment",
		ReferenceID:    fmt.Sprintf("user:%d", userID),
		CreatedBy:      &actorUserID,
	}

	credit := input.Credits > 0
	if !credit {
		// WalletService.Debit expects a positive amount; negation happens inside.
		mutation.AmountCredits = -input.Credits
	}

	var wallet models.Wallet
	var mutResult MutationResult
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.Select("id").Where("id = ?", userID).First(&user).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperr.ErrNotFound
			}
			return fmt.Errorf("load user: %w", err)
		}

		var err error
		wallet, err = getOrCreateLockedWallet(tx, userID)
		if err != nil {
			return err
		}
		mutResult, err = s.wallets.applyInTransaction(tx, mutation, credit)
		if err != nil {
			return err
		}
		if mutResult.Replayed {
			return nil
		}
		return createAuditEvent(tx, audit, "wallet.credit_adjusted", "wallet", wallet.ID, nil, mutResult)
	})
	if err != nil {
		if errors.Is(err, ErrInsufficientBalance) {
			return WalletView{}, apperr.NewBadRequest("Insufficient wallet balance for debit")
		}
		if errors.Is(err, ErrInvalidMutation) {
			return WalletView{}, apperr.NewBadRequest("Invalid credit adjustment")
		}
		return WalletView{}, err
	}
	if credit {
		s.retryDueInvoicesAfterCredit(ctx, userID)
	}

	return s.GetWalletView(ctx, userID)
}

func (s *CatalogService) retryDueInvoicesAfterCredit(ctx context.Context, userID uint) {
	// ponytail: keep an admin adjustment responsive; the minute scheduler is
	// the durable fallback if this best-effort post-commit retry fails.
	retryCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), invoiceRetryTimeout)
	defer cancel()
	if err := NewInvoiceService(s.db, s.wallets).RetryDueForUser(retryCtx, userID, time.Now().UTC()); err != nil {
		slog.Error("Billing invoice retry after wallet adjustment failed", "user_id", userID, "error", err)
	}
}

func (s *CatalogService) GetWalletView(ctx context.Context, userID uint) (WalletView, error) {
	if err := s.validateContext(ctx); err != nil {
		return WalletView{}, err
	}
	if userID == 0 {
		return WalletView{}, ErrWalletNotFound
	}
	var wallet models.Wallet
	if err := s.db.WithContext(ctx).Where("user_id = ?", userID).First(&wallet).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return WalletView{}, fmt.Errorf("load wallet: %w", err)
		}
		if s.wallets != nil {
			var user models.User
			if err := s.db.WithContext(ctx).Where("id = ?", userID).First(&user).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return WalletView{}, ErrWalletNotFound
				}
				return WalletView{}, fmt.Errorf("load user: %w", err)
			}
			wallet, err = s.wallets.GetOrCreateWallet(ctx, userID)
			if err != nil {
				return WalletView{}, fmt.Errorf("get or create wallet: %w", err)
			}
		} else {
			return WalletView{}, ErrWalletNotFound
		}
	}
	var entries []models.WalletLedgerEntry
	if err := s.db.WithContext(ctx).Where("wallet_id = ?", wallet.ID).Order("id DESC").Limit(100).Find(&entries).Error; err != nil {
		return WalletView{}, fmt.Errorf("list wallet ledger entries: %w", err)
	}
	view := WalletView{BalanceCredits: wallet.BalanceCredits, LedgerEntries: make([]WalletLedgerEntryView, 0, len(entries))}
	view.Sandbox = s.cfg != nil && s.cfg.AppEnv == "development"
	if s.cfg != nil && s.cfg.BillingEnabled {
		var row models.Setting
		err := s.db.WithContext(ctx).Where("setting_key = ?", models.SettingDefaultPaymentProvider).Take(&row).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return WalletView{}, err
		}
		view.TopupEnabled = s.cfg.CanTopup(models.NormalizePaymentProvider(row.Value), userID)
	}
	for _, entry := range entries {
		view.LedgerEntries = append(view.LedgerEntries, WalletLedgerEntryView{
			Type:          entry.Type,
			AmountCredits: entry.AmountCredits,
			BalanceAfter:  entry.BalanceAfter,
			CreatedAt:     entry.CreatedAt.UTC().Format(time.RFC3339Nano),
		})
	}
	return view, nil
}

type ListAdminWalletsFilter struct {
	Search string
}

type ListAdminInvoicesFilter struct {
	Search string
	Status string
}

type ListAdminTopupsFilter struct {
	Mode   string
	Search string
	Status string
}

func (s *CatalogService) ListAdminWallets(ctx context.Context, page, limit int, filter ...ListAdminWalletsFilter) (AdminCollection[AdminWalletView], error) {
	page, limit, err := normalizeAdminCollectionPage(page, limit)
	if err != nil {
		return AdminCollection[AdminWalletView]{}, err
	}
	if err := s.validateContext(ctx); err != nil {
		return AdminCollection[AdminWalletView]{}, err
	}

	query := s.db.WithContext(ctx).Model(&models.Wallet{}).Joins("JOIN users ON users.id = wallets.user_id")
	if len(filter) > 0 {
		search := strings.TrimSpace(filter[0].Search)
		if utf8.RuneCountInString(search) > 100 {
			return AdminCollection[AdminWalletView]{}, ErrInvalidCatalogInput
		}
		if search != "" {
			escaped := "%" + escapeLikePattern(strings.ToLower(search)) + "%"
			query = query.Where("(CAST(wallets.user_id AS TEXT) LIKE ? ESCAPE '\\' OR LOWER(users.name) LIKE ? ESCAPE '\\' OR LOWER(users.email) LIKE ? ESCAPE '\\')", escaped, escaped, escaped)
		}
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return AdminCollection[AdminWalletView]{}, fmt.Errorf("count wallets: %w", err)
	}

	type walletWithUser struct {
		models.Wallet
		UserName  string      `gorm:"column:billing_user_name"`
		UserEmail string      `gorm:"column:billing_user_email"`
		UserRole  models.Role `gorm:"column:billing_user_role"`
	}
	var wallets []walletWithUser
	if err := query.Select("wallets.*, users.name AS billing_user_name, users.email AS billing_user_email, users.role AS billing_user_role").Order("wallets.updated_at DESC, wallets.id DESC").Offset((page - 1) * limit).Limit(limit).Scan(&wallets).Error; err != nil {
		return AdminCollection[AdminWalletView]{}, fmt.Errorf("list wallets: %w", err)
	}
	result := AdminCollection[AdminWalletView]{Data: make([]AdminWalletView, 0, len(wallets)), Page: page, Limit: limit, Total: total}
	for _, wallet := range wallets {
		result.Data = append(result.Data, AdminWalletView{UserID: wallet.UserID, UserName: wallet.UserName, UserEmail: wallet.UserEmail, UserRole: wallet.UserRole, BalanceCredits: wallet.BalanceCredits, UpdatedAt: wallet.UpdatedAt})
	}
	return result, nil
}

func (s *CatalogService) ListAdminInvoices(ctx context.Context, page, limit int, filter ...ListAdminInvoicesFilter) (AdminCollection[AdminInvoiceView], error) {
	page, limit, err := normalizeAdminCollectionPage(page, limit)
	if err != nil {
		return AdminCollection[AdminInvoiceView]{}, err
	}
	if err := s.validateContext(ctx); err != nil {
		return AdminCollection[AdminInvoiceView]{}, err
	}

	query := s.db.WithContext(ctx).Model(&models.Invoice{}).Joins("JOIN users ON users.id = invoices.user_id")
	if len(filter) > 0 {
		status := strings.TrimSpace(filter[0].Status)
		if !isValidInvoiceFilterStatus(status) {
			return AdminCollection[AdminInvoiceView]{}, ErrInvalidCatalogInput
		}
		if status != "" && status != "all" {
			query = query.Where("invoices.status = ?", status)
		}
		search := strings.TrimSpace(filter[0].Search)
		if utf8.RuneCountInString(search) > 100 {
			return AdminCollection[AdminInvoiceView]{}, ErrInvalidCatalogInput
		}
		if search != "" {
			escaped := "%" + escapeLikePattern(strings.ToLower(search)) + "%"
			query = query.Where("(CAST(invoices.id AS TEXT) LIKE ? ESCAPE '\\' OR LOWER(invoices.invoice_number) LIKE ? ESCAPE '\\' OR CAST(invoices.user_id AS TEXT) LIKE ? ESCAPE '\\' OR LOWER(users.name) LIKE ? ESCAPE '\\' OR LOWER(users.email) LIKE ? ESCAPE '\\')", escaped, escaped, escaped, escaped, escaped)
		}
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return AdminCollection[AdminInvoiceView]{}, fmt.Errorf("count invoices: %w", err)
	}

	type invoiceWithUser struct {
		models.Invoice
		UserName  string      `gorm:"column:billing_user_name"`
		UserEmail string      `gorm:"column:billing_user_email"`
		UserRole  models.Role `gorm:"column:billing_user_role"`
	}
	var invoices []invoiceWithUser
	if err := query.Select("invoices.*, users.name AS billing_user_name, users.email AS billing_user_email, users.role AS billing_user_role").Order("invoices.created_at DESC, invoices.id DESC").Offset((page - 1) * limit).Limit(limit).Scan(&invoices).Error; err != nil {
		return AdminCollection[AdminInvoiceView]{}, fmt.Errorf("list invoices: %w", err)
	}

	invoiceIDs := make([]uint, 0, len(invoices))
	for _, invoice := range invoices {
		invoiceIDs = append(invoiceIDs, invoice.ID)
	}
	itemsMap, err := s.listInvoiceItemsForInvoices(ctx, invoiceIDs)
	if err != nil {
		return AdminCollection[AdminInvoiceView]{}, err
	}

	result := AdminCollection[AdminInvoiceView]{Data: make([]AdminInvoiceView, 0, len(invoices)), Page: page, Limit: limit, Total: total}
	for _, invoice := range invoices {
		view := invoiceViewFromModel(invoice.Invoice)
		// Line items drive the admin invoice detail modal. One extra query for
		// the whole page, not one per invoice.
		view.Items = itemsMap[invoice.ID]
		if view.Items == nil {
			view.Items = []InvoiceItemView{}
		}
		result.Data = append(result.Data, AdminInvoiceView{UserID: invoice.UserID, UserName: invoice.UserName, UserEmail: invoice.UserEmail, UserRole: invoice.UserRole, InvoiceView: view})
	}
	return result, nil
}

func (s *CatalogService) listInvoiceItemsForInvoices(ctx context.Context, invoiceIDs []uint) (map[uint][]InvoiceItemView, error) {
	itemsMap := make(map[uint][]InvoiceItemView, len(invoiceIDs))
	if len(invoiceIDs) == 0 {
		return itemsMap, nil
	}

	if !s.db.Migrator().HasTable(&models.InvoiceItem{}) {
		return itemsMap, nil
	}

	var items []models.InvoiceItem
	if err := s.db.WithContext(ctx).
		Preload("BillableResource").
		Preload("Spec").
		Where("invoice_id IN ?", invoiceIDs).
		Order("id ASC").
		Find(&items).Error; err != nil {
		return nil, fmt.Errorf("list invoice items: %w", err)
	}

	// For legacy records missing snapshotted ResourceName, collect IDs for fallback lookup
	var projectIDs []uint
	var databaseIDs []uint
	for _, item := range items {
		if item.ResourceName == "" {
			switch item.BillableResource.Type {
			case models.BillableTypeProject:
				if item.BillableResource.ResourceID > 0 {
					projectIDs = append(projectIDs, item.BillableResource.ResourceID)
				}
			case models.BillableTypeDatabase:
				if item.BillableResource.ResourceID > 0 {
					databaseIDs = append(databaseIDs, item.BillableResource.ResourceID)
				}
			}
		}
	}

	projectNames := make(map[uint]string, len(projectIDs))
	if len(projectIDs) > 0 {
		var projects []models.Project
		if err := s.db.WithContext(ctx).Select("id, name").Where("id IN ?", projectIDs).Find(&projects).Error; err != nil {
			return nil, fmt.Errorf("lookup legacy invoice item projects: %w", err)
		}
		for _, project := range projects {
			projectNames[project.ID] = project.Name
		}
	}

	databaseNames := make(map[uint]string, len(databaseIDs))
	if len(databaseIDs) > 0 {
		type dbInfo struct {
			ID   uint
			Name string
		}
		var databases []dbInfo
		if err := s.db.WithContext(ctx).Model(&models.DatabaseInstance{}).Select("id, name").Where("id IN ?", databaseIDs).Find(&databases).Error; err != nil {
			return nil, fmt.Errorf("lookup legacy invoice item databases: %w", err)
		}
		for _, db := range databases {
			databaseNames[db.ID] = db.Name
		}
	}

	for _, item := range items {
		resourceName := item.ResourceName
		if resourceName == "" {
			if item.BillableResource.Type == models.BillableTypeProject {
				resourceName = projectNames[item.BillableResource.ResourceID]
			} else {
				resourceName = databaseNames[item.BillableResource.ResourceID]
			}
		}
		specName := item.SpecName
		if specName == "" {
			specName = item.Spec.Name
		}
		if specName == "" {
			specName = item.Description
		}

		itemView := InvoiceItemView{
			ID:                 item.ID,
			BillableResourceID: item.BillableResourceID,
			ResourceType:       item.BillableResource.Type,
			ResourceName:       resourceName,
			SpecID:             item.SpecID,
			SpecName:           specName,
			Description:        item.Description,
			Credits:            item.Credits,
		}
		itemsMap[item.InvoiceID] = append(itemsMap[item.InvoiceID], itemView)
	}

	return itemsMap, nil
}

func (s *CatalogService) ListAdminTopups(ctx context.Context, page, limit int, filter ...ListAdminTopupsFilter) (AdminCollection[AdminTopupView], error) {
	page, limit, err := normalizeAdminCollectionPage(page, limit)
	if err != nil {
		return AdminCollection[AdminTopupView]{}, err
	}
	if err := s.validateContext(ctx); err != nil {
		return AdminCollection[AdminTopupView]{}, err
	}

	query := s.db.WithContext(ctx).Model(&models.Topup{}).
		Joins("JOIN wallets ON wallets.id = topups.wallet_id").
		Joins("JOIN users ON users.id = wallets.user_id")
	if len(filter) > 0 {
		status := strings.TrimSpace(filter[0].Status)
		switch filter[0].Mode {
		case "", "all":
		case "sandbox":
			query = query.Where("topups.provider IN ?", []string{models.BillingProviderDuitku, models.BillingProviderMidtransSandbox})
		case "production":
			query = query.Where("topups.provider NOT IN ?", []string{models.BillingProviderDuitku, models.BillingProviderMidtransSandbox})
		default:
			return AdminCollection[AdminTopupView]{}, ErrInvalidCatalogInput
		}
		if !isValidTopupFilterStatus(status) {
			return AdminCollection[AdminTopupView]{}, ErrInvalidCatalogInput
		}
		if status != "" && status != "all" {
			query = query.Where("topups.status = ?", status)
		}
		search := strings.TrimSpace(filter[0].Search)
		if utf8.RuneCountInString(search) > 100 {
			return AdminCollection[AdminTopupView]{}, ErrInvalidCatalogInput
		}
		if search != "" {
			escaped := "%" + escapeLikePattern(strings.ToLower(search)) + "%"
			query = query.Where("(CAST(topups.id AS TEXT) LIKE ? ESCAPE '\\' OR LOWER(topups.provider_order_id) LIKE ? ESCAPE '\\' OR CAST(wallets.user_id AS TEXT) LIKE ? ESCAPE '\\' OR LOWER(users.name) LIKE ? ESCAPE '\\' OR LOWER(users.email) LIKE ? ESCAPE '\\')", escaped, escaped, escaped, escaped, escaped)
		}
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return AdminCollection[AdminTopupView]{}, fmt.Errorf("count topups: %w", err)
	}

	type topupWithUser struct {
		models.Topup
		UserID    uint        `gorm:"column:billing_user_id"`
		UserName  string      `gorm:"column:billing_user_name"`
		UserEmail string      `gorm:"column:billing_user_email"`
		UserRole  models.Role `gorm:"column:billing_user_role"`
	}
	var topups []topupWithUser
	if err := query.Select("topups.*, wallets.user_id AS billing_user_id, users.name AS billing_user_name, users.email AS billing_user_email, users.role AS billing_user_role").Order("topups.created_at DESC, topups.id DESC").Offset((page - 1) * limit).Limit(limit).Scan(&topups).Error; err != nil {
		return AdminCollection[AdminTopupView]{}, fmt.Errorf("list topups: %w", err)
	}
	result := AdminCollection[AdminTopupView]{Data: make([]AdminTopupView, 0, len(topups)), Page: page, Limit: limit, Total: total}
	for _, topup := range topups {
		result.Data = append(result.Data, AdminTopupView{UserID: topup.UserID, UserName: topup.UserName, UserEmail: topup.UserEmail, UserRole: topup.UserRole, TopupHistoryView: topupHistoryViewFromModel(topup.Topup)})
	}
	return result, nil
}

type ListInvoicesFilter struct {
	Search string
	Status string
}

func escapeLikePattern(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

func isValidInvoiceFilterStatus(status string) bool {
	switch status {
	case "", "all", string(models.InvoiceStatusPaid), string(models.InvoiceStatusPaymentDue), string(models.InvoiceStatusPending), string(models.InvoiceStatusVoid):
		return true
	default:
		return false
	}
}

func isValidTopupFilterStatus(status string) bool {
	switch status {
	case "", "all", string(models.TopupStatusPending), string(models.TopupStatusPaid), string(models.TopupStatusFailed), string(models.TopupStatusExpired), string(models.TopupStatusPartialRefund), string(models.TopupStatusRefunded), string(models.TopupStatusPartialChargeback), string(models.TopupStatusChargeback):
		return true
	default:
		return false
	}
}

func (s *CatalogService) ListUserInvoices(ctx context.Context, userID uint, page, limit int, filter ...ListInvoicesFilter) (AdminCollection[InvoiceView], error) {
	page, limit, err := normalizeAdminCollectionPage(page, limit)
	if err != nil {
		return AdminCollection[InvoiceView]{}, err
	}
	if err := s.validateContext(ctx); err != nil {
		return AdminCollection[InvoiceView]{}, err
	}

	query := s.db.WithContext(ctx).Model(&models.Invoice{}).Where("user_id = ?", userID)
	if len(filter) > 0 {
		f := filter[0]
		status := strings.TrimSpace(f.Status)
		if status != "" && status != "all" {
			if !isValidInvoiceFilterStatus(status) {
				return AdminCollection[InvoiceView]{}, ErrInvalidCatalogInput
			}
			query = query.Where("status = ?", status)
		}
		search := strings.TrimSpace(f.Search)
		if search != "" {
			if utf8.RuneCountInString(search) > 100 {
				return AdminCollection[InvoiceView]{}, ErrInvalidCatalogInput
			}
			escaped := "%" + escapeLikePattern(strings.ToLower(search)) + "%"
			query = query.Where("LOWER(invoice_number) LIKE ? ESCAPE '\\' OR CAST(id AS TEXT) LIKE ? ESCAPE '\\'", escaped, escaped)
		}
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return AdminCollection[InvoiceView]{}, fmt.Errorf("count user invoices: %w", err)
	}

	var invoices []models.Invoice
	if err := query.Order("period_start DESC, id DESC").Offset((page - 1) * limit).Limit(limit).Find(&invoices).Error; err != nil {
		return AdminCollection[InvoiceView]{}, fmt.Errorf("list user invoices: %w", err)
	}

	invoiceIDs := make([]uint, 0, len(invoices))
	for _, invoice := range invoices {
		invoiceIDs = append(invoiceIDs, invoice.ID)
	}
	itemsMap, err := s.listInvoiceItemsForInvoices(ctx, invoiceIDs)
	if err != nil {
		return AdminCollection[InvoiceView]{}, err
	}

	result := AdminCollection[InvoiceView]{Data: make([]InvoiceView, 0, len(invoices)), Page: page, Limit: limit, Total: total}
	for _, invoice := range invoices {
		view := invoiceViewFromModel(invoice)
		view.Items = itemsMap[invoice.ID]
		if view.Items == nil {
			view.Items = []InvoiceItemView{}
		}
		result.Data = append(result.Data, view)
	}
	return result, nil
}

func (s *CatalogService) ListUserTopups(ctx context.Context, userID uint, page, limit int) (AdminCollection[TopupHistoryView], error) {
	page, limit, err := normalizeAdminCollectionPage(page, limit)
	if err != nil {
		return AdminCollection[TopupHistoryView]{}, err
	}
	if err := s.validateContext(ctx); err != nil {
		return AdminCollection[TopupHistoryView]{}, err
	}

	if s.wallets == nil {
		s.wallets = NewWalletService(s.db)
	}
	wallet, err := s.wallets.GetOrCreateWallet(ctx, userID)
	if err != nil {
		return AdminCollection[TopupHistoryView]{}, fmt.Errorf("load user wallet: %w", err)
	}

	query := s.db.WithContext(ctx).Model(&models.Topup{}).Where("wallet_id = ?", wallet.ID)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return AdminCollection[TopupHistoryView]{}, fmt.Errorf("count user topups: %w", err)
	}

	var topups []models.Topup
	if err := query.Order("created_at DESC, id DESC").Offset((page - 1) * limit).Limit(limit).Find(&topups).Error; err != nil {
		return AdminCollection[TopupHistoryView]{}, fmt.Errorf("list user topups: %w", err)
	}

	result := AdminCollection[TopupHistoryView]{Data: make([]TopupHistoryView, 0, len(topups)), Page: page, Limit: limit, Total: total}
	for _, topup := range topups {
		view := s.userTopupHistoryView(userID, topup)
		result.Data = append(result.Data, view)
	}
	return result, nil
}

func (s *CatalogService) ListUserLedgerEntries(ctx context.Context, userID uint, page, limit int) (AdminCollection[WalletLedgerEntryView], error) {
	page, limit, err := normalizeAdminCollectionPage(page, limit)
	if err != nil {
		return AdminCollection[WalletLedgerEntryView]{}, err
	}
	if err := s.validateContext(ctx); err != nil {
		return AdminCollection[WalletLedgerEntryView]{}, err
	}

	if s.wallets == nil {
		s.wallets = NewWalletService(s.db)
	}
	wallet, err := s.wallets.GetOrCreateWallet(ctx, userID)
	if err != nil {
		return AdminCollection[WalletLedgerEntryView]{}, fmt.Errorf("load user wallet: %w", err)
	}

	query := s.db.WithContext(ctx).Model(&models.WalletLedgerEntry{}).Where("wallet_id = ?", wallet.ID)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return AdminCollection[WalletLedgerEntryView]{}, fmt.Errorf("count user ledger entries: %w", err)
	}

	var entries []models.WalletLedgerEntry
	if err := query.Order("created_at DESC, id DESC").Offset((page - 1) * limit).Limit(limit).Find(&entries).Error; err != nil {
		return AdminCollection[WalletLedgerEntryView]{}, fmt.Errorf("list user ledger entries: %w", err)
	}

	result := AdminCollection[WalletLedgerEntryView]{Data: make([]WalletLedgerEntryView, 0, len(entries)), Page: page, Limit: limit, Total: total}
	for _, entry := range entries {
		result.Data = append(result.Data, WalletLedgerEntryView{
			Type:          entry.Type,
			AmountCredits: entry.AmountCredits,
			BalanceAfter:  entry.BalanceAfter,
			CreatedAt:     entry.CreatedAt.UTC().Format(time.RFC3339),
		})
	}
	return result, nil
}

func normalizeAdminCollectionPage(page, limit int) (int, int, error) {
	if page < 1 || page > maxAdminCollectionPage || limit < 1 || limit > maxAdminCollectionLimit {
		return 0, 0, ErrInvalidCatalogInput
	}
	return page, limit, nil
}

func invoiceViewFromModel(invoice models.Invoice) InvoiceView {
	invNum := invoice.InvoiceNumber
	if invNum == "" {
		invNum = fmt.Sprintf("INV-%04d%02d-%04d", invoice.PeriodStart.Year(), invoice.PeriodStart.Month(), invoice.ID)
	}
	return InvoiceView{
		ID:                     invoice.ID,
		InvoiceNumber:          invNum,
		BillingProfileSnapshot: invoice.BillingProfileSnapshot,
		PeriodStart:            invoice.PeriodStart,
		PeriodEnd:              invoice.PeriodEnd,
		TotalCredits:           invoice.TotalCredits,
		Status:                 invoice.Status,
		DueAt:                  invoice.DueAt,
		PaidAt:                 invoice.PaidAt,
		CreatedAt:              invoice.CreatedAt,
	}
}

func topupHistoryViewFromModel(topup models.Topup) TopupHistoryView {
	expires, now := checkoutTimes(topup, time.Now())
	return TopupHistoryView{ExpiresAt: expires, ServerTime: now,
		ID: topup.ID, Credits: topup.Credits, AmountMinor: topup.AmountMinor,
		Currency: topup.Currency, Status: topup.Status, PaidAt: topup.PaidAt, CreatedAt: topup.CreatedAt,
		Sandbox: models.SandboxProvider(topup.Provider),
	}
}

func (s *CatalogService) userTopupHistoryView(userID uint, topup models.Topup) TopupHistoryView {
	history := topupHistoryViewFromModel(topup)
	if s.cfg.CanTopup(topup.Provider, userID) {
		checkout := topupView(topup)
		history.PaymentToken, history.PaymentURL = checkout.PaymentToken, checkout.PaymentURL
	}
	return history
}

func (s *CatalogService) validateContext(ctx context.Context) error {
	if s == nil || s.db == nil {
		return ErrCatalogServiceUnavailable
	}
	if ctx == nil {
		return fmt.Errorf("%w: context is required", ErrInvalidCatalogInput)
	}
	return nil
}

func lockCatalogIdentity(tx *gorm.DB, identity string) error {
	if tx.Dialector.Name() != "postgres" {
		return nil
	}
	if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", identity).Error; err != nil {
		return fmt.Errorf("lock billing catalog identity: %w", err)
	}
	return nil
}

func validateBillableSpecInput(audit AuditContext, input BillableSpecInput) error {
	if !validAuditContext(audit) || input.Reason != audit.Reason || input.Name == "" || len(input.Name) > 100 || strings.TrimSpace(input.Name) != input.Name || !validCatalogSlug(input.Slug) || input.CPUMillicores <= 0 || input.CPUMillicores > maxBillableCPUMillicores || input.MemoryMB <= 0 || input.MemoryMB > maxBillableMemoryMB || input.StorageGB <= 0 || input.StorageGB > maxBillableStorageGB || input.MonthlyCredits <= 0 || input.MonthlyCredits > maxBillableMonthlyCredits {
		return ErrInvalidCatalogInput
	}
	switch input.Type {
	case models.BillableTypeProject:
		if input.ConnectionLimit != nil || input.BackupRetentionDays != nil {
			return ErrInvalidCatalogInput
		}
	case models.BillableTypeDatabase:
		if input.ConnectionLimit == nil || *input.ConnectionLimit <= 0 || *input.ConnectionLimit > maxConnectionLimit || input.BackupRetentionDays == nil || *input.BackupRetentionDays <= 0 || *input.BackupRetentionDays > maxBackupRetentionDays {
			return ErrInvalidCatalogInput
		}
	default:
		return ErrInvalidCatalogInput
	}
	return nil
}

func validateTopupPackageInput(audit AuditContext, input TopupPackageInput) error {
	if _, supported := models.CurrencyMinorUnits(input.Currency); !supported {
		return ErrInvalidCatalogInput
	}
	if !validAuditContext(audit) || input.Reason != audit.Reason || input.Credits <= 0 || input.Credits > maxTopupPackageCredits || input.AmountMinor <= 0 || input.AmountMinor > maxTopupPackageAmount || input.SortOrder < 0 || input.SortOrder > maxTopupPackageSortOrder {
		return ErrInvalidCatalogInput
	}
	return nil
}

func validateTopupPackageUpdateInput(audit AuditContext, input TopupPackageUpdateInput) error {
	if !validAuditContext(audit) || input.Reason != audit.Reason || (input.Credits != 0 && (input.Credits <= 0 || input.Credits > maxTopupPackageCredits)) || input.AmountMinor <= 0 || input.AmountMinor > maxTopupPackageAmount || input.SortOrder < 0 || input.SortOrder > maxTopupPackageSortOrder {
		return ErrInvalidCatalogInput
	}
	return nil
}

func validateWalletCreditAdjustmentInput(input WalletCreditAdjustmentInput) error {
	reason := strings.TrimSpace(input.Reason)
	if input.Credits == 0 || input.Credits > maxTopupPackageCredits || input.Credits < -maxTopupPackageCredits || reason == "" || len(reason) > maxBillingAuditReason {
		return ErrInvalidCatalogInput
	}
	return nil
}

type UpdateAutoRenewInput struct {
	ResourceID   uint   `json:"resource_id"`
	ResourceType string `json:"resource_type"`
	AutoRenew    bool   `json:"auto_renew"`
}

func (s *CatalogService) UpdateAutoRenew(ctx context.Context, userID uint, input UpdateAutoRenewInput) error {
	if err := s.validateContext(ctx); err != nil {

		return err
	}
	if userID == 0 {
		return ErrInvalidCatalogInput
	}

	resourceType, err := models.ParseBillableType(input.ResourceType)
	if err != nil {
		return apperr.NewBadRequest(fmt.Sprintf("Invalid resource type: %s", err.Error()))
	}
	if input.ResourceID == 0 {
		return apperr.NewBadRequest("Resource ID is required")
	}

	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var resource models.BillableResource
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("type = ? AND resource_id = ? AND user_id = ?", resourceType, input.ResourceID, userID).
			First(&resource).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperr.NewNotFound("RESOURCE_NOT_FOUND", "Billable resource not found")
			}
			return fmt.Errorf("lock billable resource: %w", err)
		}
		if resource.BillingStatus == models.BillableResourceStatusDeleted {
			return apperr.NewBadRequest("Resource billing is closed")
		}

		exists, existsErr := billableResourceExistsTx(tx, &resource)
		if existsErr != nil {
			return existsErr
		}
		if !exists {
			return apperr.NewNotFound("RESOURCE", "Underlying resource no longer exists")
		}

		if err := tx.Model(&resource).Update("auto_renew", input.AutoRenew).Error; err != nil {
			return fmt.Errorf("update auto_renew: %w", err)
		}

		return nil
	})
}

func (s *CatalogService) PayDueResource(ctx context.Context, userID uint, resourceType models.BillableType, resourceID uint, now time.Time) error {
	if err := s.validateContext(ctx); err != nil {
		return err
	}
	return NewInvoiceService(s.db, s.wallets).PayDueResource(ctx, userID, resourceType, resourceID, now)
}

func (s *CatalogService) PayDueResourceExpected(ctx context.Context, userID uint, resourceType models.BillableType, resourceID uint, now time.Time, expected DuePaymentExpectation) error {
	if err := s.validateContext(ctx); err != nil {
		return err
	}
	return NewInvoiceService(s.db, s.wallets).PayDueResourceExpected(ctx, userID, resourceType, resourceID, now, expected)
}

func validAuditContext(audit AuditContext) bool {
	reason := strings.TrimSpace(audit.Reason)
	return audit.ActorUserID > 0 && audit.EffectiveUserID > 0 && audit.ActorRole == string(models.RoleSuperAdmin) && net.ParseIP(audit.SourceIP) != nil && reason != "" && len(reason) <= maxBillingAuditReason && audit.RequestID != "" && len(audit.RequestID) <= 64
}

func validCatalogSlug(value string) bool {
	if value == "" || len(value) > 100 || strings.TrimSpace(value) != value || value[0] == '-' || value[len(value)-1] == '-' {
		return false
	}
	for _, character := range value {
		if (character < 'a' || character > 'z') && (character < '0' || character > '9') && character != '-' {
			return false
		}
	}
	return true
}

func createAuditEvent(tx *gorm.DB, audit AuditContext, event, targetType string, targetID uint, before, after any) error {
	beforeJSON, err := json.Marshal(before)
	if err != nil {
		return fmt.Errorf("marshal audit event before state: %w", err)
	}
	afterJSON, err := json.Marshal(after)
	if err != nil {
		return fmt.Errorf("marshal audit event after state: %w", err)
	}
	entry := models.BillingAuditEvent{
		ActorUserID:     audit.ActorUserID,
		EffectiveUserID: audit.EffectiveUserID,
		ActorRole:       audit.ActorRole,
		SourceIP:        audit.SourceIP,
		Reason:          audit.Reason,
		Event:           event,
		TargetType:      targetType,
		TargetID:        targetID,
		BeforeJSON:      string(beforeJSON),
		AfterJSON:       string(afterJSON),
		RequestID:       audit.RequestID,
	}
	if err := tx.Create(&entry).Error; err != nil {
		return fmt.Errorf("create billing audit event: %w", err)
	}
	return nil
}

func catalogFromModels(specs []models.BillableSpec, packages []models.TopupPackage) Catalog {
	catalog := Catalog{Specs: make([]CatalogSpec, 0, len(specs)), Packages: make([]CatalogPackage, 0, len(packages))}
	for _, spec := range specs {
		catalog.Specs = append(catalog.Specs, catalogSpecFromModel(spec))
	}
	for _, topupPackage := range packages {
		catalog.Packages = append(catalog.Packages, catalogPackageFromModel(topupPackage))
	}
	return catalog
}

func adminCatalogFromModels(specs []models.BillableSpec, packages []models.TopupPackage) AdminCatalog {
	catalog := AdminCatalog{Specs: make([]AdminCatalogSpec, 0, len(specs)), Packages: make([]AdminCatalogPackage, 0, len(packages))}
	for _, spec := range specs {
		catalog.Specs = append(catalog.Specs, adminCatalogSpecFromModel(spec))
	}
	for _, topupPackage := range packages {
		catalog.Packages = append(catalog.Packages, adminCatalogPackageFromModel(topupPackage))
	}
	return catalog
}

func catalogSpecFromModel(spec models.BillableSpec) CatalogSpec {
	return CatalogSpec{
		ID:                  spec.ID,
		Type:                spec.Type,
		Name:                spec.Name,
		Slug:                spec.Slug,
		CPUMillicores:       spec.CPUMillicores,
		MemoryMB:            spec.MemoryMB,
		StorageGB:           spec.StorageGB,
		MonthlyCredits:      spec.MonthlyCredits,
		ConnectionLimit:     spec.ConnectionLimit,
		BackupRetentionDays: spec.BackupRetentionDays,
		BadgeText:           spec.BadgeText,
	}
}

func catalogPackageFromModel(topupPackage models.TopupPackage) CatalogPackage {
	return CatalogPackage{
		ID:          topupPackage.ID,
		Credits:     topupPackage.Credits,
		Currency:    topupPackage.Currency,
		AmountMinor: topupPackage.AmountMinor,
		SortOrder:   topupPackage.SortOrder,
	}
}

func adminCatalogSpecFromModel(spec models.BillableSpec) AdminCatalogSpec {
	return AdminCatalogSpec{
		ID:                  spec.ID,
		Version:             spec.Version,
		IsActive:            spec.IsActive,
		Type:                spec.Type,
		Name:                spec.Name,
		Slug:                spec.Slug,
		CPUMillicores:       spec.CPUMillicores,
		MemoryMB:            spec.MemoryMB,
		StorageGB:           spec.StorageGB,
		MonthlyCredits:      spec.MonthlyCredits,
		ConnectionLimit:     spec.ConnectionLimit,
		BackupRetentionDays: spec.BackupRetentionDays,
		BadgeText:           spec.BadgeText,
	}
}

func adminCatalogPackageFromModel(topupPackage models.TopupPackage) AdminCatalogPackage {
	return AdminCatalogPackage{
		ID:          topupPackage.ID,
		Version:     topupPackage.Version,
		IsActive:    topupPackage.IsActive,
		Credits:     topupPackage.Credits,
		Currency:    topupPackage.Currency,
		AmountMinor: topupPackage.AmountMinor,
		SortOrder:   topupPackage.SortOrder,
	}
}
