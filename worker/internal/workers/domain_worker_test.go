package workers

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/laravel-paas/shared/models"
	"gorm.io/gorm"
)

func TestCleanupDomainCandidatesIncludesRetryableTombstones(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/domain-worker?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.Project{}, &models.CustomDomain{}); err != nil {
		t.Fatal(err)
	}

	user := models.User{Email: "domain-worker@example.test", Password: "test", Name: "Domain Worker"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	project := models.Project{UserID: user.ID, Name: "Domain Worker", GithubURL: "https://github.com/example/domain-worker", Subdomain: "domain-worker", UID: "domain-worker"}
	if err := db.Create(&project).Error; err != nil {
		t.Fatal(err)
	}

	rows := []models.CustomDomain{
		{ProjectID: project.ID, Domain: "pending.example.com", Status: models.DomainStatusPendingCleanup, CleanupCheckpoint: "init"},
		{ProjectID: project.ID, Domain: "retry.example.com", Status: models.DomainStatusDisabled, CleanupCheckpoint: "done"},
		{ProjectID: project.ID, Domain: "disabled.example.com", Status: models.DomainStatusDisabled, CleanupCheckpoint: "init"},
		{ProjectID: project.ID, Domain: "active.example.com", Status: models.DomainStatusActive, CleanupCheckpoint: "done"},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}

	softDeleted := models.CustomDomain{ProjectID: project.ID, Domain: "deleted.example.com", Status: models.DomainStatusDisabled, CleanupCheckpoint: "done"}
	if err := db.Create(&softDeleted).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&softDeleted).Error; err != nil {
		t.Fatal(err)
	}

	var candidates []models.CustomDomain
	if err := cleanupDomainCandidates(db, 0, 50).Find(&candidates).Error; err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 2 || candidates[0].ID != rows[0].ID || candidates[1].ID != rows[1].ID {
		t.Fatalf("cleanup candidates=%#v, want pending cleanup and failed tombstone retry", candidates)
	}

	candidates = nil
	if err := cleanupDomainCandidates(db, rows[0].ID, 50).Find(&candidates).Error; err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || candidates[0].ID != rows[1].ID {
		t.Fatalf("cursor candidates=%#v, want only domain after ID %d", candidates, rows[0].ID)
	}
}
