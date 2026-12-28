package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Whatever a command reads, it stops.
func TestCommandsStopAtALink(t *testing.T) {
	dir := privateProject(t)
	run(t, "add", "Work", "--id", "work", "-p", "high", "--label", "bug", "--accept")
	path := filepath.Join(dir, ".roady", "policy.yaml")
	elsewhere := filepath.Join(t.TempDir(), "policy.yaml")
	if err := os.Rename(path, elsewhere); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, path); err != nil {
		t.Skipf("no links here: %v", err)
	}
	for _, args := range [][]string{{"status"}, {"next"}, {"add", "More"}, {"task", "start", "work"}, {"plan", "approve"}, {"goal", "list"}, {"git", "sync"}} {
		if out, err := roady(t, args...); err == nil || !strings.Contains(err.Error(), "policy.yaml is not an ordinary file") {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
	}
}
