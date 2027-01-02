package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

const defaultClientTimeout = 30 * time.Second

// maxResponseBytes caps how much of a response body we read into
// memory, so a misbehaving/compromised server cannot OOM the client.
const maxResponseBytes = 16 << 20 // 16 MiB

func New(serverURL string, opts ...ClientOption) *Client {
	c := &Client{
		baseURL:    strings.TrimRight(serverURL, "/"),
		httpClient: &http.Client{Timeout: defaultClientTimeout},
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

func (c *Client) setAuthHeader(req *http.Request) {
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if c.cookie != "" {
		req.Header.Set("Cookie", c.cookie)
	}
}

func (c *Client) ListClusters() ([]model.ClusterRecord, error) {
	return c.ListClustersContext(context.Background())
}

func (c *Client) ListClustersContext(ctx context.Context) ([]model.ClusterRecord, error) {
	var clusters []model.ClusterRecord
	err := c.doJSON(ctx, http.MethodGet, "/api/clusters", nil, &clusters)
	return clusters, err
}

func (c *Client) CreateCluster(req DeployRequest) error {
	return c.CreateClusterContext(context.Background(), req)
}

func (c *Client) CreateClusterContext(ctx context.Context, req DeployRequest) error {
	return c.doJSON(ctx, http.MethodPost, "/api/deploy", req, nil)
}

func (c *Client) DeleteCluster(name string) error {
	return c.DeleteClusterContext(context.Background(), name)
}

func (c *Client) DeleteClusterContext(ctx context.Context, name string) error {
	endpoint := "/api/clusters/" + url.PathEscape(name)
	return c.doJSON(ctx, http.MethodDelete, endpoint, nil, nil)
}

func (c *Client) GetStatus() (JobStatus, error) {
	return c.GetStatusContext(context.Background())
}

func (c *Client) GetStatusContext(ctx context.Context) (JobStatus, error) {
	var st JobStatus
	err := c.doJSON(ctx, http.MethodGet, "/api/status", nil, &st)
	return st, err
}

// GetClusterStatus returns the status of the job for one specific cluster
// (the unscoped GetStatus picks an arbitrary running job when several run).
func (c *Client) GetClusterStatus(cluster string) (JobStatus, error) {
	return c.GetClusterStatusContext(context.Background(), cluster)
}

func (c *Client) GetClusterStatusContext(ctx context.Context, cluster string) (JobStatus, error) {
	var st JobStatus
	endpoint := "/api/status?cluster=" + url.QueryEscape(cluster)
	err := c.doJSON(ctx, http.MethodGet, endpoint, nil, &st)
	return st, err
}

func (c *Client) DownloadKubeconfig(clusterName, outPath string) error {
	return c.DownloadKubeconfigContext(context.Background(), clusterName, outPath)
}

func (c *Client) DownloadKubeconfigContext(ctx context.Context, clusterName, outPath string) error {
	endpoint := c.baseURL + "/api/kubeconfig/" + url.PathEscape(clusterName)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	c.setAuthHeader(req)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return err
	}

	if resp.StatusCode != http.StatusOK {
		return parseAPIError(resp.StatusCode, data)
	}

	return os.WriteFile(outPath, data, 0600)
}

// ListDrydocks returns installed drydock plugins on the server.
func (c *Client) ListDomains() ([]DomainSummary, error) {
	return c.ListDomainsContext(context.Background())
}

func (c *Client) ListDomainsContext(ctx context.Context) ([]DomainSummary, error) {
	var domains []DomainSummary
	err := c.doJSON(ctx, http.MethodGet, "/api/domains", nil, &domains)
	return domains, err
}

// GetSettingsSubset fetches the exportable settings subset
// (HarborMaster-as-Code export subset).
func (c *Client) GetSettingsSubset() (*SettingsSubset, error) {
	return c.GetSettingsSubsetContext(context.Background())
}

func (c *Client) GetSettingsSubsetContext(ctx context.Context) (*SettingsSubset, error) {
	var resp struct {
		Settings SettingsSubset `json:"settings"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/settings", nil, &resp); err != nil {
		return nil, err
	}
	return &resp.Settings, nil
}

// ListClusterApps lists installed Helm releases on one cluster.
func (c *Client) ListClusterApps(cluster string) ([]InstalledApp, error) {
	return c.ListClusterAppsContext(context.Background(), cluster)
}

func (c *Client) ListClusterAppsContext(ctx context.Context, cluster string) ([]InstalledApp, error) {
	var apps []InstalledApp
	endpoint := "/api/clusters/" + url.PathEscape(cluster) + "/apps"
	err := c.doJSON(ctx, http.MethodGet, endpoint, nil, &apps)
	return apps, err
}

// CreateDomain creates a managed domain (POST /api/domains).
func (c *Client) CreateDomain(req DomainCreateRequest) error {
	return c.doJSON(context.Background(), http.MethodPost, "/api/domains", req, nil)
}

// UpdateDomain edits a managed domain's description/membership
// (PUT /api/domains/{domain}; pointer fields, omitted = keep).
func (c *Client) UpdateDomain(name string, req DomainUpdateRequest) error {
	endpoint := "/api/domains/" + url.PathEscape(name)
	return c.doJSON(context.Background(), http.MethodPut, endpoint, req, nil)
}

// ImportCluster registers an existing cluster from kubeconfig
// content (POST /api/clusters/import) and returns the new record.
func (c *Client) ImportCluster(name, kubeconfig string) (model.ClusterRecord, error) {
	var rec model.ClusterRecord
	err := c.doJSON(context.Background(), http.MethodPost, "/api/clusters/import",
		ImportClusterRequest{Name: name, Kubeconfig: kubeconfig}, &rec)
	return rec, err
}

// UpdateClusterSettings patches a cluster's settings-like fields
// (PUT /api/clusters/{id}/settings; clusterRef is an ID or unique name).
func (c *Client) UpdateClusterSettings(clusterRef string, req ClusterSettingsRequest) error {
	endpoint := "/api/clusters/" + url.PathEscape(clusterRef) + "/settings"
	return c.doJSON(context.Background(), http.MethodPut, endpoint, req, nil)
}

// SetBackupSchedule saves a cluster's Velero auto-backup cadence
// (POST /api/clusters/{id}/backups/schedule; 0 = off).
func (c *Client) SetBackupSchedule(clusterRef string, intervalMinutes int) error {
	endpoint := "/api/clusters/" + url.PathEscape(clusterRef) + "/backups/schedule"
	payload := map[string]int{"intervalMinutes": intervalMinutes}
	return c.doJSON(context.Background(), http.MethodPost, endpoint, payload, nil)
}

// InstallApp installs (or upgrades) one catalog app release
// (POST /api/apps/install).
func (c *Client) InstallApp(req InstallAppRequest) error {
	return c.doJSON(context.Background(), http.MethodPost, "/api/apps/install", req, nil)
}

// GetSettingsRaw fetches the full persisted settings object
// (GET /api/settings, redacted form) as a generic map so callers
// can patch individual sections and PUT it back (secret fields
// round-trip through the server-side sentinel restore).
func (c *Client) GetSettingsRaw() (map[string]any, error) {
	var resp struct {
		Settings map[string]any `json:"settings"`
	}
	if err := c.doJSON(context.Background(), http.MethodGet, "/api/settings", nil, &resp); err != nil {
		return nil, err
	}
	if resp.Settings == nil {
		return nil, fmt.Errorf("settings response has no settings object")
	}
	return resp.Settings, nil
}

// PutSettingsRaw persists a full settings object (PUT /api/settings).
func (c *Client) PutSettingsRaw(settings map[string]any) error {
	return c.doJSON(context.Background(), http.MethodPut, "/api/settings", settings, nil)
}

func (c *Client) ListDrydocks() ([]DrydockInfo, error) {
	return c.ListDrydocksContext(context.Background())
}

func (c *Client) ListDrydocksContext(ctx context.Context) ([]DrydockInfo, error) {
	var drydocks []DrydockInfo
	err := c.doJSON(ctx, http.MethodGet, "/api/drydocks", nil, &drydocks)
	return drydocks, err
}

// UploadDrydock installs a drydock plugin binary (validated by the
// server by launching it) with an optional README.
func (c *Client) UploadDrydock(name string, binary, readme []byte) error {
	return c.UploadDrydockContext(context.Background(), name, binary, readme)
}

func (c *Client) UploadDrydockContext(ctx context.Context, name string, binary, readme []byte) error {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if err := mw.WriteField("name", name); err != nil {
		return err
	}
	binWriter, err := mw.CreateFormFile("binary", name+".hdp")
	if err != nil {
		return err
	}
	if _, err := binWriter.Write(binary); err != nil {
		return err
	}
	if len(readme) > 0 {
		readmeWriter, err := mw.CreateFormFile("readme", "README.md")
		if err != nil {
			return err
		}
		if _, err := readmeWriter.Write(readme); err != nil {
			return err
		}
	}
	if err := mw.Close(); err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/drydocks", &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	c.setAuthHeader(req)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseAPIError(resp.StatusCode, respBytes)
	}
	return nil
}

// DeleteDrydock removes an installed drydock plugin from the server.
func (c *Client) DeleteDrydock(name string) error {
	return c.DeleteDrydockContext(context.Background(), name)
}

func (c *Client) DeleteDrydockContext(ctx context.Context, name string) error {
	endpoint := "/api/drydocks/" + url.PathEscape(name)
	return c.doJSON(ctx, http.MethodDelete, endpoint, nil, nil)
}

// ListBarrelmen returns installed barrelman (alerting) plugins,
// including the built-in log sink.
func (c *Client) ListBarrelmen() ([]BarrelmanInfo, error) {
	return c.ListBarrelmenContext(context.Background())
}

func (c *Client) ListBarrelmenContext(ctx context.Context) ([]BarrelmanInfo, error) {
	var barrelmen []BarrelmanInfo
	err := c.doJSON(ctx, http.MethodGet, "/api/barrelmen", nil, &barrelmen)
	return barrelmen, err
}

// UploadBarrelman installs a barrelman plugin binary (validated by
// the server by launching it) with an optional README.
func (c *Client) UploadBarrelman(name string, binary, readme []byte) error {
	return c.UploadBarrelmanContext(context.Background(), name, binary, readme)
}

func (c *Client) UploadBarrelmanContext(ctx context.Context, name string, binary, readme []byte) error {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if err := mw.WriteField("name", name); err != nil {
		return err
	}
	binWriter, err := mw.CreateFormFile("binary", name+".hbp")
	if err != nil {
		return err
	}
	if _, err := binWriter.Write(binary); err != nil {
		return err
	}
	if len(readme) > 0 {
		readmeWriter, err := mw.CreateFormFile("readme", "README.md")
		if err != nil {
			return err
		}
		if _, err := readmeWriter.Write(readme); err != nil {
			return err
		}
	}
	if err := mw.Close(); err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/barrelmen", &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	c.setAuthHeader(req)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseAPIError(resp.StatusCode, respBytes)
	}
	return nil
}

// DeleteBarrelman removes an installed barrelman plugin.
func (c *Client) DeleteBarrelman(name string) error {
	return c.DeleteBarrelmanContext(context.Background(), name)
}

func (c *Client) DeleteBarrelmanContext(ctx context.Context, name string) error {
	endpoint := "/api/barrelmen/" + url.PathEscape(name)
	return c.doJSON(ctx, http.MethodDelete, endpoint, nil, nil)
}

// TestBarrelman asks the server to deliver a test alert through the
// named barrelman (requires barrelmen to be enabled server-side).
func (c *Client) TestBarrelman(name string, req BarrelmanTestRequest) error {
	return c.TestBarrelmanContext(context.Background(), name, req)
}

func (c *Client) TestBarrelmanContext(ctx context.Context, name string, req BarrelmanTestRequest) error {
	endpoint := "/api/barrelmen/" + url.PathEscape(name) + "/test"
	return c.doJSON(ctx, http.MethodPost, endpoint, req, nil)
}

// TestBarrelmanCluster sends a test alert through a barrelman's
// cluster-scope settings for one cluster (ID or unique name).
func (c *Client) TestBarrelmanCluster(clusterRef, name string, req BarrelmanTestRequest) error {
	endpoint := "/api/clusters/" + url.PathEscape(clusterRef) + "/barrelmen/" + url.PathEscape(name) + "/test"
	return c.doJSON(context.Background(), http.MethodPost, endpoint, req, nil)
}

// TestBarrelmanDomain sends a test alert through a barrelman's
// domain-scope settings for one domain.
func (c *Client) TestBarrelmanDomain(domain, name string, req BarrelmanTestRequest) error {
	endpoint := "/api/domains/" + url.PathEscape(domain) + "/barrelmen/" + url.PathEscape(name) + "/test"
	return c.doJSON(context.Background(), http.MethodPost, endpoint, req, nil)
}

func (c *Client) doJSON(ctx context.Context, method, endpoint string, payload, dest any) error {
	var bodyReader io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("marshal request payload: %w", err)
		}
		bodyReader = bytes.NewReader(data)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+endpoint, bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	c.setAuthHeader(req)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return err
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseAPIError(resp.StatusCode, respBytes)
	}

	if dest != nil && len(respBytes) > 0 {
		if err := json.Unmarshal(respBytes, dest); err != nil {
			return fmt.Errorf("decode response JSON: %w", err)
		}
	}
	return nil
}

func parseAPIError(statusCode int, body []byte) error {
	var errResp struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &errResp); err == nil && errResp.Error != "" {
		return fmt.Errorf("API error (%d): %s", statusCode, errResp.Error)
	}
	return fmt.Errorf("API error (%d): %s", statusCode, strings.TrimSpace(string(body)))
}
