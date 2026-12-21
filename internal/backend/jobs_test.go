package backend

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/config"
	"github.com/goharbormaster/harbormaster/internal/model"
)

type jobsListResp struct {
	Jobs   []model.JobRecord `json:"jobs"`
	Total  int               `json:"total"`
	Limit  int               `json:"limit"`
	Offset int               `json:"offset"`
}

func seedJob(t *testing.T, srv *Server, rec model.JobRecord) {
	t.Helper()
	if err := srv.jobStore.Upsert(context.Background(), rec); err != nil {
		t.Fatal(err)
	}
}

func jobIDsOf(recs []model.JobRecord) []string {
	out := make([]string, len(recs))
	for i, r := range recs {
		out[i] = r.ID
	}
	return out
}

func TestCancelJobEndpoint(t *testing.T) {
	srv, err := NewServer(config.Config{
		StoreDSN:     filepath.Join(t.TempDir(), "clusters.json"),
		DataDir:      t.TempDir(),
		AuthUsername: "root",
		AuthPassword: "root-password-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	handler := srv.Handler()
	root := loginCookies(t, handler, `{"username":"root","password":"root-password-1"}`)

	now := time.Now().UTC()
	seedJob(t, srv, model.JobRecord{ID: "job-done", Cluster: "alpha", User: "root", Subject: "local:root", Provider: "local", Action: "deploy", State: "completed", StartedAt: now.Add(-time.Hour)})
	seedJob(t, srv, model.JobRecord{ID: "job-live", Cluster: "alpha", User: "root", Subject: "local:root", Provider: "local", Action: "deploy", State: "running", StartedAt: now.Add(-time.Minute)})

	// Finished job: 409. Unknown job: 404. Running record without a
	// live job behind it: 409 (already gone from the manager).
	if rec := postJSON(t, handler, "/api/jobs/job-done/cancel", `{}`, root); rec.Code != http.StatusConflict {
		t.Errorf("cancel finished = %d, want 409 (%s)", rec.Code, rec.Body.String())
	}
	if rec := postJSON(t, handler, "/api/jobs/job-live/cancel", `{}`, root); rec.Code != http.StatusConflict {
		t.Errorf("cancel non-live running = %d, want 409 (%s)", rec.Code, rec.Body.String())
	}
	if rec := postJSON(t, handler, "/api/jobs/no-such-job/cancel", `{}`, root); rec.Code != http.StatusNotFound {
		t.Errorf("cancel unknown = %d, want 404 (%s)", rec.Code, rec.Body.String())
	}
	// The former global endpoint is gone (404, or 405 from the mux).
	if rec := postJSON(t, handler, "/api/cancel", `{"cluster":"alpha"}`, root); rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /api/cancel = %d, want 404/405 (replaced by per-job endpoint)", rec.Code)
	}

	// Visibility: an operator (jobs:cancel held) who neither ran nor
	// shares a group with the job owner gets 404, not 409/200.
	rec := postJSON(t, handler, "/api/groups", `{"name":"ops","roles":["operator"]}`, root)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create group = %d %s", rec.Code, rec.Body.String())
	}
	rec = postJSON(t, handler, "/api/users", `{"username":"alice","password":"correct-horse-1","groups":["ops"]}`, root)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create user = %d %s", rec.Code, rec.Body.String())
	}
	seedJob(t, srv, model.JobRecord{ID: "job-bob", Cluster: "beta", User: "bob", Subject: "user:bob-id", Provider: "managed", Groups: []string{"devs"}, Action: "deploy", State: "running", StartedAt: now})
	aliceCookies := loginCookies(t, handler, `{"username":"alice","password":"correct-horse-1"}`)
	if rec := postJSON(t, handler, "/api/jobs/job-bob/cancel", `{}`, aliceCookies); rec.Code != http.StatusNotFound {
		t.Errorf("cancel not-visible job = %d, want 404 (%s)", rec.Code, rec.Body.String())
	}
}

func TestJobsListVisibilityFilterSortPaginationAndRetention(t *testing.T) {
	srv, err := NewServer(config.Config{
		StoreDSN:     filepath.Join(t.TempDir(), "clusters.json"),
		DataDir:      t.TempDir(),
		AuthUsername: "root",
		AuthPassword: "root-password-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	handler := srv.Handler()
	jsonH := map[string]string{"Content-Type": "application/json"}

	root := loginCookies(t, handler, `{"username":"root","password":"root-password-1"}`)

	// Anonymous cannot list jobs.
	rec := doReq(handler, http.MethodGet, "/api/jobs", "", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous list jobs = %d, want 401", rec.Code)
	}

	// Groups + managed users (alice/carol in ops, bob in devs).
	for _, g := range []string{"ops", "devs"} {
		rec = postJSON(t, handler, "/api/groups", `{"name":"`+g+`","roles":["viewer"]}`, root)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create group %s = %d %s", g, rec.Code, rec.Body.String())
		}
	}
	createUser := func(username, group string) userJSON {
		t.Helper()
		rec := postJSON(t, handler, "/api/users",
			`{"username":"`+username+`","password":"correct-horse-1","groups":["`+group+`"]}`, root)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create user %s = %d %s", username, rec.Code, rec.Body.String())
		}
		var u userJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	alice := createUser("alice", "ops")
	bob := createUser("bob", "devs")
	carol := createUser("carol", "ops")

	now := time.Now().UTC()
	seedJob(t, srv, model.JobRecord{ID: "job-alice", Cluster: "alpha", User: "alice", Subject: "user:" + alice.ID, Provider: "managed", Groups: []string{"ops"}, Action: "deploy", State: "completed", StartedAt: now.Add(-time.Hour)})
	seedJob(t, srv, model.JobRecord{ID: "job-bob", Cluster: "beta", User: "bob", Subject: "user:" + bob.ID, Provider: "managed", Groups: []string{"devs"}, Action: "install", AppID: "grafana", State: "failed", Error: "boom", StartedAt: now.Add(-2 * time.Hour)})
	seedJob(t, srv, model.JobRecord{ID: "job-carol", Cluster: "alpha", User: "carol", Subject: "user:" + carol.ID, Provider: "managed", Groups: []string{"ops"}, Action: "destroy", State: "cancelled", StartedAt: now.Add(-30 * time.Minute)})
	seedJob(t, srv, model.JobRecord{ID: "job-root", Cluster: "alpha", User: "root", Subject: "local:root", Provider: "local", Action: "deploy", State: "completed", StartedAt: now.Add(-3 * time.Hour)})
	seedJob(t, srv, model.JobRecord{ID: "job-old", Cluster: "alpha", User: "alice", Subject: "user:" + alice.ID, Provider: "managed", Groups: []string{"ops"}, Action: "deploy", State: "completed", StartedAt: now.Add(-10 * 24 * time.Hour)})

	getJobs := func(cookies []*http.Cookie, query string) jobsListResp {
		t.Helper()
		rec := doReq(handler, http.MethodGet, "/api/jobs"+query, "", nil, cookies)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET jobs%s = %d %s", query, rec.Code, rec.Body.String())
		}
		var resp jobsListResp
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		return resp
	}

	aliceCookies := loginCookies(t, handler, `{"username":"alice","password":"correct-horse-1"}`)
	bobCookies := loginCookies(t, handler, `{"username":"bob","password":"correct-horse-1"}`)

	// Group visibility: alice sees own + ops group jobs (job-alice,
	// job-old, job-carol) but not bob's or root's.
	resp := getJobs(aliceCookies, "")
	if resp.Total != 3 {
		t.Errorf("alice total = %d, want 3 (%v)", resp.Total, jobIDsOf(resp.Jobs))
	}
	for _, j := range resp.Jobs {
		if j.ID == "job-bob" || j.ID == "job-root" {
			t.Errorf("alice must not see %s", j.ID)
		}
	}
	// Bob sees only his own.
	resp = getJobs(bobCookies, "")
	if resp.Total != 1 || len(resp.Jobs) != 1 || resp.Jobs[0].ID != "job-bob" {
		t.Errorf("bob jobs = %v total=%d, want [job-bob]/1", jobIDsOf(resp.Jobs), resp.Total)
	}
	// Privileged (env admin) sees everything.
	resp = getJobs(root, "")
	if resp.Total != 5 {
		t.Errorf("root total = %d, want 5", resp.Total)
	}

	// State filter + sort by cluster asc (alpha before beta).
	resp = getJobs(root, "?state=failed")
	if resp.Total != 1 || resp.Jobs[0].ID != "job-bob" {
		t.Errorf("state=failed = %v total=%d", jobIDsOf(resp.Jobs), resp.Total)
	}
	resp = getJobs(root, "?sort=cluster&dir=asc&limit=100")
	if len(resp.Jobs) != 5 || resp.Jobs[4].Cluster != "beta" {
		t.Errorf("cluster asc last = %+v, want beta last (%v)", resp.Jobs, jobIDsOf(resp.Jobs))
	}
	resp = getJobs(root, "?sort=user&dir=desc&limit=100")
	if len(resp.Jobs) != 5 || resp.Jobs[0].User != "root" {
		t.Errorf("user desc first = %+v, want root first (%v)", resp.Jobs, jobIDsOf(resp.Jobs))
	}
	// Invalid sort/state rejected.
	rec = doReq(handler, http.MethodGet, "/api/jobs?sort=nope", "", nil, root)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("invalid sort = %d, want 400", rec.Code)
	}
	rec = doReq(handler, http.MethodGet, "/api/jobs?state=nope", "", nil, root)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("invalid state = %d, want 400", rec.Code)
	}

	// Pagination.
	resp = getJobs(root, "?limit=2&offset=0")
	if len(resp.Jobs) != 2 || resp.Total != 5 || resp.Limit != 2 || resp.Offset != 0 {
		t.Errorf("page1 = %v total=%d limit=%d offset=%d", jobIDsOf(resp.Jobs), resp.Total, resp.Limit, resp.Offset)
	}
	resp = getJobs(root, "?limit=2&offset=4")
	if len(resp.Jobs) != 1 || resp.Total != 5 {
		t.Errorf("last page = %v total=%d, want 1/5", jobIDsOf(resp.Jobs), resp.Total)
	}

	// Retention: saving jobsRetentionDays=1 prunes the 10-day-old record.
	rec = doReq(handler, http.MethodGet, "/api/settings", "", nil, root)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET settings = %d", rec.Code)
	}
	var settingsResp struct {
		Settings map[string]any `json:"settings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &settingsResp); err != nil {
		t.Fatal(err)
	}
	storageSection, _ := settingsResp.Settings["storage"].(map[string]any)
	if storageSection == nil {
		storageSection = map[string]any{}
		settingsResp.Settings["storage"] = storageSection
	}
	storageSection["jobsRetentionDays"] = 1
	rawSettings, err := json.Marshal(settingsResp.Settings)
	if err != nil {
		t.Fatal(err)
	}
	rec = doReq(handler, http.MethodPut, "/api/settings", string(rawSettings), jsonH, root)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT settings retention = %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"jobsRetentionDays":1`) {
		t.Errorf("settings response missing retention: %s", rec.Body.String())
	}
	resp = getJobs(root, "")
	if resp.Total != 4 {
		t.Errorf("after retention prune total = %d, want 4 (%v)", resp.Total, jobIDsOf(resp.Jobs))
	}
	for _, j := range resp.Jobs {
		if j.ID == "job-old" {
			t.Error("job-old should have been pruned by 1-day retention")
		}
	}
}

func TestGetJobDetailVisibility(t *testing.T) {
	srv, err := NewServer(config.Config{
		StoreDSN:     filepath.Join(t.TempDir(), "clusters.json"),
		DataDir:      t.TempDir(),
		AuthUsername: "root",
		AuthPassword: "root-password-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	handler := srv.Handler()

	root := loginCookies(t, handler, `{"username":"root","password":"root-password-1"}`)
	rec := postJSON(t, handler, "/api/groups", `{"name":"ops","roles":["viewer"]}`, root)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create group = %d %s", rec.Code, rec.Body.String())
	}
	rec = postJSON(t, handler, "/api/groups", `{"name":"devs","roles":["viewer"]}`, root)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create group = %d %s", rec.Code, rec.Body.String())
	}
	createUser := func(username, group string) userJSON {
		t.Helper()
		rec := postJSON(t, handler, "/api/users",
			`{"username":"`+username+`","password":"correct-horse-1","groups":["`+group+`"]}`, root)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create user %s = %d %s", username, rec.Code, rec.Body.String())
		}
		var u userJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	alice := createUser("alice", "ops")
	bob := createUser("bob", "devs")

	finished := time.Now().UTC()
	seedJob(t, srv, model.JobRecord{
		ID: "job-detail", Cluster: "alpha", User: "alice", Subject: "user:" + alice.ID,
		Provider: "managed", Groups: []string{"ops"}, Action: "deploy", State: "failed",
		Error: "boom", Logs: []string{"[16:00:00] starting", "[16:00:01] ERROR: boom"},
		StartedAt: finished.Add(-time.Minute), FinishedAt: &finished,
	})

	aliceCookies := loginCookies(t, handler, `{"username":"alice","password":"correct-horse-1"}`)
	bobCookies := loginCookies(t, handler, `{"username":"bob","password":"correct-horse-1"}`)

	get := func(cookies []*http.Cookie, id string) *httptest.ResponseRecorder {
		return doReq(handler, http.MethodGet, "/api/jobs/"+id, "", nil, cookies)
	}

	// Owner (same subject) and privileged root can read the detail incl. logs.
	for name, cookies := range map[string][]*http.Cookie{"alice": aliceCookies, "root": root} {
		rec := get(cookies, "job-detail")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s detail = %d %s", name, rec.Code, rec.Body.String())
		}
		var detail model.JobRecord
		if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
			t.Fatal(err)
		}
		if detail.State != "failed" || len(detail.Logs) != 2 || detail.Logs[1] != "[16:00:01] ERROR: boom" {
			t.Errorf("%s detail = %+v", name, detail)
		}
	}
	// Bob (different group) gets 404 — existence is not leaked.
	rec = get(bobCookies, "job-detail")
	if rec.Code != http.StatusNotFound {
		t.Errorf("bob detail = %d, want 404", rec.Code)
	}
	// Missing job and anonymous.
	rec = get(root, "no-such-job")
	if rec.Code != http.StatusNotFound {
		t.Errorf("missing job = %d, want 404", rec.Code)
	}
	rec = doReq(handler, http.MethodGet, "/api/jobs/job-detail", "", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous detail = %d, want 401", rec.Code)
	}
	_ = bob
}

func TestListJobsFiltersByDomain(t *testing.T) {
	srv, err := NewServer(config.Config{
		StoreDSN:     filepath.Join(t.TempDir(), "clusters.json"),
		DataDir:      t.TempDir(),
		AuthUsername: "root",
		AuthPassword: "root-password-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	handler := srv.Handler()
	root := loginCookies(t, handler, "{\"username\":\"root\",\"password\":\"root-password-1\"}")

	now := time.Now().UTC()
	seedJob(t, srv, model.JobRecord{ID: "job-prod", Cluster: "alpha", Domain: "prod.example.com", Action: "deploy", State: "completed", StartedAt: now.Add(-time.Hour)})
	seedJob(t, srv, model.JobRecord{ID: "job-dev", Cluster: "beta", Domain: "dev.example.com", Action: "deploy", State: "completed", StartedAt: now})

	rec := doReq(handler, http.MethodGet, "/api/jobs?domain=prod", "", nil, root)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var got jobsListResp
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if ids := jobIDsOf(got.Jobs); len(ids) != 1 || ids[0] != "job-prod" {
		t.Fatalf("domain=prod jobs = %v, want [job-prod]", ids)
	}
}
