package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGetClusterStatusContextSendsClusterQuery(t *testing.T) {
	var gotCluster string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCluster = r.URL.Query().Get("cluster")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"state":"running","action":"deploy","progress":42,"stage":"Creating VMs","logs":["hi"]}`))
	}))
	defer srv.Close()

	st, err := New(srv.URL).GetClusterStatusContext(context.Background(), "my cluster")
	if err != nil {
		t.Fatalf("GetClusterStatusContext: %v", err)
	}
	if gotCluster != "my cluster" {
		t.Errorf("cluster query = %q, want %q", gotCluster, "my cluster")
	}
	if st.State != "running" || st.Progress != 42 || len(st.Logs) != 1 {
		t.Errorf("unexpected status: %+v", st)
	}
}

func TestGetStatusContextNoClusterQuery(t *testing.T) {
	var sawQuery bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawQuery = r.URL.RawQuery != ""
		_, _ = w.Write([]byte(`{"state":"idle","logs":[]}`))
	}))
	defer srv.Close()

	if _, err := New(srv.URL).GetStatusContext(context.Background()); err != nil {
		t.Fatalf("GetStatusContext: %v", err)
	}
	if sawQuery {
		t.Error("unscoped status should not send a cluster query")
	}
}

func TestWithTokenSendsBearerHeader(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"state":"idle","logs":[]}`))
	}))
	defer srv.Close()

	if _, err := New(srv.URL, WithToken("sekret")).GetStatusContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer sekret" {
		t.Errorf("Authorization = %q, want %q", gotAuth, "Bearer sekret")
	}

	// Without a token no header is sent (dev/loopback mode).
	gotAuth = "unchanged"
	if _, err := New(srv.URL).GetStatusContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "" {
		t.Errorf("no token configured but header sent: %q", gotAuth)
	}
}

func TestUploadDrydockMultipart(t *testing.T) {
	var gotName, gotBinary, gotReadme, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse multipart: %v", err)
			return
		}
		gotName = r.FormValue("name")
		f, _, err := r.FormFile("binary")
		if err != nil {
			t.Errorf("binary part: %v", err)
			return
		}
		defer f.Close()
		b, _ := io.ReadAll(f)
		gotBinary = string(b)
		if rf, _, err := r.FormFile("readme"); err == nil {
			defer rf.Close()
			rb, _ := io.ReadAll(rf)
			gotReadme = string(rb)
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	err := New(srv.URL, WithToken("tok")).UploadDrydock("mydrydock", []byte("BIN"), []byte("# readme"))
	if err != nil {
		t.Fatal(err)
	}
	if gotName != "mydrydock" || gotBinary != "BIN" || gotReadme != "# readme" || gotAuth != "Bearer tok" {
		t.Errorf("upload mismatch: name=%q bin=%q readme=%q auth=%q", gotName, gotBinary, gotReadme, gotAuth)
	}
}
