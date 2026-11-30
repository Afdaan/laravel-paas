package project

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/laravel-paas/shared/pkg/routingcache"
)

func TestInvalidateSubdomainCachesDeletesBothLookupKeys(t *testing.T) {
	var deleted []string
	err := invalidateSubdomainCaches(func(key string) error {
		deleted = append(deleted, key)
		return nil
	}, "demo")
	if err != nil {
		t.Fatal(err)
	}

	want := []string{routingcache.ProxySubdomainKey("demo"), routingcache.ProjectSubdomainKey("demo")}
	if !reflect.DeepEqual(deleted, want) {
		t.Fatalf("deleted keys = %v, want %v", deleted, want)
	}
}

func TestInvalidateSubdomainCachesAttemptsBothDeletes(t *testing.T) {
	deleteErr := errors.New("redis unavailable")
	var deleted []string
	err := invalidateSubdomainCaches(func(key string) error {
		deleted = append(deleted, key)
		if len(deleted) == 1 {
			return deleteErr
		}
		return nil
	}, "demo")

	if !errors.Is(err, deleteErr) {
		t.Fatalf("error = %v, want %v", err, deleteErr)
	}
	if len(deleted) != 2 {
		t.Fatalf("delete attempts = %d, want 2", len(deleted))
	}
}

func TestWaitForRoutingConfigGeneration(t *testing.T) {
	calls := 0
	err := waitForRoutingConfigGeneration(context.Background(), 4, func() (int64, error) {
		calls++
		return 4, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("generation checks = %d, want 1", calls)
	}
}

func TestWaitForRoutingConfigGenerationRecoversFromTransientError(t *testing.T) {
	calls := 0
	err := waitForRoutingConfigGeneration(context.Background(), 4, func() (int64, error) {
		calls++
		if calls == 1 {
			return 0, errors.New("redis unavailable")
		}
		return 4, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("generation checks = %d, want 2", calls)
	}
}

func TestWaitForRoutingConfigGenerationHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := waitForRoutingConfigGeneration(ctx, 1, func() (int64, error) { return 0, nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context cancellation", err)
	}
}

func TestWaitForRoutingApplyGraceHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := waitForRoutingApplyGrace(ctx, time.Hour); err == nil {
		t.Fatal("expected cancelled grace period to fail")
	}
}
