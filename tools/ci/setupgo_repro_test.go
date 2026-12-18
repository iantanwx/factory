package ci

import "testing"

// Every job of ci.yml that builds or tests installs the Go that go.mod
// names. setup-go with go-version "1.26" installs the runner's cached
// 1.26 patch and sets GOTOOLCHAIN=local, so the toolchain line never
// takes effect, and the release ships an unpatched Go (factorio-a63t).
func TestCISetupGoReadsGoMod(t *testing.T) {
	for name, j := range ciWorkflow(t).Jobs {
		for i, s := range j.Steps {
			if len(s.Uses) < len("actions/setup-go") || s.Uses[:len("actions/setup-go")] != "actions/setup-go" {
				continue
			}
			if v, ok := s.With["go-version"]; ok {
				t.Errorf("job %s step %d: setup-go go-version = %v, want go-version-file: go.mod", name, i, v)
			}
			if f := s.With["go-version-file"]; f != "go.mod" {
				t.Errorf("job %s step %d: setup-go go-version-file = %v, want go.mod", name, i, f)
			}
		}
	}
}
