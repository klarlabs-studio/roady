package storage

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// The worktrees share the real state, so the copy in the checkout is written
// last and its errors are not reported. A link there has to stop the save.
func TestALinkInPlaceOfTheStatesCopy(t *testing.T) {
	root := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil { // #nosec G204 -- a folder of the test
		t.Skipf("no git: %v %s", err, out)
	}
	r := NewFilesystemRepository(root)
	if err := r.Initialize(); err != nil {
		t.Fatal(err)
	}
	if err := r.SaveState(planning.NewExecutionState("p")); err != nil {
		t.Fatal(err)
	}
	shared, ok := r.StateLocation()
	if !ok {
		t.Fatal("not shared, so this proves nothing")
	}
	before, err := os.ReadFile(shared) // #nosec G304 -- a file of the test
	if err != nil {
		t.Fatal(err)
	}
	link(t, r, StateFile)
	s, err := r.LoadState()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SaveState(s); err == nil || !strings.Contains(err.Error(), "not an ordinary file") {
		t.Errorf("%v", err)
	}
	if after, err := os.ReadFile(shared); err != nil || string(after) != string(before) { // #nosec G304 -- as above
		t.Errorf("half of it was saved: %v", err)
	}
}

// Without a state the log says whether one is missing, and it cannot be read.
func TestALogThatCannotBeReadIsNoEmptyHistory(t *testing.T) {
	r := NewFilesystemRepository(t.TempDir())
	if err := r.Initialize(); err != nil {
		t.Fatal(err)
	}
	if err := r.RecordEvent(domain.Event{ID: "e", Action: "task.transition", Metadata: map[string]any{"task_id": "a"}}); err != nil {
		t.Fatal(err)
	}
	link(t, r, EventsFile)
	if _, err := r.LoadState(); err == nil {
		t.Error("an empty state")
	}
	if err := r.SaveState(planning.NewExecutionState("p")); err == nil {
		t.Error("saved an empty state")
	}
}

// link moves a file elsewhere and leaves a link to it.
func link(t *testing.T, r *FilesystemRepository, name string) {
	t.Helper()
	path, err := r.ResolvePath(name)
	if err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(t.TempDir(), "copy")
	if err := os.Rename(path, elsewhere); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, path); err != nil {
		t.Skipf("no links here: %v", err)
	}
}

func TestCheckFilesLooksAtTheSharedStateToo(t *testing.T) {
	root := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil { // #nosec G204 -- a folder of the test
		t.Skipf("no git: %v %s", err, out)
	}
	r := NewFilesystemRepository(root)
	if err := r.CheckFiles(); err != nil {
		t.Errorf("no project yet: %v", err)
	}
	if err := r.Initialize(); err != nil {
		t.Fatal(err)
	}
	if err := r.SaveState(planning.NewExecutionState("p")); err != nil {
		t.Fatal(err)
	}
	if err := r.CheckFiles(); err != nil {
		t.Fatal(err)
	}
	shared, ok := r.StateLocation()
	if !ok {
		t.Fatal("not shared, so this proves nothing")
	}
	elsewhere := filepath.Join(t.TempDir(), "copy")
	if err := os.Rename(shared, elsewhere); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, shared); err != nil {
		t.Skipf("no links here: %v", err)
	}
	if err := r.CheckFiles(); err == nil || !strings.Contains(err.Error(), "not an ordinary file") {
		t.Errorf("%v", err)
	}
}

func TestCheckFilesNeedsAnAnswer(t *testing.T) {
	root := t.TempDir()
	if err := os.Symlink(".roady", filepath.Join(root, ".roady")); err != nil {
		t.Skipf("no links here: %v", err)
	}
	if err := NewFilesystemRepository(root).CheckFiles(); err == nil {
		t.Error("a folder that leads to itself has no files to look at")
	}
}
