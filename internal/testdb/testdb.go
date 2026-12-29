// Package testdb gives tests a real Postgres database that is safe to change.
package testdb

import (
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// EnvURL names the Postgres server to use, for example
// postgres://postgres@localhost:5432/postgres. The application's DB_*
// settings are deliberately ignored, as they may point to a shared database.
const EnvURL = "TEST_DATABASE_URL"

// New creates an empty database for this test and drops it when the test ends.
// Without TEST_DATABASE_URL the test is skipped, except in CI, where it fails.
func New(t *testing.T) *gorm.DB {
	t.Helper()

	raw := os.Getenv(EnvURL)
	if raw == "" {
		if os.Getenv("CI") != "" {
			t.Fatalf("%s must be set in CI", EnvURL)
		}
		t.Skipf("%s is not set", EnvURL)
	}
	server, err := parseURL(raw)
	if err != nil {
		t.Fatal(err)
	}

	admin := open(t, server.String())
	name := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := admin.Exec("CREATE DATABASE " + name).Error; err != nil {
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() {
		if err := admin.Exec("DROP DATABASE " + name + " WITH (FORCE)").Error; err != nil {
			t.Errorf("drop test database: %v", err)
		}
	})

	// The data is thrown away, so do not wait for it to reach the disk.
	if err := admin.Exec("ALTER DATABASE " + name + " SET synchronous_commit = off").Error; err != nil {
		t.Fatalf("configure test database: %v", err)
	}

	own := *server
	own.Path = "/" + name
	return open(t, own.String())
}

type urlError string

func (e urlError) Error() string { return EnvURL + " " + string(e) }

// parseURL only accepts a server on this machine, so that tests can never reach
// a shared database. Errors leave out the URL because it may hold a password.
func parseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return nil, urlError("must look like postgres://postgres@localhost:5432/postgres")
	}
	// Query parameters such as ?host= would override the host checked below.
	for key := range u.Query() {
		if key != "sslmode" {
			return nil, urlError("may only have the sslmode parameter")
		}
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		return u, nil
	}
	return nil, urlError("must point to localhost, never to a shared database")
}

func open(t *testing.T, dsn string) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("connect to test database: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Errorf("close test database: %v", err)
		}
	})
	return db
}
