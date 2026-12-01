//go:build integration

package domain

import (
	"fmt"
	"net/url"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/laravel-paas/shared/apperr"
	"github.com/laravel-paas/shared/models"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestCreateDomainRecordPostgresSerializesTombstoneReuse(t *testing.T) {
	db := domainManagementPostgresTestDB(t)
	suffix := uuid.NewString()[:12]

	user := models.User{Email: "domain-race-" + suffix + "@example.test", Password: "test", Name: "Domain Race"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Unscoped().Delete(&user).Error }()

	projects := make([]models.Project, 3)
	for index := range projects {
		projects[index] = models.Project{
			UserID:    user.ID,
			Name:      fmt.Sprintf("Domain Race %d", index),
			GithubURL: "https://github.com/example/domain-race",
			Subdomain: fmt.Sprintf("domain-race-%s-%d", suffix, index),
			UID:       fmt.Sprintf("domain-race-%s-%d", suffix, index),
		}
		if err := db.Create(&projects[index]).Error; err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		for _, project := range projects {
			_ = db.Unscoped().Delete(&project).Error
		}
	}()

	domainName := "race-" + suffix + ".example.test"
	tombstone := models.CustomDomain{
		ProjectID:         projects[0].ID,
		Domain:            domainName,
		Status:            models.DomainStatusDisabled,
		CleanupCheckpoint: "done",
	}
	if err := db.Create(&tombstone).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&tombstone).Error; err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Unscoped().Where("domain = ?", domainName).Delete(&models.CustomDomain{}).Error }()

	type result struct {
		domain *models.CustomDomain
		err    error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	var workers sync.WaitGroup
	for _, projectID := range []uint{projects[1].ID, projects[2].ID} {
		workers.Add(1)
		go func(projectID uint) {
			defer workers.Done()
			<-start
			service := &DomainService{db: db.Session(&gorm.Session{})}
			domain, err := service.createDomainRecord(projectID, domainName)
			results <- result{domain: domain, err: err}
		}(projectID)
	}
	close(start)
	workers.Wait()
	close(results)

	var winner *models.CustomDomain
	conflicts := 0
	for result := range results {
		if result.err == nil {
			if winner != nil {
				t.Fatal("both concurrent registrations succeeded")
			}
			winner = result.domain
			continue
		}
		appErr, ok := result.err.(*apperr.AppError)
		if !ok || appErr.Code != "DNS_CONFLICT" {
			t.Fatalf("concurrent registration error=%#v", result.err)
		}
		conflicts++
	}
	if winner == nil || conflicts != 1 {
		t.Fatalf("winner=%#v conflicts=%d, want one winner and one conflict", winner, conflicts)
	}

	var stored []models.CustomDomain
	if err := db.Unscoped().Where("domain = ?", domainName).Find(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if len(stored) != 1 || stored[0].ID != winner.ID || stored[0].ProjectID != winner.ProjectID {
		t.Fatalf("stored domains=%#v winner=%#v", stored, winner)
	}
}

func domainManagementPostgresTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("BILLING_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("BILLING_TEST_DATABASE_URL not set")
	}
	parsed, err := url.Parse(dsn)
	if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") || parsed.Path != "/runara_billing_test" {
		t.Fatal("BILLING_TEST_DATABASE_URL must target PostgreSQL database runara_billing_test")
	}
	query := parsed.Query()
	if query.Has("dbname") || query.Has("database") {
		t.Fatal("BILLING_TEST_DATABASE_URL must not override database")
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.Project{}, &models.CustomDomain{}, &models.Setting{}); err != nil {
		t.Fatal(err)
	}
	return db
}
