package project

import (
	"errors"
	"reflect"
	"testing"

	"github.com/laravel-paas/shared/pkg/traefik"
)

func TestInvalidateRoutingCachesDeletesAllRoutingKeys(t *testing.T) {
	var deleted []string
	err := invalidateRoutingCaches(func(key string) error {
		deleted = append(deleted, key)
		return nil
	}, "demo")
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"proxy:subdomain:demo", "project:subdomain:demo", traefik.DynamicConfigCacheKey}
	if !reflect.DeepEqual(deleted, want) {
		t.Fatalf("deleted keys = %v, want %v", deleted, want)
	}
}

func TestInvalidateRoutingCachesAttemptsAllDeletes(t *testing.T) {
	deleteErr := errors.New("redis unavailable")
	var deleted []string
	err := invalidateRoutingCaches(func(key string) error {
		deleted = append(deleted, key)
		if len(deleted) == 1 {
			return deleteErr
		}
		return nil
	}, "demo")

	if !errors.Is(err, deleteErr) {
		t.Fatalf("error = %v, want %v", err, deleteErr)
	}
	if len(deleted) != 3 {
		t.Fatalf("delete attempts = %d, want 3", len(deleted))
	}
}
