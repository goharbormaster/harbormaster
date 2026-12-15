package handlers

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
)

// isBareKubeconfigName reports whether a kubeconfig path is a plain
// file name with no directory component.
func isBareKubeconfigName(p string) bool {
	return p != "" && !filepath.IsAbs(p) && !strings.ContainsAny(p, `/\`)
}

// kubeconfigWritePath resolves a desired kubeconfig output path for
// storage. Writes are ALWAYS confined to <dataDir>/kubeconfigs under
// the file's base name — a caller-supplied absolute/relative path
// must never let a deploy overwrite arbitrary server files (e.g.
// settings.json). The "incluster" sentinel passes through. Reads
// (kubeconfigReadPath) keep legacy behavior for pre-existing records.
func (s *Server) kubeconfigWritePath(desired string) string {
	desired = strings.TrimSpace(desired)
	if desired == "" || k8s.IsInClusterPath(desired) {
		return desired
	}
	return filepath.Join(s.cfg.KubeconfigsDir, filepath.Base(desired))
}

// kubeconfigReadPath resolves a stored kubeconfig path for reading:
// bare names prefer the kubeconfigs dir, falling back to the legacy
// working-directory-relative file (pre-fix records); paths with a
// directory component are used as-is.
func (s *Server) kubeconfigReadPath(stored string) string {
	if !isBareKubeconfigName(stored) {
		return stored
	}
	joined := filepath.Join(s.cfg.KubeconfigsDir, stored)
	if _, err := os.Stat(joined); err == nil {
		return joined
	}
	return stored
}

// withResolvedKubeconfig rewrites a record's kubeconfig paths to
// their read locations (see kubeconfigReadPath).
func (s *Server) withResolvedKubeconfig(rec model.ClusterRecord) model.ClusterRecord {
	if rec.Kubeconfig != "" {
		rec.Kubeconfig = s.kubeconfigReadPath(rec.Kubeconfig)
	}
	if rec.Config.Provision.KubeconfigOut != "" {
		rec.Config.Provision.KubeconfigOut = s.kubeconfigReadPath(rec.Config.Provision.KubeconfigOut)
	}
	return rec
}
