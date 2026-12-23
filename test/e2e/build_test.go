//go:build e2e

package e2e

import (
	"os"
	"testing"
)

func TestBuildShpielIsShared(t *testing.T) {
	root := repoRoot(t)
	first := buildShpiel(t, root)
	second := buildShpiel(t, root)
	if first != second {
		t.Fatalf("buildShpiel returned different binaries: %q and %q", first, second)
	}
	info, err := os.Stat(first)
	if err != nil {
		t.Fatalf("stat shared binary: %v", err)
	}
	if info.Mode()&0o111 == 0 {
		t.Fatalf("shared binary is not executable: %s", info.Mode())
	}
}
