package application_test

import (
	"strings"
	"testing"
	"time"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// Every view of a plan tells the same about a task: what it says follows from
// the decision and the work, not from state.json alone.
func TestEveryViewFollowsTheBoard(t *testing.T) {
	repo := storage.NewFilesystemRepository(t.TempDir())
	if err := repo.Initialize(); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 27, 18, 0, 0, 0, time.UTC)
	decided := func(id string, status planning.TriageStatus, deps ...string) planning.Task {
		return planning.Task{ID: id, Title: id, DependsOn: deps, Triage: &planning.Triage{Status: status, Since: at}}
	}
	plan := &planning.Plan{ID: "p", ApprovalStatus: planning.ApprovalApproved, Tasks: []planning.Task{
		decided("new", planning.TriageWaiting),
		decided("later", planning.TriageBacklog),
		decided("dropped", planning.TriageCanceled),
		{ID: "after-dropped", Title: "after-dropped", DependsOn: []string{"dropped"}},
		{ID: "waits", Title: "waits", DependsOn: []string{"after-dropped"}},
	}}
	if err := repo.SavePlan(plan); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveState(planning.NewExecutionState("p")); err != nil {
		t.Fatal(err)
	}
	audit := application.NewAuditService(repo)
	tasks := application.NewTaskService(repo, audit, application.NewPolicyService(repo))

	brief, err := tasks.Brief(t.Context(), "ana")
	if err != nil {
		t.Fatal(err)
	}
	if brief.Task == nil || brief.Task.ID != "after-dropped" || brief.Ready != 1 || brief.Blocked != 1 || brief.Remaining != 4 {
		t.Errorf("brief: %+v", brief)
	}
	snapshot, err := application.NewPlanService(repo, audit).GetProjectSnapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string][]string{"new": snapshot.Triage, "later": snapshot.Backlog, "dropped": snapshot.Canceled, "after-dropped": snapshot.UnlockedTasks, "waits": snapshot.BlockedTasks} {
		if len(got) != 1 || got[0] != name {
			t.Errorf("snapshot: %v, want only %s", got, name)
		}
	}
	for id, want := range map[string]string{"new": "in triage", "dropped": "canceled", "waits": "after-dropped"} {
		if err := tasks.StartTask(t.Context(), id, "ana"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("start %s: want a refusal with %q, got %v", id, want, err)
		}
	}
	if err := tasks.StartTask(t.Context(), "after-dropped", "ana"); err != nil {
		t.Errorf("a canceled task blocks nothing: %v", err)
	}
}
