package application_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

func repeatDoc() application.CaptureDoc {
	return application.CaptureDoc{Tasks: []application.CaptureTask{
		{ID: "db", Title: str("Create the table"), Priority: str("high")},
		{ID: "api", Title: str("Add the endpoint"), DependsOn: &[]string{"db"}},
		{Title: str("Loose end")},
	}}
}

// An answer can get lost, and the caller then sends the same document again.
func TestARepeatedCaptureAddsNothing(t *testing.T) {
	randomIDs(t)
	repo := captureRepo()
	first := capture(t, repo, repeatDoc())
	before := slices.Clone(repo.Plan.Tasks)
	again := capture(t, repo, repeatDoc())
	if again.Changed() || again.Applied || len(again.Rejected) > 0 || len(repo.Plan.Tasks) != 3 {
		t.Fatalf("%+v\n%+v", again, repo.Plan.Tasks)
	}
	db, api := first.IDs["db"], first.IDs["api"]
	if again.IDs["db"] != db || again.IDs["api"] != api || again.Titles[db] != "Create the table" {
		t.Errorf("ids %v titles %v", again.IDs, again.Titles)
	}
	if len(again.Existing) != 3 || !slices.Contains(again.Existing, db) || len(first.Existing) != 0 {
		t.Errorf("existing %v, at first %v", again.Existing, first.Existing)
	}
	if got := taskIn(t, repo.Plan, api).DependsOn; !slices.Equal(got, []string{db}) || !slices.Equal(before[1].DependsOn, got) {
		t.Errorf("depends on %v", got)
	}
}

// The title is compared as `roady add` compares it, and a repeated entry edits
// what it gives, as one under the task's id does.
func TestARepeatedEntryEditsWhatItGives(t *testing.T) {
	randomIDs(t)
	repo := captureRepo()
	first := capture(t, repo, repeatDoc())
	db := first.IDs["db"]
	res := capture(t, repo, application.CaptureDoc{Tasks: []application.CaptureTask{
		{ID: "table", Title: str("  create the TABLE "), Description: str("with an index")},
		{ID: "ui", Title: str("Show it"), DependsOn: &[]string{"table"}},
	}})
	if !res.Applied || res.IDs["table"] != db || !slices.Equal(res.Existing, []string{db}) || len(repo.Plan.Tasks) != 4 {
		t.Fatalf("%+v", res)
	}
	got := taskIn(t, repo.Plan, db)
	if got.Description != "with an index" || got.Priority != planning.PriorityHigh {
		t.Errorf("%+v", got)
	}
	if deps := taskIn(t, repo.Plan, res.IDs["ui"]).DependsOn; !slices.Equal(deps, []string{db}) {
		t.Errorf("depends on %v", deps)
	}
}

func TestARepeatLeavesAFinishedTaskFinished(t *testing.T) {
	randomIDs(t)
	repo := captureRepo()
	doc := application.CaptureDoc{Tasks: []application.CaptureTask{
		{ID: "a", Title: str("Ship it"), Priority: str("high"), Accept: true, AddLabels: &[]string{"bug"}},
	}}
	first := capture(t, repo, doc)
	id := first.IDs["a"]
	repo.State = planning.NewExecutionState("p")
	repo.State.TaskStates[id] = planning.TaskResult{Status: planning.StatusDone}
	decided := *taskIn(t, repo.Plan, id).Triage
	again := capture(t, repo, doc)
	if again.Changed() || len(again.Rejected) > 0 || again.IDs["a"] != id || len(repo.Plan.Tasks) != 1 {
		t.Fatalf("%+v", again)
	}
	if repo.State.GetTaskStatus(id) != planning.StatusDone || taskIn(t, repo.Plan, id).Triage.AcceptedAt != decided.AcceptedAt {
		t.Errorf("%s %+v", repo.State.GetTaskStatus(id), taskIn(t, repo.Plan, id).Triage)
	}
}

// Renamed, it is no longer the task the entry names.
func TestARepeatAfterARenameAddsATask(t *testing.T) {
	randomIDs(t)
	repo := captureRepo()
	first := capture(t, repo, repeatDoc())
	db, api := first.IDs["db"], first.IDs["api"]
	capture(t, repo, application.CaptureDoc{Tasks: []application.CaptureTask{{ID: db, Title: str("Create the schema")}}})
	again := capture(t, repo, repeatDoc())
	fresh := again.IDs["db"]
	if !again.Applied || fresh == db || len(repo.Plan.Tasks) != 4 || taskIn(t, repo.Plan, db).Title != "Create the schema" {
		t.Fatalf("%+v", again)
	}
	if deps := taskIn(t, repo.Plan, api).DependsOn; !slices.Equal(deps, []string{fresh}) {
		t.Errorf("api waits for %v", deps)
	}
}

func TestOneTitleTwiceInACallIsOneTask(t *testing.T) {
	randomIDs(t)
	repo := captureRepo()
	res := capture(t, repo, application.CaptureDoc{Tasks: []application.CaptureTask{
		{ID: "a", Title: str("Write docs"), Priority: str("low")},
		{ID: "b", Title: str("write docs "), Estimate: str("1h")},
		{ID: "c", Title: str("Announce"), DependsOn: &[]string{"a", "b"}},
	}})
	if !res.Applied || res.IDs["a"] != res.IDs["b"] || len(repo.Plan.Tasks) != 2 || len(res.Existing) != 0 {
		t.Fatalf("%+v %+v", res, repo.Plan.Tasks)
	}
	got := taskIn(t, repo.Plan, res.IDs["a"])
	if got.Priority != planning.PriorityLow || got.Estimate != "1h" {
		t.Errorf("%+v", got)
	}
	if deps := taskIn(t, repo.Plan, res.IDs["c"]).DependsOn; !slices.Equal(slices.Compact(deps), []string{res.IDs["a"]}) {
		t.Errorf("depends on %v", deps)
	}
}

// A title given up in the same call is free for a new task, and the document
// still adds nothing when sent again.
func TestATitleGivenUpInTheCallIsFree(t *testing.T) {
	randomIDs(t)
	repo := captureRepo()
	old := capture(t, repo, application.CaptureDoc{Tasks: []application.CaptureTask{{ID: "x", Title: str("Cleanup")}}}).IDs["x"]
	doc := application.CaptureDoc{Tasks: []application.CaptureTask{
		{ID: old, Title: str("Cleanup, part one")},
		{ID: "n", Title: str("Cleanup")},
	}}
	res := capture(t, repo, doc)
	if res.IDs["n"] == old || len(repo.Plan.Tasks) != 2 || !strings.HasPrefix(taskIn(t, repo.Plan, old).Title, "Cleanup,") {
		t.Fatalf("%+v", res)
	}
	if again := capture(t, repo, doc); again.Changed() || len(repo.Plan.Tasks) != 2 {
		t.Errorf("%+v", again)
	}
}
