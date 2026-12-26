// ===========================================
// Runara Backend - Main Entry Point
// ===========================================
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	domainHandlerPkg "github.com/laravel-paas/backend/internal/handlers/domain"
	"github.com/laravel-paas/backend/internal/routes"
	"github.com/laravel-paas/backend/internal/services"
	"github.com/laravel-paas/backend/internal/services/billing"
	projectServicePkg "github.com/laravel-paas/backend/internal/services/project"
	"github.com/laravel-paas/shared/config"
	"github.com/laravel-paas/shared/database"
	"github.com/laravel-paas/shared/infrastructure"
	"github.com/laravel-paas/shared/infrastructure/docker"
	"github.com/laravel-paas/shared/logger"
	"github.com/laravel-paas/shared/repositories"
	"github.com/laravel-paas/shared/services/deployment"
	domainServicePkg "github.com/laravel-paas/shared/services/domain"
	"github.com/laravel-paas/shared/services/setting"
)

func main() {
	// Load environment variables (Local .env takes precedence over Root .env)
	// godotenv.Load does not overwrite existing environment variables
	_ = godotenv.Load()          // Try local backend/.env
	_ = godotenv.Load("../.env") // Try project root .env

	// Initialize configuration
	cfg := config.Load()

	// Initialize structured logger
	logger.Setup(cfg)
	if err := cfg.ValidateProductionSecurity(); err != nil {
		slog.Error("Insecure production configuration", "error", err)
		os.Exit(1)
	}

	// Initialize database connection
	db, err := database.Connect(cfg)
	if err != nil {
		slog.Error("Failed to connect to database", "error", err)
		os.Exit(1)
	}

	// Run migrations
	if err := database.Migrate(db); err != nil {
		slog.Error("Failed to run migrations", "error", err)
		os.Exit(1)
	}

	// Seed default data (superadmin, settings)
	if err := database.Seed(db, cfg); err != nil {
		slog.Error("Failed to seed database", "error", err)
		os.Exit(1)
	}

	// Initialize Redis service
	slog.Info("Connecting to Redis...")
	redisService, err := infrastructure.NewRedisService(cfg)
	if err != nil {
		slog.Error("Failed to connect to Redis", "error", err)
		os.Exit(1)
	}
	defer redisService.Close()
	slog.Info("Redis connected successfully")

	// Initialize Infrastructure Services
	storageService := infrastructure.NewStorageService(cfg, db)
	dockerService := docker.NewDockerService(cfg, storageService, db)
	mysqlService := infrastructure.NewMySQLService()

	// Initialize Repositories
	userRepo := repositories.NewUserRepository(db)
	projectRepo := repositories.NewProjectRepository(db)
	settingRepo := repositories.NewSettingRepository(db)
	feedbackRepo := repositories.NewFeedbackRepository(db)

	// Initialize Core Services
	settingService := setting.NewSettingService(settingRepo, redisService)
	feedbackService := services.NewFeedbackService(feedbackRepo)
	transitionManager := deployment.NewTransitionManager(db, redisService)
	projectService := projectServicePkg.NewProjectService(cfg, projectRepo, dockerService, storageService, mysqlService, redisService, transitionManager)
	userService := services.NewUserService(userRepo, projectService)
	authService := services.NewAuthService(userRepo, cfg, redisService)
	databaseService := services.NewDatabaseService(db, cfg)
	domainService := domainServicePkg.NewDomainService(cfg, db, redisService, projectService, projectRepo)
	domainHandler := domainHandlerPkg.NewDomainHandler(cfg, db, redisService, domainService, projectService)
	secretStoreService := services.NewSecretStoreService(db, cfg, redisService)
	billingCtx, cancelBilling := context.WithCancel(context.Background())
	go services.NewDatabaseCleanupService(db, cfg.ProjectsPath).Run(billingCtx)
	go services.NewDatabaseReinstallRecoveryService(db, secretStoreService).Run(billingCtx)
	go services.NewDatabaseCredentialRotationService(db).Run(billingCtx)
	go services.NewProjectEnvSyncService(db, redisService).Run(billingCtx)
	go services.NewDatabaseStatusOperationService(db).Run(billingCtx)
	go projectServicePkg.NewDeletionDispatcher(db, redisService).Run(billingCtx)
	if cfg.BillingEnabled {
		go databaseService.RunDailyBackups(billingCtx)
		walletService := billing.NewWalletService(db)
		invoiceService := billing.NewInvoiceService(db, walletService)
		topupService := billing.NewTopupService(db, walletService, cfg, nil)
		topupService.SetSettingService(settingService)
		go billing.NewInvoiceScheduler(invoiceService, topupService).Run(billingCtx)
		go billing.NewSuspensionService(db, cfg).Run(billingCtx)
		go billing.NewProjectSuspensionDispatcher(db, redisService).Run(billingCtx)
	}

	// Initialize server
	app := routes.Setup(db, cfg, redisService, dockerService, storageService, projectService, userService, settingService, authService, databaseService, feedbackService, domainHandler, secretStoreService)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	// Create channel for idle connections.
	idleConnsClosed := make(chan struct{})

	go func() {
		// Listen for termination signals
		sigint := make(chan os.Signal, 1)
		signal.Notify(sigint, os.Interrupt, syscall.SIGTERM)
		<-sigint

		slog.Warn("Graceful shutdown initiated...")

		// 2. Stop accepting new requests (Fiber)
		// We give it a 10s timeout to finish current requests
		if err := app.ShutdownWithTimeout(10 * time.Second); err != nil {
			slog.Error("Fiber shutdown error", "error", err)
		}

		// Shutdown DomainService background pollers/checks
		cancelBilling()
		domainService.Shutdown()

		slog.Info("All systems stopped. Goodbye!")
		close(idleConnsClosed)
	}()

	slog.Info("Server starting", "port", port)
	if err := app.Listen(":" + port); err != nil {
		slog.Info("Server stopped", "info", err)
	}

	<-idleConnsClosed
}
