package services

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/laravel-paas/shared/models"
	"gorm.io/gorm"
)

var backupZone = time.FixedZone("WIB", 7*60*60)

type dailyBackupTarget struct {
	ID                     uint
	Engine, Name, Username string
	RetentionDays          int
}

// Use the subscribed spec version even when it is no longer sold.
func dailyBackupTargets(db *gorm.DB) *gorm.DB {
	return db.Table("database_instances AS d").
		Select("d.id, d.engine, d.name, d.username, s.backup_retention_days AS retention_days").
		Joins("JOIN billable_resources AS r ON r.resource_id = d.id AND r.user_id = d.user_id AND r.type = ?", models.BillableTypeDatabase).
		Joins("JOIN billable_specs AS s ON s.id = r.spec_id AND s.type = r.type").
		Where("d.status = ? AND r.billing_status = ? AND s.backup_retention_days BETWEEN 1 AND 3650", models.DBStatusActive, models.BillableResourceStatusActive)
}

// Run at startup and on the hour, including midnight WIB. Only retry today's missing dumps.
func (s *DatabaseService) RunDailyBackups(ctx context.Context) {
	for ctx.Err() == nil {
		start := time.Now()
		if err := s.runDailyBackups(ctx, time.Now); err != nil && ctx.Err() == nil {
			slog.Error("Daily database backup sweep failed", "error", err)
		}
		timer := time.NewTimer(time.Until(start.Truncate(time.Hour).Add(time.Hour)))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (s *DatabaseService) runDailyBackups(ctx context.Context, clock func() time.Time) error {
	day := clock().In(backupZone).Format(time.DateOnly)
	var targets []dailyBackupTarget
	if err := dailyBackupTargets(s.db.WithContext(ctx)).
		Where("NOT EXISTS (SELECT 1 FROM database_backups b WHERE b.database_instance_id = d.id AND b.scheduled_day = ? AND b.status IN ?)", day, []models.DatabaseBackupStatus{models.BackupStatusCompleted, models.BackupStatusDeleted}).
		Order("d.id").Scan(&targets).Error; err != nil {
		return err
	}
	// Serial dumps limit disk and database pressure.
	for _, target := range targets {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		jobCtx, cancel := context.WithTimeout(ctx, databaseBackupOperationTimeout)
		err := WithDatabaseCleanupIdentityLock(jobCtx, s.db, target.Engine, target.Name, target.Username, func(db *gorm.DB) error {
			return s.dailyBackupLocked(jobCtx, db, target, clock().In(backupZone))
		})
		cancel()
		if err != nil {
			slog.Error("Daily database backup failed", "database_id", target.ID, "sweep_day", day, "error", err)
		}
	}
	return nil
}

func (s *DatabaseService) dailyBackupLocked(ctx context.Context, db *gorm.DB, target dailyBackupTarget, now time.Time) error {
	var current dailyBackupTarget
	if err := dailyBackupTargets(db).Where("d.id = ?", target.ID).Scan(&current).Error; err != nil {
		return err
	}
	if current.ID == 0 || current.Engine != target.Engine || current.Name != target.Name || current.Username != target.Username {
		return nil
	}
	var instance models.DatabaseInstance
	if err := db.First(&instance, current.ID).Error; err != nil {
		return err
	}

	day := now.Format(time.DateOnly)
	if err := s.reconcileInterruptedDumps(db, &instance); err != nil {
		return err
	}
	var prior models.DatabaseBackup
	if err := db.Where("database_instance_id = ? AND scheduled_day = ?", instance.ID, day).Find(&prior).Error; err != nil {
		return err
	}
	switch prior.Status {
	case models.BackupStatusDeleted:
		return nil
	case models.BackupStatusFailed:
		// Do not overwrite or remove an unexpected final file on retry.
		if _, err := os.Lstat(prior.Path); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("backup %d requires manual inspection", prior.ID)
		}
		if err := db.Delete(&prior).Error; err != nil {
			return err
		}
	}
	if prior.ID == 0 || prior.Status == models.BackupStatusFailed {
		if _, err := s.createBackupLocked(ctx, db, &instance, &day); err != nil {
			return err
		}
	} else if prior.Status != models.BackupStatusCompleted {
		return fmt.Errorf("unexpected daily backup state %q", prior.Status)
	}

	// Prune only after a replacement has been published. NULL excludes manual and recovery snapshots.
	cutoff := now.AddDate(0, 0, 1-current.RetentionDays).Format(time.DateOnly)
	var expired []models.DatabaseBackup
	if err := db.Where("database_instance_id = ? AND scheduled_day < ? AND status = ?", instance.ID, day, models.BackupStatusDeleted).Delete(&models.DatabaseBackup{}).Error; err != nil {
		return err
	}
	if err := db.Where("database_instance_id = ? AND scheduled_day < ?", instance.ID, cutoff).Find(&expired).Error; err != nil {
		return err
	}
	for i := range expired {
		if expired[i].Status != models.BackupStatusCompleted {
			if _, err := os.Lstat(expired[i].Path); !errors.Is(err, os.ErrNotExist) {
				continue
			}
		}
		if err := s.deleteBackupLocked(db, &instance, &expired[i], false); err != nil {
			slog.Warn("Daily backup retention failed", "backup_id", expired[i].ID, "error", err)
		}
	}
	return nil
}

// Under the identity lock, pending daily rows can only belong to interrupted writers.
func (s *DatabaseService) reconcileInterruptedDumps(db *gorm.DB, instance *models.DatabaseInstance) error {
	var pending []models.DatabaseBackup
	if err := db.Where("database_instance_id = ? AND scheduled_day IS NOT NULL AND status = ?", instance.ID, models.BackupStatusPending).Find(&pending).Error; err != nil || len(pending) == 0 {
		return err
	}
	dir, err := s.secureBackupDirectory(instance)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, backup := range pending {
		// An atomic rename may have succeeded just before a crash. Recover the original snapshot.
		if backup.Name == "" || filepath.Base(backup.Name) != backup.Name || backup.Path != filepath.Join(dir, backup.Name) {
			return fmt.Errorf("unexpected path for interrupted backup %d", backup.ID)
		}
		path, pathErr := s.validatedBackupPath(instance, backup.Path)
		if pathErr == nil && validateNativeBackupFile(instance.Engine, path) == nil && matchesDumpDigest(path, backup.DumpSHA256) {
			if err := finalizeBackup(db, &backup); err != nil {
				return err
			}
			continue
		}

		for _, entry := range entries {
			if entry.Type().IsRegular() && strings.HasPrefix(entry.Name(), "."+backup.Name+".tmp-") {
				if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil {
					return err
				}
			}
		}
		if err := db.Model(&backup).Update("status", models.BackupStatusFailed).Error; err != nil {
			return err
		}
	}
	return nil
}

func matchesDumpDigest(path, expected string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	digest := sha256.New()
	_, err = io.Copy(digest, file)
	return err == nil && fmt.Sprintf("%x", digest.Sum(nil)) == expected
}
