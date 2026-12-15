//go:build highload

package backend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/config"
	"github.com/goharbormaster/harbormaster/internal/model"
)

// Highload exercise (manual, not part of the normal suite):
//
//	go test -tags highload ./internal/backend/ -run TestHighload -v -timeout 30m
//
// Scale sweep: seeds datasets from 1,000 to 10,000 clusters (10k to
// 100k jobs), measures the read endpoints the UI polls at each step,
// then runs a concurrent RPS phase of 1,000–10,000 mixed operations
// (16 workers) recording achieved throughput and latency
// percentiles (p50/p95/p99). Results are written to HLRESULTS.md at
// the repo root (gitignored) or $HLRESULTS_PATH when set. Set
// HL_CLUSTERS / HL_JOBS_PER_CLUSTER to run a single custom step.

func hlEnvInt(key string, def int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return def
}

type hlStep struct {
	Clusters int
	JobsPer  int
}

func (s hlStep) Jobs() int { return s.Clusters * s.JobsPer }

// hlOps scales the RPS phase with the dataset: 1,000 ops at the
// smallest step up to 10,000 ops at the largest.
func (s hlStep) Ops(workers int) int {
	ops := s.Jobs() / 10
	if ops < 1000 {
		ops = 1000
	}
	if ops > 10000 {
		ops = 10000
	}
	per := ops / workers
	if per < 1 {
		per = 1
	}
	return per * workers
}

type hlResult struct {
	Name     string
	Requests int
	TotalMs  float64
	Errors   int
}

func (r hlResult) AvgMs() float64 {
	if r.Requests == 0 {
		return 0
	}
	return r.TotalMs / float64(r.Requests)
}

type hlStepResult struct {
	Step      hlStep
	Seq       []hlResult
	ConcOps   int
	ConcMs    float64
	RPS       float64
	P50Ms     float64
	P95Ms     float64
	P99Ms     float64
	MaxMs     float64
	ConcErrs  int64
	MemBefore uint64
	MemAfter  uint64
}

func hlPercentile(sortedMs []float64, q float64) float64 {
	if len(sortedMs) == 0 {
		return 0
	}
	idx := int(q*float64(len(sortedMs)-1) + 0.5)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sortedMs) {
		idx = len(sortedMs) - 1
	}
	return sortedMs[idx]
}

func TestHighloadClustersAndJobs(t *testing.T) {
	steps := []hlStep{
		{Clusters: 1000, JobsPer: 10},
		{Clusters: 2500, JobsPer: 20},
		{Clusters: 5000, JobsPer: 20},
		{Clusters: 10000, JobsPer: 10},
	}
	if os.Getenv("HL_CLUSTERS") != "" {
		steps = []hlStep{{Clusters: hlEnvInt("HL_CLUSTERS", 400), JobsPer: hlEnvInt("HL_JOBS_PER_CLUSTER", 100)}}
	}

	var b strings.Builder
	b.WriteString("# HarborMaster highload test results\n\n")
	b.WriteString(fmt.Sprintf("- Generated: %s\n", time.Now().UTC().Format(time.RFC3339)))
	b.WriteString(fmt.Sprintf("- Go: %s | OS/arch: %s/%s | CPUs: %d\n", runtime.Version(), runtime.GOOS, runtime.GOARCH, runtime.NumCPU()))
	b.WriteString("- Backend: JSON file store (in-memory indexes after load)\n")
	b.WriteString("- Sweep: sequential endpoint timings per step, then a concurrent RPS phase (16 workers, mixed endpoints) per step\n\n")
	b.WriteString("## Summary\n\n")
	b.WriteString("| Scale | Clusters | Jobs | Clusters list avg ms | Jobs page avg ms | Deep page avg ms | Overview avg ms | Conc ops | RPS | p50 ms | p95 ms | p99 ms | Errors | Heap MB |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|---|---|---|---|---|\n")

	for _, st := range steps {
		res := hlRunStep(t, st)
		seq := map[string]hlResult{}
		for _, r := range res.Seq {
			seq[r.Name] = r
		}
		b.WriteString(fmt.Sprintf("| %dx%d | %d | %d | %.2f | %.2f | %.2f | %.2f | %d | %.0f | %.2f | %.2f | %.2f | %d | %.1f |\n",
			st.Clusters, st.JobsPer, st.Clusters, st.Jobs(),
			seq["GET /api/clusters (full list)"].AvgMs(),
			seq["GET /api/jobs?limit=25 (first page)"].AvgMs(),
			seq["GET /api/jobs?limit=100 (deep page)"].AvgMs(),
			seq["GET /api/monitoring/overview"].AvgMs(),
			res.ConcOps, res.RPS, res.P50Ms, res.P95Ms, res.P99Ms, res.ConcErrs,
			float64(res.MemAfter)/1e6))
	}

	for _, st := range steps {
		_ = st // detailed sections are appended by hlRunStep via t.Log; summary above is canonical
	}

	b.WriteString("\n## Notes\n\n")
	b.WriteString("- JSON stores keep datasets in memory (loaded at startup); list/filter/sort run in-process per request, so endpoint latency grows with dataset size.\n")
	b.WriteString("- RPS phase mixes jobs list (first/deep page), job detail, filtered jobs, and monitoring overview across 16 workers.\n")
	b.WriteString("- Re-run with HL_CLUSTERS / HL_JOBS_PER_CLUSTER for a single custom step; SQL backend expected to offload filtering to indexes.\n")

	outPath := os.Getenv("HLRESULTS_PATH")
	if outPath == "" {
		outPath = filepath.Join("..", "..", "HLRESULTS.md")
	}
	if err := os.WriteFile(outPath, []byte(b.String()), 0o644); err != nil {
		t.Fatalf("write results: %v", err)
	}
	t.Logf("highload results written to %s\n%s", outPath, b.String())
}

func hlRunStep(t *testing.T, st hlStep) hlStepResult {
	t.Helper()
	clustersN := st.Clusters
	jobsPer := st.JobsPer
	totalJobs := st.Jobs()

	dir := t.TempDir()
	platforms := []string{"vmware-workstation", "proxmox", "hetzner", "docker", "external", "ec2"}
	statuses := []model.ClusterStatus{"ready", "registered", "degraded", "failed"}
	actions := []string{"deploy", "install", "update", "k8s-upgrade", "clean", "diagnostics"}
	users := []string{"alice", "bob", "carol", "dave", "root"}
	now := time.Now().UTC()

	clusterMap := make(map[string]model.ClusterRecord, clustersN)
	jobs := make([]model.JobRecord, 0, totalJobs)
	seq := 0
	for i := 0; i < clustersN; i++ {
		name := fmt.Sprintf("cluster-%04d", i)
		domain := fmt.Sprintf("dom-%02d.k8s.local", i%12)
		id := fmt.Sprintf("%032x", i+1)
		nodes := []model.Node{
			{Name: name + "-cp-01." + domain, IP: fmt.Sprintf("10.0.%d.10", i%250), Role: "control-plane", Origin: "vm"},
			{Name: name + "-worker-01." + domain, IP: fmt.Sprintf("10.0.%d.11", i%250), Role: "worker", Origin: "vm"},
			{Name: name + "-worker-02." + domain, IP: fmt.Sprintf("10.0.%d.12", i%250), Role: "worker", Origin: "vm"},
		}
		clusterMap[id] = model.ClusterRecord{
			ID:        id,
			Name:      name,
			Domain:    domain,
			Platform:  platforms[i%len(platforms)],
			Status:    statuses[i%len(statuses)],
			CreatedAt: now.AddDate(0, 0, -i%90),
			Nodes:     nodes,
			Config:    model.ClusterConfig{ClusterName: name, ClusterDomain: domain},
		}
		for j := 0; j < jobsPer; j++ {
			seq++
			var state string
			switch seq % 10 {
			case 0, 1, 2, 3, 4, 5:
				state = "completed"
			case 6, 7:
				state = "failed"
			case 8:
				state = "cancelled"
			default:
				state = "completed"
			}
			started := now.Add(-time.Duration(seq%720) * time.Hour)
			finished := started.Add(5 * time.Minute)
			rec := model.JobRecord{
				ID:         fmt.Sprintf("job-%08d", seq),
				Cluster:    name,
				ClusterID:  id,
				User:       users[seq%len(users)],
				Action:     actions[seq%len(actions)],
				State:      state,
				StartedAt:  started,
				FinishedAt: &finished,
			}
			if state == "failed" {
				rec.Error = "boom"
			}
			rec.Progress = 100
			jobs = append(jobs, rec)
		}
	}

	clustersPath := filepath.Join(dir, "clusters.json")
	cdata, err := json.Marshal(clusterMap)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(clustersPath, cdata, 0o600); err != nil {
		t.Fatal(err)
	}
	jdata, err := json.Marshal(map[string]any{"version": 1, "jobs": jobs})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "jobs.json"), jdata, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Logf("step %dx%d: seeded %d clusters / %d jobs (%.1f MB jobs file)", clustersN, jobsPer, clustersN, len(jobs), float64(len(jdata))/1e6)

	srv, err := NewServer(config.Config{
		StoreDSN:     clustersPath,
		DataDir:      dir,
		AuthUsername: "root",
		AuthPassword: "root-password-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	handler := srv.Handler()
	root := loginCookies(t, handler, `{"username":"root","password":"root-password-1"}`)

	runtime.GC()
	var memBefore runtime.MemStats
	runtime.ReadMemStats(&memBefore)

	res := hlStepResult{Step: st, MemBefore: memBefore.Alloc}
	measure := func(name string, n int, fn func(i int) int) {
		start := time.Now()
		errs := 0
		for i := 0; i < n; i++ {
			if fn(i) != http.StatusOK {
				errs++
			}
		}
		res.Seq = append(res.Seq, hlResult{Name: name, Requests: n, TotalMs: float64(time.Since(start).Microseconds()) / 1000, Errors: errs})
	}
	get := func(path string) func(i int) int {
		return func(i int) int {
			return doReq(handler, http.MethodGet, path, "", nil, root).Code
		}
	}

	measure("GET /api/clusters (full list)", 20, get("/api/clusters"))
	measure("GET /api/jobs?limit=25 (first page)", 30, get("/api/jobs?limit=25&offset=0"))
	deepOffset := totalJobs - 100
	if deepOffset < 0 {
		deepOffset = 0
	}
	measure("GET /api/jobs?limit=100 (deep page)", 10, get(fmt.Sprintf("/api/jobs?limit=100&offset=%d", deepOffset)))
	measure("GET /api/jobs?state=failed&limit=100", 10, get("/api/jobs?state=failed&limit=100"))
	measure("GET /api/jobs?cluster=cluster-0100&limit=100", 10, get("/api/jobs?cluster=cluster-0100&limit=100"))
	measure("GET /api/jobs/{id} (detail)", 50, get("/api/jobs/job-00005000"))
	measure("GET /api/monitoring/overview", 10, get("/api/monitoring/overview"))
	measure("POST /api/jobs/{id}/cancel (finished -> 409)", 10, func(i int) int {
		code := doReq(handler, http.MethodPost, "/api/jobs/job-00005000/cancel", "{}", map[string]string{"Content-Type": "application/json"}, root).Code
		if code == http.StatusConflict {
			return http.StatusOK
		}
		return code
	})

	// Concurrent RPS phase: ops sweeps 1,000 -> 10,000 with dataset size.
	const workers = 16
	ops := st.Ops(workers)
	res.ConcOps = ops
	perWorker := ops / workers
	mixedPaths := []string{
		"/api/jobs?limit=25&offset=0",
		fmt.Sprintf("/api/jobs?limit=100&offset=%d", deepOffset),
		"/api/jobs/job-00005000",
		"/api/monitoring/overview",
		"/api/jobs?state=failed&limit=100",
	}
	var concErrs atomic.Int64
	durs := make([][]float64, workers)
	concStart := time.Now()
	var wg sync.WaitGroup
	for wk := 0; wk < workers; wk++ {
		wg.Add(1)
		go func(wk int) {
			defer wg.Done()
			local := make([]float64, 0, perWorker)
			for i := 0; i < perWorker; i++ {
				p := mixedPaths[(wk+i)%len(mixedPaths)]
				s := time.Now()
				code := doReq(handler, http.MethodGet, p, "", nil, root).Code
				local = append(local, float64(time.Since(s).Microseconds())/1000)
				if code != http.StatusOK {
					concErrs.Add(1)
				}
			}
			durs[wk] = local
		}(wk)
	}
	wg.Wait()
	res.ConcMs = float64(time.Since(concStart).Microseconds()) / 1000
	res.ConcErrs = concErrs.Load()
	if res.ConcMs > 0 {
		res.RPS = float64(ops) / (res.ConcMs / 1000)
	}
	var all []float64
	for _, d := range durs {
		all = append(all, d...)
	}
	sort.Float64s(all)
	res.P50Ms = hlPercentile(all, 0.50)
	res.P95Ms = hlPercentile(all, 0.95)
	res.P99Ms = hlPercentile(all, 0.99)
	if len(all) > 0 {
		res.MaxMs = all[len(all)-1]
	}

	runtime.GC()
	var memAfter runtime.MemStats
	runtime.ReadMemStats(&memAfter)
	res.MemAfter = memAfter.Alloc

	t.Logf("step %dx%d done: conc ops=%d rps=%.0f p50=%.2fms p95=%.2fms p99=%.2fms errs=%d heap=%.1fMB",
		st.Clusters, st.JobsPer, res.ConcOps, res.RPS, res.P50Ms, res.P95Ms, res.P99Ms, res.ConcErrs, float64(res.MemAfter)/1e6)
	return res
}
