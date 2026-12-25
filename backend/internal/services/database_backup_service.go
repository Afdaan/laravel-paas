package services

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/laravel-paas/shared/apperr"
	"github.com/laravel-paas/shared/models"
	"github.com/laravel-paas/shared/pkg/utils"
	"gorm.io/gorm"
)

const (
	manualBackupRetention          = 5
	databaseBackupOperationTimeout = 45 * time.Minute
	databaseBackupCommandTimeout   = 11 * time.Minute
	databaseCommandErrorLimit      = 4 * 1024
)

var mysqlSchemaSettingPattern = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
var databaseCommandCredentialPattern = regexp.MustCompile(`(?i)(MYSQL_PWD|PGPASSWORD)=[^\s]+`)
var errDatabaseRestoreRequiresManualRecovery = errors.New("database restore requires manual recovery")

type databaseCommandRunner func(context.Context, io.Reader, io.Writer, []string, string, ...string) error
type databaseStatusRequester func(context.Context, *gorm.DB, uint, models.DatabaseInstanceStatus) (models.DatabaseInstance, error)

type cappedErrorBuffer struct {
	buffer bytes.Buffer
}

func (b *cappedErrorBuffer) Write(data []byte) (int, error) {
	originalLength := len(data)
	remaining := databaseCommandErrorLimit - b.buffer.Len()
	if remaining > 0 {
		if len(data) > remaining {
			data = data[:remaining]
		}
		_, _ = b.buffer.Write(data)
	}
	return originalLength, nil
}

func (b *cappedErrorBuffer) String() string {
	return b.buffer.String()
}

func runNativeDatabaseCommand(ctx context.Context, stdin io.Reader, stdout io.Writer, environment []string, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Env = append(os.Environ(), environment...)
	var stderr cappedErrorBuffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("database command timed out: %w", ctx.Err())
		}
		message := databaseCommandErrorSummary(stderr.String())
		if message != "" {
			return fmt.Errorf("database command failed: %w: %s", err, message)
		}
		return fmt.Errorf("database command failed: %w", err)
	}
	return nil
}

func databaseCommandErrorSummary(stderr string) string {
	message := strings.TrimSpace(stderr)
	if newline := strings.IndexByte(message, '\n'); newline >= 0 {
		message = message[:newline]
	}
	message = databaseCommandCredentialPattern.ReplaceAllString(message, "$1=REDACTED")
	message = utils.SanitizeError(message)
	if len(message) > 512 {
		message = message[:512]
	}
	return message
}

func (s *DatabaseService) commandRunner() databaseCommandRunner {
	if s.runDatabaseCommand != nil {
		return s.runDatabaseCommand
	}
	return runNativeDatabaseCommand
}

func (s *DatabaseService) runCommand(ctx context.Context, stdin io.Reader, stdout io.Writer, environment []string, name string, args ...string) error {
	commandCtx, cancel := context.WithTimeout(ctx, databaseBackupCommandTimeout)
	defer cancel()
	return s.commandRunner()(commandCtx, stdin, stdout, environment, name, args...)
}

func (s *DatabaseService) statusRequester() databaseStatusRequester {
	if s.requestDatabaseStatus != nil {
		return s.requestDatabaseStatus
	}
	return s.requestDatabaseStatusLocked
}

func (s *DatabaseService) requestDatabaseStatusLocked(ctx context.Context, lockDB *gorm.DB, databaseID uint, desired models.DatabaseInstanceStatus) (models.DatabaseInstance, error) {
	if lockDB == nil {
		return models.DatabaseInstance{}, fmt.Errorf("database identity lock is unavailable")
	}
	lockDB = lockDB.WithContext(ctx)
	statusService := newDatabaseStatusOperationService(lockDB, applyDatabaseStatusTransition)
	if err := statusService.ensureTask(lockDB, databaseID, desired); err != nil {
		return models.DatabaseInstance{}, err
	}
	return statusService.processTaskLocked(ctx, lockDB, databaseID)
}

// CreateBackup writes a native engine dump and retains the five newest completed snapshots.
func (s *DatabaseService) CreateBackup(projectID uint) (*models.DatabaseBackup, error) {
	instance, err := s.GetDatabaseInstanceByProjectID(projectID)
	if err != nil {
		return nil, apperr.New(404, "DATABASE_NOT_ENABLED", "No database instance found for this project")
	}

	ctx, cancel := context.WithTimeout(context.Background(), databaseBackupOperationTimeout)
	defer cancel()

	var backup *models.DatabaseBackup
	err = WithDatabaseCleanupIdentityLock(ctx, s.db, instance.Engine, instance.Name, instance.Username, func(lockDB *gorm.DB) error {
		var lockedInstance models.DatabaseInstance
		if err := lockDB.Where("id = ? AND project_id = ?", instance.ID, projectID).First(&lockedInstance).Error; err != nil {
			return fmt.Errorf("reload database instance for backup: %w", err)
		}
		var createErr error
		backup, createErr = s.createBackupLocked(ctx, lockDB, &lockedInstance, nil)
		if createErr == nil {
			s.pruneOldBackupsLocked(lockDB, &lockedInstance)
		}
		return createErr
	})
	return backup, err
}

func (s *DatabaseService) createBackupLocked(ctx context.Context, db *gorm.DB, instance *models.DatabaseInstance, day *string) (*models.DatabaseBackup, error) {
	backupDir, err := s.secureBackupDirectory(instance)
	if err != nil {
		return nil, err
	}

	extension, err := nativeBackupExtension(instance.Engine)
	if err != nil {
		return nil, err
	}
	backupName := fmt.Sprintf("%s_backup_%s_%s%s", instance.Name, time.Now().UTC().Format("20060102_150405"), utils.GenerateRandom(6), extension)
	backupPath := filepath.Join(backupDir, backupName)
	backup := &models.DatabaseBackup{
		DatabaseInstanceID: instance.ID,
		ProjectID:          instance.ProjectID,
		ScheduledDay:       day,
		Name:               backupName,
		Path:               backupPath,
		Size:               "0 KB",
		Status:             models.BackupStatusPending,
		CreatedAt:          time.Now().UTC(),
	}
	if err := db.Create(backup).Error; err != nil {
		return nil, fmt.Errorf("register pending database backup: %w", err)
	}

	tempFile, err := os.CreateTemp(backupDir, "."+backupName+".tmp-*")
	if err != nil {
		return nil, s.failBackup(db, backup, fmt.Errorf("create temporary backup file: %w", err))
	}
	tempPath := tempFile.Name()
	defer os.Remove(tempPath)
	var output io.Writer = tempFile
	digest := sha256.New()
	if day != nil {
		output = io.MultiWriter(tempFile, digest)
	}
	if err := s.writeNativeBackup(ctx, instance, tempFile, output); err != nil {
		return nil, s.failBackup(db, backup, fmt.Errorf("create native database backup: %w", err))
	}
	if err := validateNativeBackupFile(instance.Engine, tempPath); err != nil {
		return nil, s.failBackup(db, backup, err)
	}
	// Persist the digest before publication so a crash cannot promote a truncated dump.
	if day != nil {
		backup.DumpSHA256 = fmt.Sprintf("%x", digest.Sum(nil))
		result := db.Model(backup).Where("status = ?", models.BackupStatusPending).Update("dump_sha256", backup.DumpSHA256)
		if result.Error != nil {
			return nil, s.failBackup(db, backup, result.Error)
		}
		if result.RowsAffected != 1 {
			return nil, errors.New("backup is no longer pending")
		}
	}
	if err := os.Rename(tempPath, backupPath); err != nil {
		return nil, s.failBackup(db, backup, fmt.Errorf("publish database backup: %w", err))
	}

	// Leave the published file intact if the catalog write fails or its outcome is unknown.
	if err := finalizeBackup(db, backup); err != nil {
		return nil, err
	}
	return backup, nil
}

func finalizeBackup(db *gorm.DB, backup *models.DatabaseBackup) error {
	info, err := os.Stat(backup.Path)
	if err != nil {
		return fmt.Errorf("stat database backup: %w", err)
	}
	size := formatBackupSize(info.Size())
	result := db.Model(backup).Where("status = ?", models.BackupStatusPending).
		Updates(map[string]any{"size": size, "status": models.BackupStatusCompleted})
	if result.Error != nil {
		return fmt.Errorf("finalize database backup record: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		return errors.New("backup is no longer pending")
	}
	backup.Size, backup.Status = size, models.BackupStatusCompleted
	return nil
}

func (s *DatabaseService) failBackup(db *gorm.DB, backup *models.DatabaseBackup, cause error) error {
	if backup == nil || backup.ID == 0 {
		return cause
	}
	if err := db.Model(backup).Updates(map[string]any{"status": models.BackupStatusFailed, "size": "0 KB"}).Error; err != nil {
		return errors.Join(cause, fmt.Errorf("mark database backup failed: %w", err))
	}
	backup.Status = models.BackupStatusFailed
	backup.Size = "0 KB"
	return cause
}

func (s *DatabaseService) writeNativeBackup(ctx context.Context, instance *models.DatabaseInstance, file *os.File, output io.Writer) error {
	args, environment, err := s.nativeDumpArgs(instance)
	if err != nil {
		_ = file.Close()
		return err
	}
	commandErr := s.runCommand(ctx, nil, output, environment, "docker", args...)
	syncErr := file.Sync()
	closeErr := file.Close()
	if commandErr != nil {
		return commandErr
	}
	if syncErr != nil {
		return fmt.Errorf("sync database backup file: %w", syncErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close database backup file: %w", closeErr)
	}
	return nil
}

func (s *DatabaseService) nativeDumpArgs(instance *models.DatabaseInstance) ([]string, []string, error) {
	switch instance.Engine {
	case "mysql":
		if s.cfg == nil || s.cfg.MYSQLRootPassword == "" {
			return nil, nil, apperr.New(500, "ADMIN_AUTH_NOT_CONFIGURED", "Database administration credentials are not configured")
		}
		containerName := s.cfg.MYSQLContainerName
		if containerName == "" {
			containerName = "paas-mysql"
		}
		return []string{
			"exec", "-i", "-e", "MYSQL_PWD", containerName,
			"timeout", "-s", "KILL", "600", "mysqldump", "--user=root", "--single-transaction", "--quick", "--routines", "--events", "--triggers", "--hex-blob", "--skip-lock-tables", "--default-character-set=utf8mb4", instance.Name,
		}, []string{"MYSQL_PWD=" + s.cfg.MYSQLRootPassword}, nil
	case "postgresql":
		containerName := "paas-user-postgres"
		if s.cfg != nil && s.cfg.POSTGRESContainerName != "" {
			containerName = s.cfg.POSTGRESContainerName
		}
		return []string{
			"exec", "-i", containerName,
			"timeout", "-s", "KILL", "600", "pg_dump", "--username=postgres", "--dbname=" + instance.Name, "--format=custom", "--no-owner", "--no-privileges",
		}, nil, nil
	default:
		return nil, nil, apperr.New(400, "UNSUPPORTED_DATABASE_ENGINE", "Unsupported database engine")
	}
}

// RestoreBackup restores only native snapshots. PostgreSQL is atomic; MySQL keeps a durable safety snapshot for rollback.
func (s *DatabaseService) RestoreBackup(projectID uint, backupID uint) (restoreErr error) {
	instance, err := s.GetDatabaseInstanceByProjectID(projectID)
	if err != nil {
		return fmt.Errorf("database instance not found: %w", err)
	}
	if instance.Status != models.DBStatusActive && instance.Status != models.DBStatusSuspended {
		return apperr.New(409, "DATABASE_NOT_RESTORABLE", "Database must be active or suspended before restore")
	}
	backup, err := s.GetBackupByID(projectID, backupID)
	if err != nil {
		return err
	}
	if backup.DatabaseInstanceID != instance.ID || backup.Status != models.BackupStatusCompleted {
		return apperr.New(409, "BACKUP_NOT_READY", "Backup snapshot is not completed")
	}
	backupPath, err := s.validatedBackupPath(instance, backup.Path)
	if err != nil {
		return err
	}
	if err := validateNativeBackupFile(instance.Engine, backupPath); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), databaseBackupOperationTimeout)
	defer cancel()
	restoreErr = WithDatabaseCleanupIdentityLock(ctx, s.db, instance.Engine, instance.Name, instance.Username, func(lockDB *gorm.DB) error {
		var lockedInstance models.DatabaseInstance
		if err := lockDB.Where("id = ? AND project_id = ?", instance.ID, projectID).First(&lockedInstance).Error; err != nil {
			return fmt.Errorf("reload database instance for restore: %w", err)
		}
		if lockedInstance.Status != models.DBStatusActive && lockedInstance.Status != models.DBStatusSuspended {
			return apperr.New(409, "DATABASE_NOT_RESTORABLE", "Database must be active or suspended before restore")
		}
		resumeAfterRestore := lockedInstance.Status == models.DBStatusActive
		if resumeAfterRestore {
			updatedInstance, err := s.statusRequester()(ctx, lockDB, lockedInstance.ID, models.DBStatusSuspended)
			if err != nil {
				return fmt.Errorf("suspend database before restore: %w", err)
			}
			lockedInstance = updatedInstance
		}
		var backup models.DatabaseBackup
		if err := projectBackups(lockDB, projectID).Where("id = ? AND database_instance_id = ?", backupID, lockedInstance.ID).First(&backup).Error; err != nil {
			restoreErr = err
		} else if backup.Status != models.BackupStatusCompleted {
			restoreErr = apperr.New(409, "BACKUP_NOT_READY", "Backup snapshot is not completed")
		} else {
			backupPath, err := s.validatedBackupPath(&lockedInstance, backup.Path)
			if err != nil {
				restoreErr = err
			} else if err := validateNativeBackupFile(lockedInstance.Engine, backupPath); err != nil {
				restoreErr = err
			} else {
				switch lockedInstance.Engine {
				case "postgresql":
					restoreErr = s.restorePostgreSQLBackup(ctx, &lockedInstance, backupPath)
				case "mysql":
					restoreErr = s.restoreMySQLBackup(ctx, lockDB, &lockedInstance, backupPath)
				default:
					restoreErr = apperr.New(400, "UNSUPPORTED_DATABASE_ENGINE", "Unsupported database engine")
				}
			}
		}

		if !resumeAfterRestore || errors.Is(restoreErr, errDatabaseRestoreRequiresManualRecovery) {
			return restoreErr
		}
		resumeCtx, resumeCancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer resumeCancel()
		if _, err := s.statusRequester()(resumeCtx, lockDB.WithContext(resumeCtx), lockedInstance.ID, models.DBStatusActive); err != nil {
			return errors.Join(restoreErr, fmt.Errorf("resume database after restore: %w", err))
		}
		return restoreErr
	})
	return restoreErr
}

func (s *DatabaseService) restorePostgreSQLBackup(ctx context.Context, instance *models.DatabaseInstance, backupPath string) error {
	containerName := "paas-user-postgres"
	if s.cfg != nil && s.cfg.POSTGRESContainerName != "" {
		containerName = s.cfg.POSTGRESContainerName
	}
	if err := s.runBackupInput(ctx, backupPath, []string{"exec", "-i", containerName, "timeout", "-s", "KILL", "600", "pg_restore", "--list"}); err != nil {
		return apperr.New(422, "BACKUP_ARCHIVE_INVALID", "Backup archive failed validation")
	}
	args := []string{
		"exec", "-i", containerName,
		"timeout", "-s", "KILL", "600", "pg_restore", "--username=postgres", "--dbname=" + instance.Name, "--role=" + instance.Username,
		"--clean", "--if-exists", "--exit-on-error", "--single-transaction", "--no-owner", "--no-privileges",
	}
	if err := s.runBackupInput(ctx, backupPath, args); err != nil {
		return fmt.Errorf("restore PostgreSQL backup atomically: %w", err)
	}
	return nil
}

func (s *DatabaseService) restoreMySQLBackup(ctx context.Context, db *gorm.DB, instance *models.DatabaseInstance, backupPath string) error {
	if err := s.terminateMySQLUserConnections(ctx, instance.Username); err != nil {
		return fmt.Errorf("terminate MySQL connections before restore: %w", err)
	}
	charset, collation, err := s.mysqlSchemaSettings(ctx, instance.Name)
	if err != nil {
		return err
	}

	safetyBackup, err := s.createBackupLocked(ctx, db, instance, nil)
	if err != nil {
		return fmt.Errorf("create MySQL safety backup: %w", err)
	}

	s.InvalidateProjectDB(instance.Name)
	if err := s.replaceMySQLDatabase(ctx, instance.Name, charset, collation); err != nil {
		return errors.Join(errDatabaseRestoreRequiresManualRecovery, fmt.Errorf("replace MySQL database before restore: %w", err))
	}
	if err := s.importMySQLBackup(ctx, instance.Name, backupPath); err == nil {
		s.pruneOldBackupsLocked(db, instance)
		return nil
	} else {
		restoreErr := fmt.Errorf("restore MySQL backup: %w", err)
		if resetErr := s.replaceMySQLDatabase(ctx, instance.Name, charset, collation); resetErr != nil {
			return errors.Join(errDatabaseRestoreRequiresManualRecovery, restoreErr, fmt.Errorf("prepare MySQL rollback: %w", resetErr))
		}
		if rollbackErr := s.importMySQLBackup(ctx, instance.Name, safetyBackup.Path); rollbackErr != nil {
			return errors.Join(errDatabaseRestoreRequiresManualRecovery, restoreErr, fmt.Errorf("rollback MySQL database from safety backup %d: %w", safetyBackup.ID, rollbackErr))
		}
		s.pruneOldBackupsLocked(db, instance)
		return fmt.Errorf("%w; original database restored from safety backup", restoreErr)
	}
}

func (s *DatabaseService) terminateMySQLUserConnections(ctx context.Context, username string) error {
	query := fmt.Sprintf("SELECT ID FROM information_schema.PROCESSLIST WHERE USER = '%s' AND ID <> CONNECTION_ID()", s.escapeSQLString(username))
	var output bytes.Buffer
	if err := s.runMySQLAdmin(ctx, nil, &output, "--batch", "--skip-column-names", "--execute", query); err != nil {
		return err
	}
	var killStatements []string
	for _, field := range strings.Fields(output.String()) {
		connectionID, err := strconv.ParseUint(field, 10, 64)
		if err != nil {
			return fmt.Errorf("invalid MySQL connection ID")
		}
		killStatements = append(killStatements, fmt.Sprintf("KILL %d", connectionID))
	}
	if len(killStatements) == 0 {
		return nil
	}
	return s.runMySQLAdmin(ctx, nil, io.Discard, "--execute", strings.Join(killStatements, "; "))
}

func (s *DatabaseService) mysqlSchemaSettings(ctx context.Context, databaseName string) (string, string, error) {
	query := fmt.Sprintf("SELECT DEFAULT_CHARACTER_SET_NAME, DEFAULT_COLLATION_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME = '%s'", s.escapeSQLString(databaseName))
	var output bytes.Buffer
	if err := s.runMySQLAdmin(ctx, nil, &output, "--batch", "--skip-column-names", "--execute", query); err != nil {
		return "", "", fmt.Errorf("read MySQL database settings: %w", err)
	}
	fields := strings.Fields(output.String())
	if len(fields) != 2 || !mysqlSchemaSettingPattern.MatchString(fields[0]) || !mysqlSchemaSettingPattern.MatchString(fields[1]) {
		return "", "", fmt.Errorf("invalid MySQL database settings response")
	}
	return fields[0], fields[1], nil
}

func (s *DatabaseService) replaceMySQLDatabase(ctx context.Context, databaseName, charset, collation string) error {
	if !s.isValidIdentifier(databaseName) || !mysqlSchemaSettingPattern.MatchString(charset) || !mysqlSchemaSettingPattern.MatchString(collation) {
		return fmt.Errorf("invalid MySQL database replacement parameters")
	}
	identifier := s.escapeIdentifier("mysql", databaseName)
	query := fmt.Sprintf("DROP DATABASE IF EXISTS %s; CREATE DATABASE %s CHARACTER SET %s COLLATE %s", identifier, identifier, charset, collation)
	return s.runMySQLAdmin(ctx, nil, io.Discard, "--execute", query)
}

func (s *DatabaseService) importMySQLBackup(ctx context.Context, databaseName, backupPath string) error {
	file, err := os.Open(backupPath)
	if err != nil {
		return err
	}
	defer file.Close()
	return s.runMySQLAdmin(ctx, file, io.Discard, "--default-character-set=utf8mb4", databaseName)
}

func (s *DatabaseService) runMySQLAdmin(ctx context.Context, stdin io.Reader, stdout io.Writer, mysqlArgs ...string) error {
	if s.cfg == nil || s.cfg.MYSQLRootPassword == "" {
		return apperr.New(500, "ADMIN_AUTH_NOT_CONFIGURED", "Database administration credentials are not configured")
	}
	containerName := s.cfg.MYSQLContainerName
	if containerName == "" {
		containerName = "paas-mysql"
	}
	args := []string{"exec", "-i", "-e", "MYSQL_PWD", containerName, "timeout", "-s", "KILL", "600", "mysql", "--user=root"}
	args = append(args, mysqlArgs...)
	return s.runCommand(ctx, stdin, stdout, []string{"MYSQL_PWD=" + s.cfg.MYSQLRootPassword}, "docker", args...)
}

func (s *DatabaseService) runBackupInput(ctx context.Context, path string, args []string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	return s.runCommand(ctx, file, io.Discard, nil, "docker", args...)
}

func (s *DatabaseService) GetDownloadableBackup(projectID uint, backupID uint) (*models.DatabaseBackup, string, error) {
	instance, err := s.GetDatabaseInstanceByProjectID(projectID)
	if err != nil {
		return nil, "", err
	}
	backup, err := s.GetBackupByID(projectID, backupID)
	if err != nil {
		return nil, "", err
	}
	if backup.DatabaseInstanceID != instance.ID || backup.Status != models.BackupStatusCompleted {
		return nil, "", apperr.New(409, "BACKUP_NOT_READY", "Backup snapshot is not completed")
	}
	path, err := s.validatedBackupPath(instance, backup.Path)
	if err != nil {
		return nil, "", err
	}
	return backup, path, nil
}

// DeleteBackup hides the file first, deletes the catalog row, then removes the hidden file after commit.
func (s *DatabaseService) DeleteBackup(projectID uint, backupID uint) error {
	instance, err := s.GetDatabaseInstanceByProjectID(projectID)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), databaseBackupOperationTimeout)
	defer cancel()
	return WithDatabaseCleanupIdentityLock(ctx, s.db, instance.Engine, instance.Name, instance.Username, func(lockDB *gorm.DB) error {
		var backup models.DatabaseBackup
		if err := projectBackups(lockDB, projectID).Where("id = ? AND database_instance_id = ?", backupID, instance.ID).First(&backup).Error; err != nil {
			return err
		}
		return s.deleteBackupLocked(lockDB, instance, &backup, backup.ScheduledDay != nil)
	})
}

func (s *DatabaseService) deleteBackupLocked(db *gorm.DB, instance *models.DatabaseInstance, backup *models.DatabaseBackup, keepDay bool) error {
	// Retain the unique day key after a user deletion so hourly sweeps cannot recreate it.
	removeRecord := func(tx *gorm.DB) error {
		if keepDay {
			return tx.Model(backup).Updates(map[string]any{"status": models.BackupStatusDeleted, "path": "", "name": "", "size": "", "dump_sha256": ""}).Error
		}
		return tx.Delete(backup).Error
	}
	backupPath, err := s.validatedBackupPath(instance, backup.Path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return removeRecord(db)
		}
		return err
	}
	tombstonePath := backupPath + ".deleting-" + utils.GenerateRandom(6)
	if err := os.Rename(backupPath, tombstonePath); err != nil {
		return fmt.Errorf("hide database backup before deletion: %w", err)
	}
	if err := db.Transaction(removeRecord); err != nil {
		if restoreErr := os.Rename(tombstonePath, backupPath); restoreErr != nil {
			return errors.Join(err, fmt.Errorf("restore database backup after catalog failure: %w", restoreErr))
		}
		return err
	}
	if err := os.Remove(tombstonePath); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("Failed to remove deleted database backup tombstone", "backup_id", backup.ID, "error", err)
	}
	return nil
}

func (s *DatabaseService) pruneOldBackupsLocked(db *gorm.DB, instance *models.DatabaseInstance) {
	var backups []models.DatabaseBackup
	if err := db.Where("database_instance_id = ? AND scheduled_day IS NULL AND status = ?", instance.ID, models.BackupStatusCompleted).Order("created_at DESC, id DESC").Find(&backups).Error; err != nil {
		slog.Warn("Failed to inspect database backup retention", "database_id", instance.ID, "error", err)
		return
	}
	for index := manualBackupRetention; index < len(backups); index++ {
		backup := backups[index]
		if err := s.deleteBackupLocked(db, instance, &backup, false); err != nil {
			slog.Warn("Failed to prune historical database backup", "backup_id", backup.ID, "error", err)
		}
	}
}

func (s *DatabaseService) secureBackupDirectory(instance *models.DatabaseInstance) (string, error) {
	if s.cfg == nil || strings.TrimSpace(s.cfg.ProjectsPath) == "" {
		return "", fmt.Errorf("projects path is not configured")
	}
	backupDir := filepath.Join(s.cfg.ProjectsPath, "database-backups", instance.UID)
	if err := os.MkdirAll(backupDir, 0700); err != nil {
		return "", fmt.Errorf("create database backup directory: %w", err)
	}
	if err := os.Chmod(backupDir, 0700); err != nil {
		return "", fmt.Errorf("secure database backup directory: %w", err)
	}
	return backupDir, nil
}

func (s *DatabaseService) validatedBackupPath(instance *models.DatabaseInstance, path string) (string, error) {
	backupDir, err := s.secureBackupDirectory(instance)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return "", apperr.New(422, "BACKUP_FILE_INVALID", "Backup snapshot file is invalid")
	}
	realBackupDir, err := filepath.EvalSymlinks(backupDir)
	if err != nil {
		return "", err
	}
	realPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	relativePath, err := filepath.Rel(realBackupDir, realPath)
	if err != nil || relativePath == ".." || strings.HasPrefix(relativePath, ".."+string(os.PathSeparator)) || filepath.IsAbs(relativePath) {
		return "", apperr.New(403, "BACKUP_PATH_FORBIDDEN", "Backup snapshot path is invalid")
	}
	return realPath, nil
}

func validateNativeBackupFile(engine, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	header := make([]byte, 4096)
	readCount, readErr := file.Read(header)
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return readErr
	}
	header = header[:readCount]
	valid := false
	switch engine {
	case "postgresql":
		valid = bytes.HasPrefix(header, []byte("PGDMP"))
	case "mysql":
		text := string(header)
		valid = strings.Contains(text, "MySQL dump") || strings.Contains(text, "MariaDB dump")
	}
	if !valid {
		return apperr.New(422, "BACKUP_FORMAT_UNSUPPORTED", "This snapshot uses an unsafe legacy format. Create a new backup before restoring.")
	}
	return nil
}

func nativeBackupExtension(engine string) (string, error) {
	switch engine {
	case "mysql":
		return ".sql", nil
	case "postgresql":
		return ".dump", nil
	default:
		return "", apperr.New(400, "UNSUPPORTED_DATABASE_ENGINE", "Unsupported database engine")
	}
}

func formatBackupSize(size int64) string {
	kilobytes := float64(size) / 1024
	if kilobytes > 1024 {
		return fmt.Sprintf("%.2f MB", kilobytes/1024)
	}
	return fmt.Sprintf("%.2f KB", kilobytes)
}
