package cmd

import (
	"strings"
	"testing"
)

func TestParseClusterCreateArgsKeepsConnAndAdditionalSeparate(t *testing.T) {
	got, err := parseClusterCreateArgs([]string{
		"-f", "cluster.yaml",
		"--conn", "baseURL=http://127.0.0.1:8697",
		"--conn", "username=vmuser",
		"--additional", "disksControllerType=pvscsi",
		"--additional", "extra=1",
		"-server", "http://127.0.0.1:9999",
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got.conn["baseURL"] != "http://127.0.0.1:8697" || got.conn["username"] != "vmuser" {
		t.Errorf("conn flags wrong: %v", got.conn)
	}
	if _, ok := got.conn["disksControllerType"]; ok {
		t.Errorf("--additional leaked into conn: %v", got.conn)
	}
	if got.additional["disksControllerType"] != "pvscsi" || got.additional["extra"] != "1" {
		t.Errorf("additional flags wrong: %v", got.additional)
	}
	if got.serverURL != "http://127.0.0.1:9999" || got.filePath != "cluster.yaml" || !got.wait {
		t.Errorf("scalar flags wrong: %+v", got)
	}
}

func TestParseClusterCreateArgsRequiresFile(t *testing.T) {
	if _, err := parseClusterCreateArgs([]string{"--conn", "a=b"}); err == nil {
		t.Fatal("missing -f must be an error")
	}
}

func TestParseClusterCreateArgsRejectsMalformedKeyValues(t *testing.T) {
	_, err := parseClusterCreateArgs([]string{"-f", "c.yaml", "--conn", "no-equals"})
	if err == nil || !strings.Contains(err.Error(), "--conn") {
		t.Errorf("malformed --conn should mention --conn, got: %v", err)
	}

	_, err = parseClusterCreateArgs([]string{"-f", "c.yaml", "--additional", "no-equals"})
	if err == nil || !strings.Contains(err.Error(), "--additional") {
		t.Errorf("malformed --additional should mention --additional, got: %v", err)
	}
}
