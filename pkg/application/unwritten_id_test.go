package application_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
)

func newRequirements(tasks ...application.CaptureTask) application.CaptureDoc {
	return application.CaptureDoc{
		Features: []application.CaptureFeature{{ID: "f2", Title: str("F2"), Requirements: []application.CaptureRequirement{
			{ID: "one", Title: str("First")},
			{ID: "two", Title: str("Second"), DependsOn: &[]string{"one"}},
		}}},
		Tasks: tasks,
	}
}

// An id that was not written is no id: a dry run and a refused capture name new
// tasks as the caller did, by title, or by requirement.
func TestWhatIsNotWrittenNamesNoNewID(t *testing.T) {
	randomIDs(t)
	task := application.CaptureTask{ID: "a", Title: str("Alone"), DependsOn: &[]string{"task-one"}}
	bad := application.CaptureTask{ID: "b", Title: str("Bad"), Priority: str("urgent")}
	cycle := application.CaptureTask{ID: "task-one", DependsOn: &[]string{"task-two"}}
	for name, tt := range map[string]struct {
		doc  application.CaptureDoc
		dry  bool
		says []string
	}{
		"dry run":             {newRequirements(task), true, []string{"task:(requirement one)", "task:(requirement two)", "task:a"}},
		"refused":             {newRequirements(task, bad), false, []string{"task:(requirement one)", "task:a", "task:b"}},
		"refused requirement": {newRequirements(cycle), false, []string{"(requirement one)"}},
		"refused dry run":     {newRequirements(bad), true, []string{"task:b"}},
	} {
		t.Run(name, func(t *testing.T) {
			repo := captureRepo()
			res, err := application.NewCaptureService(repo, application.NewAuditService(repo)).
				Capture(tt.doc, application.CaptureOptions{Actor: "ana", DryRun: tt.dry})
			if err != nil {
				t.Fatal(err)
			}
			out, err := json.Marshal(res)
			if err != nil {
				t.Fatal(err)
			}
			if res.Applied || anyID.Match(out) || len(res.IDs) != 0 || res.TaskID != "" || !strings.Contains(res.Note, "when it is written") {
				t.Errorf("%s", out)
			}
			for _, want := range tt.says {
				if !strings.Contains(string(out), want) {
					t.Errorf("no %q in %s", want, out)
				}
			}
		})
	}
	// Written, it has its ids and says nothing of them.
	res := capture(t, captureRepo(), newRequirements(task))
	if len(res.IDs) == 0 || res.Note != "" {
		t.Errorf("%+v", res)
	}
}

func TestADryRunOfAddAndSplitNamesNoNewID(t *testing.T) {
	randomIDs(t)
	repo := captureRepo()
	repo.Plan = &planning.Plan{ID: "p", Tasks: []planning.Task{{ID: "task-whole", Title: "Whole"}}}
	svc := application.NewCaptureService(repo, application.NewAuditService(repo))
	check := func(res *application.CaptureResult, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		out, _ := json.Marshal(res)
		if anyID.Match(out) || res.TaskID != "" || res.Note == "" {
			t.Errorf("%s", out)
		}
	}
	doc, _, err := application.AddTaskDoc(repo.Plan, application.AddTask{Title: "New one"})
	if err != nil {
		t.Fatal(err)
	}
	check(svc.Capture(doc, application.CaptureOptions{Actor: "ana", DryRun: true}))
	res, parts, err := svc.Split("task-whole", []string{"One", "Two"}, true, application.CaptureOptions{Actor: "ana", DryRun: true})
	check(res, err)
	if !slices.Contains(res.Created, `task:"One"`) || len(parts) != 2 {
		t.Errorf("%v %v", res.Created, parts)
	}
	// What is there has an id to say: a dry run of adding it again names it.
	doc, _, _ = application.AddTaskDoc(repo.Plan, application.AddTask{Title: "Whole"})
	again, err := svc.Capture(doc, application.CaptureOptions{Actor: "ana", DryRun: true})
	if err != nil || again.TaskID != "" || !slices.Equal(again.Existing, []string{"task-whole"}) || again.Note != "" {
		t.Errorf("%+v %v", again, err)
	}
	// Written, `add` says which task it is about.
	doc, id, _ := application.AddTaskDoc(repo.Plan, application.AddTask{Title: "New one"})
	written, err := svc.Capture(doc, application.CaptureOptions{Actor: "ana"})
	if err != nil || written.TaskID != id || written.Titles[id] != "New one" {
		t.Errorf("%+v %v", written, err)
	}
}

// A requirement may wait for a feature that has no requirements: capture and
// plan generate find that feature's task the same way.
func TestCaptureAndGenerateAgreeOnAFeatureDependency(t *testing.T) {
	randomIDs(t)
	repo := captureRepo()
	repo.Spec.Features = []spec.Feature{{ID: "docs", Title: "Docs"}}
	gen := application.NewPlanService(repo, application.NewAuditService(repo))
	plan, err := gen.GeneratePlan(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	docs := madeFrom(t, plan, "feature:docs").ID
	res := capture(t, repo, application.CaptureDoc{Features: []application.CaptureFeature{{ID: "ship", Title: str("Ship"),
		Requirements: []application.CaptureRequirement{{ID: "tag", Title: str("Tag"), DependsOn: &[]string{"docs"}}}}}})
	if !res.Applied {
		t.Fatalf("%+v", res.Rejected)
	}
	captured := madeFrom(t, repo.Plan, "requirement:tag").DependsOn
	if !slices.Equal(captured, []string{docs}) {
		t.Errorf("capture: %v, want %s", captured, docs)
	}
	plan, err = gen.GeneratePlan(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got := madeFrom(t, plan, "requirement:tag").DependsOn; !slices.Equal(got, captured) {
		t.Errorf("generate: %v, capture: %v", got, captured)
	}
}
