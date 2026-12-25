package handlers

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
)

// bilgeTick is how often the automatic cleanup checks due clusters.
const bilgeTick = time.Minute

// bilgeAutoMinAge protects recent objects in automatic runs.
const bilgeAutoMinAge = 24 * time.Hour

// bilgeLoop runs the per-cluster automatic cleanup (Bilge settings on the
// cluster record). Each due cluster gets one regular cluster job.
func (s *Server) bilgeLoop() {
	defer s.loopsWG.Done()
	ticker := time.NewTicker(bilgeTick)
	defer ticker.Stop()
	for {
		select {
		case <-s.bilgeDone:
			return
		case <-ticker.C:
			s.runBilgeTick()
		}
	}
}

func (s *Server) runBilgeTick() {
	clusters, err := s.store.List(context.Background())
	if err != nil {
		return
	}
	for _, rec := range clusters {
		cfg := rec.Config.GarbageCollector
		if !cfg.Enabled || strings.TrimSpace(rec.Kubeconfig) == "" {
			continue
		}
		interval := time.Duration(cfg.IntervalMinutes) * time.Minute
		if interval <= 0 {
			interval = time.Hour
		}
		if !cfg.LastRunAt.IsZero() && time.Since(cfg.LastRunAt) < interval {
			continue
		}
		s.startBilgeJob(rec)
	}
}

// startBilgeJob runs one automatic cleanup as a cluster job: scan, delete
// the safe items, remember the run time.
func (s *Server) startBilgeJob(rec model.ClusterRecord) {
	job, ctx, cancel, ok := s.jobMgr.TryBeginForCluster(context.Background(), rec.ID, rec.Name,
		"garbage-collect", 0, "Bilge cleanup", "", 10*time.Minute)
	if !ok {
		return
	}
	go func() {
		defer cancel()
		client, err := k8s.ConnectFromKubeconfig(rec.Kubeconfig, rec, 30*time.Second)
		if err != nil {
			job.Fail("connect: " + err.Error())
			return
		}
		job.SetStage(20, "Scanning stale objects...")
		minAge := bilgeAutoMinAge
		if configured := time.Duration(rec.Config.GarbageCollector.MinAgeMinutes) * time.Minute; configured > minAge {
			minAge = configured
		}
		items, err := client.ScanGarbage(ctx, k8s.GarbageOptions{MinAge: minAge, MaxItems: 500})
		if err != nil {
			job.Fail("scan: " + err.Error())
			return
		}
		items = applyBilgeRules(items, effectiveBilgeRules(rec.Config.GarbageCollector))
		safe := make([]k8s.GarbageItem, 0, len(items))
		for _, item := range items {
			if item.Risk == k8s.GarbageRiskSafe {
				safe = append(safe, item)
			}
		}
		job.Log(fmt.Sprintf("Bilge: %d stale object(s), deleting %d", len(items), len(safe)))
		if len(safe) > 0 {
			job.SetStage(60, "Deleting stale objects...")
			deleted, failed, derr := client.DeleteGarbage(ctx, safe)
			job.Log(fmt.Sprintf("Bilge: deleted %d, failed %d", deleted, len(failed)))
			if derr != nil {
				job.Fail("delete: " + derr.Error())
				return
			}
			s.dispatchEvent("garbage.collected", "info",
				fmt.Sprintf("Bilge removed %d object(s) on cluster %q", deleted, rec.Name), "",
				"bilge", &rec, map[string]string{"deleted": fmt.Sprintf("%d", deleted)})
		}
		if latest, err := s.store.Get(context.Background(), rec.ID); err == nil {
			latest.Config.GarbageCollector.LastRunAt = time.Now().UTC()
			_ = s.store.Upsert(context.Background(), latest)
		}
		job.SetStage(100, "Done")
		job.Complete(nil, "")
	}()
}
