package project

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/laravel-paas/backend/internal/services/billing"
	"github.com/laravel-paas/shared/apperr"
	"github.com/laravel-paas/shared/infrastructure"
	"github.com/laravel-paas/shared/infrastructure/nginx"
	"github.com/laravel-paas/shared/models"
	"github.com/laravel-paas/shared/pkg/metrics"
	"github.com/laravel-paas/shared/pkg/traefik"
	"github.com/laravel-paas/shared/pkg/utils"
	"gorm.io/gorm"
)

func sanitizeCommand(cmd string) string {
	if cmd == "" {
		return ""
	}
	lines := strings.Split(cmd, "\n")
	var cleanLines []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			// If line already ends with && or ;, don't double it up (basic check)
			if strings.HasSuffix(trimmed, "&&") || strings.HasSuffix(trimmed, ";") {
				cleanLines = append(cleanLines, trimmed)
			} else {
				cleanLines = append(cleanLines, trimmed)
			}
		}
	}
	if len(cleanLines) == 0 {
		return ""
	}
	// Join with && to ensure sequential execution
	return strings.Join(cleanLines, " && ")
}

func validateConfiguredPort(port *int) error {
	if port == nil || models.IsValidConfiguredPort(*port) {
		return nil
	}

	return apperr.New(400, "INVALID_PORT", "Port must be 0 for worker-only projects or between 1 and 65535")
}

// GetProjectByID fetches a project with preloaded associations
func (s *ProjectService) GetProjectByID(id uint) (*models.Project, error) {
	return s.projectRepo.GetByID(id)
}

// GetProjectByUID fetches a project by its secure UID
func (s *ProjectService) GetProjectByUID(uid string) (*models.Project, error) {
	return s.projectRepo.GetByUID(uid)
}

// GetBySubdomain fetches a project by its subdomain with Redis caching
func (s *ProjectService) GetBySubdomain(subdomain string) (*models.Project, error) {
	var project models.Project
	cacheKey := fmt.Sprintf("project:subdomain:%s", subdomain)

	if err := s.redisService.GetCache(cacheKey, &project); err == nil {
		slog.Debug("Subdomain cache hit", "subdomain", subdomain)
		return &project, nil
	}

	p, err := s.projectRepo.GetBySubdomain(subdomain)
	if err != nil {
		return nil, err
	}

	if shouldCacheSubdomainMapping(p) {
		if err := s.redisService.SetCache(cacheKey, p, 1*time.Hour); err != nil {
			slog.Warn("Failed to cache project in Redis", "subdomain", subdomain, "error", err)
		}
	}

	return p, nil
}

func (s *ProjectService) DeleteProject(project *models.Project) error {
	slog.Info("Enqueueing project deletion job",
		"id", project.ID,
		"name", project.Name,
		"subdomain", project.Subdomain)

	return s.projectRepo.DB().Transaction(func(tx *gorm.DB) error {
		var locked models.Project
		if err := tx.Where("id = ?", project.ID).First(&locked).Error; err != nil {
			return err
		}
		if locked.Status != models.StatusDeleting {
			if err := tx.Model(&locked).Update("status", models.StatusDeleting).Error; err != nil {
				return fmt.Errorf("mark project deleting: %w", err)
			}
		}
		// Keep the billable resource as immutable invoice history, but terminate
		// its lifecycle before asynchronous cleanup. This prevents a deleted
		// project from remaining in payment-due or suspension responses.
		if err := tx.Model(&models.BillableResource{}).
			Where("type = ? AND resource_id = ?", models.BillableTypeProject, locked.ID).
			Update("billing_status", models.BillableResourceStatusDeleted).Error; err != nil {
			return fmt.Errorf("terminate project billing: %w", err)
		}
		if locked.Status == models.StatusFailed {
			invoiceService := billing.NewInvoiceService(tx, billing.NewWalletService(tx))
			if err := invoiceService.RefundInitialResourceTx(tx, locked.UserID, models.BillableTypeProject, locked.ID, "Failed project deleted"); err != nil {
				return fmt.Errorf("refund initial project credits: %w", err)
			}
		}
		task := models.ProjectDeletionTask{ProjectID: locked.ID, UserID: locked.UserID}
		if err := tx.Where("project_id = ?", locked.ID).FirstOrCreate(&task).Error; err != nil {
			return fmt.Errorf("create project deletion dispatch task: %w", err)
		}
		project.Status = models.StatusDeleting
		return nil
	})
}

// SyncProjectNginx triggers a sync to the remote Nginx proxy and stores the resulting config hash.
func (s *ProjectService) SyncProjectNginx(project *models.Project) (string, error) {
	return s.SyncProjectNginxFrom(project, "unspecified")
}

// SyncProjectNginxFrom renders edge config from a fresh database snapshot, never caller-held partial state.
func (s *ProjectService) SyncProjectNginxFrom(project *models.Project, triggerSource string) (string, error) {
	start := time.Now()
	defer func() { metrics.GetCollector().ObserveNginxReloadDuration(time.Since(start)) }()

	if project == nil || project.ID == 0 {
		return "", fmt.Errorf("cannot sync nginx for empty project")
	}

	freshProject, err := s.projectRepo.GetByIDForNginx(project.ID)
	if err != nil {
		metrics.GetCollector().IncrNginxReloadFailedTotal()
		return "", fmt.Errorf("failed to load authoritative nginx project state: %w", err)
	}

	loadedDomains := make([]string, 0, len(freshProject.CustomDomains))
	verifiedDomains := make([]string, 0, len(freshProject.CustomDomains))
	for _, cd := range freshProject.CustomDomains {
		loadedDomains = append(loadedDomains, fmt.Sprintf("%s:%s", cd.Domain, cd.Status))
		if cd.Domain != "" && models.IsNginxRoutableCustomDomainStatus(cd.Status) {
			verifiedDomains = append(verifiedDomains, cd.Domain)
		}
	}

	slog.Info("Loaded authoritative Nginx reconciliation state",
		"triggerSource", triggerSource,
		"projectID", freshProject.ID,
		"subdomain", freshProject.Subdomain,
		"activeContainerID", freshProject.ContainerID,
		"rolloutContainerID", freshProject.RolloutContainerID,
		"port", freshProject.Port,
		"loadedCustomDomains", loadedDomains,
		"verifiedCustomDomains", verifiedDomains)

	projectDomain := s.cfg.ProjectDomain
	serverNames := append([]string{freshProject.GetFullDomain(projectDomain)}, verifiedDomains...)
	if len(freshProject.CustomDomains) > 0 && len(verifiedDomains) == 0 {
		metrics.GetCollector().IncrNginxReloadFailedTotal()
		return "", fmt.Errorf("refusing to render nginx config without verified custom domains for project %s", freshProject.Subdomain)
	}

	slog.Info("Rendering Nginx server names",
		"triggerSource", triggerSource,
		"projectID", freshProject.ID,
		"subdomain", freshProject.Subdomain,
		"serverNames", serverNames)

	// Do not debounce here: fresh DB state must always be allowed to repair stale edge config.
	hash, err := s.nginxService.SyncProject(freshProject, projectDomain)
	if err != nil {
		metrics.GetCollector().IncrNginxReloadFailedTotal()
		return "", err
	}
	metrics.GetCollector().IncrNginxReloadTotal()

	if hash != "" && hash == freshProject.ConfigHash {
		metrics.GetCollector().IncrNginxReloadSkippedTotal()
	} else if hash != "" && hash != freshProject.ConfigHash {
		oldHash := freshProject.ConfigHash
		if err := s.projectRepo.UpdateConfigHash(freshProject.ID, hash, oldHash); err != nil {
			slog.Warn("Concurrent config hash update detected", "subdomain", freshProject.Subdomain, "triggerSource", triggerSource, "error", err)
			if latest, err := s.projectRepo.GetByID(freshProject.ID); err == nil {
				project.ConfigHash = latest.ConfigHash
			}
			return hash, nil
		}
		slog.Info("Project Nginx config hash updated", "subdomain", freshProject.Subdomain, "triggerSource", triggerSource, "old", oldHash, "new", hash)
		project.ConfigHash = hash
	}
	return hash, nil
}

// ListProjects returns paginated projects with filtering
func (s *ProjectService) GetSSLStatus(project *models.Project, domain string) (*nginx.SSLStatusResponse, error) {
	if project == nil || project.Subdomain == "" {
		return nil, fmt.Errorf("cannot query ssl status for empty project")
	}

	projectDomain := s.cfg.ProjectDomain
	if projectDomain == "" {
		projectDomain = s.cfg.BaseDomain
	}
	return s.nginxService.GetSSLStatus(project.GetFullDomain(projectDomain), domain)
}

func (s *ProjectService) ListProjects(page, limit int, userID uint, status string, search string) ([]models.Project, int64, error) {
	projects, total, err := s.projectRepo.List(page, limit, userID, status, search)
	if err != nil {
		return nil, 0, err
	}
	s.PopulateURLs(projects)
	return projects, total, nil
}

// ListByUserID returns all projects for a specific user without pagination
func (s *ProjectService) ListByUserID(userID uint) ([]models.Project, error) {
	return s.projectRepo.ListByUserID(userID)
}

// CreateProject handles the initial creation of a project record
func (s *ProjectService) CreateProject(userID uint, name, githubURL, branch, databaseOption, databaseName, databaseUsername, databasePassword, baseDirectory, buildCommand, startCommand string, port *int, queueEnabled bool, databaseEngine string, githubInstallationID *int64, githubRepoOwner, githubRepoName string) (*models.Project, error) {
	return s.CreateProjectTx(nil, userID, name, githubURL, branch, databaseOption, databaseName, databaseUsername, databasePassword, baseDirectory, buildCommand, startCommand, port, queueEnabled, databaseEngine, githubInstallationID, githubRepoOwner, githubRepoName)
}

// CreateProjectTx handles the initial creation of a project record within a transaction context
func (s *ProjectService) CreateProjectTx(tx *gorm.DB, userID uint, name, githubURL, branch, databaseOption, databaseName, databaseUsername, databasePassword, baseDirectory, buildCommand, startCommand string, port *int, queueEnabled bool, databaseEngine string, githubInstallationID *int64, githubRepoOwner, githubRepoName string) (*models.Project, error) {
	if err := validateConfiguredPort(port); err != nil {
		return nil, err
	}
	if err := validateBaseDirectory(baseDirectory); err != nil {
		return nil, apperr.New(400, "INVALID_BASE_DIRECTORY", err.Error())
	}

	// 5. Generate unique subdomain using the refactored string utility
	// GenerateSubdomain already appends a random 6-character suffix
	subdomain := utils.GenerateSubdomain(name)

	// Extract the random suffix to ensure database name is also unique
	// Subdomain format: "name-suffix"
	parts := strings.Split(subdomain, "-")
	suffix := parts[len(parts)-1]

	var dbName *string
	var dbPassword string
	var dbUsername string

	if databaseOption == "new" {
		// Validate database engine
		engine, err := utils.ValidateDatabaseEngine(databaseEngine)
		if err != nil {
			return nil, apperr.New(400, "INVALID_DATABASE_ENGINE", err.Error())
		}
		databaseEngine = engine

		// Determine target database name
		tempDbName := databaseName
		if tempDbName == "" {
			tempDbName = strings.ReplaceAll(subdomain, "-", "_")
		} else {
			// Validate manual database name before formatting/suffixing
			if err := utils.ValidateDatabaseName(tempDbName); err != nil {
				return nil, apperr.New(400, "INVALID_DATABASE_NAME", err.Error())
			}
			tempDbName = fmt.Sprintf("%s_%s",
				strings.Trim(strings.ReplaceAll(strings.ToLower(tempDbName), "-", "_"), "_"),
				suffix)
		}
		// Also validate the final generated/suffixed database name
		if err := utils.ValidateDatabaseName(tempDbName); err != nil {
			return nil, apperr.New(400, "INVALID_DATABASE_NAME", err.Error())
		}
		dbName = &tempDbName

		// Determine username
		trimmedUsername := strings.TrimSpace(databaseUsername)
		if trimmedUsername != "" {
			if err := utils.ValidateDatabaseUsername(trimmedUsername); err != nil {
				return nil, apperr.New(400, "INVALID_DATABASE_USERNAME", err.Error())
			}
			dbUsername = trimmedUsername
		} else {
			// Generate deterministic username: dbuser_<short-base>_<suffix>
			cleanBase := strings.Trim(strings.ReplaceAll(strings.ToLower(name), "-", "_"), "_")
			var sb strings.Builder
			for _, char := range cleanBase {
				if (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || char == '_' {
					sb.WriteRune(char)
				}
			}
			sanitizedBase := sb.String()
			if len(sanitizedBase) > 18 {
				sanitizedBase = sanitizedBase[:18]
			}
			sanitizedBase = strings.TrimSuffix(sanitizedBase, "_")

			dbUsername = fmt.Sprintf("dbuser_%s_%s", sanitizedBase, suffix)
			// Fallback if generated username is somehow invalid (e.g. reserved SQL word)
			if err := utils.ValidateDatabaseUsername(dbUsername); err != nil {
				dbUsername = fmt.Sprintf("dbuser_%s_%s", utils.GenerateRandom(11), suffix)
			}
		}

		// Determine password
		if databasePassword != "" {
			if err := utils.ValidateDatabasePassword(databasePassword); err != nil {
				return nil, apperr.New(400, "INVALID_DATABASE_PASSWORD", err.Error())
			}
			dbPassword = databasePassword
		} else {
			dbPassword = utils.GeneratePassword(16)
			// Generated password should satisfy backend rules
			if err := utils.ValidateDatabasePassword(dbPassword); err != nil {
				return nil, apperr.New(500, "DATABASE_PASSWORD_GENERATION_FAILED", err.Error())
			}
		}

		// Check global uniqueness for Database Name and Username across all non-deleted database instances
		dbConn := tx
		if dbConn == nil {
			dbConn = s.projectRepo.DB()
		}

		var duplicateCount int64
		if err := dbConn.Model(&models.DatabaseInstance{}).Where("name = ? AND status != ?", *dbName, models.DBStatusDeleted).Count(&duplicateCount).Error; err != nil {
			return nil, err
		}
		if duplicateCount > 0 {
			uniqueName := fmt.Sprintf("%s_%s", *dbName, utils.GenerateRandom(4))
			if len(uniqueName) > 63 {
				uniqueName = uniqueName[:63]
			}
			dbName = &uniqueName
			duplicateCount = 0
			if err := dbConn.Model(&models.DatabaseInstance{}).Where("name = ? AND status != ?", *dbName, models.DBStatusDeleted).Count(&duplicateCount).Error; err != nil {
				return nil, err
			}
		}
		if duplicateCount > 0 {
			return nil, apperr.New(409, "DATABASE_NAME_CONFLICT", fmt.Sprintf("A database with name '%s' already exists in the system", *dbName))
		}

		var duplicateUserCount int64
		if err := dbConn.Model(&models.DatabaseInstance{}).Where("username = ? AND status != ?", dbUsername, models.DBStatusDeleted).Count(&duplicateUserCount).Error; err != nil {
			return nil, err
		}
		if duplicateUserCount > 0 {
			baseUser := dbUsername
			if len(baseUser) > 20 {
				baseUser = baseUser[:20]
			}
			baseUser = strings.TrimSuffix(baseUser, "_")
			dbUsername = fmt.Sprintf("%s_%s", baseUser, utils.GenerateRandom(4))
			duplicateUserCount = 0
			if err := dbConn.Model(&models.DatabaseInstance{}).Where("username = ? AND status != ?", dbUsername, models.DBStatusDeleted).Count(&duplicateUserCount).Error; err != nil {
				return nil, err
			}
		}
		if duplicateUserCount > 0 {
			return nil, apperr.New(409, "DATABASE_USER_CONFLICT", fmt.Sprintf("A database user with username '%s' already exists in the system", dbUsername))
		}
	}

	project := &models.Project{
		UserID:               userID,
		Name:                 name,
		GithubURL:            githubURL,
		Branch:               branch,
		Subdomain:            subdomain,
		DatabaseName:         dbName,
		DatabasePassword:     dbPassword,
		DatabaseOption:       databaseOption,
		BaseDirectory:        baseDirectory,
		BuildCommand:         sanitizeCommand(buildCommand),
		StartCommand:         strings.TrimSpace(startCommand),
		Port:                 port,
		QueueEnabled:         queueEnabled,
		Status:               models.StatusPending,
		DeploymentStatus:     models.DepStatusQueued,
		UID:                  utils.GenerateRandomUID(),
		GithubInstallationID: githubInstallationID,
		GithubRepoOwner:      githubRepoOwner,
		GithubRepoName:       githubRepoName,
	}

	if databaseOption == "new" {
		host := infrastructure.MySQLContainerName()
		port := infrastructure.MySQLPort()
		if databaseEngine == "postgresql" {
			host = infrastructure.PostgreSQLContainerName()
			port = infrastructure.PostgreSQLPort()
		}

		instance := &models.DatabaseInstance{
			UserID:   userID,
			Engine:   databaseEngine,
			Status:   models.DBStatusActive,
			Name:     *dbName,
			Username: dbUsername,
			Password: dbPassword,
			Host:     host,
			Port:     port,
		}
		project.DatabaseInstance = instance
	}

	if err := s.projectRepo.CreateTx(tx, project); err != nil {
		return nil, err
	}

	return project, nil
}

func (s *ProjectService) UpdateProject(id uint, userID uint, role models.Role, name, branch string, phpVersion, nodeVersion *string, baseDirectory string, queueEnabled *bool, workerCommand *string, buildCommand, startCommand string, languageVersion *string, port *int, githubURL string, githubInstallationID *int64, githubRepoOwner, githubRepoName *string) (*models.Project, error) {
	if err := validateConfiguredPort(port); err != nil {
		return nil, err
	}

	project, err := s.projectRepo.GetByID(id)
	if err != nil {
		return nil, err
	}

	// Permission check (Only owner or admin can update)
	if project.UserID != userID && role != models.RoleSuperAdmin && role != models.RoleAdmin {
		return nil, apperr.New(403, "FORBIDDEN", "You do not have permission to update this project")
	}

	// Automate Laravel .env QUEUE_CONNECTION update if queue status changes
	if queueEnabled != nil && project.Framework == "Laravel" && project.QueueEnabled != *queueEnabled {
		if content, err := s.storageService.GetEnvFile(project.UserID, project.Subdomain); err == nil {
			updatedContent := updateEnvQueueConnection(content, *queueEnabled)
			if updatedContent != content {
				if err := s.storageService.SaveEnvFile(project.UserID, project.Subdomain, updatedContent); err != nil {
					slog.Warn("Failed to automatically update QUEUE_CONNECTION in .env file on settings update", "subdomain", project.Subdomain, "error", err)
				} else {
					slog.Info("Automatically updated QUEUE_CONNECTION in .env file", "subdomain", project.Subdomain, "queue_enabled", *queueEnabled)
				}
			}
		}
	}

	if name != "" {
		project.Name = name
	}
	project.Branch = branch

	// Flag as manual version if versions are explicitly set in settings payload and differ from current values
	if (phpVersion != nil && *phpVersion != "" && *phpVersion != project.PHPVersion) ||
		(nodeVersion != nil && *nodeVersion != "" && *nodeVersion != project.NodeVersion) ||
		(languageVersion != nil && *languageVersion != "" && *languageVersion != project.LanguageVersion) {
		project.IsManualVersion = true
	}

	if phpVersion != nil {
		project.PHPVersion = *phpVersion
	}
	project.BaseDirectory = baseDirectory
	project.Port = port

	if queueEnabled != nil {
		project.QueueEnabled = *queueEnabled
	}
	if workerCommand != nil {
		project.WorkerCommand = *workerCommand
	}
	project.BuildCommand = sanitizeCommand(buildCommand)
	project.StartCommand = strings.TrimSpace(startCommand)

	if nodeVersion != nil {
		project.NodeVersion = *nodeVersion
	}
	if languageVersion != nil {
		project.LanguageVersion = *languageVersion
	}

	// Update Git connection fields if provided (or allow resetting/changing)
	project.GithubURL = githubURL
	project.GithubInstallationID = githubInstallationID
	if githubRepoOwner != nil {
		project.GithubRepoOwner = *githubRepoOwner
	}
	if githubRepoName != nil {
		project.GithubRepoName = *githubRepoName
	}

	if err := s.projectRepo.Update(project); err != nil {
		return nil, err
	}

	// Invalidate Metadata Cache
	if err := s.InvalidateSubdomainCache(project.Subdomain); err != nil {
		slog.Warn("Failed to invalidate subdomain cache after update", "subdomain", project.Subdomain, "error", err)
	}
	if err := s.redisService.DeleteCache(traefik.DynamicConfigCacheKey); err != nil {
		slog.Warn("Failed to invalidate custom-domain routing cache after project update", "project_id", project.ID, "error", err)
	}

	return project, nil
}

// UpdateProjectStatus updates the status of a project and clears cache
func (s *ProjectService) UpdateProjectStatus(id uint, status models.ProjectStatus) error {
	project, err := s.projectRepo.GetByID(id)
	if err == nil {
		if err := s.InvalidateSubdomainCache(project.Subdomain); err != nil {
			slog.Warn("Failed to invalidate subdomain cache after status update", "subdomain", project.Subdomain, "error", err)
		}
	}
	return s.projectRepo.UpdateStatus(id, status)
}

// TransitionDeploymentState delegates status updates to the centralized atomic transition manager
func (s *ProjectService) TransitionDeploymentState(ctx context.Context, projectID uint, jobID string, nextState models.DeploymentStatus, progress int, eventType, payload string) (*models.Project, error) {
	if s.transitionManager == nil {
		return nil, fmt.Errorf("transition manager not initialized")
	}
	project, err := s.transitionManager.TransitionState(ctx, projectID, jobID, nextState, progress, eventType, payload)
	if err == nil && project != nil {
		if cacheErr := s.InvalidateSubdomainCache(project.Subdomain); cacheErr != nil {
			slog.Warn("Failed to invalidate subdomain cache after atomic deployment state transition", "subdomain", project.Subdomain, "error", cacheErr)
		}
	}
	return project, err
}

// UpdateDeploymentStatus updates the deployment execution status of a project and clears cache
func (s *ProjectService) UpdateDeploymentStatus(id uint, status models.DeploymentStatus, message string, progress int, jobID string) error {
	_, err := s.TransitionDeploymentState(context.Background(), id, jobID, status, progress, "system_update", message)
	return err
}

// FailQueuedDeploymentIfUnchanged conditionally transitions a queued deployment row to failed
// only if it is still in queued state and still owned by jobID.
func (s *ProjectService) FailQueuedDeploymentIfUnchanged(ctx context.Context, projectID uint, jobID string, message string, markProjectFailed bool, restoreStatus ...models.ProjectStatus) (bool, error) {
	if s.transitionManager == nil {
		return false, fmt.Errorf("transition manager not initialized")
	}
	applied, err := s.transitionManager.FailQueuedDeploymentIfUnchanged(ctx, projectID, jobID, message, markProjectFailed, restoreStatus...)
	if err == nil && applied {
		project, _ := s.projectRepo.GetByID(projectID)
		if project != nil {
			_ = s.InvalidateSubdomainCache(project.Subdomain)
		}
	}
	return applied, err
}

// RequeueDeployment atomically transitions deployment status and project status to queued
// with the new job ID in a single database transaction.
func (s *ProjectService) RequeueDeployment(ctx context.Context, projectID uint, jobID string, message string, initialStatus ...models.ProjectStatus) error {
	if s.transitionManager == nil {
		return fmt.Errorf("transition manager not initialized")
	}
	project, err := s.transitionManager.RequeueDeployment(ctx, projectID, jobID, message, initialStatus...)
	if err == nil && project != nil && !hasServingRuntime(project) {
		_ = s.InvalidateSubdomainCache(project.Subdomain)
	}
	return err
}

func (s *ProjectService) RequeueDeploymentIfMatch(ctx context.Context, expected *models.Project, jobID string, message string, initialStatus ...models.ProjectStatus) error {
	if s.transitionManager == nil {
		return fmt.Errorf("transition manager not initialized")
	}
	project, err := s.transitionManager.RequeueDeploymentIfMatch(ctx, expected, jobID, message, initialStatus...)
	if err == nil && project != nil && !hasServingRuntime(project) {
		_ = s.InvalidateSubdomainCache(project.Subdomain)
	}
	return err
}

// PromoteRolloutContainer promotes the in-flight container to active and clears cache
func (s *ProjectService) PromoteRolloutContainer(id uint, newContainerID string) error {
	project, err := s.projectRepo.GetByID(id)
	if err == nil {
		if err := s.InvalidateSubdomainCache(project.Subdomain); err != nil {
			slog.Warn("Failed to invalidate subdomain cache after promotion", "subdomain", project.Subdomain, "error", err)
		}
	}
	return s.projectRepo.PromoteRolloutContainer(id, newContainerID)
}

// GetProjectsByStatus returns projects matching a specific status
func (s *ProjectService) GetProjectsByStatus(status models.ProjectStatus) ([]models.Project, error) {
	projects, err := s.projectRepo.ListByStatus(status)
	if err != nil {
		return nil, err
	}
	s.PopulateURLs(projects)
	return projects, nil
}

// GetProjectsByStatuses returns projects matching any of the specific statuses
func (s *ProjectService) GetProjectsByStatuses(statuses []models.ProjectStatus) ([]models.Project, error) {
	projects, err := s.projectRepo.ListByStatuses(statuses)
	if err != nil {
		return nil, err
	}
	s.PopulateURLs(projects)
	return projects, nil
}

// GetTotalCount returns total number of projects
func (s *ProjectService) GetTotalCount() (int64, error) {
	return s.projectRepo.CountTotal()
}

// GetRunningCount returns number of running projects
func (s *ProjectService) GetRunningCount() (int64, error) {
	return s.projectRepo.CountRunning()
}

// GetRunningProjectsWithContainers returns projects that have containers
func (s *ProjectService) GetRunningProjectsWithContainers() ([]models.Project, error) {
	return s.projectRepo.GetRunningWithContainers()
}

// GetDeploymentEvents returns the timeline of deployment events for a project
func (s *ProjectService) GetDeploymentEvents(projectID uint) ([]models.DeploymentEvent, error) {
	return s.projectRepo.ListDeploymentEventsByProjectID(projectID)
}

// GetAllDeploymentEvents returns the complete unfiltered timeline of deployment events for a project
func (s *ProjectService) GetAllDeploymentEvents(projectID uint) ([]models.DeploymentEvent, error) {
	return s.projectRepo.ListAllDeploymentEventsByProjectID(projectID)
}

func updateEnvQueueConnection(content string, queueEnabled bool) string {
	lines := strings.Split(content, "\n")
	found := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)

		cleanLine := trimmed
		if strings.HasPrefix(trimmed, "#") {
			cleanLine = strings.TrimSpace(strings.TrimPrefix(trimmed, "#"))
		}

		if strings.HasPrefix(cleanLine, "QUEUE_CONNECTION=") {
			parts := strings.SplitN(cleanLine, "=", 2)
			currentVal := strings.Trim(strings.TrimSpace(parts[1]), `"'`)

			newVal := currentVal
			if queueEnabled {
				if currentVal == "sync" || currentVal == "" {
					newVal = "database"
				}
			} else {
				if currentVal != "sync" {
					newVal = "sync"
				}
			}

			lines[i] = "QUEUE_CONNECTION=" + newVal
			found = true
			break
		}
	}

	if !found && queueEnabled {
		if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) != "" {
			lines = append(lines, "")
		}
		lines = append(lines, "QUEUE_CONNECTION=database")
	}

	return strings.Join(lines, "\n")
}
