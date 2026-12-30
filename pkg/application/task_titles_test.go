package application_test

import (
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

func TestAnswersNameTasksByTitle(t *testing.T) {
	randomIDs(t)
	repo := captureRepo()
	res := capture(t, repo, application.CaptureDoc{Tasks: []application.CaptureTask{
		{ID: "a", Title: str("Lay the base")},
		{ID: "b", Title: str("Fix the login"), DependsOn: &[]string{"a"}},
	}})
	a, b := res.IDs["a"], res.IDs["b"]
	if res.Titles[a] != "Lay the base" || res.Titles[b] != "Fix the login" {
		t.Errorf("titles = %v", res.Titles)
	}
	items := application.NeedsDecisions(repo.Plan, &planning.ExecutionState{TaskStates: map[string]planning.TaskResult{
		a: {Status: planning.StatusBlocked, Block: &planning.Block{Kind: planning.BlockSpecConflict}},
	}})
	if out := application.RenderNeedsDecisions(items); !strings.Contains(out, a+` "Lay the base"`) {
		t.Errorf("%s", out)
	}
	repo.State = planning.NewExecutionState("p")
	for i := range repo.Plan.Tasks {
		repo.Plan.Tasks[i].Triage = nil // accepted, so there is a task to brief on
	}
	brief, err := application.NewTaskService(repo, application.NewAuditService(repo), nil).Brief(t.Context(), "ana")
	if err != nil || brief.Task == nil || brief.Task.ID != a {
		t.Fatalf("%v %+v", err, brief)
	}
	out := brief.Render()
	for _, want := range []string{"Unblocks: " + b + ` "Fix the login"`, `commit with the subject "Lay the base [roady:` + a + `]"`} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
}
