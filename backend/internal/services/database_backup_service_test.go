package services

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/laravel-paas/shared/apperr"
	"github.com/laravel-paas/shared/config"
	"github.com/laravel-paas/shared/models"
	"gorm.io/gorm"
)

func TestCreateBackupUsesNativePostgreSQLDumpAndPrivateFile(t *testing.T) {
	service, instance, projectID := newDatabaseBackupTestService(t, "postgresql")
	var commandArgs []string
	service.runDatabaseCommand = func(_ context.Context, _ io.Reader, stdout io.Writer, _ []string, name string, args ...string) error {
		if name != "docker" {
			t.Fatalf("command=%s", name)
		}
		commandArgs = append([]string(nil), args...)
		_, err := io.WriteString(stdout, "PGDMPnative-archive")
		return err
	}

	backup, err := service.CreateBackup(projectID)
	if err != nil {
		t.Fatal(err)
	}
	if !containsArgument(commandArgs, "pg_dump") || !containsArgument(commandArgs, "--format=custom") {
		t.Fatalf("args=%v", commandArgs)
	}
	if filepath.Ext(backup.Path) != ".dump" || backup.Status != models.BackupStatusCompleted {
		t.Fatalf("backup=%#v", backup)
	}
	fileInfo, err := os.Stat(backup.Path)
	if err != nil {
		t.Fatal(err)
	}
	if fileInfo.Mode().Perm() != 0600 {
		t.Fatalf("file mode=%o", fileInfo.Mode().Perm())
	}
	dirInfo, err := os.Stat(filepath.Dir(backup.Path))
	if err != nil {
		t.Fatal(err)
	}
	if dirInfo.Mode().Perm() != 0700 {
		t.Fatalf("directory mode=%o", dirInfo.Mode().Perm())
	}
	if !strings.Contains(backup.Path, instance.UID) {
		t.Fatalf("backup path=%s uid=%s", backup.Path, instance.UID)
	}
	encoded, err := json.Marshal(backup)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), service.cfg.ProjectsPath) || strings.Contains(string(encoded), `"path"`) {
		t.Fatalf("backup path leaked in JSON: %s", encoded)
	}
}

func TestCreateMySQLBackupKeepsRootPasswordOutOfArguments(t *testing.T) {
	service, _, projectID := newDatabaseBackupTestService(t, "mysql")
	var commandArgs []string
	var commandEnvironment []string
	service.runDatabaseCommand = func(_ context.Context, _ io.Reader, stdout io.Writer, environment []string, name string, args ...string) error {
		if name != "docker" {
			t.Fatalf("command=%s", name)
		}
		commandArgs = append([]string(nil), args...)
		commandEnvironment = append([]string(nil), environment...)
		_, err := io.WriteString(stdout, "-- MariaDB dump\n")
		return err
	}

	if _, err := service.CreateBackup(projectID); err != nil {
		t.Fatal(err)
	}
	if containsArgument(commandArgs, "MYSQL_PWD=root-password") || containsArgument(commandArgs, "root-password") {
		t.Fatalf("password leaked in args=%v", commandArgs)
	}
	if !containsArgument(commandArgs, "MYSQL_PWD") {
		t.Fatalf("MYSQL_PWD forwarding missing from args=%v", commandArgs)
	}
	if !containsArgument(commandEnvironment, "MYSQL_PWD=root-password") {
		t.Fatalf("environment=%v", commandEnvironment)
	}
}

func TestDatabaseCommandErrorSummaryRedactsCredentialsAndExtraLines(t *testing.T) {
	summary := databaseCommandErrorSummary("MYSQL_PWD=secret-value failed to connect\nINSERT INTO secrets VALUES ('token')")
	if strings.Contains(summary, "secret-value") || strings.Contains(summary, "INSERT INTO") {
		t.Fatalf("summary=%q", summary)
	}
}

func TestRestorePostgreSQLBackupUsesAtomicNativeRestore(t *testing.T) {
	service, instance, projectID := newDatabaseBackupTestService(t, "postgresql")
	setDatabaseBackupTestStatus(t, service, instance, models.DBStatusSuspended)
	backup := createBackupFixture(t, service, instance, projectID, "snapshot.dump", "PGDMPnative-archive")
	var calls [][]string
	service.runDatabaseCommand = func(_ context.Context, _ io.Reader, _ io.Writer, _ []string, name string, args ...string) error {
		if name != "docker" {
			t.Fatalf("command=%s", name)
		}
		calls = append(calls, append([]string(nil), args...))
		return nil
	}

	if err := service.RestoreBackup(projectID, backup.ID); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 || !containsArgument(calls[0], "--list") {
		t.Fatalf("calls=%v", calls)
	}
	restoreArgs := calls[1]
	for _, required := range []string{"pg_restore", "--clean", "--if-exists", "--exit-on-error", "--single-transaction", "--role=" + instance.Username} {
		if !containsArgument(restoreArgs, required) {
			t.Fatalf("missing %q in %v", required, restoreArgs)
		}
	}
}

func TestRestoreBackupRejectsLegacyFormatBeforeDatabaseCommand(t *testing.T) {
	service, instance, projectID := newDatabaseBackupTestService(t, "postgresql")
	backup := createBackupFixture(t, service, instance, projectID, "legacy.sql", "-- Database Export: legacy\nDROP TABLE users;")
	called := false
	statusCalled := false
	service.requestDatabaseStatus = func(context.Context, *gorm.DB, uint, models.DatabaseInstanceStatus) (models.DatabaseInstance, error) {
		statusCalled = true
		return models.DatabaseInstance{}, nil
	}
	service.runDatabaseCommand = func(context.Context, io.Reader, io.Writer, []string, string, ...string) error {
		called = true
		return nil
	}

	err := service.RestoreBackup(projectID, backup.ID)
	var appErr *apperr.AppError
	if !errors.As(err, &appErr) || appErr.HTTPStatus != 422 || appErr.Code != "BACKUP_FORMAT_UNSUPPORTED" {
		t.Fatalf("err=%v", err)
	}
	if called || statusCalled {
		t.Fatalf("command called=%t status called=%t", called, statusCalled)
	}
}

func TestRestoreMySQLBackupRollsBackSafetyDumpAfterImportFailure(t *testing.T) {
	service, instance, projectID := newDatabaseBackupTestService(t, "mysql")
	setDatabaseBackupTestStatus(t, service, instance, models.DBStatusSuspended)
	backup := createBackupFixture(t, service, instance, projectID, "snapshot.sql", "-- MariaDB dump\nTARGET SNAPSHOT\n")
	var targetImportAttempts int
	var safetyRollbackApplied bool

	service.runDatabaseCommand = func(_ context.Context, stdin io.Reader, stdout io.Writer, _ []string, _ string, args ...string) error {
		if containsArgument(args, "mysqldump") {
			_, err := io.WriteString(stdout, "-- MariaDB dump\nSAFETY SNAPSHOT\n")
			return err
		}
		if query, ok := argumentAfter(args, "--execute"); ok {
			if strings.Contains(query, "DEFAULT_CHARACTER_SET_NAME") {
				_, err := io.WriteString(stdout, "utf8mb4 utf8mb4_unicode_ci\n")
				return err
			}
			return nil
		}
		if !containsArgument(args, "mysql") || stdin == nil {
			return nil
		}
		contents, err := io.ReadAll(stdin)
		if err != nil {
			return err
		}
		databaseName := args[len(args)-1]
		if databaseName != instance.Name {
			return nil
		}
		if strings.Contains(string(contents), "TARGET SNAPSHOT") {
			targetImportAttempts++
			return errors.New("simulated target import failure")
		}
		if strings.Contains(string(contents), "SAFETY SNAPSHOT") {
			safetyRollbackApplied = true
		}
		return nil
	}

	err := service.RestoreBackup(projectID, backup.ID)
	if err == nil || !strings.Contains(err.Error(), "original database restored from safety backup") {
		t.Fatalf("err=%v", err)
	}
	if targetImportAttempts != 1 || !safetyRollbackApplied {
		t.Fatalf("target attempts=%d safety rollback=%t", targetImportAttempts, safetyRollbackApplied)
	}
	var backups []models.DatabaseBackup
	if err := service.db.Where("database_instance_id = ?", instance.ID).Order("id ASC").Find(&backups).Error; err != nil {
		t.Fatal(err)
	}
	if len(backups) != 2 || backups[1].Status != models.BackupStatusCompleted {
		t.Fatalf("backups=%#v", backups)
	}
}

func TestRestoreMySQLBackupPreservesSafetySnapshotWhenRollbackFails(t *testing.T) {
	service, instance, projectID := newDatabaseBackupTestService(t, "mysql")
	target := createBackupFixture(t, service, instance, projectID, "snapshot.sql", "-- MariaDB dump\nTARGET SNAPSHOT\n")
	var statuses []models.DatabaseInstanceStatus
	service.requestDatabaseStatus = func(_ context.Context, lockDB *gorm.DB, databaseID uint, desired models.DatabaseInstanceStatus) (models.DatabaseInstance, error) {
		if lockDB == nil {
			t.Fatal("database identity lock is nil")
		}
		if databaseID != instance.ID {
			t.Fatalf("database id=%d", databaseID)
		}
		statuses = append(statuses, desired)
		if err := lockDB.Model(instance).Update("status", desired).Error; err != nil {
			return models.DatabaseInstance{}, err
		}
		instance.Status = desired
		return *instance, nil
	}

	service.runDatabaseCommand = func(_ context.Context, stdin io.Reader, stdout io.Writer, _ []string, _ string, args ...string) error {
		if containsArgument(args, "mysqldump") {
			_, err := io.WriteString(stdout, "-- MariaDB dump\nSAFETY SNAPSHOT\n")
			return err
		}
		if query, ok := argumentAfter(args, "--execute"); ok {
			if strings.Contains(query, "DEFAULT_CHARACTER_SET_NAME") {
				_, err := io.WriteString(stdout, "utf8mb4 utf8mb4_unicode_ci\n")
				return err
			}
			return nil
		}
		if stdin != nil && containsArgument(args, "mysql") && args[len(args)-1] == instance.Name {
			return errors.New("simulated import failure")
		}
		return nil
	}

	err := service.RestoreBackup(projectID, target.ID)
	if err == nil || !strings.Contains(err.Error(), "rollback MySQL database from safety backup") {
		t.Fatalf("err=%v", err)
	}
	var backups []models.DatabaseBackup
	if err := service.db.Where("database_instance_id = ?", instance.ID).Order("id ASC").Find(&backups).Error; err != nil {
		t.Fatal(err)
	}
	if len(backups) != 2 || backups[1].Status != models.BackupStatusCompleted {
		t.Fatalf("backups=%#v", backups)
	}
	if _, err := os.Stat(backups[1].Path); err != nil {
		t.Fatalf("safety backup missing: %v", err)
	}
	if len(statuses) != 1 || statuses[0] != models.DBStatusSuspended {
		t.Fatalf("statuses=%v", statuses)
	}
}

func TestRestoreBackupSuspendsAndResumesActiveDatabase(t *testing.T) {
	service, instance, projectID := newDatabaseBackupTestService(t, "postgresql")
	backup := createBackupFixture(t, service, instance, projectID, "snapshot.dump", "PGDMPnative-archive")
	var statuses []models.DatabaseInstanceStatus
	var sequence []string
	service.requestDatabaseStatus = func(_ context.Context, lockDB *gorm.DB, databaseID uint, desired models.DatabaseInstanceStatus) (models.DatabaseInstance, error) {
		if lockDB == nil {
			t.Fatal("database identity lock is nil")
		}
		if databaseID != instance.ID {
			t.Fatalf("database id=%d", databaseID)
		}
		statuses = append(statuses, desired)
		sequence = append(sequence, string(desired))
		if err := lockDB.Model(instance).Update("status", desired).Error; err != nil {
			return models.DatabaseInstance{}, err
		}
		instance.Status = desired
		return *instance, nil
	}
	service.runDatabaseCommand = func(_ context.Context, _ io.Reader, _ io.Writer, _ []string, _ string, args ...string) error {
		if containsArgument(args, "pg_restore") && !containsArgument(args, "--list") {
			sequence = append(sequence, "restore")
		}
		return nil
	}

	if err := service.RestoreBackup(projectID, backup.ID); err != nil {
		t.Fatal(err)
	}
	if len(statuses) != 2 || statuses[0] != models.DBStatusSuspended || statuses[1] != models.DBStatusActive {
		t.Fatalf("statuses=%v", statuses)
	}
	if strings.Join(sequence, ",") != "suspended,restore,active" {
		t.Fatalf("sequence=%v", sequence)
	}
}

func newDatabaseBackupTestService(t *testing.T, engine string) (*DatabaseService, *models.DatabaseInstance, uint) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.DatabaseInstance{}, &models.DatabaseBackup{}); err != nil {
		t.Fatal(err)
	}
	projectID := uint(42)
	instance := &models.DatabaseInstance{
		UID:             "db-instance-uid",
		UserID:          1,
		ProjectID:       &projectID,
		Engine:          engine,
		Status:          models.DBStatusActive,
		Name:            "tenant_database",
		Username:        "tenant_user",
		Password:        "ValidPass%123",
		Host:            engine,
		Port:            3306,
		ConnectionLimit: 15,
	}
	if engine == "postgresql" {
		instance.Port = 5432
	}
	if err := db.Create(instance).Error; err != nil {
		t.Fatal(err)
	}
	service := NewDatabaseService(db, &config.Config{
		ProjectsPath:          t.TempDir(),
		MYSQLRootPassword:     "root-password",
		MYSQLContainerName:    "mysql-test",
		POSTGRESContainerName: "postgres-test",
	})
	return service, instance, projectID
}

func createBackupFixture(t *testing.T, service *DatabaseService, instance *models.DatabaseInstance, projectID uint, name, contents string) *models.DatabaseBackup {
	t.Helper()
	backupDir, err := service.secureBackupDirectory(instance)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(backupDir, name)
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	backup := &models.DatabaseBackup{
		DatabaseInstanceID: instance.ID,
		ProjectID:          &projectID,
		Name:               name,
		Path:               path,
		Size:               "1 KB",
		Status:             models.BackupStatusCompleted,
	}
	if err := service.db.Create(backup).Error; err != nil {
		t.Fatal(err)
	}
	return backup
}

func setDatabaseBackupTestStatus(t *testing.T, service *DatabaseService, instance *models.DatabaseInstance, status models.DatabaseInstanceStatus) {
	t.Helper()
	if err := service.db.Model(instance).Update("status", status).Error; err != nil {
		t.Fatal(err)
	}
	instance.Status = status
}

func containsArgument(args []string, expected string) bool {
	for _, arg := range args {
		if arg == expected {
			return true
		}
	}
	return false
}

func argumentAfter(args []string, expected string) (string, bool) {
	for index := 0; index+1 < len(args); index++ {
		if args[index] == expected {
			return args[index+1], true
		}
	}
	return "", false
}
