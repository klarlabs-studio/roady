package application

import (
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// Somebody staged a plan of their own. That settles which check counts, and not
// that it has passed.
func TestAPlanSettledByHandProvesNothing(t *testing.T) {
	for passed, reopened := range map[string]int{"new": 0, "old": 1} {
		state := planning.NewExecutionState("p")
		state.TaskStates["a"] = planning.TaskResult{Status: planning.StatusVerified, Checks: []planning.CheckResult{{Command: passed, Passed: true}}}
		m := merge{
			un:     &storage.Unmerged{},
			prefer: planning.MergeOurs,
			plan:   &planning.Plan{Tasks: []planning.Task{{ID: "a", Check: &planning.Check{Run: "new"}}}},
			state:  state,
		}
		m.finishedWork()
		if len(m.result.Reopened) != reopened || state.GetTaskStatus("a").IsComplete() == (reopened > 0) || m.plan.Tasks[0].Check.Run != "new" {
			t.Errorf("passed %q: %+v", passed, m.result)
		}
	}
}

// Two issues share an id. Work on the one that gives way says nothing about
// the one that stays.
func TestTheStateGoesWithTheIssue(t *testing.T) {
	done := func() *planning.ExecutionState {
		s := planning.NewExecutionState("p")
		s.TaskStates["task-gh-1"] = planning.TaskResult{Status: planning.StatusDone}
		return s
	}
	conflicts := []planning.MergeConflict{{Item: "task-gh-1", Field: planning.FieldIssue}}
	both := &storage.MergeSides[*planning.ExecutionState]{Ours: done(), Theirs: planning.NewExecutionState("p")}
	for name, tc := range map[string]struct {
		sides  *storage.MergeSides[*planning.ExecutionState]
		prefer planning.MergeSide
		done   bool
	}{
		"ours is done and stays":         {both, planning.MergeOurs, true},
		"ours is done and gives way":     {both, planning.MergeTheirs, false},
		"only our state, ours stays":     {nil, planning.MergeOurs, true},
		"only our state, ours gives way": {nil, planning.MergeTheirs, false},
	} {
		m := merge{un: &storage.Unmerged{State: tc.sides}, prefer: tc.prefer, state: done()}
		m.otherIssues(conflicts)
		if got := m.state.GetTaskStatus("task-gh-1").IsComplete(); got != tc.done {
			t.Errorf("%s: done is %v", name, got)
		}
	}
}
