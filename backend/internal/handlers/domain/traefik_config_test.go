package domain

import (
	"net/http/httptest"
	"testing"

	"github.com/go-redis/redismock/v9"
	"github.com/gofiber/fiber/v2"
	"github.com/laravel-paas/shared/infrastructure"
	"github.com/laravel-paas/shared/pkg/routingcache"
)

func TestSendTraefikConfigAcknowledgesProviderGeneration(t *testing.T) {
	redisClient, mock := redismock.NewClientMock()
	handler := &DomainHandler{redisService: infrastructure.NewRedisServiceWithClient(redisClient)}
	mock.Regexp().ExpectEvalSha("^[a-f0-9]{40}$", []string{
		routingcache.ObservedGenerationKey,
		routingcache.DesiredGenerationKey,
	}, int64(9)).SetVal(int64(9))

	app := fiber.New()
	app.Get("/", func(c *fiber.Ctx) error { return handler.sendTraefikConfig(c, `{"http":{}}`, 9) })
	req := httptest.NewRequest("GET", "/", nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if got := resp.Header.Get(routingcache.GenerationHeader); got != "9" {
		t.Fatalf("generation header = %q, want 9", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestGetTraefikConfigServesMatchingCachedGeneration(t *testing.T) {
	redisClient, mock := redismock.NewClientMock()
	handler := &DomainHandler{redisService: infrastructure.NewRedisServiceWithClient(redisClient)}

	mock.ExpectMGet(
		routingcache.DesiredGenerationKey,
		routingcache.DynamicConfigGenerationKey,
		routingcache.DynamicConfigKey,
	).SetVal([]interface{}{"5", "5", `"{\"http\":{\"routers\":{}}}"`})

	mock.Regexp().ExpectEvalSha("^[a-f0-9]{40}$", []string{
		routingcache.ObservedGenerationKey,
		routingcache.DesiredGenerationKey,
	}, int64(5)).SetVal(int64(5))

	app := fiber.New()
	app.Get("/config", handler.GetTraefikConfig)
	req := httptest.NewRequest("GET", "/config", nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get(routingcache.GenerationHeader); got != "5" {
		t.Fatalf("generation header = %q, want 5", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
