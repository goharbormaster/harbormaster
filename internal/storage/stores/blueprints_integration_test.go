//go:build integration

package stores

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestSQLBlueprintStoreIntegration(t *testing.T) {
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
				t.Skipf("%s not set; skipping %s blueprint integration test", tc.env, tc.name)
			}
			dsn, err := tc.dsn(raw)
			if err != nil {
				t.Fatalf("resolve DSN: %v", err)
			}
			store, err := NewSQLBlueprintStore(tc.driver, dsn)
			if err != nil {
				t.Fatalf("open store: %v", err)
			}
			defer store.Close()

			ctx := context.Background()
			bp := model.ClusterBlueprint{
				ID:        "integration-bp-" + time.Now().Format("150405.000000000"),
				Name:      "Integration Blueprint",
				Cluster:   model.ClusterConfig{ClusterName: "integration"},
				CreatedAt: time.Now().UTC(),
			}
			if err := store.Upsert(ctx, bp); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = store.Delete(ctx, bp.ID) }()

			got, err := store.GetByID(ctx, bp.ID)
			if err != nil {
				t.Fatalf("get: %v", err)
			}
			if got.Name != bp.Name || got.Cluster.ClusterName != "integration" {
				t.Errorf("round trip = %+v", got)
			}
			list, err := store.List(ctx)
			if err != nil {
				t.Fatalf("list: %v", err)
			}
			found := false
			for _, item := range list {
				if item.ID == bp.ID {
					found = true
				}
			}
			if !found {
				t.Errorf("upserted blueprint missing from list")
			}
		})
	}
}
