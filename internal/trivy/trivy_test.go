package trivy

import (
	"io"
	"strings"
	"testing"
)

func TestAssetName(t *testing.T) {
	cases := []struct{ v, goos, goarch, want string }{
		{"v0.77.0", "linux", "amd64", "trivy_0.77.0_Linux-64bit.tar.gz"},
		{"v0.77.0", "linux", "arm64", "trivy_0.77.0_Linux-ARM64.tar.gz"},
		{"v0.77.0", "windows", "amd64", "trivy_0.77.0_windows-64bit.zip"},
		{"0.77.0", "darwin", "arm64", "trivy_0.77.0_macOS-ARM64.tar.gz"},
	}
	for _, c := range cases {
		got, err := assetName(c.v, c.goos, c.goarch)
		if err != nil || got != c.want {
			t.Errorf("assetName(%q,%q,%q) = %q, %v; want %q", c.v, c.goos, c.goarch, got, err, c.want)
		}
	}
	for _, c := range [][3]string{
		{"v1.0.0", "windows", "arm64"},
		{"v1.0.0", "freebsd", "amd64"},
		{"v1.0.0", "linux", "riscv64"},
	} {
		if _, err := assetName(c[0], c[1], c[2]); err == nil {
			t.Errorf("assetName(%v) must error", c)
		}
	}
}

const sampleImageReport = `{
  "SchemaVersion": 2,
  "ArtifactName": "docker.io/library/nginx:1.25",
  "Results": [
    {
      "Target": "nginx:1.25 (debian 12.4)",
      "Class": "os-pkgs",
      "Type": "debian",
      "Vulnerabilities": [
        {
          "VulnerabilityID": "CVE-2024-0001",
          "PkgName": "openssl",
          "InstalledVersion": "3.0.9",
          "FixedVersion": "3.0.13",
          "Severity": "CRITICAL",
          "Title": "openssl remote code execution",
          "Description": "A flaw in openssl allows RCE.",
          "PrimaryLink": "https://avd.aquasec.com/nvd/cve-2024-0001",
          "References": ["https://avd.aquasec.com/nvd/cve-2024-0001"],
          "PublishedDate": "2024-01-01T00:00:00Z",
          "LastModifiedDate": "2024-02-01T00:00:00Z",
          "CVSS": {
            "nvd": {"V3Score": 9.8, "V3Vector": "CVSS:3.1/AV:N"},
            "redhat": {"V3Score": 7.5, "V3Vector": "CVSS:3.1/AV:L"}
          }
        },
        {
          "VulnerabilityID": "CVE-2023-9999",
          "PkgName": "libssl3",
          "InstalledVersion": "3.0.9",
          "FixedVersion": "3.0.11",
          "Severity": "MEDIUM",
          "Title": "libssl3 info leak"
        },
        {
          "VulnerabilityID": "CVE-2024-0001",
          "PkgName": "openssl",
          "InstalledVersion": "3.0.9",
          "FixedVersion": "3.0.13",
          "Severity": "CRITICAL"
        }
      ]
    },
    {
      "Target": "app/requirements.txt",
      "Class": "lang-pkgs",
      "Type": "pip",
      "Vulnerabilities": null
    }
  ]
}`

func TestParseImageReport(t *testing.T) {
	vulns, err := ParseImageReport([]byte(sampleImageReport))
	if err != nil {
		t.Fatal(err)
	}
	// The duplicate openssl CVE within one result target is deduped.
	if len(vulns) != 2 {
		t.Fatalf("vulns = %d, want 2: %+v", len(vulns), vulns)
	}
	// Worst severity first.
	if vulns[0].ID != "CVE-2024-0001" || vulns[0].Severity != "CRITICAL" {
		t.Errorf("first = %+v, want CVE-2024-0001 CRITICAL", vulns[0])
	}
	if vulns[0].PkgName != "openssl" || vulns[0].FixedVersion != "3.0.13" || vulns[0].InstalledVersion != "3.0.9" {
		t.Errorf("pkg fields wrong: %+v", vulns[0])
	}
	if vulns[0].CVSSScore != 9.8 || vulns[0].CVSSSource != "nvd" {
		t.Errorf("cvss = %v (%s), want 9.8 (nvd)", vulns[0].CVSSScore, vulns[0].CVSSSource)
	}
	if vulns[1].ID != "CVE-2023-9999" || vulns[1].Severity != "MEDIUM" {
		t.Errorf("second = %+v, want CVE-2023-9999 MEDIUM", vulns[1])
	}

	var counts Counts
	for _, v := range vulns {
		counts.Add(v.Severity)
	}
	if counts.Critical != 1 || counts.Medium != 1 || counts.Total != 2 || counts.High != 0 {
		t.Errorf("counts = %+v, want critical=1 medium=1 total=2", counts)
	}
	if counts.CountFor("critical") != 1 || counts.CountFor("LOW") != 0 {
		t.Errorf("CountFor mismatch: %+v", counts)
	}
}

func TestParseImageReportEmptyAndInvalid(t *testing.T) {
	vulns, err := ParseImageReport([]byte(`{"SchemaVersion":2,"Results":[]}`))
	if err != nil || len(vulns) != 0 {
		t.Errorf("empty report = %v, %v", vulns, err)
	}
	if _, err := ParseImageReport([]byte("not json")); err == nil {
		t.Error("invalid JSON must error")
	}
}

func TestEnvHelpers(t *testing.T) {
	t.Setenv(EnvBinVar, "  /opt/trivy  ")
	if got := EnvExplicitPath(); got != "/opt/trivy" {
		t.Errorf("EnvExplicitPath = %q", got)
	}
	t.Setenv(EnvNoDownloadVar, "1")
	if !EnvDownloadDisabled() {
		t.Error("EnvDownloadDisabled(1) = false, want true")
	}
	t.Setenv(EnvNoDownloadVar, "0")
	if EnvDownloadDisabled() {
		t.Error("EnvDownloadDisabled(0) = true, want false")
	}
	if !strings.Contains(EnvNoDownloadVar, "NO_DOWNLOAD") {
		t.Fatal("const sanity")
	}
}

func TestDownloadProgressTracking(t *testing.T) {
	beginDownloadProgress()
	defer endDownloadProgress()
	downloadTotal.Store(10)
	w := progressWriter{w: io.Discard}
	if _, err := w.Write(make([]byte, 4)); err != nil {
		t.Fatal(err)
	}
	if p := DownloadProgress(); !p.Active || p.Downloaded != 4 || p.Total != 10 {
		t.Errorf("progress = %+v, want active 4/10", p)
	}
}
