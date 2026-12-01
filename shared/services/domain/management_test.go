package domain

import (
	"fmt"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/laravel-paas/shared/apperr"
	"github.com/laravel-paas/shared/models"
	"gorm.io/gorm"
)

func TestNormalizeCustomDomain(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "normalizes case and whitespace", input: "  WWW.Example.COM  ", want: "www.example.com"},
		{name: "accepts apex domain", input: "example.co.id", want: "example.co.id"},
		{name: "accepts punycode", input: "shop.xn--p1ai", want: "shop.xn--p1ai"},
		{name: "accepts syntactically valid reserved domain", input: "app.example.test", want: "app.example.test"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := normalizeCustomDomain(test.input)
			if err != nil {
				t.Fatalf("normalizeCustomDomain() error = %v", err)
			}
			if got != test.want {
				t.Fatalf("normalizeCustomDomain() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestCreateDomainRecordPreservesExistingOwner(t *testing.T) {
	service, db, projects := newDomainManagementTestService(t, 2)
	created, err := service.createDomainRecord(projects[0].ID, "shared.example.com")
	if err != nil {
		t.Fatal(err)
	}

	_, err = service.createDomainRecord(projects[1].ID, "shared.example.com")
	assertDomainAppError(t, err, "DNS_CONFLICT")

	var stored models.CustomDomain
	if err := db.Unscoped().Where("domain = ?", "shared.example.com").First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.ID != created.ID || stored.ProjectID != projects[0].ID {
		t.Fatalf("stored domain=%#v, want original owner project=%d domain=%d", stored, projects[0].ID, created.ID)
	}
}

func TestCreateDomainRecordRejectsIncompleteCleanup(t *testing.T) {
	service, db, projects := newDomainManagementTestService(t, 2)
	existing := models.CustomDomain{
		ProjectID:         projects[0].ID,
		Domain:            "cleanup.example.com",
		Status:            models.DomainStatusPendingCleanup,
		CleanupCheckpoint: "init",
	}
	if err := db.Create(&existing).Error; err != nil {
		t.Fatal(err)
	}

	_, err := service.createDomainRecord(projects[1].ID, existing.Domain)
	assertDomainAppError(t, err, "DOMAIN_CLEANUP_PENDING")

	var count int64
	if err := db.Unscoped().Model(&models.CustomDomain{}).Where("domain = ?", existing.Domain).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("domain rows=%d, want existing cleanup row preserved", count)
	}
}

func TestCreateDomainRecordReusesCompletedTombstoneSafely(t *testing.T) {
	service, db, projects := newDomainManagementTestService(t, 2)
	tombstone := models.CustomDomain{
		ProjectID:         projects[0].ID,
		Domain:            "reusable.example.com",
		Status:            models.DomainStatusDisabled,
		CleanupCheckpoint: "done",
	}
	if err := db.Create(&tombstone).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&tombstone).Error; err != nil {
		t.Fatal(err)
	}

	created, err := service.createDomainRecord(projects[1].ID, tombstone.Domain)
	if err != nil {
		t.Fatal(err)
	}
	if created.ProjectID != projects[1].ID || created.Status != models.DomainStatusPending {
		t.Fatalf("created domain=%#v", created)
	}

	var rows []models.CustomDomain
	if err := db.Unscoped().Where("domain = ?", tombstone.Domain).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != created.ID {
		t.Fatalf("domain rows=%#v, want only new registration", rows)
	}
}

func TestCreateDomainRecordEnforcesProjectLimit(t *testing.T) {
	service, _, projects := newDomainManagementTestService(t, 1)
	for index := 0; index < 3; index++ {
		if _, err := service.createDomainRecord(projects[0].ID, fmt.Sprintf("app-%d.example.com", index)); err != nil {
			t.Fatal(err)
		}
	}

	_, err := service.createDomainRecord(projects[0].ID, "app-4.example.com")
	assertDomainAppError(t, err, "DOMAIN_LIMIT_REACHED")
}

func TestShouldBypassDomainNetworkChecks(t *testing.T) {
	if !shouldBypassDomainNetworkChecks("local") {
		t.Fatal("local mode must bypass external DNS and health checks")
	}
	for _, appMode := range []string{"docker", "production", ""} {
		if shouldBypassDomainNetworkChecks(appMode) {
			t.Fatalf("app mode %q must not bypass domain ownership checks", appMode)
		}
	}
}

func newDomainManagementTestService(t *testing.T, projectCount int) (*DomainService, *gorm.DB, []models.Project) {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/domain-management.db?_pragma=busy_timeout(5000)"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.Project{}, &models.CustomDomain{}, &models.Setting{}); err != nil {
		t.Fatal(err)
	}

	user := models.User{Email: "domain-test@example.test", Password: "test", Name: "Domain Test"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}

	projects := make([]models.Project, 0, projectCount)
	for index := 0; index < projectCount; index++ {
		project := models.Project{
			UserID:    user.ID,
			Name:      fmt.Sprintf("Domain Project %d", index),
			GithubURL: "https://github.com/example/domain-test",
			Subdomain: fmt.Sprintf("domain-test-%d", index),
			UID:       fmt.Sprintf("domain-test-uid-%d", index),
		}
		if err := db.Create(&project).Error; err != nil {
			t.Fatal(err)
		}
		projects = append(projects, project)
	}

	return &DomainService{db: db}, db, projects
}

func assertDomainAppError(t *testing.T, err error, code string) {
	t.Helper()
	appErr, ok := err.(*apperr.AppError)
	if !ok || appErr.Code != code {
		t.Fatalf("error=%#v, want AppError code=%s", err, code)
	}
}

func TestNormalizeCustomDomainRejectsInvalidHostnames(t *testing.T) {
	longLabel := strings.Repeat("a", 64) + ".com"
	longDomain := strings.Repeat("a.", 126) + "example.com"
	invalidDomains := []string{
		"",
		"numart",
		"https://example.com",
		"example.com/path",
		"example.com:443",
		"*.example.com",
		"example..com",
		"-example.com",
		"example-.com",
		"example.123",
		"127.0.0.1",
		"münchen.example",
		longLabel,
		longDomain,
	}

	for _, domainName := range invalidDomains {
		t.Run(domainName, func(t *testing.T) {
			_, err := normalizeCustomDomain(domainName)
			appErr, ok := err.(*apperr.AppError)
			if !ok || appErr.HTTPStatus != 400 || appErr.Code != "INVALID_DOMAIN" {
				t.Fatalf("normalizeCustomDomain(%q) error = %#v", domainName, err)
			}
		})
	}
}
