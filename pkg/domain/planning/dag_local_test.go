package planning

import "testing"

func TestValidateDAGStillCatchesLocalCycles(t *testing.T) {
	plan := &Plan{Tasks: []Task{
		{ID: "task-a", Title: "A", DependsOn: []string{"task-b"}},
		{ID: "task-b", Title: "B", DependsOn: []string{"task-a"}},
	}}

	if err := plan.ValidateDAG(); err == nil {
		t.Error("expected a cycle to be reported")
	}
}
