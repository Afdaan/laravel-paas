package project

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/laravel-paas/shared/config"
	"github.com/laravel-paas/shared/infrastructure"
	"github.com/laravel-paas/shared/infrastructure/docker"
	"github.com/laravel-paas/shared/infrastructure/nginx"
	"github.com/laravel-paas/shared/models"
	"github.com/laravel-paas/shared/pkg/routingcache"
	"github.com/laravel-paas/shared/repositories"
	"github.com/laravel-paas/shared/services/deployment"
)

// ===========================================
// Project Service
// ===========================================
// Centralized business logic for project management
// ===========================================
type ProjectService struct {
	cfg               *config.Config
	projectRepo       repositories.ProjectRepository
	dockerService     *docker.DockerService
	storageService    *infrastructure.StorageService
	mysqlService      *infrastructure.MySQLService
	nginxService      *nginx.NginxWebhookService
	redisService      *infrastructure.RedisService
	transitionManager deployment.TransitionManager
}

func validateBaseDirectory(baseDirectory string) error {
	bd := strings.TrimSpace(baseDirectory)
	if bd == "" {
		return nil
	}
	clean := filepath.Clean(bd)
	if filepath.IsAbs(clean) || clean == "." || clean == string(filepath.Separator) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return fmt.Errorf("invalid base_directory")
	}
	// Avoid Windows-style separators sneaking in.
	if strings.ContainsRune(bd, '\\') {
		return fmt.Errorf("invalid base_directory")
	}
	return nil
}

func NewProjectService(
	cfg *config.Config,
	projectRepo repositories.ProjectRepository,
	dockerService *docker.DockerService,
	storageService *infrastructure.StorageService,
	mysqlService *infrastructure.MySQLService,
	redisService *infrastructure.RedisService,
	transitionManager deployment.TransitionManager,
) *ProjectService {
	return &ProjectService{
		cfg:               cfg,
		projectRepo:       projectRepo,
		dockerService:     dockerService,
		storageService:    storageService,
		mysqlService:      mysqlService,
		nginxService:      nginx.NewNginxWebhookService(cfg),
		redisService:      redisService,
		transitionManager: transitionManager,
	}
}

// PopulateURL sets the URL and UID fields on a project model
func (s *ProjectService) PopulateURL(project *models.Project) {
	project.URL = "https://" + project.GetFullDomain(s.cfg.ProjectDomain)
}

// PopulateURLs sets the URL and UID fields on a slice of project models
func (s *ProjectService) PopulateURLs(projects []models.Project) {
	for i := range projects {
		projects[i].URL = "https://" + projects[i].GetFullDomain(s.cfg.ProjectDomain)
	}
}

func hasServingRuntime(project *models.Project) bool {
	return project != nil &&
		project.Status == models.StatusRunning &&
		project.Subdomain != "" &&
		project.ContainerID != nil &&
		*project.ContainerID != ""
}

func shouldCacheSubdomainMapping(project *models.Project) bool {
	return hasServingRuntime(project) &&
		(project.DeploymentStatus == "" || models.IsTerminalDeploymentStatus(project.DeploymentStatus))
}

// CacheSubdomainMapping syncs project lookup data to Redis
func (s *ProjectService) CacheSubdomainMapping(project *models.Project) error {
	if !shouldCacheSubdomainMapping(project) {
		return nil
	}
	key := routingcache.ProxySubdomainKey(project.Subdomain)
	// Cache for 1 hour, auto-refresh on access
	return s.redisService.SetCache(key, project, 1*time.Hour)
}

// InvalidateSubdomainCache removes project mapping from Redis
func (s *ProjectService) InvalidateSubdomainCache(subdomain string) error {
	return errors.Join(
		s.redisService.DeleteCache(routingcache.ProxySubdomainKey(subdomain)),
		s.redisService.DeleteCache(routingcache.ProjectSubdomainKey(subdomain)),
	)
}
