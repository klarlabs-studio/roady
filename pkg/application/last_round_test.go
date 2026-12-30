package application_test

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

func imported(id, title string) planning.Task {
	return planning.Task{ID: id, Title: title, Origin: planning.OriginIssue,
		Source: planning.TaskSource{Doc: "https://github.com/o/r/issues/1"}}
}

// Whoever opens an issue chooses its title. It must not decide what a later
// add, capture or split of yours lands on.
func TestATitleNeverMeansAnImportedTask(t *testing.T) {
	randomIDs(t)
	start := func() *MockRepo {
		repo := captureRepo()
		repo.Plan = &planning.Plan{ID: "p", Tasks: []planning.Task{imported("task-issue", "Add tests"), {ID: "task-whole", Title: "Whole"}}}
		return repo
	}
	untouched := func(t *testing.T, repo *MockRepo) {
		t.Helper()
		if got := taskIn(t, repo.Plan, "task-issue"); got.Description != "" || len(got.DependsOn) != 0 {
			t.Errorf("the imported task changed: %+v", got)
		}
	}

	repo := start()
	doc, id, err := application.AddTaskDoc(repo.Plan, application.AddTask{Title: "add tests", Description: "mine"})
	if err != nil || id == "task-issue" {
		t.Fatalf("add took over %q %v", id, err)
	}
	capture(t, repo, doc)
	untouched(t, repo)

	// Also when the task was imported between the look and the write.
	repo = start()
	doc, id, _ = application.AddTaskDoc(&planning.Plan{ID: "p"}, application.AddTask{Title: "Add tests", Description: "mine"})
	if res := capture(t, repo, doc); res.IDs[id] != "" || len(repo.Plan.Tasks) != 3 {
		t.Errorf("add under the lock: %+v", res)
	}
	untouched(t, repo)

	repo = start()
	mine := application.CaptureDoc{Tasks: []application.CaptureTask{{ID: "t", Title: str("Add tests"), Description: str("mine")}}}
	res := capture(t, repo, mine)
	if res.IDs["t"] == "task-issue" || len(res.Existing) != 0 || len(repo.Plan.Tasks) != 3 {
		t.Fatalf("capture: %+v", res)
	}
	untouched(t, repo)
	if again := capture(t, repo, mine); again.Changed() || again.IDs["t"] != res.IDs["t"] {
		t.Errorf("sent again: %+v", again)
	}

	// Named by its id, it is meant.
	res = capture(t, repo, application.CaptureDoc{Tasks: []application.CaptureTask{{ID: "task-issue", Priority: str("high")}}})
	if !res.Applied || taskIn(t, repo.Plan, "task-issue").Priority != planning.PriorityHigh {
		t.Errorf("by id: %+v", res)
	}

	// A part that is called as an imported dependency is not split twice.
	repo = start()
	repo.Plan.Tasks[1].DependsOn = []string{"task-issue"}
	if _, _, err := application.SplitTaskDoc(repo.Plan, "task-whole", []string{"Add tests", "Other"}, false); err != nil {
		t.Errorf("split: %v", err)
	}
}

var anyID = regexp.MustCompile(`task-[0-9a-f]{8}`)

// Nothing was written, so no answer may name an id made on the way.
func TestARefusedAddOrSplitNamesNoNewID(t *testing.T) {
	randomIDs(t)
	noNewID := func(t *testing.T, res *application.CaptureResult) {
		t.Helper()
		out, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		if res.Applied || len(res.Rejected) == 0 || anyID.Match(out) {
			t.Errorf("%s", out)
		}
	}
	for name, add := range map[string]application.AddTask{
		"bad priority": {Title: "Fix it", Priority: "urgent"},
		"status title": {Title: "Done"},
		"bad feature":  {Title: "Fix it", Feature: "nope"},
	} {
		t.Run(name, func(t *testing.T) {
			repo := captureRepo()
			doc, _, err := application.AddTaskDoc(repo.Plan, add)
			if err != nil {
				t.Fatal(err)
			}
			res := capture(t, repo, doc)
			noNewID(t, res)
			if !slices.ContainsFunc(res.Rejected, func(r application.CaptureRejection) bool { return strings.Contains(r.Item, add.Title) }) {
				t.Errorf("does not say the title: %+v", res.Rejected)
			}
		})
	}
	t.Run("split", func(t *testing.T) {
		repo := captureRepo()
		repo.Plan = &planning.Plan{ID: "p", Tasks: []planning.Task{{ID: "task-whole", Title: "Whole"}}}
		res, _, err := application.NewCaptureService(repo, application.NewAuditService(repo)).
			Split("task-whole", []string{"Done", "Other"}, true, application.CaptureOptions{Actor: "ana"})
		if err != nil {
			t.Fatal(err)
		}
		noNewID(t, res)
	})
}
