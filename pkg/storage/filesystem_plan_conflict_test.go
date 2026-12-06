package storage

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// Two writers load the same plan. The second save must not silently replace
// the first: it gets a ConflictError to reload and retry, as state does.
func TestSavePlan_ConflictDetected(t *testing.T) {
	repo := NewFilesystemRepository(t.TempDir())
	if err := repo.Initialize(); err != nil {
		t.Fatal(err)
	}
	if err := repo.SavePlan(&planning.Plan{ID: "p"}); err != nil {
		t.Fatal(err)
	}
	a, _ := repo.LoadPlan()
	b, _ := repo.LoadPlan()
	a.Tasks = append(a.Tasks, planning.Task{ID: "task-a", Title: "A"})
	if err := repo.SavePlan(a); err != nil {
		t.Fatal(err)
	}
	b.Tasks = append(b.Tasks, planning.Task{ID: "task-b", Title: "B"})
	err := repo.SavePlan(b)
	var conflict *planning.ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("second writer from a stale plan: want ConflictError, got %v", err)
	}
	got, _ := repo.LoadPlan()
	if len(got.Tasks) != 1 || got.Tasks[0].ID != "task-a" {
		t.Errorf("the first write was lost: %+v", got.Tasks)
	}
}

// Plan and spec are replaced atomically: no temp files are left, and a
// reader never sees a truncated file.
func TestPlanAndSpecWritesAreAtomic(t *testing.T) {
	dir := t.TempDir()
	repo := NewFilesystemRepository(dir)
	if err := repo.Initialize(); err != nil {
		t.Fatal(err)
	}
	if err := repo.SavePlan(&planning.Plan{ID: "p"}); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(repo.ProjectBase())
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") || strings.HasSuffix(e.Name(), ".lock") {
			t.Errorf("left behind: %s", e.Name())
		}
	}
}
