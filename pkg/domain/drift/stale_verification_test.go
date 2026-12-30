package drift_test

import (
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain/drift"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// A task verified against one revision of its requirement is not verified
// against the next: once the requirement changes, drift says so.
func TestVerifiedAgainstOldIntentIsReported(t *testing.T) {
	sp := greeting()
	state := planning.NewExecutionState("p")
	state.TaskStates["task-hello"] = planning.TaskResult{Status: planning.StatusVerified, VerifiedIntent: sp.Features[0].Requirements[0].IntentHash()}
	state.TaskStates["task-bye"] = planning.TaskResult{Status: planning.StatusVerified, VerifiedIntent: sp.Features[0].Requirements[1].IntentHash()}
	// Verified before intent revisions were recorded: nothing to compare.
	state.TaskStates["task-legacy"] = planning.TaskResult{Status: planning.StatusVerified}

	// Made before the link was recorded, so known by their ids.
	plan := &planning.Plan{Tasks: []planning.Task{{ID: "task-hello"}, {ID: "task-bye"}, {ID: "task-legacy"}}}

	d := drift.NewDriftDetector()
	if issues := d.DetectStaleVerification(sp, plan, state); len(issues) != 0 {
		t.Fatalf("unchanged intent: %+v", issues)
	}

	sp.Features[0].Requirements[0].Title = "hello.txt contains HELLO in capitals"
	issues := d.DetectStaleVerification(sp, plan, state)
	if len(issues) != 1 {
		t.Fatalf("want 1 issue, got %+v", issues)
	}
	is := issues[0]
	if is.ComponentID != "task-hello" || is.Category != drift.CategoryStaleVerification || is.Severity != drift.SeverityHigh {
		t.Errorf("issue %+v", is)
	}
	if !strings.Contains(is.Message, "hello") || !strings.Contains(is.Hint, "roady task reopen task-hello") {
		t.Errorf("message %q hint %q", is.Message, is.Hint)
	}

	// A task that is no longer verified is not stale.
	r := state.TaskStates["task-hello"]
	r.Status = planning.StatusDone
	state.TaskStates["task-hello"] = r
	if issues := d.DetectStaleVerification(sp, plan, state); len(issues) != 0 {
		t.Errorf("a reopened task is still reported: %+v", issues)
	}
}
