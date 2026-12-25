package apps

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// SecretResolver resolves a Quartermaster reference for app payload
// templating - a credential name or "qm:<id>" - to its secret. The host
// implements it; the apps package never imports the vault.
type SecretResolver func(ctx context.Context, ref string) (string, error)

// SetSecretResolver wires the resolver used for {{ Quartermaster.x }}
// templates in install payloads (nil disables templating).
func (m *Manager) SetSecretResolver(fn SecretResolver) {
	m.secretResolver = fn
}

// secretRefRe matches {{ Quartermaster.<ref> }} and {{ qm:<id> }}. Other
// template expressions ({{ .Fields.x }}, {{ .ClusterName }}) are untouched.
var secretRefRe = regexp.MustCompile(
	`\{\{\s*(?:Quartermaster\.([A-Za-z0-9_.:-]+)|qm:([A-Za-z0-9_.-]+))\s*\}\}`)

// renderSecretRefs replaces Quartermaster templates in text with their
// resolved secrets.
func renderSecretRefs(ctx context.Context, text string, resolve SecretResolver) (string, error) {
	if resolve == nil || !strings.Contains(text, "{{") {
		return text, nil
	}
	var firstErr error
	out := secretRefRe.ReplaceAllStringFunc(text, func(match string) string {
		if firstErr != nil {
			return match
		}
		sub := secretRefRe.FindStringSubmatch(match)
		ref := sub[1]
		if ref == "" {
			ref = "qm:" + sub[2]
		}
		secret, err := resolve(ctx, ref)
		if err != nil {
			firstErr = fmt.Errorf("%s: %w", match, err)
			return match
		}
		return secret
	})
	if firstErr != nil {
		return "", firstErr
	}
	return out, nil
}

// resolveInstallFieldSecrets resolves declared field values before they feed
// the values template: a bare Quartermaster reference ("qm:<id>", what the
// credential picker stores) or {{ Quartermaster.x }}/{{ qm:<id> }} templates
// inside the value.
func (m *Manager) resolveInstallFieldSecrets(ctx context.Context, req *InstallRequest) error {
	if m.secretResolver == nil || len(req.Fields) == 0 {
		return nil
	}
	fields := make(map[string]string, len(req.Fields))
	for key, value := range req.Fields {
		resolved, err := resolveFieldSecret(ctx, value, m.secretResolver)
		if err != nil {
			return fmt.Errorf("field %q: %w", key, err)
		}
		fields[key] = resolved
	}
	req.Fields = fields
	return nil
}

// resolveFieldSecret resolves one field value: a bare reference goes straight
// to the resolver, anything else is treated as templated text.
func resolveFieldSecret(ctx context.Context, value string, resolve SecretResolver) (string, error) {
	if trimmed := strings.TrimSpace(value); strings.HasPrefix(trimmed, "qm:") && !strings.Contains(trimmed, "{{") {
		return resolve(ctx, trimmed)
	}
	return renderSecretRefs(ctx, value, resolve)
}
