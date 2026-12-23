package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/apps"
	"github.com/goharbormaster/harbormaster/internal/storage"
)

const maxAppUploadSize = 64 << 20 // 64 MB

func (s *Server) HandleListApps(w http.ResponseWriter, r *http.Request) {
	list, err := s.appsMgr.ListApps()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) HandleUploadApp(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAppUploadSize)
	if err := r.ParseMultipartForm(maxAppUploadSize); err != nil {
		writeError(w, http.StatusBadRequest, "Failed to parse multipart upload: "+err.Error())
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}

	appName := strings.TrimSpace(r.FormValue("name"))
	data, filename, err := readUploadedFormFile(r, "file")
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errReadFileFailed) {
			status = http.StatusInternalServerError
		}
		writeError(w, status, err.Error())
		return
	}

	pkg, err := s.processAppUpload(r, appName, filename, data)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, pkg)
}

func (s *Server) HandleInstallApp(w http.ResponseWriter, r *http.Request) {
	var req apps.InstallRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}

	rec, err := s.resolveCluster(r.Context(), req.Cluster)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Target cluster not found")
		return
	}
	if errors.Is(err, storage.ErrAmbiguousCluster) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to load target cluster: "+err.Error())
		return
	}
	if rec.Kubeconfig == "" {
		writeError(w, http.StatusBadRequest, "Target cluster has no kubeconfig available")
		return
	}

	if err := s.appsMgr.StartAsyncInstall(r.Context(), rec.Kubeconfig, req, rec); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]string{"status": "started"})
}

func (s *Server) HandleDeleteApp(w http.ResponseWriter, r *http.Request) {
	appID := strings.TrimSpace(r.PathValue("id"))
	if appID == "" {
		writeError(w, http.StatusBadRequest, "App ID is required")
		return
	}

	if err := s.appsMgr.DeleteApp(appID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"status": "deleted",
		"id":     appID,
	})
}

func (s *Server) HandlePreviewApp(w http.ResponseWriter, r *http.Request) {
	var req apps.InstallRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	rec, err := s.resolveCluster(r.Context(), req.Cluster)
	if err != nil {
		writeClusterResolveError(w, err)
		return
	}
	objects, err := s.appsMgr.PreviewApp(r.Context(), req, rec)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"objects": objects})
}

func (s *Server) processAppUpload(r *http.Request, appName, filename string, data []byte) (apps.AppPackage, error) {
	ext := strings.ToLower(filepath.Ext(filename))
	if ext == ".yaml" || ext == ".yml" {
		if appName == "" {
			return apps.AppPackage{}, errors.New("app name is required for YAML apps")
		}

		readmeBytes, _, _ := readUploadedFormFile(r, "readme")
		iconBytes, iconFilename, iconErr := readUploadedFormFile(r, "icon")
		var iconExt string
		if iconErr == nil {
			iconExt = filepath.Ext(iconFilename)
		}

		return s.appsMgr.SaveUploadedYamlApp(appName, data, readmeBytes, iconBytes, iconExt)
	}

	targetFilename := filename
	if appName != "" {
		targetFilename = appName + ".tgz"
	}

	return s.appsMgr.SaveUploadedTgz(targetFilename, data)
}
