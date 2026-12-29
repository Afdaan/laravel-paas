package docker

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"

	"github.com/laravel-paas/shared/config"
	"github.com/laravel-paas/shared/infrastructure"
	sharedDocker "github.com/laravel-paas/shared/infrastructure/docker"
	"github.com/laravel-paas/shared/models"
)

// Opt-in: run the test binary as root on the Docker host with both images cached locally.
func TestStorageDocker(t *testing.T) {
	php, nonroot := os.Getenv("RUNARA_TEST_PHP_IMAGE"), os.Getenv("RUNARA_TEST_NONROOT_IMAGE")
	if php == "" || nonroot == "" {
		t.Skip("set RUNARA_TEST_PHP_IMAGE and RUNARA_TEST_NONROOT_IMAGE")
	}
	dir := t.TempDir()
	cfg := &config.Config{DataPath: dir, HostDataPath: dir, ProjectsPath: filepath.Join(dir, "projects")}
	service := &DockerService{storage: infrastructure.NewStorageService(cfg, nil)}
	for _, tc := range []struct{ name, image, framework, database string }{
		{"laravel", php, "Laravel", "sqlite"}, {"nonroot", nonroot, "Node.js", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := &models.Project{UserID: 1, Subdomain: tc.name, Framework: tc.framework, DatabaseOption: tc.database}
			for i := 0; i < 2; i++ {
				path, err := service.prepareStorage(project, tc.image, true)
				if err != nil {
					t.Fatal(err)
				}
				args := []string{"run", "--rm", "--pull=never", "--network=none", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--entrypoint=sh", "-v", path + ":/uploads"}
				check := `test "$(id -u)" != 0; cd /uploads/public; echo ok > first; mv first second; test "$(cat second)" = ok; rm second`
				if tc.database == "sqlite" {
					args = append(args, "--user", "www-data", "-v", filepath.Join(path, "sqlite/database.sqlite")+":/var/www/html/database/database.sqlite")
					check += `; php -r '$db=new PDO("sqlite:/var/www/html/database/database.sqlite"); $db->exec("create table if not exists checks (n integer)"); $db->exec("insert into checks values (1)");'`
				}
				if i == 0 {
					if err := exec.Command("docker", append(args, tc.image, "-c", "exit 1")...).Run(); err == nil {
						t.Fatal("expected failed startup")
					}
					continue
				}
				if output, err := exec.Command("docker", append(args, tc.image, "-ec", check)...).CombinedOutput(); err != nil {
					t.Fatalf("upload failed: %v: %s", err, output)
				}
			}
		})
	}
}

// Opt-in, same requirements as TestStorageDocker. Storage written by the non-root image
// must be refused to an image whose numeric USER conflicts, before any container starts.
func TestStorageDockerRejectsConflictingUID(t *testing.T) {
	nonroot := os.Getenv("RUNARA_TEST_NONROOT_IMAGE")
	if nonroot == "" {
		t.Skip("set RUNARA_TEST_NONROOT_IMAGE")
	}
	if os.Geteuid() != 0 {
		t.Fatal("run as root: the access check assumes the image UID")
	}
	docker := func(args ...string) (string, error) {
		out, err := exec.Command("docker", args...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	sub := fmt.Sprintf("runara-test-conflict-%d", os.Getpid())
	project := &models.Project{UserID: 1, Subdomain: sub, Framework: "Node.js", DatabaseOption: "sqlite", LastCommitHash: strings.Repeat("c", 40)}
	owner, err := storageUser(project, nonroot)
	if err != nil || owner.UID <= 0 {
		t.Fatalf("non-root image required: %+v %v", owner, err)
	}
	// Derive the conflicting image without running it; the tag is what rollback would start.
	tag := fmt.Sprintf("paas-%s:%s", sub, project.LastCommitHash)
	id, err := docker("create", "--pull=never", "--network=none", nonroot, "true")
	if err != nil {
		t.Fatal(id)
	}
	defer func() {
		if out, err := docker("rm", "-v", id); err != nil {
			t.Errorf("Docker cleanup failed: %v: %s", err, out)
		}
	}()
	conflict := fmt.Sprintf("%d:%d", owner.UID+1, owner.UID+1)
	if out, err := docker("commit", "--change", "USER "+conflict, id, tag); err != nil {
		t.Fatal(out)
	}
	defer func() {
		if out, err := docker("rmi", "-f", tag); err != nil {
			t.Errorf("Docker cleanup failed: %v: %s", err, out)
		}
	}()

	dir := t.TempDir()
	cfg := &config.Config{DataPath: dir, HostDataPath: dir, ProjectsPath: filepath.Join(dir, "projects")}
	storage := infrastructure.NewStorageService(cfg, nil)
	service := &DockerService{DockerService: sharedDocker.NewDockerService(cfg, storage, nil), cfg: cfg, storage: storage}
	path, err := service.prepareStorage(project, nonroot, true)
	if err != nil {
		t.Fatal(err)
	}
	write := func(image, name string) error {
		_, err := docker("run", "--rm", "--pull=never", "--network=none", "--cap-drop=ALL", "--security-opt=no-new-privileges",
			"--entrypoint=sh", "-v", path+":/uploads", image, "-ec", "echo data > /uploads/public/"+name)
		return err
	}
	if err := write(nonroot, "old"); err != nil {
		t.Fatalf("owner image cannot write: %v", err)
	}
	before := dataSnapshot(t, dir)

	if _, err := service.StartExistingImage(project, "example.test", true); err == nil || !strings.Contains(err.Error(), "persistent storage") {
		t.Fatalf("rollback to conflicting UID must be refused by the storage check: %v", err)
	}
	if _, err := service.prepareStorage(project, tag, true); err == nil {
		t.Fatal("deploy of conflicting UID must be refused")
	}
	if out, _ := docker("ps", "-aq", "--filter", "name=paas-project-"+sub); out != "" {
		t.Fatalf("container started despite refusal: %s", out)
	}
	if after := dataSnapshot(t, dir); !reflect.DeepEqual(after, before) {
		t.Fatalf("refused rollout changed storage metadata")
	}
	if err := write(tag, "conflict"); err == nil {
		t.Fatal("check refused an image that can write")
	}

	if _, err := service.prepareStorage(project, nonroot, false); err != nil {
		t.Fatalf("owner image rejected: %v", err)
	}
	if err := write(nonroot, "new"); err != nil {
		t.Fatalf("owner image cannot write after refusal: %v", err)
	}
}

func dataSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, _ fs.DirEntry, err error) error {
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

func TestArtisanCommandsExcludePersistentMount(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "commands")
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\necho \"$*\" >>\"$LOG\"\necho 123\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("LOG", log)
	id := "test"
	p := &models.Project{ContainerID: &id, Framework: "Laravel"}
	s := &DockerService{}
	if _, err := s.RunMigrations(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ExecProjectCommand(p, "migrate"); err != nil {
		t.Fatal(err)
	}
	if _, err := (&sharedDocker.DockerService{}).ExecProjectCommand(p, "php artisan migrate"); err != nil {
		t.Fatal(err)
	}
	commands, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(commands), "chown -R www-data:www-data storage/framework storage/logs bootstrap/cache") != 3 || strings.Contains(string(commands), " storage ") || strings.Contains(string(commands), "storage/app") {
		t.Fatal(string(commands))
	}
}

func TestStorageUserReadsImageWithoutStartingContainer(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FIXTURE", dir)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("IMAGE_USER", "1234:56")
	if err := os.WriteFile(filepath.Join(dir, "passwd"), []byte("www-data:x:4123:123::/:/bin/sh\napp:x:2000:2001::/:/bin/sh\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "group"), []byte("www-data:x:123:\nshared:x:300:app,www-data\nstaff:x:50:\n"), 0600); err != nil {
		t.Fatal(err)
	}
	fake := `#!/bin/sh
case "$1" in
image) echo "$IMAGE_USER";;
create) echo temp;;
cp) tar -C "$FIXTURE" -cf - "${2##*/}";;
rm) touch "$FIXTURE/removed";;
*) exit 1;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(fake), 0755); err != nil {
		t.Fatal(err)
	}
	node := &models.Project{Framework: "Node.js"}
	for _, tc := range []struct {
		user    string
		project *models.Project
		want    infrastructure.StorageUser
	}{
		{"1234:56", node, infrastructure.StorageUser{UID: 1234, GID: 56}},
		{"", &models.Project{Framework: "Laravel"}, infrastructure.StorageUser{UID: 4123, GID: 123, Groups: []int{300}}},
		{"2000", node, infrastructure.StorageUser{UID: 2000, GID: 2001, Groups: []int{300}}},
		{"app:staff", node, infrastructure.StorageUser{UID: 2000, GID: 50}},
		{"3000", node, infrastructure.StorageUser{UID: 3000, GID: 0}},
		{"root", node, infrastructure.StorageUser{UID: -1}},
	} {
		t.Setenv("IMAGE_USER", tc.user)
		got, err := storageUser(tc.project, "fixture")
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%q: got %+v %v, want %+v", tc.user, got, err, tc.want)
		}
	}
	for _, user := range []string{"missing", "app:missing"} {
		t.Setenv("IMAGE_USER", user)
		if _, err := storageUser(node, "fixture"); err == nil {
			t.Fatalf("%q: unknown user or group accepted", user)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "removed")); err != nil {
		t.Fatal(err)
	}
}
