package handlers

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/goharbormaster/harbormaster/internal/k8s"
)

const backupsListTimeout = 30 * time.Second

// backupsResponse is GET /api/clusters/{id}/backups: Velero
// presence, backup storage location health and the Backup list.
type backupsResponse struct {
	Installed bool                       `json:"installed"`
	Locations []k8s.VeleroBackupLocation `json:"locations"`
	Backups   []k8s.VeleroBackup         `json:"backups"`
}

// HandleListBackups serves GET /api/clusters/{id}/backups. Read-only
// over velero.io/v1 Backup and BackupStorageLocation objects; a
// cluster without the Velero CRDs answers installed=false instead of
// an error so the tab can offer the catalog install.
func (s *Server) HandleListBackups(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterWithKubeconfig(w, r)
	if !ok {
		return
	}
	client, err := k8s.ConnectFromKubeconfig(rec.Kubeconfig, rec, defaultConnectTimeout)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Failed to connect to cluster: "+err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), backupsListTimeout)
	defer cancel()

	res := backupsResponse{Locations: []k8s.VeleroBackupLocation{}, Backups: []k8s.VeleroBackup{}}
	backups, err := client.ListVeleroBackups(ctx)
	if errors.Is(err, k8s.ErrVeleroNotInstalled) {
		writeJSON(w, http.StatusOK, res)
		return
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, "Failed to list Velero backups: "+err.Error())
		return
	}
	res.Installed = true
	if res.Locations, err = client.ListVeleroBackupLocations(ctx); err != nil && !errors.Is(err, k8s.ErrVeleroNotInstalled) {
		writeError(w, http.StatusBadGateway, "Failed to list Velero backup storage locations: "+err.Error())
		return
	}
	res.Backups = backups
	writeJSON(w, http.StatusOK, res)
}
