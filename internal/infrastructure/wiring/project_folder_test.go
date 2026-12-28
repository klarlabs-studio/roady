package wiring

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

func projectAt(t *testing.T, dir, id string, tasks []planning.Task, states map[string]planning.TaskResult) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	repo := storage.NewFilesystemRepository(dir)
	state := planning.NewExecutionState(id)
	state.TaskStates = states
	if err := errors.Join(repo.Initialize(), repo.SaveSpec(&spec.ProductSpec{ID: id, Title: id}),
		repo.SavePlan(&planning.Plan{ID: id, ApprovalStatus: planning.ApprovalApproved, Tasks: tasks}), repo.SaveState(state)); err != nil {
		t.Fatal(err)
	}
}

// What a project names lies in its own folder, wherever roady was started.
func TestDriftLooksForFilesInTheProject(t *testing.T) {
	project, elsewhere := t.TempDir(), t.TempDir()
	projectAt(t, project, "app", []planning.Task{{ID: "here", Title: "Here"}, {ID: "gone", Title: "Gone"}}, map[string]planning.TaskResult{
		"here": {Status: planning.StatusDone, Path: "here.go"}, "gone": {Status: planning.StatusDone, Path: "gone.go"},
	})
	for _, file := range []string{filepath.Join(project, "here.go"), filepath.Join(elsewhere, "gone.go")} {
		if err := os.WriteFile(file, []byte("package x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(elsewhere)
	services, err := BuildAppServices(project)
	if err != nil {
		t.Fatal(err)
	}
	report, err := services.Drift.DetectDrift(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	missing := map[string]bool{}
	for _, i := range report.Issues {
		missing[i.ID] = true
	}
	if missing["missing-code-here"] || !missing["missing-code-gone"] {
		t.Errorf("%v", missing)
	}
}

func TestOtherProjectsAreFoundNextToTheProject(t *testing.T) {
	ours, theirs := t.TempDir(), t.TempDir()
	open, done := map[string]planning.TaskResult{"api": {Status: planning.StatusPending}}, map[string]planning.TaskResult{"api": {Status: planning.StatusDone}}
	projectAt(t, filepath.Join(ours, "app"), "app", []planning.Task{{ID: "use", Title: "Use", DependsOn: []string{"lib:api"}}}, nil)
	projectAt(t, filepath.Join(ours, "lib"), "lib", []planning.Task{{ID: "api", Title: "API"}}, open)
	projectAt(t, filepath.Join(theirs, "lib"), "lib", []planning.Task{{ID: "api", Title: "API"}}, done)
	projectAt(t, filepath.Join(theirs, "other"), "other", nil, nil)
	t.Chdir(filepath.Join(theirs, "other"))
	services, err := BuildAppServices(filepath.Join(ours, "app"))
	if err != nil {
		t.Fatal(err)
	}
	if err := services.Policy.ValidateTransition("use", "start"); err == nil || !strings.Contains(err.Error(), "currently 'pending'") {
		t.Errorf("our lib is not done yet: %v", err)
	}
	lib := storage.NewFilesystemRepository(filepath.Join(ours, "lib"))
	state, err := lib.LoadState()
	if err != nil {
		t.Fatal(err)
	}
	state.TaskStates = done
	if err := lib.SaveState(state); err != nil {
		t.Fatal(err)
	}
	if err := services.Policy.ValidateTransition("use", "start"); err != nil {
		t.Errorf("our lib is done: %v", err)
	}
}
