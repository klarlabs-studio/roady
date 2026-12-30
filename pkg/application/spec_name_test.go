package application_test

import (
	"slices"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
)

// An entry task-<requirement>, or task-<feature> for a feature without any, is
// that one's task while it has none, so that plan generate makes no second one.
func TestAnEntryNamedAfterTheSpecBecomesItsTask(t *testing.T) {
	randomIDs(t)
	repo := captureRepo()
	repo.Spec.Features = []spec.Feature{
		{ID: "auth", Title: "Auth", Requirements: []spec.Requirement{{ID: "login", Title: "Login"}}},
		{ID: "docs", Title: "Docs"},
	}
	// Titles another task has do not take the entry away from the spec.
	repo.Plan = &planning.Plan{ID: "p", Tasks: []planning.Task{{ID: "task-other", Title: "By hand"}}}

	doc := application.CaptureDoc{
		Features: []application.CaptureFeature{{ID: "ship", Title: str("Ship"),
			Requirements: []application.CaptureRequirement{{ID: "tag", Title: str("Tag"), DependsOn: &[]string{"login"}}}}},
		Tasks: []application.CaptureTask{
			{ID: "task-login", Title: str("By hand")},
			{ID: "task-docs", Title: str("Write them"), DependsOn: &[]string{"task-login"}},
		},
	}
	res := capture(t, repo, doc)
	if !res.Applied {
		t.Fatalf("%+v", res.Rejected)
	}
	login, docs := madeFrom(t, repo.Plan, "requirement:login"), madeFrom(t, repo.Plan, "feature:docs")
	if login.ID != res.IDs["task-login"] || docs.ID != res.IDs["task-docs"] || !anyID.MatchString(login.ID) || !anyID.MatchString(docs.ID) {
		t.Errorf("ids %v: %s %s", res.IDs, login.ID, docs.ID)
	}
	if login.FeatureID != "auth" || docs.FeatureID != "docs" {
		t.Errorf("features %q %q", login.FeatureID, docs.FeatureID)
	}
	for _, id := range []string{"requirement:tag"} {
		if got := madeFrom(t, repo.Plan, id).DependsOn; !slices.Equal(got, []string{login.ID}) {
			t.Errorf("%s waits for %v, want %s", id, got, login.ID)
		}
	}
	if !slices.Equal(docs.DependsOn, []string{login.ID}) {
		t.Errorf("docs waits for %v", docs.DependsOn)
	}
	if again := capture(t, repo, doc); again.Changed() {
		t.Errorf("sent again: %+v", again)
	}

	count := len(repo.Plan.Tasks)
	plan, err := application.NewPlanService(repo, application.NewAuditService(repo)).GeneratePlan(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Tasks) != count || madeFrom(t, plan, "requirement:login").ID != login.ID || madeFrom(t, plan, "feature:docs").ID != docs.ID {
		t.Errorf("generate: %d tasks, had %d: %+v", len(plan.Tasks), count, plan.Tasks)
	}
}
