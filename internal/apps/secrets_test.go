package apps

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
		Fields: map[string]string{"token": "{{ qm:cred_x }}", "bare": "qm:cred_y", "plain": "x"},
	}
	if err := m.resolveInstallFieldSecrets(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if req.Fields["token"] != "resolved-qm:cred_x" ||
		req.Fields["bare"] != "resolved-qm:cred_y" ||
		req.Fields["plain"] != "x" {
		t.Errorf("fields = %v", req.Fields)
	}
}

func TestRenderManifestsForApplyResolvesQuartermasterTemplates(t *testing.T) {
	dir := t.TempDir()
	manifest := "apiVersion: v1\nkind: Secret\nmetadata:\n  name: demo\nstringData:\n  password: {{ qm:cred_1 }}\n"
	if err := os.WriteFile(filepath.Join(dir, "deploy.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	target := AppPackage{ID: "demo", Name: "demo", Type: "manifest", ArchivePath: dir}
	resolve := func(_ context.Context, ref string) (string, error) {
		if ref == "qm:cred_1" {
			return "s3cret", nil
		}
		return "", fmt.Errorf("unknown %q", ref)
	}
	outPath, cleanup, err := renderManifestsForApply(context.Background(), os.Environ(), target, dir, "demo", resolve)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "password: s3cret") {
		t.Fatalf("manifest did not resolve the Quartermaster template: %s", data)
	}
	if strings.Contains(string(data), "qm:cred_1") {
		t.Fatalf("reference leaked into the rendered manifest: %s", data)
	}
	// An unknown reference aborts the render (nothing installed).
	if _, _, err := renderManifestsForApply(context.Background(), os.Environ(), target, dir, "demo",
		func(context.Context, string) (string, error) { return "", errors.New("boom") }); err == nil {
		t.Fatal("unknown Quartermaster reference must fail the render")
	}
}
