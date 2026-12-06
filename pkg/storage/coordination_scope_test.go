package storage

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitInit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// Where claims are coordinated depends on where state lives. Roady says
// so instead of letting a claim in an uncoordinated checkout pass as safe.
func TestCoordinationScope(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	plain := NewFilesystemRepository(t.TempDir())
	if s := plain.CoordinationScope(); s.Shared {
		t.Errorf("a directory outside git shares state: %+v", s)
	} else if !strings.Contains(s.Note(), "this checkout only") {
		t.Errorf("note: %q", s.Note())
	}

	repoDir := t.TempDir()
	gitInit(t, repoDir, "init", "-q")
	local := NewFilesystemRepository(repoDir)
	if s := local.CoordinationScope(); !s.Shared || s.Remotes || s.Note() != "" {
		t.Errorf("a repository without remotes: %+v %q", s, s.Note())
	}

	gitInit(t, repoDir, "remote", "add", "origin", filepath.Join(t.TempDir(), "elsewhere.git"))
	if s := local.CoordinationScope(); !s.Shared || !s.Remotes || !strings.Contains(s.Note(), "other clones") {
		t.Errorf("a repository with a remote (a clone, or cloned elsewhere): %+v %q", s, s.Note())
	}

	off := NewFilesystemRepository(repoDir)
	if err := off.Initialize(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, ".roady", "policy.yaml"), []byte("shared_state: false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s := off.CoordinationScope(); s.Shared {
		t.Errorf("shared_state: false still shares: %+v", s)
	}
}
