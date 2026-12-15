//go:build integration

package stores

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// Integration tests for the SQL cluster store. Run against real databases:
//
//	docker compose up -d postgres mysql
//	HM_TEST_PG_DSN='postgres://hm:hmtest@127.0.0.1:55432/hm?sslmode=disable' \
//	HM_TEST_MYSQL_DSN='hm:hmtest@tcp(127.0.0.1:53306)/hm' \
//	go test -tags=integration ./internal/storage/stores/ -run Integration -v
func TestSQLClusterStoreIntegration(t *testing.T) {
	cases := []struct {
		name   string
		driver string
		env    string
		newFn  func(string) (*SQLClusterStore, error)
	}{
		{"postgres", "pgx", "HM_TEST_PG_DSN", NewPostgresClusterStore},
		{"mysql", "mysql", "HM_TEST_MYSQL_DSN", func(dsn string) (*SQLClusterStore, error) {
			driverDSN, err := MySQLDriverDSN(dsn)
			if err != nil {
				// Env may already be driver-native; use as-is.
				driverDSN = dsn
			}
			return NewSQLClusterStore("mysql", driverDSN)
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dsn := os.Getenv(tc.env)
			if dsn == "" {
				t.Skipf("%s not set; skipping %s integration test", tc.env, tc.name)
			}
			store, err := tc.newFn(dsn)
			if err != nil {
				t.Fatalf("open store: %v", err)
			}
			defer store.Close()

			ctx := context.Background()
			suffix := fmt.Sprintf("%d", time.Now().UnixNano())
			rec := model.ClusterRecord{
				ID:        "integration-test-" + suffix,
				Name:      "integration-test-" + suffix,
				Domain:    "k8s.local",
				Platform:  "external",
				Status:    model.ClusterStatusReady,
				CreatedAt: time.Now().UTC(),
				Config:    model.ClusterConfig{ClusterName: "integration-test-" + suffix},
			}
			if err := store.Upsert(ctx, rec); err != nil {
				t.Fatalf("upsert: %v", err)
			}
			defer func() { _ = store.Delete(ctx, rec.ID) }()

			got, err := store.Get(ctx, rec.ID)
			if err != nil {
				t.Fatalf("record not found after upsert: %v", err)
			}
			if got.Name != rec.Name || got.Status != rec.Status || got.ID != rec.ID {
				t.Errorf("round-trip mismatch: %+v", got)
			}

			// A second cluster with the same display name coexists
			// under a different ID.
			dup := rec
			dup.ID = rec.ID + "-dup"
			dup.Status = model.ClusterStatusRegistered
			if err := store.Upsert(ctx, dup); err != nil {
				t.Fatalf("duplicate-name upsert: %v", err)
			}
			defer func() { _ = store.Delete(ctx, dup.ID) }()
			matches, err := store.GetByName(ctx, rec.Name)
			if err != nil || len(matches) != 2 {
				t.Fatalf("GetByName = %d matches, %v; want 2", len(matches), err)
			}

			list, err := store.List(ctx)
			if err != nil {
				t.Fatalf("list: %v", err)
			}
			found := false
			for _, r := range list {
				if r.ID == rec.ID {
					found = true
					break
				}
			}
			if !found {
				t.Error("record missing from List()")
			}

			if err := store.Delete(ctx, rec.ID); err != nil {
				t.Fatalf("delete: %v", err)
			}
			if _, err := store.Get(ctx, rec.ID); !errors.Is(err, ErrNotFound) {
				t.Errorf("after delete: want ErrNotFound, got %v", err)
			}
			// The same-name duplicate survives the other's deletion.
			if _, err := store.Get(ctx, dup.ID); err != nil {
				t.Errorf("duplicate-name record should survive delete: %v", err)
			}
		})
	}
}

func TestSQLTokenStoreIntegration(t *testing.T) {
	cases := []struct {
		name   string
		driver string
		env    string
		newFn  func(string) (*SQLTokenStore, error)
	}{
		{"postgres", "pgx", "HM_TEST_PG_DSN", NewPostgresTokenStore},
		{"mysql", "mysql", "HM_TEST_MYSQL_DSN", func(dsn string) (*SQLTokenStore, error) {
			driverDSN, err := MySQLDriverDSN(dsn)
			if err != nil {
				driverDSN = dsn
			}
			return NewSQLTokenStore("mysql", driverDSN)
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dsn := os.Getenv(tc.env)
			if dsn == "" {
				t.Skipf("%s not set; skipping %s integration test", tc.env, tc.name)
			}
			store, err := tc.newFn(dsn)
			if err != nil {
				t.Fatalf("open store: %v", err)
			}
			defer store.Close()

			ctx := context.Background()
			id := fmt.Sprintf("integration-token-%d", time.Now().UnixNano())
			tok := model.APIToken{
				ID: id, Label: "integration", Subject: "sub-integration", Provider: "oidc",
				Username: "integ", Groups: []string{"ops"},
				Hash: "hash-" + id, CreatedAt: time.Now().UTC(),
			}
			if err := store.Upsert(ctx, tok); err != nil {
				t.Fatalf("upsert: %v", err)
			}
			// Best-effort cleanup (no Delete in the token interface).
			defer func() {
				placeholder := "$1"
				if tc.driver == "mysql" {
					placeholder = "?"
				}
				_, _ = store.db.ExecContext(ctx,
					fmt.Sprintf(`DELETE FROM api_tokens WHERE id = %s`, placeholder), id)
			}()

			got, err := store.GetByID(ctx, id)
			if err != nil || got.Hash != tok.Hash || got.Label != "integration" {
				t.Errorf("GetByID round-trip = %+v, %v", got, err)
			}
			got, err = store.GetByHash(ctx, tok.Hash)
			if err != nil || got.ID != id {
				t.Errorf("GetByHash round-trip = %+v, %v", got, err)
			}
			if _, err := store.GetByHash(ctx, "no-such-hash"); !errors.Is(err, ErrTokenNotFound) {
				t.Errorf("GetByHash missing: want ErrTokenNotFound, got %v", err)
			}

			// Revoke upsert updates the same row.
			tok.Revoked = true
			if err := store.Upsert(ctx, tok); err != nil {
				t.Fatalf("revoke upsert: %v", err)
			}
			got, err = store.GetByID(ctx, id)
			if err != nil || !got.Revoked {
				t.Errorf("after revoke upsert = %+v, %v", got, err)
			}

			list, err := store.List(ctx)
			if err != nil {
				t.Fatalf("list: %v", err)
			}
			found := false
			for _, r := range list {
				if r.ID == id {
					found = true
					break
				}
			}
			if !found {
				t.Error("token missing from List()")
			}
		})
	}
}

func TestSQLDirectoryStoresIntegration(t *testing.T) {
	cases := []struct {
		name   string
		driver string
		env    string
		newU   func(string) (*SQLUserStore, error)
		newG   func(string) (*SQLGroupStore, error)
	}{
		{"postgres", "pgx", "HM_TEST_PG_DSN", NewPostgresUserStore, NewPostgresGroupStore},
		{"mysql", "mysql", "HM_TEST_MYSQL_DSN", func(dsn string) (*SQLUserStore, error) {
			driverDSN, err := MySQLDriverDSN(dsn)
			if err != nil {
				driverDSN = dsn
			}
			return NewSQLUserStore("mysql", driverDSN)
		}, func(dsn string) (*SQLGroupStore, error) {
			driverDSN, err := MySQLDriverDSN(dsn)
			if err != nil {
				driverDSN = dsn
			}
			return NewSQLGroupStore("mysql", driverDSN)
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dsn := os.Getenv(tc.env)
			if dsn == "" {
				t.Skipf("%s not set; skipping %s integration test", tc.env, tc.name)
			}
			ctx := context.Background()
			suffix := fmt.Sprintf("%d", time.Now().UnixNano())
			userID := "integration-user-" + suffix
			groupName := "integration-group-" + suffix

			gs, err := tc.newG(dsn)
			if err != nil {
				t.Fatalf("open group store: %v", err)
			}
			defer gs.Close()
			grp := model.UserGroup{
				ID: groupName, Name: groupName, Description: "integration",
				Roles: []string{"operator"}, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
			}
			if err := gs.Upsert(ctx, grp); err != nil {
				t.Fatalf("group upsert: %v", err)
			}
			defer func() { _ = gs.Delete(ctx, groupName) }()
			gotG, err := gs.GetByID(ctx, groupName)
			if err != nil || gotG.Description != "integration" || len(gotG.Roles) != 1 {
				t.Errorf("group round-trip = %+v, %v", gotG, err)
			}
			if _, err := gs.GetByID(ctx, "no-such-group"); !errors.Is(err, ErrGroupNotFound) {
				t.Errorf("GetByID missing group: want ErrGroupNotFound, got %v", err)
			}

			us, err := tc.newU(dsn)
			if err != nil {
				t.Fatalf("open user store: %v", err)
			}
			defer us.Close()
			user := model.UserAccount{
				ID: userID, Username: "integ-" + suffix, Email: "integ@example.com",
				PasswordHash: "$2a$hash", Groups: []string{groupName},
				CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
			}
			if err := us.Upsert(ctx, user); err != nil {
				t.Fatalf("user upsert: %v", err)
			}
			defer func() { _ = us.Delete(ctx, userID) }()
			gotU, err := us.GetByID(ctx, userID)
			if err != nil || gotU.Username != user.Username || gotU.PasswordHash != "$2a$hash" || len(gotU.Groups) != 1 {
				t.Errorf("user round-trip = %+v, %v", gotU, err)
			}
			if _, err := us.GetByID(ctx, "no-such-user"); !errors.Is(err, ErrUserNotFound) {
				t.Errorf("GetByID missing user: want ErrUserNotFound, got %v", err)
			}
			list, err := us.List(ctx)
			if err != nil {
				t.Fatalf("user list: %v", err)
			}
			found := false
			for _, u := range list {
				if u.ID == userID {
					found = true
					break
				}
			}
			if !found {
				t.Error("user missing from List()")
			}
			if err := us.Delete(ctx, userID); err != nil {
				t.Fatalf("user delete: %v", err)
			}
			if _, err := us.GetByID(ctx, userID); !errors.Is(err, ErrUserNotFound) {
				t.Errorf("after delete: want ErrUserNotFound, got %v", err)
			}
		})
	}
}

func TestSQLJobStoreIntegration(t *testing.T) {
	cases := []struct {
		name   string
		driver string
		env    string
		newFn  func(string) (*SQLJobStore, error)
	}{
		{"postgres", "pgx", "HM_TEST_PG_DSN", NewPostgresJobStore},
		{"mysql", "mysql", "HM_TEST_MYSQL_DSN", func(dsn string) (*SQLJobStore, error) {
			driverDSN, err := MySQLDriverDSN(dsn)
			if err != nil {
				driverDSN = dsn
			}
			return NewSQLJobStore("mysql", driverDSN)
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dsn := os.Getenv(tc.env)
			if dsn == "" {
				t.Skipf("%s not set; skipping %s integration test", tc.env, tc.name)
			}
			store, err := tc.newFn(dsn)
			if err != nil {
				t.Fatalf("open store: %v", err)
			}
			defer store.Close()

			ctx := context.Background()
			suffix := fmt.Sprintf("%d", time.Now().UnixNano())
			idA := "integration-job-a-" + suffix
			idB := "integration-job-b-" + suffix
			now := time.Now().UTC()
			recs := []model.JobRecord{
				{ID: idA, Cluster: "alpha-" + suffix, User: "alice", Subject: "user:alice", Provider: "managed", Groups: []string{"ops"}, Action: "deploy", State: "completed", StartedAt: now.Add(-time.Hour)},
				{ID: idB, Cluster: "beta-" + suffix, User: "bob", Subject: "user:bob", Provider: "managed", Groups: []string{"devs"}, Action: "install", State: "failed", Error: "boom", StartedAt: now},
			}
			for _, r := range recs {
				if err := store.Upsert(ctx, r); err != nil {
					t.Fatalf("upsert %s: %v", r.ID, err)
				}
			}
			defer func() {
				ph := "$1"
				if tc.driver == "mysql" {
					ph = "?"
				}
				_, _ = store.db.ExecContext(ctx, fmt.Sprintf(`DELETE FROM job_groups WHERE job_id = %s`, ph), idA)
				_, _ = store.db.ExecContext(ctx, fmt.Sprintf(`DELETE FROM job_groups WHERE job_id = %s`, ph), idB)
				_, _ = store.db.ExecContext(ctx, fmt.Sprintf(`DELETE FROM jobs WHERE id = %s`, ph), idA)
				_, _ = store.db.ExecContext(ctx, fmt.Sprintf(`DELETE FROM jobs WHERE id = %s`, ph), idB)
			}()

			// Visibility: ops member sees alice's job only; subject-only sees own.
			got, total, err := store.List(ctx, model.JobFilter{Cluster: suffix, Subjects: []string{"user:alice"}, Groups: []string{"ops"}, Sort: "startedAt", Desc: true}, 0, 0)
			if err != nil || total != 1 || len(got) != 1 || got[0].ID != idA {
				t.Errorf("visibility list = %+v total=%d err=%v, want [idA]/1", got, total, err)
			}
			// Sort by cluster ascending within the suffix filter.
			got, total, err = store.List(ctx, model.JobFilter{Cluster: suffix, Sort: "cluster"}, 0, 0)
			if err != nil || total != 2 || len(got) != 2 || got[0].ID != idA {
				t.Errorf("cluster asc = %+v total=%d err=%v, want [idA idB]/2", got, total, err)
			}
			// State filter + pagination.
			got, total, err = store.List(ctx, model.JobFilter{Cluster: suffix, State: "failed"}, 1, 0)
			if err != nil || total != 1 || len(got) != 1 || got[0].ID != idB {
				t.Errorf("state page = %+v total=%d err=%v", got, total, err)
			}
			// Date range [from, to): idA started now-1h, idB at now.
			fromT := now.Add(-90 * time.Minute)
			toT := now.Add(-30 * time.Minute)
			got, total, err = store.List(ctx, model.JobFilter{Cluster: suffix, From: &fromT, To: &toT}, 0, 0)
			if err != nil || total != 1 || len(got) != 1 || got[0].ID != idA {
				t.Errorf("date range = %+v total=%d err=%v, want [idA]/1", got, total, err)
			}
			// Prune by cutoff removes only the older record.
			n, err := store.Prune(ctx, now.Add(-30*time.Minute))
			if err != nil || n != 1 {
				t.Errorf("prune = %d, %v; want 1, nil", n, err)
			}
		})
	}
}

func TestSQLDomainBareMetalIntegration(t *testing.T) {
	cases := []struct {
		name   string
		driver string
		env    string
		newD   func(string) (*SQLDomainStore, error)
		newB   func(string) (*SQLBareMetalHostStore, error)
	}{
		{"postgres", "pgx", "HM_TEST_PG_DSN", NewPostgresDomainStore, NewPostgresBareMetalHostStore},
		{"mysql", "mysql", "HM_TEST_MYSQL_DSN", func(dsn string) (*SQLDomainStore, error) {
			driverDSN, err := MySQLDriverDSN(dsn)
			if err != nil {
				driverDSN = dsn
			}
			return NewSQLDomainStore("mysql", driverDSN)
		}, func(dsn string) (*SQLBareMetalHostStore, error) {
			driverDSN, err := MySQLDriverDSN(dsn)
			if err != nil {
				driverDSN = dsn
			}
			return NewSQLBareMetalHostStore("mysql", driverDSN)
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dsn := os.Getenv(tc.env)
			if dsn == "" {
				t.Skipf("%s not set; skipping %s integration test", tc.env, tc.name)
			}
			ctx := context.Background()
			suffix := fmt.Sprintf("%d", time.Now().UnixNano())
			domainName := "integ-domain-" + suffix

			ds, err := tc.newD(dsn)
			if err != nil {
				t.Fatalf("open domain store: %v", err)
			}
			defer ds.Close()
			if err := ds.Upsert(ctx, model.Domain{Name: domainName}); err != nil {
				t.Fatalf("domain upsert: %v", err)
			}
			defer func() { _ = ds.Delete(ctx, domainName) }()
			// Lookup is case-insensitive (lowercased key).
			if got, err := ds.GetByName(ctx, "INTEG-DOMAIN-"+suffix); err != nil || got.Name != domainName {
				t.Errorf("domain round-trip (case-insensitive) = %+v, %v", got, err)
			}
			if _, err := ds.GetByName(ctx, "no-such-domain-"+suffix); !errors.Is(err, ErrDomainNotFound) {
				t.Errorf("GetByName missing: want ErrDomainNotFound, got %v", err)
			}
			if err := ds.Delete(ctx, domainName); err != nil {
				t.Fatalf("domain delete: %v", err)
			}
			if _, err := ds.GetByName(ctx, domainName); !errors.Is(err, ErrDomainNotFound) {
				t.Errorf("after delete: want ErrDomainNotFound, got %v", err)
			}
			if err := ds.Delete(ctx, domainName); !errors.Is(err, ErrDomainNotFound) {
				t.Errorf("double delete: want ErrDomainNotFound, got %v", err)
			}

			bs, err := tc.newB(dsn)
			if err != nil {
				t.Fatalf("open bare-metal store: %v", err)
			}
			defer bs.Close()
			hostID := "integ-host-" + suffix
			host := model.BareMetalHost{ID: hostID, Hostname: "integ-" + suffix}
			if err := bs.Upsert(ctx, host); err != nil {
				t.Fatalf("bare-metal upsert: %v", err)
			}
			defer func() { _ = bs.Delete(ctx, hostID) }()
			gotH, err := bs.GetByID(ctx, hostID)
			if err != nil || gotH.Hostname != host.Hostname {
				t.Errorf("bare-metal round-trip = %+v, %v", gotH, err)
			}
			if _, err := bs.GetByID(ctx, "no-such-host"); !errors.Is(err, ErrBareMetalHostNotFound) {
				t.Errorf("GetByID missing: want ErrBareMetalHostNotFound, got %v", err)
			}
			list, err := bs.List(ctx)
			if err != nil {
				t.Fatalf("bare-metal list: %v", err)
			}
			found := false
			for _, h := range list {
				if h.ID == hostID {
					found = true
					break
				}
			}
			if !found {
				t.Error("bare-metal host missing from List()")
			}
		})
	}
}
