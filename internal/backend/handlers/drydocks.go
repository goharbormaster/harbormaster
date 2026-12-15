package handlers

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/api"
	"github.com/goharbormaster/harbormaster/internal/drydocks"
	"github.com/goharbormaster/harbormaster/internal/model"
)

const (
	maxDrydockUploadSize = 100 << 20 // 100 MB
	tempDrydockPrefix    = ".tmp-"
)

var errPluginValidationFail = errors.New("plugin validation failed")

func (s *Server) HandleListDrydocks(w http.ResponseWriter, r *http.Request) {
	dir := s.drydocksDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			writeJSON(w, http.StatusOK, []api.DrydockInfo{})
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	list := make([]api.DrydockInfo, 0, len(entries))
	seen := map[string]bool{}
	for _, entry := range entries {
		if !isDrydockPluginEntry(entry) {
			continue
		}
		// De-duplicate by stem (first-seen wins).
		stem := pluginStem(entry.Name())
		if seen[stem] {
			continue
		}
		seen[stem] = true

		info, err := entry.Info()
		if err != nil {
			continue
		}

		list = append(list, buildDrydockInfo(dir, s.cfg.DrydocksDir, entry.Name(), info.Size()))
	}

	writeJSON(w, http.StatusOK, list)
}

func (s *Server) HandleInstallDrydock(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxDrydockUploadSize)
	if err := r.ParseMultipartForm(maxDrydockUploadSize); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart form: "+err.Error())
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}

	file, header, err := r.FormFile("binary")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing 'binary' file field")
		return
	}
	defer file.Close()

	name, err := resolveDrydockName(r.FormValue("name"), header.Filename)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	dir := s.drydocksDir()
	dstPath, connSchema, additionalSchema, perNodeSchema, settingsSchema, err := stageAndInstallPlugin(dir, s.cfg.DrydocksDir, name, file)
	if err != nil {
		if errors.Is(err, errPluginValidationFail) {
			slog.Warn("rejected invalid drydock plugin upload", "name", name, "error", err)
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	saveOptionalDrydockReadme(r, dir, name)

	slog.Info("validated and installed drydock plugin", "name", name, "connection fields", len(connSchema), "additional fields", len(additionalSchema), "per-node fields", len(perNodeSchema), "settings fields", len(settingsSchema))
	s.dispatchEvent("plugin.installed", "info", fmt.Sprintf("Drydock plugin %q installed", name), "", "plugin", nil,
		map[string]string{"kind": "drydock", "plugin": name})
	writeJSON(w, http.StatusCreated, map[string]any{
		"status":           "installed",
		"name":             name,
		"path":             dstPath,
		"connSchema":       connSchema,
		"additionalSchema": additionalSchema,
		"perNodeSchema":    perNodeSchema,
		"settingsSchema":   settingsSchema,
	})
}

func (s *Server) HandleRemoveDrydock(w http.ResponseWriter, r *http.Request) {
	name, err := sanitizeDrydockName(r.PathValue("name"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	dir := s.drydocksDir()
	binPath := filepath.Join(dir, name+model.DrydockBinaryExt)
	if _, err := os.Stat(binPath); os.IsNotExist(err) {
		writeError(w, http.StatusNotFound, fmt.Sprintf("drydock %q not found", name))
		return
	}
	if err := os.Remove(binPath); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = os.Remove(filepath.Join(dir, name+".md"))

	s.dispatchEvent("plugin.removed", "warning", fmt.Sprintf("Drydock plugin %q removed", name), "", "plugin", nil,
		map[string]string{"kind": "drydock", "plugin": name})
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "removed",
		"name":   name,
	})
}

func (s *Server) drydocksDir() string {
	return filepath.Join(s.cfg.DrydocksDir, runtime.GOOS, runtime.GOARCH)
}

func isDrydockPluginEntry(entry os.DirEntry) bool {
	name := entry.Name()
	return !entry.IsDir() &&
		strings.HasSuffix(name, model.DrydockBinaryExt) &&
		!strings.HasPrefix(name, tempDrydockPrefix)
}

func isBarrelmanPluginEntry(entry os.DirEntry) bool {
	name := entry.Name()
	return !entry.IsDir() &&
		strings.HasSuffix(name, model.BarrelmanBinaryExt) &&
		!strings.HasPrefix(name, tempDrydockPrefix)
}

// pluginStem strips a known plugin binary extension (.hdp/.hbp).
func pluginStem(filename string) string {
	for _, ext := range []string{model.DrydockBinaryExt, model.BarrelmanBinaryExt} {
		filename = strings.TrimSuffix(filename, ext)
	}
	return filename
}

func buildDrydockInfo(dir, baseDir, filename string, size int64) api.DrydockInfo {
	name := pluginStem(filename)
	fullPath := filepath.Join(dir, filename)

	var desc string
	if mdBytes, err := os.ReadFile(filepath.Join(dir, name+".md")); err == nil {
		desc = strings.TrimSpace(string(mdBytes))
	}

	connSchema, additionalSchema, perNodeSchema, settingsSchema, err := drydocks.LoadPluginSchema(baseDir, name)
	if err != nil {
		slog.Warn("failed to load built-in schema from plugin", "plugin", name, "error", err)
		connSchema = []model.ConnFieldSchema{}
		additionalSchema = []model.AdditionalFieldSchema{}
		perNodeSchema = []model.PerNodeFieldSchema{}
		settingsSchema = []model.SettingsFieldSchema{}
	}
	if perNodeSchema == nil {
		perNodeSchema = []model.PerNodeFieldSchema{}
	}
	if settingsSchema == nil {
		settingsSchema = []model.SettingsFieldSchema{}
	}

	return api.DrydockInfo{
		Name:             name,
		OS:               runtime.GOOS,
		Arch:             runtime.GOARCH,
		Path:             fullPath,
		SizeBytes:        size,
		Description:      desc,
		ConnSchema:       connSchema,
		AdditionalSchema: additionalSchema,
		PerNodeSchema:    perNodeSchema,
		SettingsSchema:   settingsSchema,
	}
}

func resolveDrydockName(formName, filename string) (string, error) {
	raw := strings.TrimSpace(formName)
	if raw == "" {
		raw = strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	}
	return sanitizeDrydockName(raw)
}

func sanitizeDrydockName(raw string) (string, error) {
	clean := filepath.Base(strings.TrimSpace(raw))
	if clean == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, tempDrydockPrefix) {
		return "", errors.New("invalid drydock name")
	}
	return clean, nil
}

func stageAndInstallPlugin(dir, baseDir, name string, src io.Reader) (string, []model.ConnFieldSchema, []model.AdditionalFieldSchema, []model.PerNodeFieldSchema, []model.SettingsFieldSchema, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", nil, nil, nil, nil, err
	}

	tmpFile, err := os.CreateTemp(dir, tempDrydockPrefix+"validate-*"+model.DrydockBinaryExt)
	if err != nil {
		return "", nil, nil, nil, nil, fmt.Errorf("creating temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer func() {
		if tmpPath != "" {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmpFile, src); err != nil {
		_ = tmpFile.Close()
		return "", nil, nil, nil, nil, fmt.Errorf("saving upload: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return "", nil, nil, nil, nil, fmt.Errorf("closing temp file: %w", err)
	}
	if err := os.Chmod(tmpPath, 0755); err != nil {
		return "", nil, nil, nil, nil, fmt.Errorf("chmod temp file: %w", err)
	}

	tempPluginName := pluginStem(filepath.Base(tmpPath))
	connSchema, additionalSchema, perNodeSchema, settingsSchema, err := drydocks.LoadPluginSchema(baseDir, tempPluginName)
	if err != nil {
		return "", nil, nil, nil, nil, fmt.Errorf("%w: %v", errPluginValidationFail, err)
	}

	dstPath := filepath.Join(dir, name+model.DrydockBinaryExt)
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return "", nil, nil, nil, nil, fmt.Errorf("activating plugin: %w", err)
	}
	tmpPath = ""

	return dstPath, connSchema, additionalSchema, perNodeSchema, settingsSchema, nil
}

func saveOptionalDrydockReadme(r *http.Request, dir, name string) {
	if mdBytes, _, err := readUploadedFormFile(r, "readme"); err == nil {
		_ = os.WriteFile(filepath.Join(dir, name+".md"), mdBytes, 0644)
	}
}
