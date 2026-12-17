//go:build integration

package stores

import (
	"context"
	"os"
	"sync"
	"testing"
)

// Integration tests for the schema migration runner. Run against real
// databases (same DSNs as sql_integration_test.go):
//
//	HM_TEST_PG_DSN='postgres://hm:hmtest@127.0.0.1:55432/hm?sslmode=disable' \
//	HM_TEST_MYSQL_DSN='hm:hmtest@tcp(127.0.0.1:53306)/hm' \
//	go test -tags=integration ./internal/storage/stores/ -run Migrations -v
func TestSchemaMigrationsIntegration(t *testing.T) {
	cases := []struct {
		name   string
		driver string
		env    string
		dsn    func(string) (string, error)
	}{
		{"postgres", "pgx", "HM_TEST_PG_DSN", func(dsn string) (string, error) { return dsn, nil }},
		{"mysql", "mysql", "HM_TEST_MYSQL_DSN", MySQLDriverDSN},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := os.Getenv(tc.env)
			if raw == "" {
				t.Skipf("%s not set; skipping %s migration integration test", tc.env, tc.name)
			}
			dsn, err := tc.dsn(raw)
			if err != nil {
				t.Fatalf("resolve DSN: %v", err)
			}
			tuning := DefaultSQLTuning()
			db, err := OpenPooledSQL(tc.driver, dsn, tuning)
			if err != nil {
				t.Fatalf("open pool: %v", err)
			}
			defer db.Close()
			ctx := context.Background()

			// Applying twice is a no-op the second time (ledger).
			for i := 0; i < 2; i++ {
				if err := runMigrations(ctx, db, tc.driver); err != nil {
					t.Fatalf("run %d: %v", i+1, err)
				}
			}

			var n int
			if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = 1`).Scan(&n); err != nil {
				t.Fatalf("read ledger: %v", err)
			}
			if n != 1 {
				t.Fatalf("ledger has %d baseline rows, want 1", n)
			}

			// Concurrent starts serialize on the advisory lock and all
			// succeed.
			var wg sync.WaitGroup
			errs := make([]error, 4)
			for i := range errs {
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					errs[i] = runMigrations(ctx, db, tc.driver)
				}(i)
			}
			wg.Wait()
			for i, err := range errs {
				if err != nil {
					t.Fatalf("concurrent run %d: %v", i, err)
				}
			}
		})
	}
}
