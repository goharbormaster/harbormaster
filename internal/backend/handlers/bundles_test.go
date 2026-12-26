package handlers

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func bundleUploadRequest(t *testing.T, filename, content string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/bundles", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func TestHandleUploadBundleRefusesOverwriteAndUnsafeID(t *testing.T) {
	s := newTestServer(newFakeClusterStore())
	s.cfg.DataDir = t.TempDir()
	s.cfg.Normalize()

	rec := httptest.NewRecorder()
	s.HandleUploadBundle(rec, bundleUploadRequest(t, "custom.yaml", "id: custom\nname: Custom\n"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("first upload status = %d, body: %s", rec.Code, rec.Body.String())
	}

	// Re-uploading an existing bundle id must not silently replace it.
	rec = httptest.NewRecorder()
	s.HandleUploadBundle(rec, bundleUploadRequest(t, "renamed.yaml", "id: custom\nname: Changed\n"))
	if rec.Code != http.StatusConflict {
		t.Fatalf("overwrite upload status = %d, want 409", rec.Code)
	}
	saved, err := os.ReadFile(filepath.Join(s.cfg.DataDir, "bundles", "custom", "custom.yaml"))
	if err != nil || !bytes.Contains(saved, []byte("id: custom")) {
		t.Fatalf("original bundle file changed: %q, %v", saved, err)
	}

	// A reserved/unsafe bundle id is rejected before any file is written.
	rec = httptest.NewRecorder()
	s.HandleUploadBundle(rec, bundleUploadRequest(t, ".", "id: '../escape'\nname: Bad\n"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unsafe id upload status = %d, want 400", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(s.cfg.DataDir), "escape.yaml")); err == nil {
		t.Fatal("bundle upload escaped the bundles directory")
	}
}
