package application

import (
	"testing"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// A task finished in a linked worktree is in the shared state and not in this
// checkout's log. That is unknown, not "nothing done", although the log's
// newest entry is older than the completion.
func TestInitiativeFactsDoNotCallAnUnloggedCompletionNone(t *testing.T) {
	added := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	completed, now := added.Add(time.Hour), added.Add(2*time.Hour)
	const project = "project-0000000a"
	catalog := planning.NewProjectCatalog()
	catalog.Projects[project] = planning.Project{Name: "P", Status: "planned"}
	catalog.Tasks["task-a"] = planning.Assignment{Project: project}
	state := planning.NewExecutionState("p")
	state.TaskStates["task-a"] = planning.TaskResult{Status: planning.StatusDone, CompletedAt: &completed}
	m := memberRead{
		stored: planning.InitiativeProject{Project: project, Added: added},
		co:     struct{ Checkout }{},
		plan:   &planning.Plan{Tasks: []planning.Task{{ID: "task-a"}}},
		c:      catalog,
		events: []domain.Event{{ID: "1", Action: "project.task_assigned", Timestamp: added.Add(time.Second)}},
		state:  state,
	}
	facts, err := initiativeFacts(planning.Initiative{}, m, now)
	if err != nil {
		t.Fatal(err)
	}
	if facts.Done != nil {
		t.Errorf("done = %v, want unknown", facts.Done)
	}
	if !slicesHasField(facts.Unknown, "done") {
		t.Errorf("unknown = %v", facts.Unknown)
	}
	if facts.Until == nil || !facts.Until.Equal(added.Add(time.Second)) {
		t.Errorf("the window still ends with the newest entry: %v", facts.Until)
	}
}

func slicesHasField(all []planning.FactUnknown, field string) bool {
	for _, u := range all {
		if u.Field == field {
			return true
		}
	}
	return false
}
