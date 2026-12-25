package services

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/laravel-paas/shared/config"
	"github.com/laravel-paas/shared/database"
	"github.com/laravel-paas/shared/models"
	"gorm.io/gorm"
)

// RUNARA_TEST_DB_SOCKET_DIR must contain disposable PostgreSQL (.s.PGSQL.5432)
// and MySQL (mysql.sock) sockets with local postgres/root access. No TCP fallback.
func TestDailyBackupNativeRoundTrip(t *testing.T) {
	dir := os.Getenv("RUNARA_TEST_DB_SOCKET_DIR")
	if dir == "" {
		t.Skip("set RUNARA_TEST_DB_SOCKET_DIR for disposable database servers")
	}
	if !filepath.IsAbs(dir) {
		t.Fatal("expected absolute socket directory")
	}
	t.Setenv("PGHOST", dir)
	t.Setenv("PGUSER", "postgres")
	t.Setenv("PGPORT", "5432")
	t.Setenv("PGHOSTADDR", "")
	socket := filepath.Join(dir, "mysql.sock")
	for _, engine := range []string{"mysql", "postgresql"} {
		t.Run(engine, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			query := func(engine, db, sql string) string {
				t.Helper()
				cmd := exec.CommandContext(ctx, "psql", "-XAt", "-v", "ON_ERROR_STOP=1", "-d", db, "-c", sql)
				if engine == "mysql" {
					cmd = exec.CommandContext(ctx, "mysql", "--no-defaults", "--protocol=socket", "--socket="+socket, "-uroot", "-N", db, "-e", sql)
				}
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%s: %v %s", sql, err, out)
				}
				return strings.TrimSpace(string(out))
			}
			admin := "postgres"
			if engine == "mysql" {
				admin = "mysql"
			}
			src := fmt.Sprintf("daily_test_%d", time.Now().UnixNano())
			dst, meta := src+"_restore", src+"_catalog"
			query("postgresql", "postgres", "CREATE DATABASE "+meta)
			defer query("postgresql", "postgres", "DROP DATABASE "+meta)
			for _, name := range []string{src, dst} {
				query(engine, admin, "CREATE DATABASE "+name)
				defer query(engine, admin, "DROP DATABASE "+name)
			}
			query(engine, src, "CREATE TABLE sample (id INT PRIMARY KEY); INSERT INTO sample VALUES (42)")
			cfg := &config.Config{PGHost: dir, PGPassword: "disposable", PGPort: "5432", PGDatabase: meta, PGUser: "postgres", ProjectsPath: t.TempDir()}
			db, err := database.Connect(cfg)
			if err != nil {
				t.Fatal(err)
			}
			pool, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			defer pool.Close()
			var current string
			if err := db.Raw("SELECT current_database()").Scan(&current).Error; err != nil || current != meta {
				t.Fatalf("unexpected catalog %q: %v", current, err)
			}
			db.DisableForeignKeyConstraintWhenMigrating = true
			if err := db.AutoMigrate(&models.DatabaseInstance{}, &models.DatabaseBackup{}); err != nil {
				t.Fatal(err)
			}
			instance := &models.DatabaseInstance{UID: src, Name: src, Username: src, UserID: 1, Engine: engine, Status: models.DBStatusActive}
			if err := db.Create(instance).Error; err != nil {
				t.Fatal(err)
			}
			// Simulate an upgrade with multiple existing snapshots on one database.
			if err := db.Exec("ALTER TABLE database_backups DROP COLUMN scheduled_day, DROP COLUMN dump_sha256").Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Exec("INSERT INTO database_backups (database_instance_id, name, path, status) VALUES (?, 'a', 'a', 'completed'), (?, 'b', 'b', 'completed')", instance.ID, instance.ID).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.AutoMigrate(&models.DatabaseBackup{}); err != nil {
				t.Fatal(err)
			}
			var legacy int64
			if err := db.Model(&models.DatabaseBackup{}).Where("scheduled_day IS NULL").Count(&legacy).Error; err != nil || legacy != 2 {
				t.Fatalf("legacy backups=%d err=%v", legacy, err)
			}
			s := NewDatabaseService(db, cfg)
			enableDailyBackups(t, s, instance, 7)
			cfg.MYSQLRootPassword = "test"
			var calls atomic.Int32
			s.runDatabaseCommand = func(ctx context.Context, in io.Reader, out io.Writer, _ []string, _ string, args ...string) error {
				calls.Add(1)
				// Keep the production dump arguments, replacing only the Docker transport.
				if i := slices.Index(args, "mysqldump"); i >= 0 {
					opts := append([]string{"--no-defaults", "--protocol=socket", "--socket=" + socket}, args[i+1:]...)
					return runNativeDatabaseCommand(ctx, in, out, nil, "mysqldump", opts...)
				}
				return runNativeDatabaseCommand(ctx, in, out, nil, "pg_dump", args[slices.Index(args, "pg_dump")+1:]...)
			}
			results := make(chan error, 2)
			now := time.Now()
			for i := 0; i < 2; i++ {
				go func() { results <- s.runDailyBackups(ctx, func() time.Time { return now }) }()
			}
			for i := 0; i < 2; i++ {
				if err := <-results; err != nil {
					t.Fatal(err)
				}
			}
			var backup models.DatabaseBackup
			if err := db.Where("scheduled_day IS NOT NULL AND status = ?", models.BackupStatusCompleted).First(&backup).Error; err != nil || calls.Load() != 1 {
				t.Fatalf("dump calls=%d err=%v", calls.Load(), err)
			}
			if err := db.Exec("INSERT INTO database_backups (database_instance_id, scheduled_day, name, path) VALUES (?, ?, 'duplicate', 'duplicate')", instance.ID, backup.ScheduledDay).Error; err == nil {
				t.Fatal("database accepted a duplicate daily snapshot")
			}
			// Replay the crash window after rename with a real native dump.
			if err := db.Model(&backup).Updates(map[string]any{"status": models.BackupStatusPending, "size": "0 KB"}).Error; err != nil {
				t.Fatal(err)
			}
			if err := s.runDailyBackups(ctx, func() time.Time { return now }); err != nil {
				t.Fatal(err)
			}
			if err := db.First(&backup, backup.ID).Error; err != nil || backup.Status != models.BackupStatusCompleted || backup.Size == "0 KB" || calls.Load() != 1 {
				t.Fatalf("recovery status=%s size=%s calls=%d err=%v", backup.Status, backup.Size, calls.Load(), err)
			}
			lockCtx, stop := context.WithCancel(ctx)
			err = WithDatabaseCleanupIdentityLock(lockCtx, db, engine, src, src, func(*gorm.DB) error {
				stop()
				return nil
			})
			stop()
			var held int64
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Raw("SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND database = (SELECT oid FROM pg_database WHERE datname = current_database())").Scan(&held).Error; err != nil || held != 0 {
				t.Fatalf("leaked locks=%d err=%v", held, err)
			}
			f, err := os.Open(backup.Path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			restore := exec.CommandContext(ctx, "pg_restore", "--exit-on-error", "-d", dst)
			if engine == "mysql" {
				restore = exec.CommandContext(ctx, "mysql", "--no-defaults", "--protocol=socket", "--socket="+socket, "-uroot", dst)
			}
			restore.Stdin = f
			if out, err := restore.CombinedOutput(); err != nil {
				t.Fatalf("restore: %v %s", err, out)
			}
			if got := query(engine, dst, "SELECT id FROM sample"); got != "42" {
				t.Fatalf("restored %q", got)
			}
		})
	}
}
