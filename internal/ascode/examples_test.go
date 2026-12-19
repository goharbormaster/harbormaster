package ascode

import (
	"os"
	"path/filepath"
	"testing"
)

// Every shipped harbor example must parse strictly and validate - the
// examples are the docs' copy-paste starting points.
func TestLoadHarborExamples(t *testing.T) {
	files, err := filepath.Glob("../../examples/harbor*.example.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no harbor examples found: %v", err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		spec, err := LoadSpec(data)
		if err != nil {
			t.Errorf("%s must load: %v", filepath.Base(file), err)
			continue
		}
		if err := Validate(spec); err != nil {
			t.Errorf("%s must validate: %v", filepath.Base(file), err)
		}
	}
}
