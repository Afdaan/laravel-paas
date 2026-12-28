package infrastructure

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/laravel-paas/shared/config"
	"github.com/laravel-paas/shared/models"
	"golang.org/x/sys/unix"
	"gorm.io/gorm"
)

type StorageService struct {
	cfg *config.Config
	db  *gorm.DB
}

func NewStorageService(cfg *config.Config, db *gorm.DB) *StorageService {
	return &StorageService{cfg: cfg, db: db}
}

// StorageUser is the identity a container uses to write persistent storage.
// UID < 0 means root.
type StorageUser struct {
	UID, GID int
	Groups   []int
}

// PreparePersistentStorage initializes only missing entries. Existing tenant data
// may be owned by a different runtime and must not be repaired during a deploy;
// instead the runtime user's access is verified before the container is started.
// syncAssets copies new files from the current checkout and must only be set when
// the image being started was built from that checkout.
func (s *StorageService) PreparePersistentStorage(project *models.Project, resolveUser func() (StorageUser, error), syncAssets bool) (string, error) {
	if project == nil || !filepath.IsLocal(project.Subdomain) || filepath.Base(project.Subdomain) != project.Subdomain || project.Subdomain == "." {
		return "", fmt.Errorf("invalid project storage path")
	}
	user := models.GetUserDirName(s.db, project.UserID)
	rel := filepath.Join(user, project.Subdomain, "storage")
	if err := os.MkdirAll(s.cfg.DataPath, 0755); err != nil {
		return "", err
	}
	base, err := os.OpenFile(s.cfg.DataPath, os.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return "", err
	}
	defer base.Close()
	platform := storageInit{stage: fdPath(base)}
	parent, err := platform.dir(base, user)
	if err != nil {
		return "", err
	}
	defer parent.Close()
	dir, err := platform.dir(parent, project.Subdomain)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	tenant := storageInit{stage: fdPath(dir), user: sync.OnceValues(resolveUser)}
	root, err := tenant.dir(dir, "storage")
	if err != nil {
		return "", err
	}
	defer root.Close()
	public, err := tenant.dir(root, "public")
	if err != nil {
		return "", err
	}
	defer public.Close()
	checks := []accessCheck{{"storage", root, rwx}, {"public", public, rwx}}
	if project.DatabaseOption == "sqlite" {
		db, err := tenant.dir(root, "sqlite")
		if err != nil {
			return "", err
		}
		defer db.Close()
		if err := tenant.addFile(db, "database.sqlite", nil); err != nil {
			return "", fmt.Errorf("prepare SQLite file: %w", err)
		}
		file, err := openRegular(db, "database.sqlite")
		if err != nil {
			return "", fmt.Errorf("prepare SQLite file: %w", err)
		}
		defer file.Close()
		checks = append(checks, accessCheck{"sqlite", db, rwx}, accessCheck{"database.sqlite", file, unix.R_OK | unix.W_OK})
	}
	owner, err := tenant.user()
	if err != nil {
		return "", fmt.Errorf("resolve storage owner: %w", err)
	}
	if err := verifyAccess(owner, checks); err != nil {
		return "", err
	}
	if !syncAssets {
		return filepath.Join(s.cfg.HostDataPath, rel), nil
	}
	source := filepath.Join(s.cfg.ProjectsPath, rel, "app")
	assets, err := unix.Openat2(unix.AT_FDCWD, source, &unix.OpenHow{
		Flags: unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_NO_SYMLINKS,
	})
	if err == nil {
		src := os.NewFile(uintptr(assets), source)
		defer src.Close()
		if err := tenant.syncAssets(src, root); err != nil {
			return "", fmt.Errorf("sync storage assets: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("open storage assets: %w", err)
	}
	return filepath.Join(s.cfg.HostDataPath, rel), nil
}

// Anchor each operation to its opened parent, including inside a live bind mount.
func fdPath(dir *os.File) string { return fmt.Sprintf("/proc/self/fd/%d", dir.Fd()) }

// Stage outside the tenant mount, then publish only if the destination is
// still absent. A racing deployment never sees a partially initialized entry.
type storageInit struct {
	stage string
	user  func() (StorageUser, error)
}

func (s storageInit) dir(parent *os.File, name string) (*os.File, error) {
	path := filepath.Join(fdPath(parent), name)
	const flags = os.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW
	if dir, err := os.OpenFile(path, flags, 0); !os.IsNotExist(err) {
		return dir, err
	}
	tmp, err := os.MkdirTemp(s.stage, ".runara-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp)
	if err := s.publish(tmp, path, 0755); err != nil {
		return nil, err
	}
	return os.OpenFile(path, flags, 0)
}

func (s storageInit) publish(tmp, path string, mode os.FileMode) error {
	if err := os.Chmod(tmp, mode); err != nil {
		return err
	}
	if s.user != nil {
		user, err := s.user()
		if err != nil {
			return fmt.Errorf("resolve storage owner: %w", err)
		}
		if err := os.Chown(tmp, user.UID, -1); err != nil {
			return err
		}
	}
	err := unix.Renameat2(unix.AT_FDCWD, tmp, unix.AT_FDCWD, path, unix.RENAME_NOREPLACE)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	return err
}

func (s storageInit) addFile(dst *os.File, name string, src io.Reader) error {
	path := filepath.Join(fdPath(dst), name)
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		tmp, err := os.CreateTemp(s.stage, ".runara-*")
		if err != nil {
			return err
		}
		defer os.Remove(tmp.Name())
		if src != nil {
			if _, err := io.Copy(tmp, src); err != nil {
				tmp.Close()
				return err
			}
		}
		if err := tmp.Close(); err != nil {
			return err
		}
		if err := s.publish(tmp.Name(), path, 0664); err != nil {
			return err
		}
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("storage entry %q is not a regular file", name)
	}
	return nil
}

const rwx = unix.R_OK | unix.W_OK | unix.X_OK

type accessCheck struct {
	name string
	file *os.File
	mode uint32
}

// openRegular pins a regular file without following symlinks or opening its data.
func openRegular(dir *os.File, name string) (*os.File, error) {
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), name)
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil || st.Mode&unix.S_IFMT != unix.S_IFREG {
		file.Close()
		return nil, fmt.Errorf("storage entry %q is not a regular file", name)
	}
	return file, nil
}

// verifyAccess asks the kernel whether the runtime identity may use each pinned
// entry. It checks DAC, ACLs, read-only mounts and immutable flags without writing
// or changing metadata. Checks run on already opened entries, so a racing rename or
// symlink cannot redirect them.
func verifyAccess(user StorageUser, checks []accessCheck) error {
	if user.UID < 0 {
		return nil // root bypasses file permissions
	}
	done := make(chan error, 1)
	go func() {
		if user.UID != os.Geteuid() || user.GID != os.Getegid() {
			// Credentials below are per thread. Never unlock: the thread exits with
			// this goroutine, so no other goroutine runs with them.
			runtime.LockOSThread()
			if err := assumeStorageUser(user); err != nil {
				done <- err
				return
			}
		}
		for _, c := range checks {
			if err := unix.Faccessat2(int(c.file.Fd()), "", c.mode, unix.AT_EACCESS|unix.AT_EMPTY_PATH); err != nil {
				done <- fmt.Errorf("storage entry %q is not accessible to runtime UID %d: %w", c.name, user.UID, err)
				return
			}
		}
		done <- nil
	}()
	return <-done
}

func assumeStorageUser(user StorageUser) error {
	if err := unix.Setgroups(user.Groups); err != nil {
		return fmt.Errorf("cannot assume runtime groups: %w", err)
	}
	_, _ = unix.SetfsgidRetGid(user.GID)
	_, _ = unix.SetfsuidRetUid(user.UID)
	// An invalid ID leaves the value unchanged and returns the current one.
	gid, _ := unix.SetfsgidRetGid(-1)
	uid, _ := unix.SetfsuidRetUid(-1)
	if uid != user.UID || gid != user.GID {
		return fmt.Errorf("cannot assume runtime UID %d GID %d", user.UID, user.GID)
	}
	return nil
}

func (s storageInit) syncAssets(src, dst *os.File) error {
	entries, err := src.ReadDir(-1)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() && !entry.Type().IsRegular() {
			continue
		}
		name := entry.Name()
		input, err := os.OpenFile(filepath.Join(fdPath(src), name), os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			var child *os.File
			child, err = s.dir(dst, name)
			if err == nil {
				err = s.syncAssets(input, child)
				child.Close()
			}
		} else {
			err = s.addFile(dst, name, input)
		}
		input.Close()
		if err != nil {
			return fmt.Errorf("asset %q: %w", name, err)
		}
	}
	return nil
}

// GetProjectsHostPath returns the project path as seen by the Host OS
func (s *StorageService) GetProjectsHostPath(userID uint, subdomain string) string {
	return filepath.Join(s.cfg.HostProjectsPath, models.GetUserDirName(s.db, userID), subdomain)
}

// CleanupPersistentData removes project storage folders.
func (s *StorageService) CleanupPersistentData(project *models.Project) error {
	if project == nil {
		return fmt.Errorf("project is required")
	}
	path := filepath.Join(s.cfg.DataPath, models.GetUserDirName(s.db, project.UserID), project.Subdomain)
	slog.Info("Cleaning up persistent data", "path", path)
	if err := os.RemoveAll(path); err != nil {
		return fmt.Errorf("remove persistent data %q: %w", path, err)
	}
	return nil
}

// CopyFile helper for general file copying
func (s *StorageService) CopyFile(src, dst string) error {
	sourceFile, err := os.Open(src)
	if err != nil {
		return err
	}
	defer sourceFile.Close()

	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return fmt.Errorf("failed to create destination directory: %w", err)
	}

	destFile, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer destFile.Close()

	_, err = io.Copy(destFile, sourceFile)
	return err
}

// GetEnvFile reads the .env file for a project
func (s *StorageService) GetEnvFile(userID uint, subdomain string) (string, error) {
	projectPath := filepath.Join(s.cfg.ProjectsPath, models.GetUserDirName(s.db, userID), subdomain)
	content, err := os.ReadFile(filepath.Join(projectPath, ".env"))
	if err != nil {
		return "", err
	}
	return string(content), nil
}

// SaveEnvFile updates the .env file for a project using an atomic write pattern (write temp -> fsync -> rename)
func (s *StorageService) SaveEnvFile(userID uint, subdomain, content string) error {
	projectPath := filepath.Join(s.cfg.ProjectsPath, models.GetUserDirName(s.db, userID), subdomain)
	envPath := filepath.Join(projectPath, ".env")
	tempPath := envPath + ".tmp"

	// Ensure parent directory exists
	if err := os.MkdirAll(projectPath, 0755); err != nil {
		return err
	}

	f, err := os.OpenFile(tempPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	defer os.Remove(tempPath)

	if _, err := f.Write([]byte(content)); err != nil {
		f.Close()
		return err
	}

	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	f.Close()

	return os.Rename(tempPath, envPath)
}
