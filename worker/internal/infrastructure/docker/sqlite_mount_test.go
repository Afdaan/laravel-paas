package docker

import (
	"slices"
	"testing"
)

func TestSQLiteVolumeMountFormat(t *testing.T) {
	const path = "/data/user-1/myapp/storage"
	base := projectStorageArgs(path, "mysql")
	if len(base) != 6 {
		t.Fatal("unexpected mounts for external database", base)
	}
	want := append(base, "--mount", "type=bind,src="+path+"/sqlite/database.sqlite,dst=/var/www/html/database/database.sqlite")
	if got := projectStorageArgs(path, "sqlite"); !slices.Equal(got, want) {
		t.Fatalf("expected SQLite file bind mount, got %v", got)
	}
}
