package mcp

import (
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

func TestIsTaskUnlockedByDeps(t *testing.T) {
	task := planning.Task{ID: "t3", DependsOn: []string{"t1", "t2"}}

	state := planning.NewExecutionState("plan-1")
	ready := func() bool { return planning.NewBoard(nil, state).View(task).Ready }
	state.TaskStates["t1"] = planning.TaskResult{Status: planning.StatusDone}

	if ready() {
		t.Fatal("expected task to be locked when dependency missing")
	}

	state.TaskStates["t2"] = planning.TaskResult{Status: planning.StatusPending}
	if ready() {
		t.Fatal("expected task to be locked when dependency incomplete")
	}

	state.TaskStates["t2"] = planning.TaskResult{Status: planning.StatusVerified}
	if !ready() {
		t.Fatal("expected task to be unlocked when dependencies complete")
	}
}
