package project

import (
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

func TestIsUnlockedLocalStillBlocks(t *testing.T) {
	state := planning.NewExecutionState("p")
	state.TaskStates["task-local"] = planning.TaskResult{Status: planning.StatusInProgress}

	task := planning.Task{ID: "t1", DependsOn: []string{"task-local", "task-done"}}
	state.TaskStates["task-done"] = planning.TaskResult{Status: planning.StatusDone}

	if ready(task, state) {
		t.Error("an incomplete local dependency must still block")
	}
}

func TestIsUnlockedPurelyLocalUnaffected(t *testing.T) {
	state := planning.NewExecutionState("p")
	state.TaskStates["task-a"] = planning.TaskResult{Status: planning.StatusDone}

	task := planning.Task{ID: "t1", DependsOn: []string{"task-a"}}

	if !ready(task, state) {
		t.Error("a completed dependency must unlock the task")
	}
}

func ready(task planning.Task, state *planning.ExecutionState) bool {
	c := &Coordinator{}
	return c.Board(&planning.Plan{Tasks: []planning.Task{task}}, state).View(task).Ready
}
