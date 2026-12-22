package apps

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestRenderSecretRefs(t *testing.T) {
	resolve := func(_ context.Context, ref string) (string, error) {
		switch ref {
		case "db-password":
			return "s3cret", nil
		case "qm:cred_1":
			return "token", nil
		}
		return "", fmt.Errorf("unknown %q", ref)
	}
	in := "password: {{ Quartermaster.db-password }}\ntoken: {{ qm:cred_1 }}\nkeep: {{ .ClusterName }}"
	out, err := renderSecretRefs(context.Background(), in, resolve)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "password: s3cret") ||
		!strings.Contains(out, "token: token") ||
		!strings.Contains(out, "keep: {{ .ClusterName }}") {
		t.Fatalf("out = %q", out)
	}
	if _, err := renderSecretRefs(context.Background(), "{{ Quartermaster.nope }}", resolve); err == nil {
		t.Fatal("unknown reference must fail")
	}
	if out, err := renderSecretRefs(context.Background(), in, nil); err != nil || out != in {
		t.Fatalf("nil resolver must keep text: %q %v", out, err)
	}
}

func TestResolveInstallFieldSecrets(t *testing.T) {
	m := &Manager{}
	m.SetSecretResolver(func(_ context.Context, ref string) (string, error) {
		return "resolved-" + ref, nil
	})
	req := &InstallRequest{
		Fields: map[string]string{"token": "{{ qm:cred_x }}", "plain": "x"},
	}
	if err := m.resolveInstallFieldSecrets(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if req.Fields["token"] != "resolved-qm:cred_x" || req.Fields["plain"] != "x" {
		t.Errorf("fields = %v", req.Fields)
	}
}
