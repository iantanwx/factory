package ci

import (
	"path/filepath"
	"testing"
)

// C-bug-2: the release job fails before it publishes when go version
// reports a Go for a built binary that is older than go.mod's toolchain
// line, or its go line when go.mod has no toolchain line
// (factorio-a63t, release v0.0.369 built with go1.26.10).
func TestReleaseJobFailsABinaryBuiltWithAGoOlderThanGoMod(t *testing.T) {
	for _, c := range []struct {
		name, goMod, builtGo string
		release              bool
	}{
		{"older than the toolchain line", releaseGoMod, "go1.26.10", false},
		{"the toolchain line", releaseGoMod, "go1.26.12", true},
		{"newer than the toolchain line", releaseGoMod, "go1.26.13", true},
		{"older than the go line with no toolchain line", "module example.com/m\n\ngo 1.26.12\n", "go1.26.9", false},
		{"the go line with no toolchain line", "module example.com/m\n\ngo 1.26.12\n", "go1.26.12", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			tmp := t.TempDir()
			work := filepath.Join(tmp, "work")
			origin := filepath.Join(tmp, "origin.git")
			gitIn(t, tmp, "init", "-q", "-b", "main", work)
			gitIn(t, work, "commit", "-q", "--allow-empty", "-m", "c0")
			gitIn(t, work, "tag", "v0.0.1")
			gitIn(t, work, "commit", "-q", "--allow-empty", "-m", "c1")
			tip := gitIn(t, work, "rev-parse", "HEAD")
			gitIn(t, tmp, "clone", "-q", "--bare", "--no-hardlinks", work, origin)
			checkout := filepath.Join(tmp, "checkout")
			gitIn(t, tmp, "clone", "-q", origin, checkout)

			ghArgs, err := releaseJob(t, checkout, tip, c.goMod, c.builtGo)
			got := releaseTarget(t, ghArgs)
			if c.release {
				if err != nil || got != tip {
					t.Fatalf("binaries built with %s: released %q, want %s; err: %v", c.builtGo, got, tip[:7], err)
				}
				return
			}
			if err == nil || got != "" {
				t.Fatalf("binaries built with %s: released %q with no failed step, want the job to fail before it publishes", c.builtGo, got)
			}
			t.Log(err)
		})
	}
}
