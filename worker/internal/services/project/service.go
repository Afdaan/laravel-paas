package project

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/laravel-paas/shared/config"
	"github.com/laravel-paas/shared/infrastructure"
	"github.com/laravel-paas/shared/infrastructure/nginx"
	"github.com/laravel-paas/shared/models"
	"github.com/laravel-paas/shared/pkg/metrics"
	"github.com/laravel-paas/shared/pkg/traefik"
	"github.com/laravel-paas/shared/repositories"
	"github.com/laravel-paas/shared/services/deployment"
	"github.com/laravel-paas/shared/services/setting"
	"github.com/laravel-paas/worker/internal/infrastructure/docker"
)

type ProjectService struct {
	cfg               *config.Config
	projectRepo       repositories.ProjectRepository
	settingService    *setting.SettingService
	dockerService     *docker.DockerService
	storageService    *infrastructure.StorageService
	mysqlService      *infrastructure.MySQLService
	nginxService      *nginx.NginxWebhookService
	redisService      *infrastructure.RedisService
	transitionManager deployment.TransitionManager
}

var ErrRolloutPersistence = errors.New("rollout persistence failed")

func NewProjectService(
	cfg *config.Config,
	projectRepo repositories.ProjectRepository,
	settingService *setting.SettingService,
	dockerService *docker.DockerService,
	storageService *infrastructure.StorageService,
	mysqlService *infrastructure.MySQLService,
	redisService *infrastructure.RedisService,
	transitionManager deployment.TransitionManager,
) *ProjectService {
	return &ProjectService{
		cfg:               cfg,
		projectRepo:       projectRepo,
		settingService:    settingService,
		dockerService:     dockerService,
		storageService:    storageService,
		mysqlService:      mysqlService,
		nginxService:      nginx.NewNginxWebhookService(cfg),
		redisService:      redisService,
		transitionManager: transitionManager,
	}
}

func (s *ProjectService) GetSetting(key, defaultValue string) string {
	return s.settingService.Get(key, defaultValue)
}

func (s *ProjectService) GetConfig() *config.Config {
	return s.cfg
}

func (s *ProjectService) CacheSubdomainMapping(project *models.Project) error {
	if project.Subdomain == "" || project.ContainerID == nil {
		return nil
	}
	key := fmt.Sprintf("proxy:subdomain:%s", project.Subdomain)
	return s.redisService.SetCache(key, project, 1*time.Hour)
}

func (s *ProjectService) InvalidateSubdomainCache(subdomain string) error {
	key := fmt.Sprintf("proxy:subdomain:%s", subdomain)
	return s.redisService.DeleteCache(key)
}

func invalidateRoutingCaches(deleteCache func(string) error, subdomain string) error {
	return errors.Join(
		deleteCache(fmt.Sprintf("proxy:subdomain:%s", subdomain)),
		deleteCache(fmt.Sprintf("project:subdomain:%s", subdomain)),
		deleteCache(traefik.DynamicConfigCacheKey),
	)
}

func (s *ProjectService) InvalidateRoutingCaches(subdomain string) error {
	return invalidateRoutingCaches(s.redisService.DeleteCache, subdomain)
}

func (s *ProjectService) PromoteRolloutContainer(id uint, newContainerID string) error {
	return s.projectRepo.PromoteRolloutContainer(id, newContainerID)
}

func (s *ProjectService) PromoteRolloutContainerWithWorker(id uint, newContainerID string, workerContainerID *string) error {
	return s.projectRepo.PromoteRolloutContainerWithWorker(id, newContainerID, workerContainerID)
}

func (s *ProjectService) PromoteRolloutForJob(project *models.Project, jobID, newContainerID string, runtimeUpdates map[string]interface{}) error {
	updates := make(map[string]interface{}, len(runtimeUpdates)+6)
	for key, value := range runtimeUpdates {
		updates[key] = value
	}
	updates["container_id"] = newContainerID
	updates["worker_container_id"] = project.WorkerContainerID
	updates["rollout_container_id"] = nil
	updates["rollout_worker_container_id"] = nil
	updates["status"] = models.StatusRunning
	updates["port"] = project.Port
	updates["last_commit_hash"] = project.LastCommitHash
	return s.projectRepo.UpdateMetadataForJob(project.ID, jobID, updates, newContainerID)
}

func (s *ProjectService) DeleteProject(project *models.Project) error {
	slog.Info("Executing thorough project deletion",
		"id", project.ID,
		"name", project.Name,
		"subdomain", project.Subdomain)

	var cleanupErr error
	projectDomain := s.cfg.ProjectDomain
	if err := s.nginxService.DeleteProject(project, projectDomain); err != nil {
		cleanupErr = errors.Join(cleanupErr, fmt.Errorf("delete nginx project: %w", err))
	}

	// Clean up Traefik dynamic routing file
	if err := traefik.DeleteProjectDynamicFile(s.cfg, project.UserID, project.ID, project.Subdomain); err != nil {
		cleanupErr = errors.Join(cleanupErr, fmt.Errorf("delete traefik project config: %w", err))
	}

	if err := s.InvalidateSubdomainCache(project.Subdomain); err != nil {
		cleanupErr = errors.Join(cleanupErr, fmt.Errorf("invalidate project cache: %w", err))
	}

	if project.ContainerID != nil {
		slog.Debug("Removing containers", "mainID", *project.ContainerID, "workerID", project.WorkerContainerID)
		if err := s.dockerService.RemoveContainer(*project.ContainerID, project.WorkerContainerID); err != nil {
			cleanupErr = errors.Join(cleanupErr, fmt.Errorf("remove project container: %w", err))
		}
	}
	if project.RolloutContainerID != nil && *project.RolloutContainerID != "" && (project.ContainerID == nil || *project.RolloutContainerID != *project.ContainerID) {
		if err := s.dockerService.RemoveContainer(*project.RolloutContainerID, project.RolloutWorkerContainerID); err != nil {
			cleanupErr = errors.Join(cleanupErr, fmt.Errorf("remove rollout container: %w", err))
		}
	}
	if err := s.dockerService.RemoveImage(project.Subdomain); err != nil {
		cleanupErr = errors.Join(cleanupErr, fmt.Errorf("remove project image: %w", err))
	}

	// Managed databases are detached by the repository rather than deleted/dropped.

	// CleanupFilesystem (Source Code & Persistent Data)
	if err := s.dockerService.CleanupProject(project.UserID, project.Subdomain); err != nil {
		cleanupErr = errors.Join(cleanupErr, fmt.Errorf("cleanup project filesystem: %w", err))
	}
	if err := s.storageService.CleanupPersistentData(project); err != nil {
		cleanupErr = errors.Join(cleanupErr, fmt.Errorf("cleanup persistent project data: %w", err))
	}
	if err := os.RemoveAll(project.GetDeploymentLogsPath(s.cfg.ProjectsPath)); err != nil {
		cleanupErr = errors.Join(cleanupErr, fmt.Errorf("cleanup deployment logs: %w", err))
	}
	if cleanupErr != nil {
		return cleanupErr
	}

	// Hard Delete from Database. The billing row stays immutable enough for
	// invoice history; DeleteProject marks it suspended before dispatch.
	if err := s.projectRepo.Delete(project.ID); err != nil {
		slog.Error("CRITICAL: Failed to delete project record", "id", project.ID, "error", err)
		return err
	}

	// Cleanup dangling images after deletion
	go func() {
		if err := s.dockerService.PruneImages(); err != nil {
			slog.Error("Failed to prune images after project deletion", "error", err)
		}
	}()

	slog.Info("Project thoroughly purged from system", "name", project.Name)
	return nil
}

func (s *ProjectService) SyncProjectNginx(project *models.Project) (string, error) {
	return s.SyncProjectNginxFrom(project, "unspecified")
}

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

func (s *ProjectService) RecreateProjectZeroDowntime(ctx context.Context, project *models.Project, logFunc func(string), jobID string, requireCommitTag bool) error {
	if logFunc == nil {
		logFunc = func(string) {}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	updateRollout := func(updates map[string]interface{}) error {
		if jobID != "" {
			return s.projectRepo.UpdateMetadataForJob(project.ID, jobID, updates)
		}
		return s.projectRepo.UpdateMetadata(project.ID, updates)
	}
	projectDomain := s.cfg.ProjectDomain

	if project.ContainerID == nil || *project.ContainerID == "" {
		if jobID != "" {
			return errors.New("no running container to replace")
		}
		return nil
	}

	logFunc(">> Initiating application transition...")
	slog.Info("Executing zero-downtime container recreation with health guard",
		"subdomain", project.Subdomain,
		"projectId", project.ID)

	oldWebID := *project.ContainerID
	var oldWorkerID *string
	if project.WorkerContainerID != nil {
		workerID := *project.WorkerContainerID
		oldWorkerID = &workerID
	}
	// StartExistingImage only assigns this field after creating a new worker.
	// Clearing it keeps failed-rollout cleanup from targeting the active worker.
	project.WorkerContainerID = nil

	logFunc(">> Starting new application instance...")
	newID, err := s.dockerService.StartExistingImage(project, projectDomain, requireCommitTag)
	if err != nil {
		logFunc("✗ Failed to start new application instance: " + err.Error())
		slog.Error("Failed to start new container during recreation", "subdomain", project.Subdomain, "error", err)
		return err
	}
	logFunc("✓ New application instance started.")
	if err := ctx.Err(); err != nil {
		_ = s.dockerService.RemoveContainer(newID, project.WorkerContainerID)
		return err
	}

	project.RolloutContainerID = &newID
	project.RolloutWorkerContainerID = project.WorkerContainerID
	if err := updateRollout(map[string]interface{}{
		"rollout_container_id":        newID,
		"rollout_worker_container_id": project.WorkerContainerID,
	}); err != nil {
		_ = s.dockerService.RemoveContainer(newID, project.WorkerContainerID)
		return fmt.Errorf("%w: checkpoint recreation rollout: %w", ErrRolloutPersistence, err)
	}

	logFunc("")
	logFunc(">> Running application health checks...")
	// Run Advanced 2-step Healthcheck with timeout context
	hcCtx, hcCancel := context.WithTimeout(ctx, 2*time.Minute)
	defer hcCancel()

	if err := s.dockerService.AdvancedHealthcheck(hcCtx, project, newID, project.ResolveRuntimeExposure(0)); err != nil {
		logFunc("✗ Health checks failed. Rolling back configuration changes...")
		slog.Error("New container failed advanced healthcheck, rolling back", "subdomain", project.Subdomain, "newID", newID, "error", err)

		logFunc("")
		logFunc(">> Rolling back release...")
		if err := s.dockerService.RemoveContainer(newID, project.WorkerContainerID); err != nil {
			slog.Warn("Failed to cleanup unhealthy new container", "id", newID, "error", err)
		} else if err := updateRollout(map[string]interface{}{
			"rollout_container_id":        nil,
			"rollout_worker_container_id": nil,
		}); err != nil {
			slog.Warn("Failed to clear rollout checkpoint after healthcheck cleanup", "id", project.ID, "error", err)
		}

		return fmt.Errorf("recreation failed: %w", err)
	}
	logFunc("✓ Health checks passed successfully.")
	if err := ctx.Err(); err != nil {
		if cleanupErr := s.dockerService.RemoveContainer(newID, project.WorkerContainerID); cleanupErr == nil {
			_ = updateRollout(map[string]interface{}{"rollout_container_id": nil, "rollout_worker_container_id": nil})
		}
		return err
	}

	logFunc("")
	logFunc(">> Swapping application routing...")
	var promoteErr error
	if jobID != "" {
		promoteErr = s.PromoteRolloutForJob(project, jobID, newID, nil)
	} else {
		promoteErr = s.PromoteRolloutContainerWithWorker(project.ID, newID, project.WorkerContainerID)
	}
	if err := promoteErr; err != nil {
		logFunc("✗ Failed to route traffic to the new instance: " + err.Error())
		slog.Error("Failed to promote rollout container during recreation", "id", project.ID, "error", err)
		if cleanupErr := s.dockerService.RemoveContainer(newID, project.WorkerContainerID); cleanupErr != nil {
			slog.Warn("Failed to cleanup unpromoted container", "id", newID, "error", cleanupErr)
		} else if cleanupErr := updateRollout(map[string]interface{}{
			"rollout_container_id":        nil,
			"rollout_worker_container_id": nil,
		}); cleanupErr != nil {
			slog.Warn("Failed to clear rollout checkpoint after promotion failure", "id", project.ID, "error", cleanupErr)
		}
		return fmt.Errorf("%w: promote rollout container: %w", ErrRolloutPersistence, err)
	}
	logFunc("✓ Application routing updated successfully.")
	project.ContainerID = &newID
	project.RolloutContainerID = nil

	routingReady := true
	if err := s.InvalidateRoutingCaches(project.Subdomain); err != nil {
		routingReady = false
		slog.Warn("Failed to invalidate routing caches after recreation; preserving previous container", "subdomain", project.Subdomain, "error", err)
	} else if project.ResolveRuntimeExposure(0).WebFacing {
		time.Sleep(traefik.DynamicConfigPropagationDelay)
	}

	logFunc("")
	if routingReady {
		logFunc(">> Cleaning up legacy resources...")
		slog.Info("Cleaning up legacy containers",
			"subdomain", project.Subdomain,
			"oldWebID", oldWebID)

		if err := s.dockerService.RemoveContainer(oldWebID, oldWorkerID); err != nil {
			logFunc("✗ Failed to prune legacy resources: " + err.Error())
			slog.Warn("Failed to remove old containers after successful swap", "error", err)
		} else {
			logFunc("✓ Legacy resources cleaned up.")
		}

		s.dockerService.CleanupLegacyContainers(project.Subdomain, newID, project.WorkerContainerID)
	} else {
		logFunc(">> Previous instance preserved until routing cache recovery.")
	}

	logFunc("")
	logFunc("✓ Transition completed.")

	return nil
}

func (s *ProjectService) TransitionDeploymentState(ctx context.Context, projectID uint, jobID string, nextState models.DeploymentStatus, progress int, eventType, payload string) (*models.Project, error) {
	return s.transitionManager.TransitionState(ctx, projectID, jobID, nextState, progress, eventType, payload)
}

// UpdateDeploymentStatus routes through the transition manager so state machine
// validation, audit events and lifecycle timestamps are identical on every path.
func (s *ProjectService) UpdateDeploymentStatus(id uint, status models.DeploymentStatus, message string, progress int, jobID string) error {
	_, err := s.transitionManager.TransitionState(context.Background(), id, jobID, status, progress, "system_update", message)
	return err
}

// FailQueuedDeploymentIfUnchanged conditionally transitions a queued deployment row to failed
// only if it is still in queued state and still owned by jobID.
func (s *ProjectService) FailQueuedDeploymentIfUnchanged(ctx context.Context, projectID uint, jobID string, message string, markProjectFailed bool) (bool, error) {
	if s.transitionManager == nil {
		return false, fmt.Errorf("transition manager not initialized")
	}
	return s.transitionManager.FailQueuedDeploymentIfUnchanged(ctx, projectID, jobID, message, markProjectFailed)
}

func (s *ProjectService) TransitionStateIfMatch(ctx context.Context, projectID uint, expectedStatus models.DeploymentStatus, expectedJobID *string, newJobID string, nextState models.DeploymentStatus, progress int, eventType, payload string) (*models.Project, bool, error) {
	if s.transitionManager == nil {
		return nil, false, fmt.Errorf("transition manager not initialized")
	}
	return s.transitionManager.TransitionStateIfMatch(ctx, projectID, expectedStatus, expectedJobID, newJobID, nextState, progress, eventType, payload)
}

func (s *ProjectService) RequeueDeployment(ctx context.Context, projectID uint, jobID string, message string, initialStatus ...models.ProjectStatus) error {
	if s.transitionManager == nil {
		return fmt.Errorf("transition manager not initialized")
	}
	_, err := s.transitionManager.RequeueDeployment(ctx, projectID, jobID, message, initialStatus...)
	return err
}

func (s *ProjectService) GetProjectByID(id uint) (*models.Project, error) {
	return s.projectRepo.GetByID(id)
}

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
