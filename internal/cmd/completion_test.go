package cmd

import (
	"strings"
	"testing"
)

func TestCompletionScripts(t *testing.T) {
	cases := map[string][]string{
		"bash":       {"_harbormaster", "complete -F _harbormaster harbormaster", "cluster", "kubeconfig", "fields", "--detached", "--from-source"},
		"zsh":        {"#compdef harbormaster", "cluster", "kubeconfig", "--detached"},
		"fish":       {"complete -c harbormaster", "kubeconfig", "-l from-source"},
		"powershell": {"Register-ArgumentCompleter", "harbormaster", "kubeconfig", "--detached"},
	}
	for shell, wants := range cases {
		t.Run(shell, func(t *testing.T) {
			script, err := completionScript(shell)
			if err != nil {
				t.Fatalf("completionScript(%q): %v", shell, err)
			}
			for _, want := range wants {
				if !strings.Contains(script, want) {
					t.Errorf("%s script missing %q", shell, want)
				}
			}
		})
	}
	if _, err := completionScript("tcsh"); err == nil {
		t.Error("unsupported shell: want error, got nil")
	}
	if err := RunCompletion(nil); err == nil {
		t.Error("missing shell arg: want error, got nil")
	}
}
