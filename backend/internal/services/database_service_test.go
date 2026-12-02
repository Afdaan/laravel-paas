package services

import (
	"strings"
	"testing"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
	"github.com/laravel-paas/shared/models"
	"github.com/laravel-paas/shared/pkg/utils"
)

func TestBuildDSN(t *testing.T) {
	uidSalt := "test-salt"
	passwords := []string{
		"ValidPass%123",
		"ValidPass:123",
		"ValidPass+123",
		"ValidPass=123",
	}

	for _, password := range passwords {
		if err := utils.ValidateDatabasePassword(password); err != nil {
			t.Fatalf("test password %q rejected by validator: %v", password, err)
		}

		t.Run("mysql_"+password, func(t *testing.T) {
			instance := &models.DatabaseInstance{
				Engine:   "mysql",
				Host:     "127.0.0.1",
				Port:     3306,
				Name:     "custom_db_name",
				Username: "custom_db_user",
				Password: password,
			}

			config, err := mysqlDriver.ParseDSN(buildDSN(instance, uidSalt))
			if err != nil {
				t.Fatalf("mysql.ParseDSN() error = %v", err)
			}
			if config.User != instance.Username || config.Passwd != password || config.DBName != instance.Name {
				t.Fatalf("parsed MySQL DSN does not preserve database credentials")
			}
		})

		t.Run("postgresql_"+password, func(t *testing.T) {
			instance := &models.DatabaseInstance{
				Engine:   "postgresql",
				Host:     "paas-user-postgres",
				Port:     5432,
				Name:     "pg_db_name",
				Username: "pg_db_user",
				Password: password,
			}

			config, err := pgx.ParseConfig(buildDSN(instance, uidSalt))
			if err != nil {
				t.Fatalf("pgx.ParseConfig() error = %v", err)
			}
			if config.User != instance.Username || config.Password != password || config.Database != instance.Name {
				t.Fatalf("parsed PostgreSQL DSN does not preserve database credentials")
			}
			if !strings.HasPrefix(config.RuntimeParams["application_name"], "paas-backend-") {
				t.Fatalf("PostgreSQL application name is missing or invalid")
			}
		})
	}
}
