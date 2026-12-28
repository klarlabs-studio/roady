package storage

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// Only ".." itself leads out of a repository, not a name that starts with it.
func TestAFolderThatStartsWithTwoDotsSharesItsState(t *testing.T) {
	top := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", top).CombinedOutput(); err != nil { // #nosec G204 -- the test's own folder
		t.Fatalf("%v %s", err, out)
	}
	repo := NewFilesystemRepository(filepath.Join(top, "..tools"))
	if err := os.MkdirAll(repo.ProjectBase(), 0o700); err != nil {
		t.Fatal(err)
	}
	// What an earlier version left in the checkout is taken over.
	if err := os.WriteFile(filepath.Join(repo.ProjectBase(), StateFile), []byte(`{"project_id":"p","task_states":{"a":{"status":"done"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	path, shared := repo.StateLocation()
	if want := filepath.Join(canonical(filepath.Join(top, ".git")), SharedStateDir, "..tools", RoadyDir, StateFile); !shared || path != want {
		t.Errorf("%s, shared %v, want %s", path, shared, want)
	}
	state, err := repo.LoadState()
	if err != nil || state.TaskStates["a"].Status != planning.StatusDone {
		t.Errorf("%v %+v", err, state)
	}
}
