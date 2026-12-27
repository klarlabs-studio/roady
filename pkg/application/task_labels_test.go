package application_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/policy"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

func labelledRepo(t *testing.T) *MockRepo {
	t.Helper()
	repo := captureRepo()
	svc := application.NewCaptureService(repo, application.NewAuditService(repo))
	res, err := svc.Capture(application.CaptureDoc{Tasks: []application.CaptureTask{
		{ID: "task-a", Title: str("Do A"), FeatureID: str("base"), Labels: &[]string{"bug", "P1"}},
	}}, application.CaptureOptions{Actor: "agent", CreateLabels: true})
	if err != nil || len(res.Rejected) > 0 {
		t.Fatalf("capture: %+v (%v)", res, err)
	}
	repo.Plan.ApprovalStatus = planning.ApprovalApproved
	return repo
}

func planLabels(t *testing.T, repo *MockRepo, id string) []string {
	t.Helper()
	for _, task := range repo.Plan.Tasks {
		if task.ID == id {
			return task.Labels
		}
	}
	t.Fatalf("no task %s in the plan", id)
	return nil
}

func wantLabels(t *testing.T, repo *MockRepo, id string, want ...string) {
	t.Helper()
	if got := planLabels(t, repo, id); !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: labels %q, want %q", id, got, want)
	}
}

func TestCaptureLabels(t *testing.T) {
	repo := labelledRepo(t)
	wantLabels(t, repo, "task-a", "Bug", "P1")

	one := func(ct application.CaptureTask) *application.CaptureResult {
		ct.ID = "task-a"
		return capture(t, repo, application.CaptureDoc{Tasks: []application.CaptureTask{ct}})
	}
	if res := one(application.CaptureTask{Labels: &[]string{"p1", "BUG"}}); res.Changed() || res.Applied {
		t.Fatalf("the same labels in another case and order changed something: %+v", res)
	}
	one(application.CaptureTask{Priority: str("high")})
	wantLabels(t, repo, "task-a", "Bug", "P1")
	one(application.CaptureTask{AddLabels: &[]string{"security"}, DropLabels: &[]string{"p1"}})
	wantLabels(t, repo, "task-a", "Security")
	one(application.CaptureTask{Labels: &[]string{}})
	wantLabels(t, repo, "task-a")

	res := one(application.CaptureTask{AddLabels: &[]string{"securty"}})
	if len(res.Rejected) != 1 || !strings.Contains(res.Rejected[0].Reason, `"Security"`) {
		t.Fatalf("an unknown label was not refused with the nearest: %+v", res)
	}
}

func TestCreatedLabelsAreReported(t *testing.T) {
	repo := labelledRepo(t)
	repo.Plan.Tasks[0].Labels = []string{"left over"}
	repo.SpecLock = &spec.ProductSpec{ID: "s", Title: "What was agreed"}
	svc := application.NewCaptureService(repo, application.NewAuditService(repo))
	res, err := svc.Capture(application.CaptureDoc{Tasks: []application.CaptureTask{{ID: "task-a", AddLabels: &[]string{"left over"}}}},
		application.CaptureOptions{Actor: "me", CreateLabels: true})
	if err != nil || !res.Applied || len(res.Created) != 1 || res.Created[0] != "label:left over" {
		t.Fatalf("result %+v (%v)", res, err)
	}
	if res.PlanApproval != string(planning.ApprovalApproved) {
		t.Fatalf("defining a label reopened the approval: %+v", res)
	}
	if repo.SpecLock.Title != "What was agreed" {
		t.Fatal("a label capture replaced the spec lock")
	}
}

func TestLabelService(t *testing.T) {
	repo := labelledRepo(t)
	svc := application.NewLabelService(repo, application.NewAuditService(repo))
	must := func(changed bool, err error) {
		t.Helper()
		if err != nil || !changed {
			t.Fatalf("changed %v, err %v", changed, err)
		}
	}
	must(svc.AddGroup("me", planning.LabelGroup{Name: "Theme"}))
	must(svc.Add("me", planning.Label{Name: "Search", Group: "Theme"}))
	must(svc.Edit("me", "bug", planning.LabelEdit{Name: str("Defect")}))
	wantLabels(t, repo, "task-a", "Defect", "P1")
	must(svc.Remove("me", "Search"))
	if _, err := svc.Remove("me", "Defect"); err == nil {
		t.Fatal("a label in use was removed")
	}
	if repo.Plan.ApprovalStatus != planning.ApprovalApproved {
		t.Fatal("defining labels reopened the approval")
	}
}

func TestLabelsAreNoPartOfTheApproval(t *testing.T) {
	for _, mode := range []string{policy.PlanApprovalScope, policy.PlanApprovalEveryChange} {
		t.Run(mode, func(t *testing.T) {
			repo := labelledRepo(t)
			repo.Policy = &domain.PolicyConfig{PlanApproval: mode}
			res := capture(t, repo, application.CaptureDoc{Tasks: []application.CaptureTask{{ID: "task-a", AddLabels: &[]string{"feature"}}}})
			if !res.Applied || res.PlanApproval != string(planning.ApprovalApproved) {
				t.Fatalf("a label reopened the approval: %+v", res)
			}
		})
	}
	repo := labelledRepo(t)
	repo.Policy = &domain.PolicyConfig{PlanApproval: policy.PlanApprovalEveryChange}
	res := capture(t, repo, application.CaptureDoc{Tasks: []application.CaptureTask{
		{ID: "task-a", AddLabels: &[]string{"feature"}, Priority: str("high")},
	}})
	if res.PlanApproval != string(planning.ApprovalPending) {
		t.Fatalf("every_change let a priority change through beside a label: %+v", res)
	}
}

func TestSingleTaskEditsKeepLabels(t *testing.T) {
	repo := labelledRepo(t)
	apply := func(doc application.CaptureDoc, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if res := capture(t, repo, doc); len(res.Rejected) > 0 {
			t.Fatalf("rejected: %+v", res.Rejected)
		}
	}
	doc, id, err := application.AddTaskDoc(repo.Plan, application.AddTask{Title: "Fix B", Feature: "base", Labels: []string{"bug"}})
	apply(doc, err)
	wantLabels(t, repo, id, "Bug")

	doc, err = application.EditTaskDoc(repo.Plan, id, application.EditTask{AddLabels: []string{"p1"}, DropLabels: []string{"bug"}})
	apply(doc, err)
	wantLabels(t, repo, id, "P1")

	doc, err = application.EditTaskDoc(repo.Plan, id, application.EditTask{Labels: &[]string{}})
	apply(doc, err)
	wantLabels(t, repo, id)

	doc, parts, err := application.SplitTaskDoc(repo.Plan, "task-a", []string{"First", "Second"}, false)
	apply(doc, err)
	for _, p := range append(parts, "task-a") {
		wantLabels(t, repo, p, "Bug", "P1")
	}

	capture(t, repo, application.CaptureDoc{Features: []application.CaptureFeature{{ID: "other", Title: str("Other")}}})
	doc, err = application.MoveTaskDoc(repo.Plan, "task-a", "", "other")
	apply(doc, err)
	wantLabels(t, repo, "task-a", "Bug", "P1")
}

func TestSplitLeavesAnotherTaskWithThePartsIDAlone(t *testing.T) {
	repo := labelledRepo(t)
	capture(t, repo, application.CaptureDoc{Tasks: []application.CaptureTask{
		{ID: "task-a-first", Title: str("Something else"), FeatureID: str("base"), Labels: &[]string{"security"}},
	}})
	doc, parts, err := application.SplitTaskDoc(repo.Plan, "task-a", []string{"First", "Second"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if parts[0] == "task-a-first" {
		t.Fatalf("the part takes the id of another task: %v", parts)
	}
	capture(t, repo, doc)
	wantLabels(t, repo, "task-a-first", "Security")
	wantLabels(t, repo, parts[0], "Bug", "P1")

	// Splitting the same way again finds the parts and keeps their labels.
	capture(t, repo, application.CaptureDoc{Tasks: []application.CaptureTask{{ID: "task-a-second", Labels: &[]string{}}}})
	doc, _, err = application.SplitTaskDoc(repo.Plan, "task-a", []string{"First", "Second"}, false)
	if err != nil {
		t.Fatal(err)
	}
	capture(t, repo, doc)
	wantLabels(t, repo, "task-a-second")
}

func TestAPlanThatCannotBeReadIsNotAnEmptyBrief(t *testing.T) {
	root := t.TempDir()
	repo := storage.NewFilesystemRepository(root)
	if err := repo.Initialize(); err != nil {
		t.Fatal(err)
	}
	if err := repo.SavePlan(&planning.Plan{ID: "p", Tasks: []planning.Task{{ID: "a", Title: "A"}}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".roady", "tasks.json"), []byte("<<<<<<<"), 0o600); err != nil {
		t.Fatal(err)
	}
	audit := application.NewAuditService(repo)
	svc := application.NewTaskService(repo, audit, application.NewPolicyService(repo))
	if brief, err := svc.Brief(context.Background(), "me"); err == nil || !strings.Contains(err.Error(), "tasks.json") {
		t.Fatalf("brief %+v, err %v", brief, err)
	}
}

func TestLabelsDoNotMakeAPlanLookFresh(t *testing.T) {
	root := t.TempDir()
	repo := storage.NewFilesystemRepository(root)
	if err := repo.Initialize(); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveSpec(&spec.ProductSpec{ID: "s", Title: "S", Features: []spec.Feature{{ID: "base", Title: "Base"}}}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SavePlan(&planning.Plan{ID: "p", Tasks: []planning.Task{{ID: "a", Title: "A"}}}); err != nil {
		t.Fatal(err)
	}
	before, err := repo.LoadPlan()
	if err != nil {
		t.Fatal(err)
	}
	svc := application.NewLabelService(repo, application.NewAuditService(repo))
	if changed, err := svc.Add("me", planning.Label{Name: "Later"}); err != nil || !changed {
		t.Fatalf("changed %v, err %v", changed, err)
	}
	res, err := application.NewCaptureService(repo, application.NewAuditService(repo)).Capture(
		application.CaptureDoc{Tasks: []application.CaptureTask{{ID: "a", AddLabels: &[]string{"later"}}}}, application.CaptureOptions{Actor: "me"})
	if err != nil || !res.Applied {
		t.Fatalf("capture %+v, err %v", res, err)
	}
	after, err := repo.LoadPlan()
	if err != nil {
		t.Fatal(err)
	}
	if !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("updated_at moved from %s to %s", before.UpdatedAt, after.UpdatedAt)
	}
}
