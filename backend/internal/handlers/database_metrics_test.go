package handlers

import (
	"context"
	"database/sql"
	"testing"

	_ "github.com/glebarez/sqlite"
	"github.com/laravel-paas/shared/config"
	"github.com/laravel-paas/shared/models"
)

// SQLite views exercise database/sql scan and iteration errors without external servers.
// abs(MinInt64) fails when the driver reads that row, after one valid host for MySQL.
func TestActiveConnections(t *testing.T) {
	const mysqlIdle = "SELECT 'tenant' AS db, '127.0.0.1:42' AS host UNION ALL SELECT 'other', '192.0.2.1:42'"
	const pgIdle = "SELECT 'tenant' AS datname, 'paas-backend-e3b0c44298fc1c14' AS application_name UNION ALL SELECT 'other', 'app'"
	const unavailable = -1
	for _, tc := range []struct {
		engine, name, view string
		want               int
	}{
		{"mysql", "idle", mysqlIdle, 0},
		{"mysql", "active", mysqlIdle + " UNION ALL SELECT 'tenant', '192.0.2.1:42'", 1},
		{"mysql", "connection failure", "", unavailable},
		{"mysql", "query failure", "", unavailable},
		{"mysql", "scan failure", "SELECT 'tenant' AS db, NULL AS host", unavailable},
		{"mysql", "iteration failure", "SELECT 'tenant' AS db, '192.0.2.1:42' AS host UNION ALL SELECT 'tenant', abs(-9223372036854775808)", unavailable},
		{"postgresql", "idle", pgIdle, 0},
		{"postgresql", "active", pgIdle + " UNION ALL SELECT 'tenant', 'app'", 1},
		{"postgresql", "connection failure", "", unavailable},
		{"postgresql", "query failure", "", unavailable},
		{"postgresql", "iteration failure", "SELECT abs(-9223372036854775808) AS datname, 'app' AS application_name", unavailable},
	} {
		t.Run(tc.engine+"/"+tc.name, func(t *testing.T) {
			db, err := sql.Open("sqlite", ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			db.SetMaxOpenConns(1)
			if tc.name == "connection failure" {
				if err := db.Close(); err != nil {
					t.Fatal(err)
				}
			} else if tc.view != "" {
				view := "pg_stat_activity"
				if tc.engine == "mysql" {
					if _, err := db.Exec("ATTACH ':memory:' AS information_schema"); err != nil {
						t.Fatal(err)
					}
					view = "information_schema.processlist"
				}
				if _, err := db.Exec("CREATE VIEW " + view + " AS " + tc.view); err != nil {
					t.Fatal(err)
				}
			}
			h := &DatabaseHandler{cfg: &config.Config{}}
			instance := &models.DatabaseInstance{Name: "tenant", Engine: tc.engine}
			got, err := h.activeConnections(context.Background(), db, instance)
			if tc.want == unavailable {
				if err == nil || got != nil {
					t.Fatalf("expected unavailable, got %v, %v", got, err)
				}
				return
			}
			if err != nil || got == nil {
				t.Fatalf("expected count, got %v", err)
			}
			if *got != tc.want {
				t.Fatalf("got %d, want %d", *got, tc.want)
			}
		})
	}
}
