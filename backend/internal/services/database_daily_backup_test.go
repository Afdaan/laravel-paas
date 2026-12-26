package services

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"testing"
	"time"

	"github.com/laravel-paas/shared/models"
)

func enableDailyBackups(t *testing.T, s *DatabaseService, instance *models.DatabaseInstance, days int) {
	t.Helper()
	s.cfg.BillingEnabled = true
	if err := s.db.AutoMigrate(&models.BillableSpec{}, &models.BillableResource{}); err != nil {
		t.Fatal(err)
	}
	spec := models.BillableSpec{Type: models.BillableTypeDatabase, BackupRetentionDays: &days}
	if err := s.db.Create(&spec).Error; err != nil {
		t.Fatal(err)
	}
	resource := models.BillableResource{Type: spec.Type, UserID: instance.UserID, ResourceID: instance.ID, SpecID: spec.ID, BillingStatus: models.BillableResourceStatusActive}
	if err := s.db.Create(&resource).Error; err != nil {
		t.Fatal(err)
	}
}

func TestDailyBackupLifecycle(t *testing.T) {
	for _, engine := range []string{"mysql", "postgresql"} {
		t.Run(engine, func(t *testing.T) {
			s, instance, project := newDatabaseBackupTestService(t, engine)
			enableDailyBackups(t, s, instance, 2)
			calls := 0
			fail := true
			s.runDatabaseCommand = func(_ context.Context, _ io.Reader, w io.Writer, _ []string, _ string, _ ...string) error {
				calls++
				if fail {
					return errors.New("dump unavailable")
				}
				_, err := io.WriteString(w, "PGDMP MySQL dump")
				return err
			}
			now := time.Date(2026, 12, 24, 17, 0, 0, 0, time.UTC)
			run := func(at time.Time) []models.DatabaseBackup {
				t.Helper()
				if err := s.runDailyBackups(context.Background(), func() time.Time { return at }); err != nil {
					t.Fatal(err)
				}
				backups, days, err := s.ListBackups(project)
				if err != nil || days == nil || *days != 2 {
					t.Fatalf("plan %v: %v", days, err)
				}
				return backups
			}
			first := run(now)
			if len(first) != 1 || first[0].Status != models.BackupStatusFailed {
				t.Fatal(first)
			}
			fail = false
			retry := run(now.Add(time.Hour))
			if len(retry) != 1 || retry[0].Status != models.BackupStatusCompleted || *retry[0].ScheduledDay != "2026-12-25" {
				t.Fatal(retry)
			}
			run(now.Add(2 * time.Hour))
			if calls != 2 {
				t.Fatalf("duplicate daily dump: %d", calls)
			}
			for i := 0; i < 6; i++ {
				if _, err := s.CreateBackup(project); err != nil {
					t.Fatal(err)
				}
			}
			if n := len(run(now.Add(24 * time.Hour))); n != 7 {
				t.Fatalf("expected 5 manual plus 2 daily, got %d", n)
			}
			fail = true
			run(now.Add(48 * time.Hour))
			if _, err := os.Stat(retry[0].Path); err != nil {
				t.Fatal("failed backup pruned a good copy", err)
			}
			fail = false
			if n := len(run(now.Add(49 * time.Hour))); n != 7 {
				t.Fatalf("retention: got %d", n)
			}
			if _, err := os.Stat(retry[0].Path); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("expired daily file remains")
			}
		})
	}
}

func TestDailyBackupEligibility(t *testing.T) {
	s, instance, project := newDatabaseBackupTestService(t, "mysql")
	enableDailyBackups(t, s, instance, 7)
	s.runDatabaseCommand = func(_ context.Context, _ io.Reader, w io.Writer, _ []string, _ string, _ ...string) error {
		_, err := io.WriteString(w, "MySQL dump")
		return err
	}
	now := time.Now()
	checkSkipped := func() {
		t.Helper()
		if err := s.runDailyBackups(context.Background(), func() time.Time { return now }); err != nil {
			t.Fatal(err)
		}
		backups, days, err := s.ListBackups(project)
		if err != nil || len(backups) != 0 || days != nil {
			t.Fatalf("ineligible database: %v %v %v", backups, days, err)
		}
	}
	for _, status := range []string{"suspended", "deleted", "provisioning"} {
		if err := s.db.Model(instance).Update("status", status).Error; err != nil {
			t.Fatal(err)
		}
		checkSkipped()
	}
	if err := s.db.Model(instance).Update("status", models.DBStatusActive).Error; err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"payment_due", "suspended", "deleted"} {
		if err := s.db.Model(&models.BillableResource{}).Where("resource_id = ?", instance.ID).Update("billing_status", status).Error; err != nil {
			t.Fatal(err)
		}
		checkSkipped()
	}
	if err := s.db.Model(&models.BillableResource{}).Where("resource_id = ?", instance.ID).Update("billing_status", "active").Error; err != nil {
		t.Fatal(err)
	}
	if err := s.db.Model(instance).Update("project_id", nil).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.runDailyBackups(context.Background(), func() time.Time { return now }); err != nil {
		t.Fatal(err)
	}
	if err := s.db.Model(instance).Update("project_id", project).Error; err != nil {
		t.Fatal(err)
	}
	backups, _, err := s.ListBackups(project)
	if err != nil || len(backups) != 1 || backups[0].ProjectID != nil {
		t.Fatalf("standalone backup missing: %v %v", backups, err)
	}
	if _, _, err := s.GetDownloadableBackup(project, backups[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.GetDownloadableBackup(project+1, backups[0].ID); err == nil {
		t.Fatal("cross-project access")
	}
}

func TestDailyBackupRestart(t *testing.T) {
	s, instance, project := newDatabaseBackupTestService(t, "postgresql")
	enableDailyBackups(t, s, instance, 7)
	now := time.Now().In(backupZone)
	day := now.Format(time.DateOnly)
	dir, err := s.secureBackupDirectory(instance)
	if err != nil {
		t.Fatal(err)
	}
	b := models.DatabaseBackup{DatabaseInstanceID: instance.ID, Name: "interrupted.dump", Path: dir + "/interrupted.dump", ScheduledDay: &day, Status: models.BackupStatusPending}
	if err := s.db.Create(&b).Error; err != nil {
		t.Fatal(err)
	}
	temp := dir + "/.interrupted.dump.tmp-123"
	other := dir + "/.manual.dump.tmp-123"
	for _, name := range []string{temp, other} {
		if err := os.WriteFile(name, []byte("partial"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s.runDatabaseCommand = func(_ context.Context, _ io.Reader, w io.Writer, _ []string, _ string, _ ...string) error {
		_, err := io.WriteString(w, "PGDMPnew")
		return err
	}
	if err := s.runDailyBackups(context.Background(), func() time.Time { return now }); err != nil {
		t.Fatal(err)
	}
	backups, _, err := s.ListBackups(project)
	if err != nil || len(backups) != 1 || backups[0].Status != models.BackupStatusCompleted {
		t.Fatalf("retry: %v %v", backups, err)
	}
	if _, err := os.Stat(temp); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("partial dump left behind")
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("unrelated file removed", err)
	}
}

func TestDailyBackupPublishedBeforeCrash(t *testing.T) {
	for _, scenario := range []string{"valid", "corrupt", "truncated", "symlink"} {
		t.Run(scenario, func(t *testing.T) {
			s, instance, project := newDatabaseBackupTestService(t, "postgresql")
			enableDailyBackups(t, s, instance, 1)
			now := time.Date(2026, 12, 25, 0, 0, 0, 0, backupZone)
			day := now.Format(time.DateOnly)
			dir, err := s.secureBackupDirectory(instance)
			if err != nil {
				t.Fatal(err)
			}
			b := models.DatabaseBackup{DatabaseInstanceID: instance.ID, Name: "published.dump", DumpSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("PGDMPoriginal"))), Path: dir + "/published.dump", ScheduledDay: &day, Status: models.BackupStatusPending}
			if err := s.db.Create(&b).Error; err != nil {
				t.Fatal(err)
			}
			data := []byte("PGDMPoriginal")
			if scenario == "truncated" {
				data = data[:6]
			}
			if scenario == "corrupt" {
				data = []byte("broken")
			}
			if scenario == "symlink" {
				if err := os.WriteFile(dir+"/other", data, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(dir+"/other", b.Path); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(b.Path, data, 0600); err != nil {
				t.Fatal(err)
			}
			s.runDatabaseCommand = func(context.Context, io.Reader, io.Writer, []string, string, ...string) error {
				t.Error("unexpected replacement dump")
				return errors.New("engine unavailable")
			}
			for i := 0; i < 2; i++ {
				if err := s.runDailyBackups(context.Background(), func() time.Time { return now }); err != nil {
					t.Fatal(err)
				}
			}
			rows, _, err := s.ListBackups(project)
			if err != nil || len(rows) != 1 || rows[0].ID != b.ID {
				t.Fatalf("catalog: %v %v", rows, err)
			}
			if scenario == "valid" {
				if rows[0].Status != models.BackupStatusCompleted || rows[0].Size != formatBackupSize(int64(len(data))) {
					t.Fatalf("not recovered: %v", rows)
				}
			} else if rows[0].Status != models.BackupStatusFailed {
				t.Fatal("invalid snapshot published")
			}
			if got, err := os.ReadFile(b.Path); err != nil || string(got) != string(data) {
				t.Fatal("original file lost", err)
			}
		})
	}
}

func TestDailyBackupClockAndDeletion(t *testing.T) {
	s, instance, project := newDatabaseBackupTestService(t, "mysql")
	enableDailyBackups(t, s, instance, 1)
	calls := 0
	s.runDatabaseCommand = func(_ context.Context, _ io.Reader, w io.Writer, _ []string, _ string, _ ...string) error {
		calls++
		_, err := io.WriteString(w, "MySQL dump")
		return err
	}
	current := time.Date(2026, 12, 31, 16, 59, 59, 0, time.UTC)
	clock := func() time.Time { at := current; current = current.Add(time.Second); return at }
	run := func() []models.DatabaseBackup {
		t.Helper()
		if err := s.runDailyBackups(context.Background(), clock); err != nil {
			t.Fatal(err)
		}
		rows, _, err := s.ListBackups(project)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	rows := run()
	if len(rows) != 1 || *rows[0].ScheduledDay != "2027-01-01" {
		t.Fatalf("wrong WIB day: %v", rows)
	}
	if err := s.DeleteBackup(project, rows[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(rows[0].Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("file remains")
	}
	if _, err := s.GetBackupByID(project, rows[0].ID); err == nil {
		t.Fatal("deleted backup visible")
	}
	for i := 0; i < 2; i++ {
		if len(run()) != 0 || calls != 1 {
			t.Fatal("recreated deleted daily backup")
		}
	}
	current = current.Add(24 * time.Hour)
	if next := run(); len(next) != 1 || calls != 2 || *next[0].ScheduledDay != "2027-01-02" {
		t.Fatal("next day did not run")
	}
}

func TestDailyBackupProjectIsolation(t *testing.T) {
	s, instance, project := newDatabaseBackupTestService(t, "postgresql")
	enableDailyBackups(t, s, instance, 7)
	otherID := project + 1
	other := models.DatabaseInstance{UID: "other", Name: "other", UserID: instance.UserID + 1, ProjectID: &otherID, Engine: "postgresql"}
	if err := s.db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	s.runDatabaseCommand = func(_ context.Context, _ io.Reader, w io.Writer, _ []string, _ string, _ ...string) error {
		_, err := io.WriteString(w, "PGDMPnative")
		return err
	}
	if err := s.runDailyBackups(context.Background(), time.Now); err != nil {
		t.Fatal(err)
	}
	rows, _, err := s.ListBackups(project)
	if err != nil || len(rows) != 1 {
		t.Fatalf("source backups: %v %v", rows, err)
	}
	id := rows[0].ID
	if otherRows, days, err := s.ListBackups(otherID); err != nil || len(otherRows) != 0 || days != nil {
		t.Fatal("other project can see backup or plan", err)
	}
	if _, _, err := s.GetDownloadableBackup(otherID, id); err == nil {
		t.Fatal("cross-project download")
	}
	if err := s.RestoreBackup(otherID, id); err == nil {
		t.Fatal("cross-project restore")
	}
	if err := s.DeleteBackup(otherID, id); err == nil {
		t.Fatal("cross-project delete")
	}
	nextID := project + 2
	if err := s.db.Model(instance).Update("project_id", nextID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetBackupByID(project, id); err == nil {
		t.Fatal("old attachment can read backup")
	}
	if _, _, err := s.GetDownloadableBackup(nextID, id); err != nil {
		t.Fatal(err)
	}
}
