package application

import (
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// Somebody staged a plan of their own. That settles which check counts, and not
// that it has passed.
func TestAPlanSettledByHandProvesNothing(t *testing.T) {
	for passed, reopened := range map[string]int{"new": 0, "old": 1} {
		state := planning.NewExecutionState("p")
		state.TaskStates["a"] = planning.TaskResult{Status: planning.StatusVerified, Checks: []planning.CheckResult{{Kind: planning.CheckKindRun, Command: passed, Passed: true}}}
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

func TestResolveTakesOnlyASide(t *testing.T) {
	s := NewGitService(storage.NewFilesystemRepository(t.TempDir()), "", nil)
	if _, err := s.Resolve(ResolveOptions{Prefer: "their"}); err == nil || !strings.Contains(err.Error(), "their") {
		t.Errorf("%v", err)
	}
}
