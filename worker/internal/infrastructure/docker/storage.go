package docker

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/laravel-paas/shared/infrastructure"
	"github.com/laravel-paas/shared/models"
	"github.com/laravel-paas/shared/pkg/utils"
)

// prepareStorage verifies the image's runtime user can use persistent storage before
// any container starts. syncAssets is only for images built from the current checkout.
func (s *DockerService) prepareStorage(project *models.Project, image string, syncAssets bool) (string, error) {
	resolve := func() (infrastructure.StorageUser, error) { return storageUser(project, image) }
	path, err := s.storage.PreparePersistentStorage(project, resolve, syncAssets)
	if err != nil {
		slog.Error("Persistent storage preparation failed", "projectID", project.ID, "image", image, "syncAssets", syncAssets, "error", err)
		return "", fmt.Errorf("could not prepare persistent storage, check file permissions and image user")
	}
	return path, nil
}

// storageUser resolves the identity the runtime writes storage with, following Docker's
// USER rules. Managed Laravel uses PHP-FPM's www-data even when the image starts as root.
// Image files are copied from a created, never started container.
func storageUser(project *models.Project, image string) (infrastructure.StorageUser, error) {
	spec := "www-data"
	if project.Framework != "Laravel" {
		res, err := utils.Run(10*time.Second, "docker", "image", "inspect", "--format", "{{.Config.User}}", image)
		if err != nil {
			return infrastructure.StorageUser{}, err
		}
		spec = strings.TrimSpace(res.Stdout)
	}
	name, group, _ := strings.Cut(spec, ":")
	if name == "" || name == "root" || name == "0" {
		return infrastructure.StorageUser{UID: -1}, nil
	}
	uid, uidErr := parseID(name)
	gid, gidErr := parseID(group)
	if uidErr == nil && gidErr == nil {
		return infrastructure.StorageUser{UID: uid, GID: gid}, nil
	}

	res, err := utils.Run(20*time.Second, "docker", "create", "--pull=never", "--network=none", image, "true")
	if err != nil {
		return infrastructure.StorageUser{}, err
	}
	id := strings.TrimSpace(res.Stdout)
	defer func() { _ = utils.RunSilent(10*time.Second, "docker", "rm", "-v", id) }()

	passwd, err := imageFile(id, "/etc/passwd")
	if err != nil {
		return infrastructure.StorageUser{}, err
	}
	user := infrastructure.StorageUser{UID: uid} // Docker uses GID 0 for unknown numeric users.
	login, found := "", false
	for _, f := range colonRecords(passwd, 7) {
		if (uidErr == nil && f[2] == name) || (uidErr != nil && f[0] == name) {
			if user.UID, err = parseID(f[2]); err == nil {
				user.GID, err = parseID(f[3])
			}
			if err != nil {
				return infrastructure.StorageUser{}, fmt.Errorf("invalid image passwd entry for %q", name)
			}
			login, found = f[0], true
			break
		}
	}
	if !found && uidErr != nil {
		return infrastructure.StorageUser{}, fmt.Errorf("storage user %q not found in image", name)
	}
	if gidErr == nil {
		user.GID = gid
		return user, nil
	}
	if group == "" && !found {
		return user, nil
	}
	groups, err := imageFile(id, "/etc/group")
	if err != nil {
		return infrastructure.StorageUser{}, err
	}
	for _, f := range colonRecords(groups, 4) {
		groupID, err := parseID(f[2])
		if err != nil {
			continue
		}
		if group != "" {
			if f[0] == group {
				user.GID = groupID
				return user, nil
			}
			continue
		}
		// Supplementary groups apply only when USER names no group.
		for _, member := range strings.Split(f[3], ",") {
			if member == login {
				user.Groups = append(user.Groups, groupID)
				break
			}
		}
	}
	if group != "" {
		return infrastructure.StorageUser{}, fmt.Errorf("storage group %q not found in image", group)
	}
	return user, nil
}

func parseID(value string) (int, error) {
	id, err := strconv.ParseUint(value, 10, 31)
	return int(id), err
}

func colonRecords(data []byte, fields int) [][]string {
	var records [][]string
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		if f := strings.SplitN(scanner.Text(), ":", fields); len(f) == fields {
			records = append(records, f)
		}
	}
	return records
}

// imageFile reads a small regular file from a created container without starting it.
func imageFile(id, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "cp", id+":"+path, "-")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	reader := tar.NewReader(out)
	header, err := reader.Next()
	if err != nil || header.Typeflag != tar.TypeReg || header.Size > 1<<20 {
		return nil, fmt.Errorf("cannot read image %s", path)
	}
	return io.ReadAll(io.LimitReader(reader, 1<<20))
}

func projectStorageArgs(path, database string) []string {
	args := []string{
		"-v", path + ":/var/www/html/storage/app",
		"-v", path + ":/app/storage/app",
		"-v", path + ":/app/data",
	}
	if database == "sqlite" {
		// --mount rejects a missing file instead of creating a directory like -v.
		file := filepath.Join(path, "sqlite", "database.sqlite")
		args = append(args, "--mount", "type=bind,src="+file+",dst=/var/www/html/database/database.sqlite")
	}
	return args
}
