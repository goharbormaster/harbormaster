package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/jobs"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/provisioner"
	"github.com/goharbormaster/harbormaster/internal/storage"
)

// Bare-metal host inventory (managed from a cluster's Nodes tab)
// and the manual join/release flows. Hosts are fixed physical capacity:
// the node autoscaler never adds or removes them (it scales
// drydock VMs only). An operator adds a specific free host to a
// cluster from the Nodes tab — it is renamed via the standard join
// preparation (hostnamectl to the inventory hostname) and
// kubeadm-joined over SSH; deleting the node drains it, runs the
// standard Kubernetes cleanup over SSH, and returns the host to
// the free pool.

var bareMetalHostnameRe = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]*[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]*[a-zA-Z0-9])?)*$`)

func validateBareMetalHostname(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 253 || !bareMetalHostnameRe.MatchString(name) {
		return fmt.Errorf("hostname %q must be a DNS name (letters, digits, dashes, dots; max 253 chars)", name)
	}
	return nil
}

type bareMetalHostRequest struct {
	Hostname                   string            `json:"hostname"`
	Address                    string            `json:"address"`
	SSHUser                    string            `json:"sshUser"`
	SSHPassword                string            `json:"sshPassword"`
	SSHKey                     string            `json:"sshKey"`
	SSHPasswordQuartermasterID string            `json:"sshPasswordQuartermasterId"`
	SSHKeyQuartermasterID      string            `json:"sshKeyQuartermasterId"`
	Labels                     map[string]string `json:"labels"`
	Notes                      string            `json:"notes"`
}

// bareMetalSecretSentinel replaces set SSH credentials in API
// responses (write-only convention, cf. redact.go): the sentinel
// signals "a value is stored" without exposing it, and submitting
// it (or an empty value) on update keeps the stored secret.
const bareMetalSecretSentinel = "********"

// redactBareMetalHost returns a response-safe copy of a host
// record (SSH password/key sentinel-redacted when set).
func redactBareMetalHost(h model.BareMetalHost) model.BareMetalHost {
	if h.SSHPassword != "" {
		h.SSHPassword = bareMetalSecretSentinel
	}
	if h.SSHKey != "" {
		h.SSHKey = bareMetalSecretSentinel
	}
	return h
}

func cleanBareMetalLabels(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		out[k] = strings.TrimSpace(v)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (s *Server) HandleListBareMetalHosts(w http.ResponseWriter, r *http.Request) {
	if s.baremetalHosts == nil {
		writeJSON(w, http.StatusOK, []model.BareMetalHost{})
		return
	}
	hosts, err := s.baremetalHosts.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list bare-metal hosts: "+err.Error())
		return
	}
	if hosts == nil {
		hosts = []model.BareMetalHost{}
	}
	redacted := make([]model.BareMetalHost, len(hosts))
	for i, h := range hosts {
		redacted[i] = redactBareMetalHost(h)
	}
	writeJSON(w, http.StatusOK, redacted)
}

func (s *Server) HandleCreateBareMetalHost(w http.ResponseWriter, r *http.Request) {
	if s.baremetalHosts == nil {
		writeError(w, http.StatusInternalServerError, "bare-metal host store is not available")
		return
	}
	var req bareMetalHostRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	hostname := strings.TrimSpace(req.Hostname)
	address := strings.TrimSpace(req.Address)
	if err := validateBareMetalHostname(hostname); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if address == "" || strings.ContainsAny(address, " \t\r\n") {
		writeError(w, http.StatusBadRequest, "address is required (SSH-reachable IP or DNS name)")
		return
	}
	existing, err := s.baremetalHosts.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list bare-metal hosts: "+err.Error())
		return
	}
	for _, h := range existing {
		if strings.EqualFold(h.Hostname, hostname) {
			writeError(w, http.StatusConflict, fmt.Sprintf("bare-metal host %q already exists in the inventory", hostname))
			return
		}
	}
	id, err := model.GenerateClusterID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to generate host ID: "+err.Error())
		return
	}
	if err := s.validateQuartermasterRef(r.Context(), strings.TrimSpace(req.SSHPasswordQuartermasterID), sshPasswordKinds...); err != nil {
		writeError(w, http.StatusBadRequest, "sshPasswordQuartermasterId: "+err.Error())
		return
	}
	if err := s.validateQuartermasterRef(r.Context(), strings.TrimSpace(req.SSHKeyQuartermasterID), sshKeyKinds...); err != nil {
		writeError(w, http.StatusBadRequest, "sshKeyQuartermasterId: "+err.Error())
		return
	}
	sshPassword := strings.TrimSpace(req.SSHPassword)
	if strings.TrimSpace(req.SSHPasswordQuartermasterID) != "" {
		sshPassword = ""
	}
	sshKey := strings.TrimSpace(req.SSHKey)
	if strings.TrimSpace(req.SSHKeyQuartermasterID) != "" {
		sshKey = ""
	}
	now := time.Now()
	host := model.BareMetalHost{
		ID:                         id,
		Hostname:                   hostname,
		Address:                    address,
		SSHUser:                    strings.TrimSpace(req.SSHUser),
		SSHPassword:                sshPassword,
		SSHKey:                     sshKey,
		SSHPasswordQuartermasterID: strings.TrimSpace(req.SSHPasswordQuartermasterID),
		SSHKeyQuartermasterID:      strings.TrimSpace(req.SSHKeyQuartermasterID),
		State:                      model.BareMetalStateFree,
		Labels:                     cleanBareMetalLabels(req.Labels),
		Notes:                      strings.TrimSpace(req.Notes),
		CreatedAt:                  now,
		UpdatedAt:                  now,
	}
	if err := s.baremetalHosts.Upsert(r.Context(), host); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save bare-metal host: "+err.Error())
		return
	}
	s.dispatchEvent("baremetal.host-added", "info",
		fmt.Sprintf("Bare-metal host %q added to inventory", host.Hostname), host.Address,
		"baremetal", nil, map[string]string{"hostname": host.Hostname, "address": host.Address, "hostId": host.ID})
	writeJSON(w, http.StatusCreated, redactBareMetalHost(host))
}

type bareMetalHostUpdateRequest struct {
	State       *string `json:"state"`
	Address     *string `json:"address"`
	SSHUser     *string `json:"sshUser"`
	SSHPassword *string `json:"sshPassword"`
	SSHKey      *string `json:"sshKey"`
	// Vault credential references (pointers: omitted keeps, explicit
	// empty clears; non-empty replaces inline plaintext).
	SSHPasswordQuartermasterID *string `json:"sshPasswordQuartermasterId"`
	SSHKeyQuartermasterID      *string `json:"sshKeyQuartermasterId"`
	// ClearSSHCredentials drops all per-host SSH overrides so the
	// host inherits the cluster SSH config again (the UI's
	// "cluster SSH configuration" choice). Explicit non-empty
	// values in the same request still apply afterwards.
	ClearSSHCredentials *bool             `json:"clearSSHCredentials"`
	Labels              map[string]string `json:"labels"`
	Notes               *string           `json:"notes"`
}

func (s *Server) HandleUpdateBareMetalHost(w http.ResponseWriter, r *http.Request) {
	if s.baremetalHosts == nil {
		writeError(w, http.StatusInternalServerError, "bare-metal host store is not available")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	host, err := s.baremetalHosts.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, storage.ErrBareMetalHostNotFound) {
			writeError(w, http.StatusNotFound, fmt.Sprintf("bare-metal host %q not found", id))
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed to load bare-metal host: "+err.Error())
		return
	}
	var req bareMetalHostUpdateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}

	allocated := host.State == model.BareMetalStateReserved || host.State == model.BareMetalStateInUse

	if req.Address != nil {
		if allocated {
			writeError(w, http.StatusConflict, "address cannot be changed while the host is allocated to a cluster")
			return
		}
		addr := strings.TrimSpace(*req.Address)
		if addr == "" || strings.ContainsAny(addr, " \t\r\n") {
			writeError(w, http.StatusBadRequest, "address must not be empty")
			return
		}
		host.Address = addr
	}
	if req.SSHPasswordQuartermasterID != nil {
		if err := s.validateQuartermasterRef(r.Context(), strings.TrimSpace(*req.SSHPasswordQuartermasterID), sshPasswordKinds...); err != nil {
			writeError(w, http.StatusBadRequest, "sshPasswordQuartermasterId: "+err.Error())
			return
		}
	}
	if req.SSHKeyQuartermasterID != nil {
		if err := s.validateQuartermasterRef(r.Context(), strings.TrimSpace(*req.SSHKeyQuartermasterID), sshKeyKinds...); err != nil {
			writeError(w, http.StatusBadRequest, "sshKeyQuartermasterId: "+err.Error())
			return
		}
	}
	if req.ClearSSHCredentials != nil && *req.ClearSSHCredentials {
		host.SSHUser = ""
		host.SSHPassword = ""
		host.SSHKey = ""
		host.SSHPasswordQuartermasterID = ""
		host.SSHKeyQuartermasterID = ""
	}
	if req.SSHUser != nil {
		host.SSHUser = strings.TrimSpace(*req.SSHUser)
	}
	// SSH credentials are write-only: empty or the redaction
	// sentinel keeps the stored secret; clearing back to the
	// cluster default is the explicit ClearSSHCredentials path
	// above.
	if req.SSHPassword != nil {
		if v := strings.TrimSpace(*req.SSHPassword); v != "" && v != bareMetalSecretSentinel {
			host.SSHPassword = v
			host.SSHPasswordQuartermasterID = ""
		}
	}
	if req.SSHKey != nil {
		if v := strings.TrimSpace(*req.SSHKey); v != "" && v != bareMetalSecretSentinel {
			host.SSHKey = v
			host.SSHKeyQuartermasterID = ""
		}
	}
	if req.SSHPasswordQuartermasterID != nil {
		host.SSHPasswordQuartermasterID = strings.TrimSpace(*req.SSHPasswordQuartermasterID)
		if host.SSHPasswordQuartermasterID != "" {
			host.SSHPassword = ""
		}
	}
	if req.SSHKeyQuartermasterID != nil {
		host.SSHKeyQuartermasterID = strings.TrimSpace(*req.SSHKeyQuartermasterID)
		if host.SSHKeyQuartermasterID != "" {
			host.SSHKey = ""
		}
	}
	if req.Labels != nil {
		host.Labels = cleanBareMetalLabels(req.Labels)
	}
	if req.Notes != nil {
		host.Notes = strings.TrimSpace(*req.Notes)
	}
	if req.State != nil {
		want := strings.TrimSpace(*req.State)
		if want != host.State {
			switch want {
			case model.BareMetalStateMaintenance:
				if host.State != model.BareMetalStateFree && host.State != model.BareMetalStateError {
					writeError(w, http.StatusConflict, fmt.Sprintf("host in state %q cannot be put into maintenance", host.State))
					return
				}
			case model.BareMetalStateFree:
				if host.State != model.BareMetalStateMaintenance && host.State != model.BareMetalStateError {
					writeError(w, http.StatusConflict, fmt.Sprintf("host in state %q cannot be returned to the free pool (found=%q)", host.State, host.State))
					return
				}
				host.LastError = ""
				host.ClusterID = ""
				host.NodeName = ""
			default:
				writeError(w, http.StatusBadRequest, fmt.Sprintf("unsupported state %q: use %q (return to pool) or %q (maintenance)", want, model.BareMetalStateFree, model.BareMetalStateMaintenance))
				return
			}
			host.State = want
		}
	}
	host.UpdatedAt = time.Now()
	if err := s.baremetalHosts.Upsert(r.Context(), host); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save bare-metal host: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, redactBareMetalHost(host))
}

func (s *Server) HandleDeleteBareMetalHost(w http.ResponseWriter, r *http.Request) {
	if s.baremetalHosts == nil {
		writeError(w, http.StatusInternalServerError, "bare-metal host store is not available")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	host, err := s.baremetalHosts.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, storage.ErrBareMetalHostNotFound) {
			writeError(w, http.StatusNotFound, fmt.Sprintf("bare-metal host %q not found", id))
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed to load bare-metal host: "+err.Error())
		return
	}
	if host.State == model.BareMetalStateReserved || host.State == model.BareMetalStateInUse {
		writeError(w, http.StatusConflict, fmt.Sprintf("host %q is %s (cluster %s); remove its node from the cluster first", host.Hostname, host.State, host.ClusterID))
		return
	}
	if err := s.baremetalHosts.Delete(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to delete bare-metal host: "+err.Error())
		return
	}
	s.dispatchEvent("baremetal.host-removed", "warning",
		fmt.Sprintf("Bare-metal host %q removed from inventory", host.Hostname), host.Address,
		"baremetal", nil, map[string]string{"hostname": host.Hostname, "address": host.Address, "hostId": host.ID})
	writeJSON(w, http.StatusOK, map[string]string{"status": "removed"})
}

// mutateBareMetalHost applies fn to the stored host record and
// persists it (best-effort logging on failure; nil store = no-op).
func (s *Server) mutateBareMetalHost(ctx context.Context, id string, fn func(*model.BareMetalHost)) {
	if s.baremetalHosts == nil {
		return
	}
	host, err := s.baremetalHosts.GetByID(ctx, id)
	if err != nil {
		slog.Warn("bare-metal host lookup failed", "host", id, "error", err)
		return
	}
	fn(&host)
	host.UpdatedAt = time.Now()
	if err := s.baremetalHosts.Upsert(ctx, host); err != nil {
		slog.Warn("bare-metal host update failed", "host", id, "error", err)
	}
}

// provisionConfigForHost returns the cluster provision config with
// the per-host SSH credential overrides applied (user, password
// and key each override the cluster SSH config when set on the
// host record). Used by both the join and the release/clean flows.
func provisionConfigForHost(rec model.ClusterRecord, host model.BareMetalHost) model.ClusterConfig {
	cfg := rec.Config
	if strings.TrimSpace(host.SSHUser) != "" {
		cfg.Provision.SSHConfig.SSHUser = host.SSHUser
	}
	if strings.TrimSpace(host.SSHPassword) != "" {
		cfg.Provision.SSHConfig.SSHPassword = host.SSHPassword
		cfg.Provision.SSHConfig.SSHPasswordQuartermasterID = ""
	} else if strings.TrimSpace(host.SSHPasswordQuartermasterID) != "" {
		cfg.Provision.SSHConfig.SSHPasswordQuartermasterID = host.SSHPasswordQuartermasterID
	}
	if strings.TrimSpace(host.SSHKey) != "" {
		cfg.Provision.SSHConfig.SSHKey = host.SSHKey
		cfg.Provision.SSHConfig.SSHKeyQuartermasterID = ""
	} else if strings.TrimSpace(host.SSHKeyQuartermasterID) != "" {
		cfg.Provision.SSHConfig.SSHKeyQuartermasterID = host.SSHKeyQuartermasterID
	}
	return cfg
}

// launchAddBaremetalNodeJob starts the bare-metal add-node job for
// an already-allocated host. False when a job is running.
func (s *Server) launchAddBaremetalNodeJob(ctx context.Context, rec model.ClusterRecord, host model.BareMetalHost) bool {
	job, jobCtx, cancel, started := s.tryBeginClusterJob(ctx,
		rec,
		"add-node",
		5,
		fmt.Sprintf("Adding bare-metal worker %s (%s)...", host.Hostname, host.Address),
		fmt.Sprintf("=== Adding bare-metal node %q (%s) to cluster %q ===", host.Hostname, host.Address, rec.Name),
		defaultWorkflowTimeout,
	)
	if !started {
		return false
	}
	go s.runAddBaremetalNodeJob(jobCtx, cancel, job, rec, host)
	return true
}

func (s *Server) runAddBaremetalNodeJob(ctx context.Context, cancel context.CancelFunc, job *jobs.Job, rec model.ClusterRecord, host model.BareMetalHost) {
	defer cancel()

	// Stamp the host's SSH overrides onto the node record so later
	// operations (upgrade/clean) resolve the same per-node
	// credentials the join used; empty fields inherit the cluster
	// SSH config at resolution time.
	node := model.Node{
		Name:                       host.Hostname,
		IP:                         host.Address,
		Role:                       model.NodeRoleWorker,
		Origin:                     model.NodeOriginBareMetal,
		HostID:                     host.ID,
		SSHUser:                    host.SSHUser,
		SSHPassword:                host.SSHPassword,
		SSHKey:                     host.SSHKey,
		SSHPasswordQuartermasterID: host.SSHPasswordQuartermasterID,
		SSHKeyQuartermasterID:      host.SSHKeyQuartermasterID,
	}
	if strings.TrimSpace(host.SSHPasswordQuartermasterID) != "" {
		node.SSHPassword = ""
	}
	if strings.TrimSpace(host.SSHKeyQuartermasterID) != "" {
		node.SSHKey = ""
	}

	job.SetStage(40, fmt.Sprintf("Preparing and joining bare-metal host %s...", host.Hostname))
	job.Log(fmt.Sprintf("Joining bare-metal host %s (%s) via kubeadm (SSH)...", node.Name, node.IP))
	resolvedHost, resolveErr := s.resolveHost(ctx, host)
	if resolveErr != nil {
		s.markClusterFailed(ctx, job, rec, rec.Nodes, fmt.Sprintf("SSH credential resolution failed: %v", resolveErr))
		return
	}
	resolvedCfg, resolveErr := s.resolveConfig(ctx, provisionConfigForHost(rec, resolvedHost))
	if resolveErr != nil {
		s.markClusterFailed(ctx, job, rec, rec.Nodes, fmt.Sprintf("SSH credential resolution failed: %v", resolveErr))
		return
	}
	cfg := resolvedCfg
	if err := provisioner.JoinNodeToCluster(ctx, rec.Nodes, node, cfg, s.cfg.AppsDir); err != nil {
		s.mutateBareMetalHost(ctx, host.ID, func(h *model.BareMetalHost) {
			h.State = model.BareMetalStateError
			h.LastError = err.Error()
		})
		s.deleteNodePlaceholderBestEffort(ctx, rec, node.Name)
		s.markClusterFailed(ctx, job, rec, rec.Nodes, fmt.Sprintf("Bare-metal join failed for %s: %v", node.Name, err))
		return
	}

	allNodes := append(append([]model.Node(nil), rec.Nodes...), node)
	rec.Nodes = allNodes
	if rec.Kubeconfig != "" {
		rec.Status = model.ClusterStatusReady
	}
	if err := s.store.Upsert(ctx, rec); err != nil {
		s.mutateBareMetalHost(ctx, host.ID, func(h *model.BareMetalHost) {
			h.State = model.BareMetalStateError
			h.LastError = "joined, but saving cluster state failed: " + err.Error()
		})
		job.Fail(fmt.Sprintf("Node %s was joined but saving cluster state failed: %v", node.Name, err))
		return
	}
	s.mutateBareMetalHost(ctx, host.ID, func(h *model.BareMetalHost) {
		h.State = model.BareMetalStateInUse
		h.ClusterID = rec.ID
		h.NodeName = node.Name
		h.LastError = ""
	})
	if rec.Config.NodeAutoscaler.Enabled {
		s.ensureNodePlaceholderBestEffort(ctx, rec, node)
	}
	job.Log(fmt.Sprintf("=== Bare-metal node %s (%s) added successfully ===", node.Name, node.IP))
	job.Complete(rec.Nodes, rec.Kubeconfig)
}

// releaseBaremetalNode cleans Kubernetes from the physical host and
// returns it to the free pool. A cleanup failure marks the host
// "error" (operator attention) and is returned for logging; the
// caller decides whether node removal proceeds (it does — the host
// record keeps the evidence).
func (s *Server) releaseBaremetalNode(ctx context.Context, job *jobs.Job, rec model.ClusterRecord, node model.Node) error {
	if s.baremetalHosts == nil {
		return nil
	}
	host, err := s.findBareMetalHost(ctx, node)
	if err != nil || host == nil {
		job.Log(fmt.Sprintf("No bare-metal inventory record for node %s; skipping host cleanup", node.Name))
		return nil
	}

	job.Log(fmt.Sprintf("Cleaning Kubernetes from bare-metal host %s (%s)...", host.Hostname, host.Address))
	resolvedHost, resolveErr := s.resolveHost(ctx, *host)
	if resolveErr != nil {
		return fmt.Errorf("SSH credential resolution failed: %w", resolveErr)
	}
	resolvedCfg, resolveErr := s.resolveConfig(ctx, provisionConfigForHost(rec, resolvedHost))
	if resolveErr != nil {
		return fmt.Errorf("SSH credential resolution failed: %w", resolveErr)
	}
	cfg := resolvedCfg
	if err := provisioner.CleanKubernetesNode(ctx, model.Node{Name: host.Hostname, IP: host.Address, SSHUser: resolvedHost.SSHUser, SSHPassword: resolvedHost.SSHPassword, SSHKey: resolvedHost.SSHKey, SSHPasswordQuartermasterID: resolvedHost.SSHPasswordQuartermasterID, SSHKeyQuartermasterID: resolvedHost.SSHKeyQuartermasterID}, cfg.Provision); err != nil {
		s.mutateBareMetalHost(ctx, host.ID, func(h *model.BareMetalHost) {
			h.State = model.BareMetalStateError
			h.LastError = err.Error()
		})
		return fmt.Errorf("clean bare-metal host %s: %w", host.Hostname, err)
	}
	s.mutateBareMetalHost(ctx, host.ID, func(h *model.BareMetalHost) {
		h.State = model.BareMetalStateFree
		h.ClusterID = ""
		h.NodeName = ""
		h.LastError = ""
	})
	job.Log(fmt.Sprintf("Bare-metal host %s returned to the free pool", host.Hostname))
	return nil
}

// HandleAddBaremetalNode manually adds an inventory host to a
// cluster: the host is reserved, renamed by join preparation to
// its inventory hostname, and kubeadm-joined over SSH. Bare-metal
// hosts are fixed physical capacity — the autoscaler never does
// this; an operator picks a specific free host.
func (s *Server) HandleAddBaremetalNode(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return
	}
	if rec.Platform == "external" {
		writeError(w, http.StatusBadRequest, "Cannot add bare-metal nodes to an imported external cluster")
		return
	}
	if s.baremetalHosts == nil {
		writeError(w, http.StatusInternalServerError, "bare-metal host store is not available")
		return
	}
	var req struct {
		HostID string `json:"hostId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	host, err := s.baremetalHosts.GetByID(r.Context(), strings.TrimSpace(req.HostID))
	if err != nil {
		if errors.Is(err, storage.ErrBareMetalHostNotFound) {
			writeError(w, http.StatusNotFound, fmt.Sprintf("bare-metal host %q not found", req.HostID))
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed to load bare-metal host: "+err.Error())
		return
	}
	if host.State != model.BareMetalStateFree {
		writeError(w, http.StatusConflict, fmt.Sprintf("bare-metal host %q is not free (state: %s)", host.Hostname, host.State))
		return
	}
	for _, n := range rec.Nodes {
		if n.Name == host.Hostname {
			writeError(w, http.StatusConflict, fmt.Sprintf("cluster %q already has a node named %q", rec.Name, host.Hostname))
			return
		}
	}

	// Reserve the host for this cluster before launching the join.
	host.State = model.BareMetalStateReserved
	host.ClusterID = rec.ID
	host.NodeName = host.Hostname
	host.LastError = ""
	host.UpdatedAt = time.Now()
	if err := s.baremetalHosts.Upsert(r.Context(), host); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to reserve bare-metal host: "+err.Error())
		return
	}

	node := model.Node{Name: host.Hostname, IP: host.Address, Role: model.NodeRoleWorker, Origin: model.NodeOriginBareMetal, HostID: host.ID}
	if rec.Config.NodeAutoscaler.Enabled {
		s.ensureNodePlaceholderBestEffort(r.Context(), rec, node)
	}
	if !s.launchAddBaremetalNodeJob(r.Context(), rec, host) {
		s.mutateBareMetalHost(r.Context(), host.ID, func(h *model.BareMetalHost) {
			h.State = model.BareMetalStateFree
			h.ClusterID = ""
			h.NodeName = ""
		})
		writeError(w, http.StatusConflict, fmt.Sprintf("A job is already running for cluster %q", rec.Name))
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "adding-node", "node": host.Hostname, "hostId": host.ID})
}

func (s *Server) findBareMetalHost(ctx context.Context, node model.Node) (*model.BareMetalHost, error) {
	if s.baremetalHosts == nil {
		return nil, nil
	}
	if node.HostID != "" {
		if host, err := s.baremetalHosts.GetByID(ctx, node.HostID); err == nil {
			return &host, nil
		} else if !errors.Is(err, storage.ErrBareMetalHostNotFound) {
			return nil, err
		}
	}
	hosts, err := s.baremetalHosts.List(ctx)
	if err != nil {
		return nil, err
	}
	for i := range hosts {
		if hosts[i].Hostname == node.Name {
			return &hosts[i], nil
		}
	}
	return nil, nil
}
