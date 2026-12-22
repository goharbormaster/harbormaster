package handlers

import (
	"context"
	"fmt"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/quartermaster"
)

// Quartermaster resolution for SSH config. Stored records carry
// Quartermaster references (SSHPasswordQuartermasterID/SSHKeyQuartermasterID) on
// the cluster SSH config, per-node fields, and bare-metal hosts;
// plaintext secrets are resolved into short-lived copies at
// operation time only and never persisted back. When no Quartermaster is
// wired (tests constructing Server literals), copies pass through
// unchanged.

// sshPasswordKinds / sshKeyKinds are the Quartermaster kinds accepted for
// the SSH password / private-key reference fields.
var (
	sshPasswordKinds = []string{model.QuartermasterKindSSHPassword, model.QuartermasterKindGenericSecret}
	sshKeyKinds      = []string{model.QuartermasterKindSSHPrivateKey}
)

// SetQuartermaster wires the Quartermaster used to resolve SSH
// credential references at operation time (nil disables resolution). It
// also feeds the barrelmen secret resolver (channel configs) and the app
// payload templating.
func (s *Server) SetQuartermaster(v *quartermaster.Service) {
	s.quartermaster = v
	if s.appsMgr != nil {
		if v == nil {
			s.appsMgr.SetSecretResolver(nil)
		} else {
			s.appsMgr.SetSecretResolver(func(ctx context.Context, ref string) (string, error) {
				return s.resolveAppSecret(ctx, ref)
			})
		}
	}
	if s.barrelmen == nil {
		return
	}
	if v == nil {
		s.barrelmen.SetSecretResolver(nil)
		return
	}
	s.barrelmen.SetSecretResolver(func(value string) (string, error) {
		// Delivery runs in background goroutines without a request
		// context; vault reads are local and quick.
		return v.ResolveRef(context.Background(), value)
	})
}

// resolveAppSecret resolves an app-payload Quartermaster reference: a
// credential name or "qm:<id>", user entries only (system records are not
// referenceable from app values).
func (s *Server) resolveAppSecret(ctx context.Context, ref string) (string, error) {
	if s.quartermaster == nil {
		return "", fmt.Errorf("quartermaster is not available")
	}
	id := ref
	if quartermaster.IsReference(ref) {
		id = quartermaster.ReferenceID(ref)
	} else {
		cred, err := s.quartermaster.GetByName(ctx, ref)
		if err != nil {
			return "", err
		}
		id = cred.ID
	}
	cred, err := s.quartermaster.GetByID(ctx, id)
	if err != nil {
		return "", err
	}
	if cred.System {
		return "", quartermaster.ErrSystemEntry
	}
	return s.quartermaster.Resolve(ctx, id)
}

func (s *Server) resolvePair(ctx context.Context, passwordID, keyID string) (password, key string, err error) {
	if s.quartermaster == nil {
		return "", "", nil
	}
	if id := strings.TrimSpace(passwordID); id != "" {
		secret, rerr := s.quartermaster.Resolve(ctx, id)
		if rerr != nil {
			return "", "", fmt.Errorf("resolve SSH password credential: %w", rerr)
		}
		password = secret
	}
	if id := strings.TrimSpace(keyID); id != "" {
		secret, rerr := s.quartermaster.Resolve(ctx, id)
		if rerr != nil {
			return "", "", fmt.Errorf("resolve SSH key credential: %w", rerr)
		}
		key = secret
	}
	return password, key, nil
}

// resolveConfig returns a copy of cfg with Quartermaster SSH references
// replaced by their plaintext secrets (in-memory only).
func (s *Server) resolveConfig(ctx context.Context, cfg model.ClusterConfig) (model.ClusterConfig, error) {
	out := cfg
	pw, key, err := s.resolvePair(ctx, out.Provision.SSHConfig.SSHPasswordQuartermasterID, out.Provision.SSHConfig.SSHKeyQuartermasterID)
	if err != nil {
		return cfg, err
	}
	if strings.TrimSpace(out.Provision.SSHConfig.SSHPasswordQuartermasterID) != "" {
		out.Provision.SSHConfig.SSHPassword = pw
	}
	if strings.TrimSpace(out.Provision.SSHConfig.SSHKeyQuartermasterID) != "" {
		out.Provision.SSHConfig.SSHKey = key
	}
	return out, nil
}

// resolveNodes returns a copy of nodes with Quartermaster SSH references
// resolved per node.
func (s *Server) resolveNodes(ctx context.Context, nodes []model.Node) ([]model.Node, error) {
	if len(nodes) == 0 || s.quartermaster == nil {
		return nodes, nil
	}
	out := make([]model.Node, len(nodes))
	copy(out, nodes)
	for i := range out {
		pw, key, err := s.resolvePair(ctx, out[i].SSHPasswordQuartermasterID, out[i].SSHKeyQuartermasterID)
		if err != nil {
			return nodes, err
		}
		if strings.TrimSpace(out[i].SSHPasswordQuartermasterID) != "" {
			out[i].SSHPassword = pw
		}
		if strings.TrimSpace(out[i].SSHKeyQuartermasterID) != "" {
			out[i].SSHKey = key
		}
	}
	return out, nil
}

// resolveHost returns a copy of host with Quartermaster SSH references
// resolved.
func (s *Server) resolveHost(ctx context.Context, host model.BareMetalHost) (model.BareMetalHost, error) {
	out := host
	pw, key, err := s.resolvePair(ctx, out.SSHPasswordQuartermasterID, out.SSHKeyQuartermasterID)
	if err != nil {
		return host, err
	}
	if strings.TrimSpace(out.SSHPasswordQuartermasterID) != "" {
		out.SSHPassword = pw
	}
	if strings.TrimSpace(out.SSHKeyQuartermasterID) != "" {
		out.SSHKey = key
	}
	return out, nil
}

// resolveRecord returns a copy of rec with config + node SSH
// references resolved (for clean/upgrade/reconfigure flows).
func (s *Server) resolveRecord(ctx context.Context, rec model.ClusterRecord) (model.ClusterRecord, error) {
	out := rec
	cfg, err := s.resolveConfig(ctx, rec.Config)
	if err != nil {
		return rec, err
	}
	out.Config = cfg
	nodes, err := s.resolveNodes(ctx, rec.Nodes)
	if err != nil {
		return rec, err
	}
	out.Nodes = nodes
	return out, nil
}

// validateQuartermasterRef checks one Quartermaster reference (existence, user
// record, kind) when a Quartermaster is wired; empty ids and a missing
// Quartermaster pass.
func (s *Server) validateQuartermasterRef(ctx context.Context, id string, kinds ...string) error {
	if s.quartermaster == nil || strings.TrimSpace(id) == "" {
		return nil
	}
	return s.quartermaster.ValidateRef(ctx, id, kinds...)
}

// validateSSHCredentialRefs validates every SSH credential
// reference in a deploy/update payload (cluster config + nodes).
func (s *Server) validateSSHCredentialRefs(ctx context.Context, cfg model.ClusterConfig, nodes []model.Node) error {
	if err := s.validateQuartermasterRef(ctx, cfg.Provision.SSHConfig.SSHPasswordQuartermasterID, sshPasswordKinds...); err != nil {
		return fmt.Errorf("sshPasswordQuartermasterId: %w", err)
	}
	if err := s.validateQuartermasterRef(ctx, cfg.Provision.SSHConfig.SSHKeyQuartermasterID, sshKeyKinds...); err != nil {
		return fmt.Errorf("sshKeyQuartermasterId: %w", err)
	}
	for i, n := range nodes {
		if err := s.validateQuartermasterRef(ctx, n.SSHPasswordQuartermasterID, sshPasswordKinds...); err != nil {
			return fmt.Errorf("existingNodes[%d].sshPasswordQuartermasterId: %w", i, err)
		}
		if err := s.validateQuartermasterRef(ctx, n.SSHKeyQuartermasterID, sshKeyKinds...); err != nil {
			return fmt.Errorf("existingNodes[%d].sshKeyQuartermasterId: %w", i, err)
		}
	}
	return nil
}
