package cmd

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestParseDrydockSpec(t *testing.T) {
	tests := []struct {
		spec         string
		author, repo string
		wantErr      bool
	}{
		{"author/repo", "author", "repo", false},
		{"author/repo@v1.2.3", "author", "repo", false},
		{"https://github.com/author/repo", "author", "repo", false},
		{"https://github.com/author/repo.git", "author", "repo", false},
		{"https://github.com/author/repo/tree/main/sub", "author", "repo", false}, // last two segments win (documented behavior)
		{"goharbormaster/drydock-vmware", "goharbormaster", "drydock-vmware", false},
		{"repo", "", "", true},
		{"a/b/c", "", "", true},
		{"", "", "", true},
		{"a b/repo", "", "", true},
		{"/repo", "", "", true},
	}
	for _, tt := range tests {
		author, repo, err := parseDrydockSpec(tt.spec)
		if tt.wantErr {
			if err == nil {
				t.Errorf("parseDrydockSpec(%q) = %q/%q, want error", tt.spec, author, repo)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseDrydockSpec(%q): %v", tt.spec, err)
			continue
		}
		if author != tt.author || repo != tt.repo {
			t.Errorf("parseDrydockSpec(%q) = %q/%q, want %q/%q", tt.spec, author, repo, tt.author, tt.repo)
		}
	}
}

func TestParseInterspersedFlagsAfterPositional(t *testing.T) {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	server := fs.String("server", "http://default", "")
	token := fs.String("token", "", "")
	positional, err := parseInterspersed(fs, []string{"myname", "--server", "http://x:18099", "--token", "tok", "extra"})
	if err != nil {
		t.Fatal(err)
	}
	if *server != "http://x:18099" || *token != "tok" {
		t.Errorf("flags after positional not parsed: server=%q token=%q", *server, *token)
	}
	if len(positional) != 2 || positional[0] != "myname" || positional[1] != "extra" {
		t.Errorf("positional = %v", positional)
	}
}

func TestSpecVersion(t *testing.T) {
	if v := specVersion("author/repo@v2.0.0"); v != "v2.0.0" {
		t.Errorf("specVersion = %q", v)
	}
	if v := specVersion("author/repo"); v != "" {
		t.Errorf("no version expected, got %q", v)
	}
	if v := specVersion("https://github.com/author/repo"); v != "" {
		t.Errorf("URL without version should yield empty, got %q", v)
	}
}

func TestSelectReleaseAsset(t *testing.T) {
	assets := []githubAsset{
		{Name: "checksums.txt"},
		{Name: fmt.Sprintf("testdrydock-%s-%s.tar.gz", runtime.GOOS, runtime.GOARCH)},
		{Name: fmt.Sprintf("testdrydock-%s-%s.hdp", runtime.GOOS, runtime.GOARCH)},
		{Name: "testdrydock-linux-arm64"},
	}
	got, ok := selectReleaseAsset(assets, "testdrydock", runtime.GOOS, runtime.GOARCH)
	if !ok {
		t.Fatal("expected a matching asset")
	}
	if want := fmt.Sprintf("testdrydock-%s-%s.hdp", runtime.GOOS, runtime.GOARCH); got.Name != want {
		t.Errorf("selected %q, want direct binary %q preferred over tarball", got.Name, want)
	}

	tarOnly := []githubAsset{{Name: fmt.Sprintf("testdrydock-%s-%s.tar.gz", runtime.GOOS, runtime.GOARCH)}}
	got, ok = selectReleaseAsset(tarOnly, "testdrydock", runtime.GOOS, runtime.GOARCH)
	if !ok || !strings.HasSuffix(got.Name, ".tar.gz") {
		t.Errorf("tarball fallback failed: %+v ok=%v", got, ok)
	}

	if _, ok := selectReleaseAsset([]githubAsset{{Name: "other-1.0"}}, "testdrydock", runtime.GOOS, runtime.GOARCH); ok {
		t.Error("unrelated assets must not match")
	}
}

// TestSelectReleaseAssetPublishedPrefixes covers the release naming used
// by the reference fleet: drydock repos (drydock-ec2) publish
// harbormaster-<short>, and barrelman repos (barrelman-webhook) publish
// barrelman-<short> assets (the legacy barrelmen-<short> repo prefix is
// still accepted).
func TestSelectReleaseAssetPublishedPrefixes(t *testing.T) {
	platform := runtime.GOOS + "-" + runtime.GOARCH
	cases := []struct {
		repo  string
		asset string
	}{
		{"drydock-ec2", "harbormaster-ec2-" + platform + ".hdp"},
		{"drydock-vmware-workstation", "harbormaster-vmware-workstation-" + platform + ".hdp"},
		{"barrelman-webhook", "barrelman-webhook-" + platform + ".hbp"},
		{"barrelman-telegram", "barrelman-telegram-" + platform + ".hbp"},
		{"barrelmen-webhook", "barrelman-webhook-" + platform + ".hbp"}, // legacy repo prefix
		{"barrelman-email", "barrelman-email-" + platform + ".hbp"},
	}
	for _, tc := range cases {
		got, ok := selectReleaseAsset([]githubAsset{{Name: "checksums.txt"}, {Name: tc.asset}}, tc.repo, runtime.GOOS, runtime.GOARCH)
		if !ok || got.Name != tc.asset {
			t.Errorf("repo %q: selected %+v ok=%v, want %q", tc.repo, got, ok, tc.asset)
		}
	}
}

func TestParseChecksums(t *testing.T) {
	sum := sha256Hex([]byte("payload"))
	data := []byte(fmt.Sprintf("%s  drydock-linux-amd64\n%s *other.bin\ninvalidline\n", sum, strings.Repeat("a", 64)))
	parsed := parseChecksums(data)
	if parsed["drydock-linux-amd64"] != sum {
		t.Errorf("parsed = %v", parsed)
	}
	if _, ok := parsed["other.bin"]; !ok {
		t.Errorf("binary-mode (*) entry missing: %v", parsed)
	}
	if sha256Hex([]byte("payload")) != sum {
		t.Error("sha256Hex mismatch")
	}
}

func TestExtractDrydockTarGZ(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	write := func(name, content string, mode int64) {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(content))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	write("bundle/testdrydock", "BINARY", 0o755)
	write("bundle/README.md", "# readme", 0o644)
	_ = tw.Close()
	_ = gz.Close()

	bin, readme, err := extractDrydockTarGZ(buf.Bytes(), "testdrydock")
	if err != nil {
		t.Fatal(err)
	}
	if string(bin) != "BINARY" || string(readme) != "# readme" {
		t.Errorf("extracted bin=%q readme=%q", bin, readme)
	}

	// No recognizable binary entry -> error.
	var buf2 bytes.Buffer
	gz2 := gzip.NewWriter(&buf2)
	tw2 := tar.NewWriter(gz2)
	_ = tw2.WriteHeader(&tar.Header{Name: "notes.txt", Mode: 0o644, Size: 2})
	_, _ = tw2.Write([]byte("hi"))
	_ = tw2.Close()
	_ = gz2.Close()
	if _, _, err := extractDrydockTarGZ(buf2.Bytes(), "testdrydock"); err == nil {
		t.Error("tarball without binary should fail")
	}
}

func TestFindPluginMainDir(t *testing.T) {
	root := t.TempDir()
	cmdDir := filepath.Join(root, "cmd", "mydrydock")
	if err := os.MkdirAll(cmdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cmdDir, "go.mod"), []byte("module example.com/mydrydock\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cmdDir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := findPluginMainDir(root, "mydrydock")
	if err != nil {
		t.Fatal(err)
	}
	if got != cmdDir {
		t.Errorf("findPluginMainDir = %q, want %q", got, cmdDir)
	}

	empty := t.TempDir()
	if _, err := findPluginMainDir(empty, "nope"); err == nil {
		t.Error("empty tree should error")
	}
}

// fakeGitHub serves a one-release repo whose asset/download/checksum
// endpoints behave per variant ("good", "badsum", "nochecksum").
func fakeGitHub(t *testing.T, variant string) *httptest.Server {
	t.Helper()
	assetName := fmt.Sprintf("testdrydock-%s-%s", runtime.GOOS, runtime.GOARCH)
	binary := []byte("FAKE-PLUGIN-BINARY")
	sum := sha256Hex(binary)
	if variant == "badsum" {
		sum = strings.Repeat("0", 64)
	}
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/testauthor/testdrydock/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		assets := []map[string]string{
			{"name": assetName, "browser_download_url": srv.URL + "/download/" + assetName},
			{"name": "README.md", "browser_download_url": srv.URL + "/download/README.md"},
		}
		if variant != "nochecksum" {
			assets = append(assets, map[string]string{"name": "checksums.txt", "browser_download_url": srv.URL + "/download/checksums.txt"})
		}
		w.Header().Set("Content-Type", "application/json")
		type assetJSON struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		}
		out := []assetJSON{
			{Name: assets[0]["name"], BrowserDownloadURL: assets[0]["browser_download_url"]},
			{Name: assets[1]["name"], BrowserDownloadURL: assets[1]["browser_download_url"]},
		}
		if variant != "nochecksum" {
			out = append(out, assetJSON{Name: "checksums.txt", BrowserDownloadURL: srv.URL + "/download/checksums.txt"})
		}
		payload, _ := json.Marshal(map[string]any{"tag_name": "v1.2.3", "assets": out})
		_, _ = w.Write(payload)
	})
	mux.HandleFunc("/download/", func(w http.ResponseWriter, r *http.Request) {
		switch strings.TrimPrefix(r.URL.Path, "/download/") {
		case assetName:
			_, _ = w.Write(binary)
		case "README.md":
			_, _ = w.Write([]byte("# Test Drydock\n"))
		case "checksums.txt":
			_, _ = fmt.Fprintf(w, "%s  %s\n", sum, assetName)
		default:
			http.NotFound(w, r)
		}
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func withFakeGitHub(t *testing.T, variant string) *httptest.Server {
	t.Helper()
	srv := fakeGitHub(t, variant)
	prev := githubAPIBaseURL
	githubAPIBaseURL = srv.URL
	t.Cleanup(func() { githubAPIBaseURL = prev })
	return srv
}

func TestDownloadDrydockReleaseVerified(t *testing.T) {
	withFakeGitHub(t, "good")
	hc := &http.Client{}
	bin, readme, desc, err := downloadDrydockRelease(context.Background(), hc, "testauthor", "testdrydock", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if string(bin) != "FAKE-PLUGIN-BINARY" {
		t.Errorf("binary = %q", bin)
	}
	if string(readme) != "# Test Drydock\n" {
		t.Errorf("readme = %q", readme)
	}
	if !strings.Contains(desc, "sha256 verified") {
		t.Errorf("desc should note verification: %q", desc)
	}
}

func TestDownloadDrydockReleaseBadChecksum(t *testing.T) {
	withFakeGitHub(t, "badsum")
	hc := &http.Client{}
	_, _, _, err := downloadDrydockRelease(context.Background(), hc, "testauthor", "testdrydock", "", false)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("want checksum mismatch error, got: %v", err)
	}
}

func TestDownloadDrydockReleaseNoChecksums(t *testing.T) {
	withFakeGitHub(t, "nochecksum")
	hc := &http.Client{}
	if _, _, _, err := downloadDrydockRelease(context.Background(), hc, "testauthor", "testdrydock", "", false); err == nil {
		t.Fatal("missing checksums must fail without --allow-unverified")
	} else if !strings.Contains(err.Error(), "allow-unverified") {
		t.Errorf("error should hint --allow-unverified: %v", err)
	}
	bin, _, desc, err := downloadDrydockRelease(context.Background(), hc, "testauthor", "testdrydock", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if string(bin) != "FAKE-PLUGIN-BINARY" || strings.Contains(desc, "verified") {
		t.Errorf("unverified download = %q desc=%q", bin, desc)
	}
}
