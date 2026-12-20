package weft

import (
	"os"
	"path/filepath"
	"testing"
)

// TestVizExamplesValidate keeps the shipped visualization example workflows
// honest: every JSON file under viz/examples/workflows must parse strictly and
// pass kernel validation (tools are unknown to the kernel here, as for any
// host-supplied effect).
func TestVizExamplesValidate(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("viz", "examples", "workflows", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 3 {
		t.Fatalf("expected example workflows under viz/examples/workflows, found %d", len(files))
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		def, err := ParseDefinition(b)
		if err != nil {
			t.Errorf("%s: parse: %v", f, err)
			continue
		}
		for _, e := range Validate(def, ValidateOpts{}) {
			if e.Severity == SevError {
				t.Errorf("%s: validation error: %s", f, e.Error())
			}
		}
	}
}
