package storage

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/storage/stores"
)

// --- in-memory fakes for migration tests ---

type fakeDomainStore struct{ m map[string]model.Domain }

func (f *fakeDomainStore) List(ctx context.Context) ([]model.Domain, error) {
	out := make([]model.Domain, 0, len(f.m))
	for _, d := range f.m {
		out = append(out, d)
	}
	return out, nil
}

func (f *fakeDomainStore) GetByName(ctx context.Context, name string) (model.Domain, error) {
	d, ok := f.m[strings.ToLower(strings.TrimSpace(name))]
	if !ok {
		return model.Domain{}, ErrDomainNotFound
	}
	return d, nil
}

func (f *fakeDomainStore) Upsert(ctx context.Context, d model.Domain) error {
	if f.m == nil {
		f.m = map[string]model.Domain{}
	}
	f.m[strings.ToLower(strings.TrimSpace(d.Name))] = d
	return nil
}

func (f *fakeDomainStore) Delete(ctx context.Context, name string) error {
	delete(f.m, strings.ToLower(strings.TrimSpace(name)))
	return nil
}

func (f *fakeDomainStore) Close() error { return nil }

type fakeBareMetalStore struct {
	m map[string]model.BareMetalHost
}

func (f *fakeBareMetalStore) List(ctx context.Context) ([]model.BareMetalHost, error) {
	out := make([]model.BareMetalHost, 0, len(f.m))
	for _, h := range f.m {
		out = append(out, h)
	}
	return out, nil
}

func (f *fakeBareMetalStore) GetByID(ctx context.Context, id string) (model.BareMetalHost, error) {
	h, ok := f.m[id]
	if !ok {
		return model.BareMetalHost{}, ErrBareMetalHostNotFound
	}
	return h, nil
}

func (f *fakeBareMetalStore) Upsert(ctx context.Context, h model.BareMetalHost) error {
	if f.m == nil {
		f.m = map[string]model.BareMetalHost{}
	}
	f.m[h.ID] = h
	return nil
}

func (f *fakeBareMetalStore) Delete(ctx context.Context, id string) error {
	delete(f.m, id)
	return nil
}

func (f *fakeBareMetalStore) Close() error { return nil }

// --- tests ---

func TestMigrateDomainsJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "domains.json")
	js, err := stores.NewJSONDomainStore(path)
	if err != nil {
		t.Fatalf("NewJSONDomainStore: %v", err)
	}
	ctx := context.Background()
	for _, name := range []string{"Prod", "dev"} {
		if err := js.Upsert(ctx, model.Domain{Name: name}); err != nil {
			t.Fatalf("seed domain %q: %v", name, err)
		}
	}
	_ = js.Close()

	fake := &fakeDomainStore{m: map[string]model.Domain{}}
	if err := migrateDomainsJSON(ctx, fake, path); err != nil {
		t.Fatalf("migrateDomainsJSON: %v", err)
	}
	if len(fake.m) != 2 {
		t.Fatalf("migrated domains = %v, want prod+dev", fake.m)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("source file should be renamed away, stat err = %v", err)
	}
	if _, err := os.Stat(path + ".migrated"); err != nil {
		t.Errorf("expected .migrated file: %v", err)
	}
	// Idempotent: re-importing the same records adds nothing.
	if err := migrateDomainsJSON(ctx, fake, path+".migrated"); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	if len(fake.m) != 2 {
		t.Errorf("after second migrate domains = %v, want still 2", fake.m)
	}
}

func TestMigrateBareMetalJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "baremetal-hosts.json")
	js, err := stores.NewJSONBareMetalHostStore(path)
	if err != nil {
		t.Fatalf("NewJSONBareMetalHostStore: %v", err)
	}
	ctx := context.Background()
	if err := js.Upsert(ctx, model.BareMetalHost{ID: "h1", Hostname: "bm1"}); err != nil {
		t.Fatalf("seed host: %v", err)
	}
	_ = js.Close()

	fake := &fakeBareMetalStore{m: map[string]model.BareMetalHost{}}
	if err := migrateBareMetalJSON(ctx, fake, path); err != nil {
		t.Fatalf("migrateBareMetalJSON: %v", err)
	}
	if h, ok := fake.m["h1"]; !ok || h.Hostname != "bm1" {
		t.Fatalf("migrated hosts = %v", fake.m)
	}
	if _, err := os.Stat(path + ".migrated"); err != nil {
		t.Errorf("expected .migrated file: %v", err)
	}
}

func TestOpenBackendJSONRoundtrip(t *testing.T) {
	dir := t.TempDir()
	dsn := filepath.Join(dir, "clusters.json")
	b, err := OpenBackend(dsn, dir)
	if err != nil {
		t.Fatalf("OpenBackend: %v", err)
	}
	defer b.Close()
	ctx := context.Background()
	now := time.Now().UTC()

	if err := b.Clusters.Upsert(ctx, model.ClusterRecord{ID: "c1", Name: "edge", Domain: "k8s.local", CreatedAt: now}); err != nil {
		t.Fatalf("cluster upsert: %v", err)
	}
	if err := b.Domains.Upsert(ctx, model.Domain{Name: "Prod"}); err != nil {
		t.Fatalf("domain upsert: %v", err)
	}
	if d, err := b.Domains.GetByName(ctx, "prod"); err != nil || d.Name != "Prod" {
		t.Errorf("domain get = %+v, %v", d, err)
	}
	if err := b.BareMetalHosts.Upsert(ctx, model.BareMetalHost{ID: "h1", Hostname: "bm1"}); err != nil {
		t.Fatalf("baremetal upsert: %v", err)
	}
	if err := b.Users.Upsert(ctx, model.UserAccount{ID: "u1", Username: "alice", CreatedAt: now}); err != nil {
		t.Fatalf("user upsert: %v", err)
	}
	if err := b.Groups.Upsert(ctx, model.UserGroup{ID: "ops", Name: "ops", CreatedAt: now}); err != nil {
		t.Fatalf("group upsert: %v", err)
	}
	if err := b.Tokens.Upsert(ctx, model.APIToken{ID: "t1", Hash: "hash1", Subject: "s1", Provider: "managed", CreatedAt: now}); err != nil {
		t.Fatalf("token upsert: %v", err)
	}
	if err := b.Jobs.Upsert(ctx, model.JobRecord{ID: "j1", Cluster: "edge", Action: "deploy", State: "completed"}); err != nil {
		t.Fatalf("job upsert: %v", err)
	}
	if job, err := b.Jobs.GetByID(ctx, "j1"); err != nil || job.Action != "deploy" {
		t.Errorf("job get = %+v, %v", job, err)
	}
	// Sibling JSON files land next to the cluster file.
	for _, f := range []string{"users.json", "groups.json", "jobs.json", "api-tokens.json", "domains.json", "baremetal-hosts.json"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("expected sibling store file %s: %v", f, err)
		}
	}
	// Close is idempotent.
	if err := b.Close(); err != nil {
		t.Errorf("first Close: %v", err)
	}
	if err := b.Close(); err != nil {
		t.Errorf("second Close: %v", err)
	}
}

func TestOpenBackendUnsupportedScheme(t *testing.T) {
	if _, err := OpenBackend("redis://127.0.0.1:6379", t.TempDir()); err == nil {
		t.Fatal("expected error for unsupported scheme")
	}
}
