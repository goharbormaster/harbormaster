package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/apps"
	"github.com/goharbormaster/harbormaster/internal/model"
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

// HandleListAppVersions serves GET /api/apps/{id}/versions: the published
// Helm chart versions of a catalog app, newest first (the first entry is
// the latest). An unreachable repository index is not an error - the
// response carries an empty list plus `error` and the dialog falls back to
// "latest".
func (s *Server) HandleListAppVersions(w http.ResponseWriter, r *http.Request) {
	appID := strings.TrimSpace(r.PathValue("id"))
	if appID == "" {
		writeError(w, http.StatusBadRequest, "App ID is required")
		return
	}
	out, err := s.appsMgr.ListChartVersions(r.Context(), appID)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// HandleListAppBundles serves GET /api/bundles: the catalog app bundles
// (scripts/bundles/bundles.yaml, generated next to the catalog) with every extends
// chain resolved into one ordered app list.
func (s *Server) HandleListAppBundles(w http.ResponseWriter, r *http.Request) {
	bundles, err := apps.LoadBundles(filepath.Join(s.cfg.DataDir, apps.BundlesDirName))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to load app bundles: "+err.Error())
		return
	}
	resolved, err := apps.ResolveBundles(bundles)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid app bundles: "+err.Error())
		return
	}
	if resolved == nil {
		resolved = []model.AppBundle{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"bundles": resolved})
}

// HandleUploadBundle serves POST /api/bundles (multipart file field
// "file"): validates the bundle definition and stores each bundle as
// <data-dir>/bundles/<id>/<id>.yaml (README.md beside it).
func (s *Server) HandleUploadBundle(w http.ResponseWriter, r *http.Request) {
	// Cap the whole body, not just the file field: ParseMultipartForm's
	// argument is only the in-memory limit, the rest spills to temp disk.
	r.Body = http.MaxBytesReader(w, r.Body, maxDrydockUploadSize)
	if err := r.ParseMultipartForm(maxDrydockUploadSize); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid multipart payload: "+err.Error())
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "Bundle file is required (multipart field \"file\")")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Failed to read bundle file: "+err.Error())
		return
	}
	uploaded, err := apps.ParseBundles(data)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// The upload must resolve together with the existing bundles
	// (unknown extends target, cycles, duplicate ids are caught here).
	dir := filepath.Join(s.cfg.DataDir, apps.BundlesDirName)
	existing, err := apps.LoadBundles(dir)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to load bundles: "+err.Error())
		return
	}
	ids := map[string]bool{}
	for _, b := range existing {
		ids[b.ID] = true
	}
	for _, b := range uploaded {
		if ids[b.ID] {
			writeError(w, http.StatusConflict, fmt.Sprintf("bundle %q already exists", b.ID))
			return
		}
		ids[b.ID] = true
	}
	if _, err := apps.ResolveBundles(append(existing, uploaded...)); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid bundle: "+err.Error())
		return
	}
	for _, b := range uploaded {
		if err := apps.SaveBundleDir(filepath.Join(dir, b.ID), b); err != nil {
			writeError(w, http.StatusInternalServerError, "Failed to save bundle: "+err.Error())
			return
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"status": "uploaded", "bundles": len(uploaded)})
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
