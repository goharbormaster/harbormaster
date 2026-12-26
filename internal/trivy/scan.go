package trivy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/goharbormaster/harbormaster/internal/proc"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Vulnerability is one CVE finding in an image, flattened from
// Trivy's JSON report.
type Vulnerability struct {
	ID               string   `json:"id"`
	Severity         string   `json:"severity"` // CRITICAL|HIGH|MEDIUM|LOW|UNKNOWN
	PkgName          string   `json:"pkgName"`
	PkgPath          string   `json:"pkgPath,omitempty"`
	InstalledVersion string   `json:"installedVersion"`
	FixedVersion     string   `json:"fixedVersion,omitempty"`
	Title            string   `json:"title,omitempty"`
	Description      string   `json:"description,omitempty"`
	PrimaryLink      string   `json:"primaryLink,omitempty"`
	References       []string `json:"references,omitempty"`
	PublishedDate    string   `json:"publishedDate,omitempty"`
	LastModifiedDate string   `json:"lastModifiedDate,omitempty"`
	CVSSSource       string   `json:"cvssSource,omitempty"`
	CVSSScore        float64  `json:"cvssScore,omitempty"`
	CVSSVector       string   `json:"cvssVector,omitempty"`
	Target           string   `json:"target,omitempty"` // Trivy result target (OS / SBOM file)
}

// Counts tallies vulnerabilities by severity.
type Counts struct {
	Critical int `json:"critical"`
	High     int `json:"high"`
	Medium   int `json:"medium"`
	Low      int `json:"low"`
	Unknown  int `json:"unknown"`
	Total    int `json:"total"`
}

// Add tallies one vulnerability.
func (c *Counts) Add(severity string) {
	c.Total++
	switch strings.ToUpper(strings.TrimSpace(severity)) {
	case "CRITICAL":
		c.Critical++
	case "HIGH":
		c.High++
	case "MEDIUM":
		c.Medium++
	case "LOW":
		c.Low++
	default:
		c.Unknown++
	}
}

// CountFor returns the count for a severity label.
func (c Counts) CountFor(severity string) int {
	switch strings.ToUpper(strings.TrimSpace(severity)) {
	case "CRITICAL":
		return c.Critical
	case "HIGH":
		return c.High
	case "MEDIUM":
		return c.Medium
	case "LOW":
		return c.Low
	default:
		return c.Unknown
	}
}

// SeverityRank orders severities worst-first for sorting.
func SeverityRank(severity string) int {
	switch strings.ToUpper(strings.TrimSpace(severity)) {
	case "CRITICAL":
		return 0
	case "HIGH":
		return 1
	case "MEDIUM":
		return 2
	case "LOW":
		return 3
	default:
		return 4
	}
}

// --- Trivy JSON wire types (SchemaVersion 2) ---

type scanReport struct {
	Results []scanResult `json:"Results"`
}

type scanResult struct {
	Target          string             `json:"Target"`
	Vulnerabilities []rawVulnerability `json:"Vulnerabilities"`
}

type rawVulnerability struct {
	VulnerabilityID  string   `json:"VulnerabilityID"`
	PkgName          string   `json:"PkgName"`
	PkgPath          string   `json:"PkgPath"`
	InstalledVersion string   `json:"InstalledVersion"`
	FixedVersion     string   `json:"FixedVersion"`
	Severity         string   `json:"Severity"`
	Title            string   `json:"Title"`
	Description      string   `json:"Description"`
	PrimaryLink      string   `json:"PrimaryLink"`
	References       []string `json:"References"`
	PublishedDate    string   `json:"PublishedDate"`
	LastModifiedDate string   `json:"LastModifiedDate"`
	CVSS             map[string]struct {
		V2Vector string  `json:"V2Vector"`
		V3Vector string  `json:"V3Vector"`
		V2Score  float64 `json:"V2Score"`
		V3Score  float64 `json:"V3Score"`
	} `json:"CVSS"`
}

// ParseImageReport parses `trivy image --format json` output into a
// flat, de-duplicated vulnerability list sorted worst-severity
// first. Results with no vulnerabilities contribute nothing.
func ParseImageReport(data []byte) ([]Vulnerability, error) {
	var report scanReport
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, fmt.Errorf("parsing trivy JSON output: %w", err)
	}
	seen := make(map[string]struct{})
	var out []Vulnerability
	for _, res := range report.Results {
		for _, raw := range res.Vulnerabilities {
			v := Vulnerability{
				ID:               raw.VulnerabilityID,
				Severity:         strings.ToUpper(strings.TrimSpace(raw.Severity)),
				PkgName:          raw.PkgName,
				PkgPath:          raw.PkgPath,
				InstalledVersion: raw.InstalledVersion,
				FixedVersion:     raw.FixedVersion,
				Title:            raw.Title,
				Description:      raw.Description,
				PrimaryLink:      raw.PrimaryLink,
				References:       raw.References,
				PublishedDate:    raw.PublishedDate,
				LastModifiedDate: raw.LastModifiedDate,
				Target:           res.Target,
			}
			if v.Severity == "" {
				v.Severity = "UNKNOWN"
			}
			// Best CVSS: prefer the highest V3 score across sources.
			for source, cv := range raw.CVSS {
				score, vector := cv.V3Score, cv.V3Vector
				if score == 0 {
					score, vector = cv.V2Score, cv.V2Vector
				}
				if score > v.CVSSScore {
					v.CVSSScore = score
					v.CVSSVector = vector
					v.CVSSSource = source
				}
			}
			key := strings.Join([]string{v.ID, v.PkgName, v.InstalledVersion, v.Target}, "|")
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, v)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if SeverityRank(out[i].Severity) != SeverityRank(out[j].Severity) {
			return SeverityRank(out[i].Severity) < SeverityRank(out[j].Severity)
		}
		if out[i].CVSSScore != out[j].CVSSScore {
			return out[i].CVSSScore > out[j].CVSSScore
		}
		if out[i].ID != out[j].ID {
			return out[i].ID < out[j].ID
		}
		return out[i].PkgName < out[j].PkgName
	})
	if out == nil {
		out = []Vulnerability{}
	}
	return out, nil
}

// ScanImage runs `trivy image` against one image reference (tag or
// digest) and returns its vulnerabilities. cacheDir (may be "")
// holds Trivy's DB/cache via TRIVY_CACHE_DIR.
func ScanImage(ctx context.Context, bin, cacheDir, imageRef string) ([]Vulnerability, error) {
	ctx, cancel := context.WithTimeout(ctx, imageScanTimeout)
	defer cancel()

	args := []string{
		"image",
		"--format", "json",
		"--quiet",
		"--severity", "UNKNOWN,LOW,MEDIUM,HIGH,CRITICAL",
		imageRef,
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	proc.Hide(cmd)
	if cacheDir != "" {
		cmd.Env = append(os.Environ(), "TRIVY_CACHE_DIR="+filepath.Join(cacheDir, "cache"))
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	runErr := cmd.Run()
	// A clean image scans with no JSON vulnerability payload issues;
	// parse whatever stdout we got before surfacing failures.
	if stdout.Len() > 0 {
		if vulns, err := ParseImageReport(stdout.Bytes()); err == nil {
			return vulns, nil
		}
	}
	if runErr != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = runErr.Error()
		}
		// Trivy's "not found in docker/containerd/podman/remote" wall is
		// noise: the image simply isn't in any registry we can reach.
		if strings.Contains(msg, "unable to find the specified image") {
			return nil, fmt.Errorf("image %s is not available in a registry (locally built or imported images cannot be scanned remotely)", imageRef)
		}
		// Trivy progress noise goes to stderr; keep the tail.
		if lines := strings.Split(msg, "\n"); len(lines) > 6 {
			msg = strings.Join(lines[len(lines)-6:], "\n")
		}
		if len(msg) > 600 {
			msg = msg[:600]
		}
		return nil, fmt.Errorf("trivy image %s failed: %s", imageRef, msg)
	}
	return []Vulnerability{}, nil
}
