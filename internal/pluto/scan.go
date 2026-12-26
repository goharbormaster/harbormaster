package pluto

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/goharbormaster/harbormaster/internal/proc"
	"os/exec"
	"strings"
)

// APIInfo mirrors Pluto's per-item "api" object.
type APIInfo struct {
	Version        string `json:"version"`
	Kind           string `json:"kind"`
	DeprecatedIn   string `json:"deprecated-in"`
	RemovedIn      string `json:"removed-in"`
	ReplacementAPI string `json:"replacement-api"`
	Component      string `json:"component"`
}

// Finding is one deprecated/removed apiVersion usage reported by
// Pluto. Name is "release/object" for Helm findings, the object name
// otherwise; FilePath is set for file scans.
type Finding struct {
	Name       string  `json:"name"`
	Namespace  string  `json:"namespace"`
	API        APIInfo `json:"api"`
	Deprecated bool    `json:"deprecated"`
	Removed    bool    `json:"removed"`
	FilePath   string  `json:"filepath,omitempty"`
}

type scanOutput struct {
	Items          []Finding         `json:"items"`
	TargetVersions map[string]string `json:"target-versions"`
}

// NormalizeTargetVersion converts a user target ("1.36", "v1.36",
// "v1.36.2") into the full "v1.36.0" form Pluto's semver parsing
// requires.
func NormalizeTargetVersion(v string) (string, error) {
	s := strings.TrimSpace(v)
	s = strings.TrimPrefix(s, "v")
	if s == "" {
		return "", fmt.Errorf("target version is required")
	}
	parts := strings.Split(s, ".")
	if len(parts) > 3 {
		return "", fmt.Errorf("invalid target version %q", v)
	}
	for len(parts) < 3 {
		parts = append(parts, "0")
	}
	for _, p := range parts {
		if p == "" {
			return "", fmt.Errorf("invalid target version %q", v)
		}
		for _, c := range p {
			if c < '0' || c > '9' {
				return "", fmt.Errorf("invalid target version %q", v)
			}
		}
	}
	return "v" + strings.Join(parts, "."), nil
}

// ScanHelm runs `pluto detect-helm` against the cluster reachable
// through kubeconfigPath, targeting the given Kubernetes version.
func ScanHelm(ctx context.Context, bin, kubeconfigPath, targetVersion string) ([]Finding, error) {
	args := []string{"detect-helm", "-o", "json", "--ignore-deprecations", "--ignore-removals"}
	if kubeconfigPath != "" {
		args = append(args, "--kubeconfig", kubeconfigPath)
	}
	return runScan(ctx, bin, args, targetVersion)
}

// ScanAPIResources runs `pluto detect-api-resources` (all live API
// resources, Helm-managed or not) against the target version.
func ScanAPIResources(ctx context.Context, bin, kubeconfigPath, targetVersion string) ([]Finding, error) {
	args := []string{"detect-api-resources", "-o", "json", "--ignore-deprecations", "--ignore-removals"}
	if kubeconfigPath != "" {
		args = append(args, "--kubeconfig", kubeconfigPath)
	}
	return runScan(ctx, bin, args, targetVersion)
}

// ScanFiles runs `pluto detect-files -d <dir>` over a manifest
// directory (catalog app sources).
func ScanFiles(ctx context.Context, bin, dir, targetVersion string) ([]Finding, error) {
	args := []string{"detect-files", "-d", dir, "-o", "json", "--ignore-deprecations", "--ignore-removals"}
	return runScan(ctx, bin, args, targetVersion)
}

func runScan(ctx context.Context, bin string, args []string, targetVersion string) ([]Finding, error) {
	target, err := NormalizeTargetVersion(targetVersion)
	if err != nil {
		return nil, err
	}
	args = append(args, "--target-versions", "k8s="+target)

	ctx, cancel := context.WithTimeout(ctx, scanTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, args...)
	proc.Hide(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	runErr := cmd.Run()
	findings, parseErr := parseScanOutput(stdout.Bytes())
	if parseErr == nil {
		// Pluto exits 2/3 when findings exist despite the ignore
		// flags on some versions; a valid JSON payload wins.
		return findings, nil
	}
	if runErr != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = runErr.Error()
		}
		if len(msg) > 600 {
			msg = msg[:600]
		}
		return nil, fmt.Errorf("pluto %s failed: %s", args[0], msg)
	}
	return nil, fmt.Errorf("pluto %s: %w", args[0], parseErr)
}

func parseScanOutput(data []byte) ([]Finding, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return []Finding{}, nil
	}
	var out scanOutput
	if err := json.Unmarshal(trimmed, &out); err != nil {
		return nil, fmt.Errorf("parsing pluto JSON output: %w", err)
	}
	if out.Items == nil {
		out.Items = []Finding{}
	}
	return out.Items, nil
}
