package storage

import (
	"os"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

func TestMadeFromIsKeptInTasksFile(t *testing.T) {
	repo := NewFilesystemRepository(t.TempDir())
	if err := repo.Initialize(); err != nil {
		t.Fatal(err)
	}
	plan := &planning.Plan{ID: "plan-1", Tasks: []planning.Task{{ID: "task-old", Title: "Old", Labels: []string{"bug"}}}}
	read := func(name string) string {
		path, err := repo.ResolvePath(name)
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if err := repo.SavePlan(plan); err != nil {
		t.Fatal(err)
	}
	if got := read(TasksFile); !strings.Contains(got, `"format": 2`) {
		t.Fatalf("without a link the file stays readable for older releases:\n%s", got)
	}

	plan.Tasks = append(plan.Tasks, planning.Task{ID: "task-0a0a0a0a", Title: "New", MadeFrom: "requirement:r1"})
	if err := repo.SavePlan(plan); err != nil {
		t.Fatal(err)
	}
	if got := read(TasksFile); !strings.Contains(got, `"format": 3`) || !strings.Contains(got, `"made_from":"requirement:r1"`) {
		t.Fatalf("tasks.json:\n%s", got)
	}
	if got := read(PlanFile); strings.Contains(got, "made_from") {
		t.Fatalf("plan.json must not carry the link:\n%s", got)
	}
	loaded, err := repo.LoadPlan()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Tasks[1].MadeFrom != "requirement:r1" || loaded.Tasks[0].MadeFrom != "" {
		t.Fatalf("loaded %+v", loaded.Tasks)
	}
}
