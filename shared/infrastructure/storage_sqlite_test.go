package infrastructure

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"

	"github.com/laravel-paas/shared/config"
	"github.com/laravel-paas/shared/models"
)

func testStorageUser() (StorageUser, error) {
	return StorageUser{UID: os.Geteuid(), GID: os.Getegid()}, nil
}

func TestPreparePersistentStorage_SQLiteCreatesFile(t *testing.T) {
	tmpDir := t.TempDir()

	cfg := &config.Config{
		DataPath:         tmpDir,
		HostDataPath:     tmpDir,
		ProjectsPath:     filepath.Join(tmpDir, "projects"),
		HostProjectsPath: filepath.Join(tmpDir, "projects"),
	}

	// nil DB causes GetUserDirName to return "user-1"
	svc := NewStorageService(cfg, nil)

	project := &models.Project{
		UserID:         1,
		Subdomain:      "test-app",
		DatabaseOption: "sqlite",
	}

	if _, err := svc.PreparePersistentStorage(project, testStorageUser, true); err != nil {
		t.Fatal(err)
	}

	// Verify sqlite directory exists
	sqliteDir := filepath.Join(tmpDir, "user-1", "test-app", "storage", "sqlite")
	info, err := os.Stat(sqliteDir)
	if err != nil {
		t.Fatalf("sqlite dir not created: %v", err)
	}
	if !info.IsDir() {
		t.Fatal("sqlite path is not a directory")
	}

	// Verify database.sqlite file exists
	sqliteFile := filepath.Join(sqliteDir, "database.sqlite")
	fInfo, err := os.Stat(sqliteFile)
	if err != nil {
		t.Fatalf("database.sqlite not created: %v", err)
	}
	if fInfo.IsDir() {
		t.Fatal("database.sqlite should be a file, not a directory")
	}

	// Verify permissions
	if fInfo.Mode().Perm() != 0664 {
		t.Errorf("expected file perms 0664, got %o", fInfo.Mode().Perm())
	}
}

func TestPreparePersistentStorage_NonSQLiteSkipsFile(t *testing.T) {
	tmpDir := t.TempDir()

	cfg := &config.Config{
		DataPath:         tmpDir,
		HostDataPath:     tmpDir,
		ProjectsPath:     filepath.Join(tmpDir, "projects"),
		HostProjectsPath: filepath.Join(tmpDir, "projects"),
	}

	svc := NewStorageService(cfg, nil)

	project := &models.Project{
		UserID:         1,
		Subdomain:      "mysql-app",
		DatabaseOption: "new",
	}

	if _, err := svc.PreparePersistentStorage(project, testStorageUser, true); err != nil {
		t.Fatal(err)
	}

	sqliteDir := filepath.Join(tmpDir, "user-1", "mysql-app", "storage", "sqlite")
	if _, err := os.Stat(sqliteDir); err == nil {
		t.Fatal("sqlite dir should not exist for non-sqlite project")
	}
}

func TestPreparePersistentStorage_SQLiteIdempotent(t *testing.T) {
	tmpDir := t.TempDir()

	cfg := &config.Config{
		DataPath:         tmpDir,
		HostDataPath:     tmpDir,
		ProjectsPath:     filepath.Join(tmpDir, "projects"),
		HostProjectsPath: filepath.Join(tmpDir, "projects"),
	}

	svc := NewStorageService(cfg, nil)

	project := &models.Project{
		UserID:         1,
		Subdomain:      "idempotent-app",
		DatabaseOption: "sqlite",
	}

	// Call twice - must not error
	if _, err := svc.PreparePersistentStorage(project, testStorageUser, true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PreparePersistentStorage(project, testStorageUser, true); err != nil {
		t.Fatal(err)
	}

	sqliteFile := filepath.Join(tmpDir, "user-1", "idempotent-app", "storage", "sqlite", "database.sqlite")
	if _, err := os.Stat(sqliteFile); err != nil {
		t.Fatalf("database.sqlite missing after second call: %v", err)
	}
}

func TestPreparePersistentStorage_Success(t *testing.T) {
	tmpDir := t.TempDir()

	cfg := &config.Config{
		DataPath:         tmpDir,
		HostDataPath:     tmpDir,
		ProjectsPath:     filepath.Join(tmpDir, "projects"),
		HostProjectsPath: filepath.Join(tmpDir, "projects"),
	}

	svc := NewStorageService(cfg, nil)

	project := &models.Project{
		UserID:         1,
		Subdomain:      "sqlite-ok",
		DatabaseOption: "sqlite",
	}

	// Pre-create storage path (normally PreparePersistentStorage does this)
	storagePath := filepath.Join(tmpDir, "user-1", "sqlite-ok", "storage")
	if err := os.MkdirAll(storagePath, 0777); err != nil {
		t.Fatal(err)
	}

	_, err := svc.PreparePersistentStorage(project, testStorageUser, true)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	sqliteFile := filepath.Join(storagePath, "sqlite", "database.sqlite")
	fInfo, err := os.Stat(sqliteFile)
	if err != nil {
		t.Fatalf("sqlite file not created: %v", err)
	}
	if fInfo.IsDir() {
		t.Fatal("sqlite file should not be a directory")
	}
	if fInfo.Mode().Perm() != 0664 {
		t.Errorf("expected 0664, got %o", fInfo.Mode().Perm())
	}
}

func TestPreparePersistentStorage_NonSQLiteNoop(t *testing.T) {
	tmpDir := t.TempDir()

	cfg := &config.Config{
		DataPath:         tmpDir,
		HostDataPath:     tmpDir,
		ProjectsPath:     filepath.Join(tmpDir, "projects"),
		HostProjectsPath: filepath.Join(tmpDir, "projects"),
	}

	svc := NewStorageService(cfg, nil)

	project := &models.Project{
		UserID:         1,
		Subdomain:      "mysql-app",
		DatabaseOption: "new",
	}

	_, err := svc.PreparePersistentStorage(project, testStorageUser, true)
	if err != nil {
		t.Fatalf("non-sqlite project should return nil, got: %v", err)
	}
}

func TestPreparePersistentStorage_FailsOnUnwritableParent(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}
	tmpDir := t.TempDir()

	cfg := &config.Config{
		DataPath:         tmpDir,
		HostDataPath:     tmpDir,
		ProjectsPath:     filepath.Join(tmpDir, "projects"),
		HostProjectsPath: filepath.Join(tmpDir, "projects"),
	}

	svc := NewStorageService(cfg, nil)

	project := &models.Project{
		UserID:         1,
		Subdomain:      "broken-app",
		DatabaseOption: "sqlite",
	}

	// Create storage path as a read-only directory to block sqlite dir creation
	storagePath := filepath.Join(tmpDir, "user-1", "broken-app", "storage")
	if err := os.MkdirAll(storagePath, 0777); err != nil {
		t.Fatal(err)
	}
	// Make it unwritable
	if err := os.Chmod(storagePath, 0555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(storagePath, 0755) }() // cleanup

	_, err := svc.PreparePersistentStorage(project, testStorageUser, true)
	if err == nil {
		t.Fatal("expected error when parent is unwritable, got nil")
	}
}

func TestPreparePersistentStorage_FailsWhenPathIsFile(t *testing.T) {
	tmpDir := t.TempDir()

	cfg := &config.Config{
		DataPath:         tmpDir,
		HostDataPath:     tmpDir,
		ProjectsPath:     filepath.Join(tmpDir, "projects"),
		HostProjectsPath: filepath.Join(tmpDir, "projects"),
	}

	svc := NewStorageService(cfg, nil)

	project := &models.Project{
		UserID:         1,
		Subdomain:      "conflict-app",
		DatabaseOption: "sqlite",
	}

	// Create a file at the path where the sqlite directory should be
	storagePath := filepath.Join(tmpDir, "user-1", "conflict-app", "storage")
	if err := os.MkdirAll(storagePath, 0777); err != nil {
		t.Fatal(err)
	}
	// Create a file named "sqlite" which conflicts with the directory
	conflictPath := filepath.Join(storagePath, "sqlite")
	if err := os.WriteFile(conflictPath, []byte("conflict"), 0644); err != nil {
		t.Fatal(err)
	}

	_, err := svc.PreparePersistentStorage(project, testStorageUser, true)
	if err == nil {
		t.Fatal("expected error when sqlite path conflicts with existing file, got nil")
	}
}

func TestPersistentStorageIsolatedConcurrentSync(t *testing.T) {
	base := t.TempDir()
	cfg := &config.Config{DataPath: base, HostDataPath: base, ProjectsPath: t.TempDir()}
	svc := NewStorageService(cfg, nil)
	a := &models.Project{UserID: 1, Subdomain: "a", DatabaseOption: "sqlite"}
	b := &models.Project{UserID: 1, Subdomain: "b", DatabaseOption: "sqlite"}
	type metadata struct {
		uid, gid uint32
		mode     os.FileMode
		hash     [32]byte
	}
	snapshot := func(path string) metadata {
		t.Helper()
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		st := fi.Sys().(*syscall.Stat_t)
		var data []byte
		if !fi.IsDir() {
			data, err = os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
		}
		return metadata{st.Uid, st.Gid, fi.Mode(), sha256.Sum256(data)}
	}
	before := map[string]metadata{}
	for _, p := range []*models.Project{a, b} {
		root, err := svc.PreparePersistentStorage(p, testStorageUser, true)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(root, "public", "upload")
		if err := os.WriteFile(file, []byte("tenant data"), 0600); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{root, filepath.Join(root, "public"), file, filepath.Join(root, "sqlite", "database.sqlite")} {
			if err := os.Chmod(path, 0700); err != nil {
				t.Fatal(err)
			}
			before[path] = snapshot(path)
		}
	}
	source := filepath.Join(cfg.ProjectsPath, "user-1", "b", "storage", "app", "public")
	if err := os.MkdirAll(source, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"upload", "new"} {
		if err := os.WriteFile(filepath.Join(source, name), []byte("new asset"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(base, filepath.Join(source, "outside")); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := svc.PreparePersistentStorage(b, testStorageUser, true); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if _, err := svc.PreparePersistentStorage(b, testStorageUser, true); err != nil {
		t.Fatal(err)
	}
	for path, m := range before {
		if got := snapshot(path); got != m {
			t.Fatalf("changed %s: %+v vs %+v", path, got, m)
		}
	}
	dst := filepath.Join(base, "user-1", "b", "storage", "public")
	if data, err := os.ReadFile(filepath.Join(dst, "new")); err != nil || string(data) != "new asset" {
		t.Fatalf("missing asset %q: %v", data, err)
	}
	if _, err := os.Lstat(filepath.Join(dst, "outside")); !os.IsNotExist(err) {
		t.Fatalf("copied symlink: %v", err)
	}
}

func TestPersistentStorageRejectsSymlinks(t *testing.T) {
	for _, entry := range []string{"user-1", "user-1/b", "user-1/b/storage", "user-1/b/storage/public", "user-1/b/storage/sqlite", "user-1/b/storage/sqlite/database.sqlite", "user-1/b/storage/public/subdir"} {
		t.Run(entry, func(t *testing.T) {
			base, outer := t.TempDir(), t.TempDir()
			cfg := &config.Config{DataPath: base, HostDataPath: base, ProjectsPath: t.TempDir()}
			svc := NewStorageService(cfg, nil)
			path := filepath.Join(base, entry)
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outer, path); err != nil {
				t.Fatal(err)
			}
			source := filepath.Join(cfg.ProjectsPath, "user-1", "b", "storage", "app", "public", "subdir")
			if err := os.MkdirAll(source, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(source, "asset"), []byte("data"), 0644); err != nil {
				t.Fatal(err)
			}
			if _, err := svc.PreparePersistentStorage(&models.Project{UserID: 1, Subdomain: "b", DatabaseOption: "sqlite"}, testStorageUser, true); err == nil {
				t.Fatal("accepted symlink")
			}
			if files, err := os.ReadDir(outer); err != nil || len(files) > 0 {
				t.Fatalf("outside storage changed: %v %v", files, err)
			}
		})
	}
}

func TestStorageConcurrentFirstDeployAfterFailedOwnerLookup(t *testing.T) {
	base := t.TempDir()
	cfg := &config.Config{DataPath: base, HostDataPath: base, ProjectsPath: t.TempDir()}
	svc := NewStorageService(cfg, nil)
	p := &models.Project{UserID: 1, Subdomain: "new", DatabaseOption: "sqlite"}
	_, err := svc.PreparePersistentStorage(p, func() (StorageUser, error) { return StorageUser{}, errors.New("failed lookup") }, true)
	if err == nil {
		t.Fatal("expected failed owner lookup")
	}
	root := filepath.Join(base, "user-1", "new", "storage")
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("failed initialization left a mount")
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := svc.PreparePersistentStorage(p, testStorageUser, true); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	entries, err := os.ReadDir(filepath.Dir(root))
	if err != nil || len(entries) != 1 {
		t.Fatalf("initialization left temporary entries: %v %v", entries, err)
	}
	db, err := os.Stat(filepath.Join(root, "sqlite", "database.sqlite"))
	if err != nil || db.Size() != 0 || db.Mode().Perm() != 0664 {
		t.Fatalf("invalid SQLite: %v %v", db, err)
	}
}
