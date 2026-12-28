package infrastructure

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/laravel-paas/shared/config"
	"github.com/laravel-paas/shared/models"
)

// treeSnapshot records ownership, mode, timestamps and content of every entry.
func treeSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		st := info.Sys().(*syscall.Stat_t)
		var sum [32]byte
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			sum = sha256.Sum256(data)
		}
		out[path] = fmt.Sprintf("%v|%d|%d|%d|%d|%x", info.Mode(), st.Uid, st.Gid, st.Mtim.Nano(), st.Ctim.Nano(), sum)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// runtimeUser is the caller itself, or a non-root identity when tests run as root so
// the credential switch path is exercised.
func runtimeUser() StorageUser {
	if os.Geteuid() == 0 {
		return StorageUser{UID: 4242, GID: 4242}
	}
	return StorageUser{UID: os.Geteuid(), GID: os.Getegid()}
}

func TestPersistentStorageRejectsInaccessibleExistingEntries(t *testing.T) {
	user := runtimeUser()
	resolve := func() (StorageUser, error) { return user, nil }
	for _, tc := range []struct {
		entry, rel string
		mode       os.FileMode
	}{
		{"storage", "", 0555},
		{"public", "public", 0555},
		{"sqlite", "sqlite", 0555},
		{"database.sqlite", "sqlite/database.sqlite", 0444},
	} {
		t.Run(tc.entry, func(t *testing.T) {
			base := t.TempDir()
			cfg := &config.Config{DataPath: base, HostDataPath: base, ProjectsPath: t.TempDir()}
			svc := NewStorageService(cfg, nil)
			project := &models.Project{UserID: 1, Subdomain: "app", DatabaseOption: "sqlite"}
			root, err := svc.PreparePersistentStorage(project, resolve, true)
			if err != nil {
				t.Fatal(err)
			}
			source := filepath.Join(cfg.ProjectsPath, "user-1", "app", "storage", "app", "public")
			if err := os.MkdirAll(source, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(source, "new"), []byte("asset"), 0644); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(root, tc.rel)
			if err := os.Chmod(target, tc.mode); err != nil { // fixture: simulate an old runtime's mode
				t.Fatal(err)
			}
			before := treeSnapshot(t, root)
			_, err = svc.PreparePersistentStorage(project, resolve, true)
			if err == nil || !strings.Contains(err.Error(), "\""+tc.entry+"\"") {
				t.Fatalf("expected %s rejection, got %v", tc.entry, err)
			}
			if after := treeSnapshot(t, root); len(after) != len(before) {
				t.Fatalf("rejected deploy changed storage: %d vs %d entries", len(after), len(before))
			} else {
				for path, m := range before {
					if after[path] != m {
						t.Fatalf("rejected deploy changed %s", path)
					}
				}
			}
			if err := os.Chmod(target, tc.mode|0220); err != nil {
				t.Fatal(err)
			}
			if _, err := svc.PreparePersistentStorage(project, resolve, true); err != nil {
				t.Fatalf("accessible storage rejected: %v", err)
			}
		})
	}
}

func TestPersistentStorageRestartSkipsSourceAssets(t *testing.T) {
	base := t.TempDir()
	cfg := &config.Config{DataPath: base, HostDataPath: base, ProjectsPath: t.TempDir()}
	svc := NewStorageService(cfg, nil)
	project := &models.Project{UserID: 1, Subdomain: "app"}
	root, err := svc.PreparePersistentStorage(project, testStorageUser, true)
	if err != nil {
		t.Fatal(err)
	}
	docs := filepath.Join(root, "public", "docs")
	if err := os.WriteFile(docs, []byte("old image file"), 0644); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(cfg.ProjectsPath, "user-1", "app", "storage", "app", "public", "docs")
	if err := os.MkdirAll(source, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "guide"), []byte("new"), 0644); err != nil {
		t.Fatal(err)
	}
	before := treeSnapshot(t, root)
	if _, err := svc.PreparePersistentStorage(project, testStorageUser, false); err != nil {
		t.Fatalf("restart must not sync checkout assets: %v", err)
	}
	if _, err := svc.PreparePersistentStorage(project, testStorageUser, true); err == nil {
		t.Fatal("deploy sync should still report the conflict")
	}
	after := treeSnapshot(t, root)
	for path, m := range before {
		if after[path] != m {
			t.Fatalf("changed %s", path)
		}
	}
	if data, err := os.ReadFile(docs); err != nil || string(data) != "old image file" {
		t.Fatalf("existing file damaged: %q %v", data, err)
	}
}
