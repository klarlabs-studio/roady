package application_test

import (
	"regexp"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
)

var generatedID = regexp.MustCompile(`^task-[0-9a-f]{8}$`)

func madeFrom(t *testing.T, p *planning.Plan, key string) planning.Task {
	t.Helper()
	i := p.TaskMadeFrom(key)
	if i < 0 {
		t.Fatalf("no task made from %s in %+v", key, p.Tasks)
	}
	return p.Tasks[i]
}

func TestGenerateGivesRandomIDsAndFindsItsTasksAgain(t *testing.T) {
	randomIDs(t)
	repo := captureRepo()
	repo.Spec.Features = []spec.Feature{
		{ID: "login", Title: "Login", Requirements: []spec.Requirement{
			{ID: "form", Title: "Show the form"},
			{ID: "check", Title: "Check the password", DependsOn: []string{"form"}},
		}},
		{ID: "docs", Title: "Docs"},
	}
	// From before the link was recorded: it keeps its id and gets no link.
	repo.Plan = &planning.Plan{ID: "p", Tasks: []planning.Task{{ID: "task-form", Title: "old", FeatureID: "login"}}}
	svc := application.NewPlanService(repo, application.NewAuditService(repo))
	plan, err := svc.GeneratePlan(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Tasks) != 3 {
		t.Fatalf("%+v", plan.Tasks)
	}
	old := madeFrom(t, plan, "requirement:form")
	check, docs := madeFrom(t, plan, "requirement:check"), madeFrom(t, plan, "feature:docs")
	if old.ID != "task-form" || old.MadeFrom != "" {
		t.Errorf("the old task changed: %+v", old)
	}
	if !generatedID.MatchString(check.ID) || !generatedID.MatchString(docs.ID) || check.MadeFrom != "requirement:check" {
		t.Errorf("new tasks: %+v %+v", check, docs)
	}
	if len(check.DependsOn) != 1 || check.DependsOn[0] != "task-form" {
		t.Errorf("depends on %v", check.DependsOn)
	}

	// Renamed requirement, renamed task: still the same task.
	repo.Spec.Features[0].Requirements[1].Title = "Check the passphrase"
	again, err := svc.GeneratePlan(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Tasks) != 3 || madeFrom(t, again, "requirement:check").ID != check.ID || madeFrom(t, again, "feature:docs").ID != docs.ID {
		t.Fatalf("generated twice: %+v", again.Tasks)
	}
}
