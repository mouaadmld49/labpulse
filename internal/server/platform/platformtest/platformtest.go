// Package platformtest gives tests a real PostgreSQL and a controllable clock.
package platformtest

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"labpulse/internal/server/platform"
)

// PostgresImage must match deploy/compose.yaml.
const PostgresImage = "postgres:19.0-alpine"

var dsn string

// Main starts one PostgreSQL container for the whole package.
func Main(m *testing.M) {
	ctx := context.Background()
	c, err := postgres.Run(ctx, PostgresImage, postgres.WithDatabase("labpulse"), postgres.BasicWaitStrategies())
	if err == nil {
		dsn, err = c.ConnectionString(ctx, "sslmode=disable")
	}
	code := 1
	if err != nil {
		fmt.Fprintln(os.Stderr, "PostgreSQL container (is Docker running?):", err)
	} else {
		code = m.Run()
	}
	if c != nil {
		_ = c.Terminate(ctx)
	}
	os.Exit(code)
}

// DB returns a migrated database, emptied before the test. Tests using it must
// not run in parallel.
func DB(t *testing.T) *platform.DB {
	t.Helper()
	db, err := platform.OpenDB(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if _, err := db.Conn(t.Context()).Exec(t.Context(), `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	return db
}

// Clock is a manual clock.
type Clock struct {
	mu  sync.Mutex
	now time.Time
}

// NewClock starts at a fixed instant.
func NewClock() *Clock { return &Clock{now: time.Date(2027, 1, 11, 9, 0, 0, 0, time.UTC)} }

// Now implements platform.Clock.
func (c *Clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }

// Advance moves the clock forward.
func (c *Clock) Advance(d time.Duration) { c.mu.Lock(); defer c.mu.Unlock(); c.now = c.now.Add(d) }
