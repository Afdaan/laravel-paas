package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/laravel-paas/shared/apperr"
	"github.com/laravel-paas/shared/models"
	"github.com/laravel-paas/shared/pkg/metrics"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AddDomain adds a new custom domain for a project
func (s *DomainService) AddDomain(projectID uint, domainName string) (*models.CustomDomain, error) {
	domainName, err := normalizeCustomDomain(domainName)
	if err != nil {
		return nil, err
	}

	token, err := s.redisService.AcquireProjectDomainLock(projectID, 15*time.Second)
	if err != nil || token == "" {
		return nil, apperr.New(423, "LOCKED", "Another domain operation is in progress on this project. Please try again.")
	}
	defer func() {
		_ = s.redisService.ReleaseProjectDomainLock(projectID, token)
	}()

	domain, err := s.createDomainRecord(projectID, domainName)
	if err != nil {
		return nil, err
	}

	var projectName string
	project, err := s.projectRepo.GetByID(projectID)
	if err == nil && project != nil {
		projectName = project.Name
	} else {
		projectName = fmt.Sprintf("%d", projectID)
	}

	_ = s.RecordEvent(domain, models.DomainStatusPending, models.DomainStatusPending, "domain_registered", fmt.Sprintf("Custom domain %s registered to project %s", domainName, projectName), "")

	return domain, nil
}

func (s *DomainService) createDomainRecord(projectID uint, domainName string) (*models.CustomDomain, error) {
	var domain *models.CustomDomain

	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := lockCustomDomainName(tx, domainName); err != nil {
			return err
		}

		projectQuery := tx.Select("id")
		if tx.Dialector.Name() == "postgres" {
			projectQuery = projectQuery.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		if err := projectQuery.First(&models.Project{}, projectID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperr.New(404, "PROJECT_NOT_FOUND", "Project not found")
			}
			return err
		}

		var currentDomainsCount int64
		if err := tx.Model(&models.CustomDomain{}).
			Where("project_id = ? AND status NOT IN (?)", projectID, []string{string(models.DomainStatusPendingCleanup), string(models.DomainStatusDisabled)}).
			Count(&currentDomainsCount).Error; err != nil {
			return err
		}

		maxDomains := 3
		var setting models.Setting
		if err := tx.Where("setting_key = ?", models.SettingMaxDomainsPerProject).First(&setting).Error; err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		} else if value, err := strconv.Atoi(setting.Value); err == nil {
			maxDomains = value
		}

		if currentDomainsCount >= int64(maxDomains) {
			return apperr.New(400, "DOMAIN_LIMIT_REACHED", fmt.Sprintf("You have reached the maximum limit of %d domains for this project", maxDomains))
		}

		var existing models.CustomDomain
		err := tx.Unscoped().Where("domain = ?", domainName).First(&existing).Error
		switch {
		case err == nil && existing.DeletedAt.Valid && existing.Status == models.DomainStatusDisabled && existing.CleanupCheckpoint == "done":
			result := tx.Unscoped().Where(
				"id = ? AND deleted_at IS NOT NULL AND status = ? AND cleanup_checkpoint = ?",
				existing.ID,
				models.DomainStatusDisabled,
				"done",
			).Delete(&models.CustomDomain{})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return apperr.New(409, "DOMAIN_CLEANUP_PENDING", "Domain cleanup is still in progress. Please try again shortly")
			}
		case err == nil && (existing.Status == models.DomainStatusPendingCleanup || existing.Status == models.DomainStatusDisabled || existing.DeletedAt.Valid):
			return apperr.New(409, "DOMAIN_CLEANUP_PENDING", "Domain cleanup is still in progress. Please try again shortly")
		case err == nil:
			return apperr.New(409, "DNS_CONFLICT", "Domain is already registered to another project")
		case !errors.Is(err, gorm.ErrRecordNotFound):
			return err
		}

		domain = &models.CustomDomain{
			ProjectID:    projectID,
			Domain:       domainName,
			IsPrimary:    currentDomainsCount == 0,
			Status:       models.DomainStatusPending,
			HealthStatus: models.DomainHealthUnknown,
		}

		if err := tx.Create(domain).Error; err != nil {
			if isDomainUniqueConstraintError(err) {
				return apperr.New(409, "DNS_CONFLICT", "Domain is already registered to another project")
			}
			return err
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	return domain, nil
}

func lockCustomDomainName(tx *gorm.DB, domainName string) error {
	if tx.Dialector.Name() != "postgres" {
		return nil
	}

	return tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", domainName).Error
}

func isDomainUniqueConstraintError(err error) bool {
	return errors.Is(err, gorm.ErrDuplicatedKey) ||
		strings.Contains(err.Error(), "duplicate key") ||
		strings.Contains(err.Error(), "23505") ||
		strings.Contains(err.Error(), "uni_custom_domains_domain")
}

func normalizeCustomDomain(rawDomain string) (string, error) {
	domainName := strings.ToLower(strings.TrimSpace(rawDomain))
	if len(domainName) == 0 || len(domainName) > 253 {
		return "", invalidCustomDomainError()
	}

	labels := strings.Split(domainName, ".")
	if len(labels) < 2 {
		return "", invalidCustomDomainError()
	}

	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", invalidCustomDomainError()
		}

		for i := 0; i < len(label); i++ {
			char := label[i]
			if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '-' {
				return "", invalidCustomDomainError()
			}
		}
	}

	lastLabel := labels[len(labels)-1]
	allNumeric := true
	for i := 0; i < len(lastLabel); i++ {
		if lastLabel[i] < '0' || lastLabel[i] > '9' {
			allNumeric = false
			break
		}
	}
	if allNumeric {
		return "", invalidCustomDomainError()
	}

	return domainName, nil
}

func invalidCustomDomainError() error {
	return apperr.New(400, "INVALID_DOMAIN", "Enter a complete domain such as app.example.com without a scheme, path, wildcard, or port")
}

// RemoveDomain safely removes a custom domain with distributed locking and Nginx config cleanup.
func (s *DomainService) RemoveDomain(domainID uint, projectID uint) error {
	var domain models.CustomDomain
	if err := s.db.Where("id = ? AND project_id = ?", domainID, projectID).First(&domain).Error; err != nil {
		return apperr.New(404, "NOT_FOUND", "Domain not found")
	}

	token, err := s.redisService.AcquireDomainLock(domain.ID, 30*time.Second)
	if err != nil || token == "" {
		metrics.GetCollector().IncrLockContention()
		return apperr.New(423, "LOCKED", "Domain is currently locked by an active provisioning operation. Please try again in a few moments.")
	}
	defer func() {
		_ = s.redisService.ReleaseDomainLock(domain.ID, token)
	}()

	wasPrimary := domain.IsPrimary
	errTx := s.db.Transaction(func(tx *gorm.DB) error {
		domain.IsPrimary = false
		if err := tx.Model(&domain).Updates(map[string]interface{}{"cleanup_checkpoint": "init", "is_primary": false}).Error; err != nil {
			return err
		}

		if wasPrimary {
			var nextDomain models.CustomDomain
			errNext := tx.Where("project_id = ? AND id != ? AND status NOT IN (?)", projectID, domain.ID, []string{string(models.DomainStatusPendingCleanup), string(models.DomainStatusDisabled)}).Order("created_at ASC").First(&nextDomain).Error
			if errNext == nil {
				nextDomain.IsPrimary = true
				if errSave := tx.Save(&nextDomain).Error; errSave != nil {
					return errSave
				}
			} else if !errors.Is(errNext, gorm.ErrRecordNotFound) {
				return errNext
			}
		}
		return nil
	})
	if errTx != nil {
		return errTx
	}

	if err := s.TransitionState(&domain, models.DomainStatusPendingCleanup, models.ErrNone, "Domain scheduled for deletion"); err != nil {
		return err
	}

	project, err := s.projectRepo.GetByID(projectID)
	if err == nil {
		_, _ = s.projectService.SyncProjectNginxFrom(project, "domain_remove")
	}

	return nil
}

// ListDomains returns all active and provisioning domains for a project
func (s *DomainService) ListDomains(projectID uint) ([]models.CustomDomain, error) {
	var domains []models.CustomDomain
	if err := s.db.Where("project_id = ? AND status NOT IN (?)", projectID, []string{string(models.DomainStatusPendingCleanup), string(models.DomainStatusDisabled)}).Find(&domains).Error; err != nil {
		return nil, err
	}
	return domains, nil
}

// ListUserDomains returns all domains across all projects of a user
func (s *DomainService) ListUserDomains(userID uint) ([]models.CustomDomain, error) {
	var domains []models.CustomDomain
	subQuery := s.db.Model(&models.Project{}).Select("id").Where("user_id = ?", userID)

	err := s.db.Where("project_id IN (?) AND status NOT IN (?)", subQuery, []string{string(models.DomainStatusPendingCleanup), string(models.DomainStatusDisabled)}).
		Order("created_at DESC").
		Preload("Project").
		Find(&domains).Error

	return domains, err
}

// ListAllDomains returns all domains in the system (Admin)
func (s *DomainService) ListAllDomains() ([]models.CustomDomain, error) {
	var domains []models.CustomDomain
	err := s.db.Where("status NOT IN (?)", []string{string(models.DomainStatusPendingCleanup), string(models.DomainStatusDisabled)}).Preload("Project.User").Order("created_at DESC").Find(&domains).Error
	return domains, err
}

// TransferDomain moves a domain from one project to another (same user only)
func (s *DomainService) TransferDomain(userID uint, domainID uint, targetProjectID uint) error {
	// 1. Lock the domain first to serialize lifecycle modifications
	domainToken, err := s.redisService.AcquireDomainLock(domainID, 30*time.Second)
	if err != nil || domainToken == "" {
		return apperr.New(423, "LOCKED", "Domain is currently locked by another active operation. Please try again.")
	}
	defer func() {
		_ = s.redisService.ReleaseDomainLock(domainID, domainToken)
	}()

	var domain models.CustomDomain
	if err := s.db.Preload("Project").First(&domain, domainID).Error; err != nil {
		return apperr.New(404, "NOT_FOUND", "Domain not found")
	}

	if domain.Project.UserID != userID {
		return apperr.New(403, "FORBIDDEN", "You do not own this domain")
	}

	targetProject, err := s.projectRepo.GetByID(targetProjectID)
	if err != nil {
		return apperr.New(404, "TARGET_NOT_FOUND", "Target project not found")
	}
	if targetProject.UserID != userID {
		return apperr.New(403, "FORBIDDEN", "You do not own the target project")
	}

	sourceProjectID := domain.ProjectID
	if sourceProjectID == targetProjectID {
		return apperr.New(400, "SAME_PROJECT", "Domain is already assigned to this project")
	}

	// 2. Lock both source and target projects in order of their IDs to prevent deadlocks
	var lockToken1, lockToken2 string
	var lockID1, lockID2 uint
	if sourceProjectID < targetProjectID {
		lockID1, lockID2 = sourceProjectID, targetProjectID
	} else {
		lockID1, lockID2 = targetProjectID, sourceProjectID
	}

	lockToken1, err = s.redisService.AcquireProjectDomainLock(lockID1, 15*time.Second)
	if err != nil || lockToken1 == "" {
		return apperr.New(423, "LOCKED", "Another domain operation is in progress on one of the projects. Please try again.")
	}
	defer func() {
		_ = s.redisService.ReleaseProjectDomainLock(lockID1, lockToken1)
	}()

	lockToken2, err = s.redisService.AcquireProjectDomainLock(lockID2, 15*time.Second)
	if err != nil || lockToken2 == "" {
		return apperr.New(423, "LOCKED", "Another domain operation is in progress on one of the projects. Please try again.")
	}
	defer func() {
		_ = s.redisService.ReleaseProjectDomainLock(lockID2, lockToken2)
	}()

	// 3. Enforce custom domains limit per project on target project
	var currentDomainsCount int64
	s.db.Model(&models.CustomDomain{}).Where("project_id = ? AND status NOT IN (?)", targetProjectID, []string{string(models.DomainStatusPendingCleanup), string(models.DomainStatusDisabled)}).Count(&currentDomainsCount)

	maxDomains := 3
	var setting models.Setting
	if err := s.db.Where("setting_key = ?", models.SettingMaxDomainsPerProject).First(&setting).Error; err == nil {
		if val, err := strconv.Atoi(setting.Value); err == nil {
			maxDomains = val
		}
	}

	if currentDomainsCount >= int64(maxDomains) {
		return apperr.New(400, "DOMAIN_LIMIT_REACHED", fmt.Sprintf("Target project has reached the maximum limit of %d domains", maxDomains))
	}

	wasPrimaryOnSource := domain.IsPrimary
	isPrimaryOnTarget := currentDomainsCount == 0

	// 4. Update project ID and primary status of custom domain inside a transaction
	errTx := s.db.Transaction(func(tx *gorm.DB) error {
		domain.ProjectID = targetProjectID
		domain.IsPrimary = isPrimaryOnTarget
		if err := tx.Model(&models.CustomDomain{}).Where("id = ?", domain.ID).Updates(map[string]interface{}{
			"project_id": targetProjectID,
			"is_primary": isPrimaryOnTarget,
		}).Error; err != nil {
			return err
		}

		if wasPrimaryOnSource {
			var nextDomain models.CustomDomain
			if errNext := tx.Where("project_id = ? AND id != ? AND status NOT IN (?)", sourceProjectID, domain.ID, []string{string(models.DomainStatusPendingCleanup), string(models.DomainStatusDisabled)}).Order("created_at ASC").First(&nextDomain).Error; errNext == nil {
				nextDomain.IsPrimary = true
				if errSave := tx.Save(&nextDomain).Error; errSave != nil {
					return errSave
				}
			}
		}
		return nil
	})
	if errTx != nil {
		return errTx
	}

	sourceProjectName := fmt.Sprintf("%d", sourceProjectID)
	if domain.Project.Name != "" {
		sourceProjectName = domain.Project.Name
	}
	targetProjectName := fmt.Sprintf("%d", targetProjectID)
	if targetProject != nil && targetProject.Name != "" {
		targetProjectName = targetProject.Name
	}

	event, err := s.RecordEventTx(s.db, &domain, domain.Status, domain.Status, "domain_transferred", fmt.Sprintf("Domain transferred from project %s to project %s", sourceProjectName, targetProjectName), "")
	if err == nil {
		eventBytes, _ := json.Marshal(event)
		_ = s.redisService.PublishDomainEvent(domain.ID, sourceProjectID, string(eventBytes))
		_ = s.redisService.PublishDomainEvent(domain.ID, targetProjectID, string(eventBytes))
	}

	sourceProject, err := s.projectRepo.GetByID(sourceProjectID)
	if err == nil {
		_, _ = s.projectService.SyncProjectNginxFrom(sourceProject, "domain_transfer_source")
	}
	_, _ = s.projectService.SyncProjectNginxFrom(targetProject, "domain_transfer_target")

	return nil
}

// ListEvents returns all lifecycle transition and audit events for a custom domain.
func (s *DomainService) ListEvents(domainID uint) ([]models.DomainEvent, error) {
	var events []models.DomainEvent
	if err := s.db.Where("domain_id = ?", domainID).Order("created_at DESC").Find(&events).Error; err != nil {
		return nil, err
	}
	return events, nil
}
