package application_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

func TestCaptureNamesHoldOnlyInsideTheCall(t *testing.T) {
	randomIDs(t)
	repo := captureRepo()
	repo.Plan = &planning.Plan{ID: "p", Tasks: []planning.Task{{ID: "task-old", Title: "Old"}}}
	doc := application.CaptureDoc{
		Features: []application.CaptureFeature{{ID: "f", Title: str("F"), Requirements: []application.CaptureRequirement{
			{ID: "r2", Title: str("Second"), DependsOn: &[]string{"r1"}},
			{ID: "r1", Title: str("First")},
		}}},
		Tasks: []application.CaptureTask{
			{ID: "a", Title: str("A"), DependsOn: &[]string{"b", "task-r1", "task-old"}},
			{ID: "b", Title: str("B")},
			{Title: str("Nobody waits for me")},
		},
	}
	res := capture(t, repo, doc)
	if !res.Applied {
		t.Fatalf("%+v", res)
	}
	a, b, first := res.IDs["a"], res.IDs["b"], res.IDs["task-r1"]
	for _, id := range []string{a, b, first} {
		if !generatedID.MatchString(id) {
			t.Fatalf("ids = %v", res.IDs)
		}
	}
	if got := taskIn(t, repo.Plan, a).DependsOn; !slices.Equal(got, []string{b, first, "task-old"}) {
		t.Errorf("a waits for %v", got)
	}
	if got := taskIn(t, repo.Plan, res.IDs["task-r2"]).DependsOn; !slices.Equal(got, []string{first}) {
		t.Errorf("r2 waits for %v", got)
	}
	if len(repo.Plan.Tasks) != 6 {
		t.Errorf("%+v", repo.Plan.Tasks)
	}
	if doc.Tasks[0].ID != "a" || (*doc.Tasks[0].DependsOn)[0] != "b" {
		t.Errorf("the caller's document changed: %+v", doc.Tasks[0])
	}

	// An id of the plan keeps meaning that task.
	res = capture(t, repo, application.CaptureDoc{Tasks: []application.CaptureTask{{ID: a, Title: str("A renamed")}, {ID: "task-old", Description: str("still it")}}})
	if !res.Applied || len(res.IDs) != 0 || len(repo.Plan.Tasks) != 6 || taskIn(t, repo.Plan, a).Title != "A renamed" {
		t.Errorf("%+v", res)
	}
}

func TestCaptureRefusesAnUnknownReference(t *testing.T) {
	repo := captureRepo()
	for name, tasks := range map[string][]application.CaptureTask{
		"dependency": {{ID: "a", Title: str("A"), DependsOn: &[]string{"nobody"}}},
		"task":       {{ID: "nobody", Priority: str("low")}},
	} {
		res := capture(t, repo, application.CaptureDoc{Tasks: tasks})
		if res.Applied || len(res.Rejected) == 0 || !strings.Contains(res.Rejected[0].Reason, `"nobody"`) || repo.Plan != nil && len(repo.Plan.Tasks) > 0 {
			t.Errorf("%s: %+v", name, res)
		}
	}
}

func TestImportingAPlanTwiceFindsItsTasks(t *testing.T) {
	randomIDs(t)
	repo := captureRepo()
	file := filepath.Join(t.TempDir(), "plan.md")
	imported := func(steps string) *application.CaptureResult {
		if err := os.WriteFile(file, []byte("# Release\n\n## Tasks\n\n"+steps), 0o600); err != nil {
			t.Fatal(err)
		}
		imp, err := application.ImportPlanFile(file, repo.Spec, application.PlanImportOptions{})
		if err != nil {
			t.Fatal(err)
		}
		res := capture(t, repo, imp.Doc)
		if len(res.Rejected) > 0 {
			t.Fatalf("%+v", res.Rejected)
		}
		return res
	}
	imported("- [ ] Write notes\n- [ ] Tag\n")
	first := slices.Clone(repo.Plan.Tasks)
	// Renamed in roady: the link still says which step it is.
	repo.Plan.Tasks[0].Title = "Write the notes"
	res := imported("- [ ] Write notes\n- [ ] Tag\n- [ ] Announce\n")
	if len(repo.Plan.Tasks) != 3 || repo.Plan.Tasks[0].ID != first[0].ID || repo.Plan.Tasks[1].ID != first[1].ID {
		t.Fatalf("%+v %+v", res, repo.Plan.Tasks)
	}
	if got := repo.Plan.Tasks[2].DependsOn; !slices.Equal(got, []string{first[1].ID}) {
		t.Errorf("the new step waits for %v", got)
	}
}

// A task imported by an earlier release is known by the id built then.
func TestImportKeepsTheTasksOfAnEarlierRelease(t *testing.T) {
	randomIDs(t)
	repo := captureRepo()
	repo.Plan = &planning.Plan{ID: "p", Tasks: []planning.Task{{ID: "task-release-tag", Title: "Tag", FeatureID: "base"}}}
	file := filepath.Join(t.TempDir(), "plan.md")
	if err := os.WriteFile(file, []byte("# Release\n\n## Tasks\n\n- [ ] Tag\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	imp, err := application.ImportPlanFile(file, repo.Spec, application.PlanImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res := capture(t, repo, imp.Doc); len(res.Rejected) > 0 {
		t.Fatalf("%+v", res.Rejected)
	}
	if len(repo.Plan.Tasks) != 1 || repo.Plan.Tasks[0].ID != "task-release-tag" || repo.Plan.Tasks[0].MadeFrom != "" {
		t.Fatalf("%+v", repo.Plan.Tasks)
	}
}

func TestAnIDThatIsTakenIsNotGivenAgain(t *testing.T) {
	ids := []string{"task-aaaaaaaa", "task-aaaaaaaa", "task-bbbbbbbb"}
	application.MakeTaskID = func(string) string { id := ids[0]; ids = ids[1:]; return id }
	t.Cleanup(func() { application.MakeTaskID = namedIDs })
	repo := captureRepo()
	res := capture(t, repo, application.CaptureDoc{Tasks: []application.CaptureTask{{ID: "a", Title: str("Same")}, {ID: "b", Title: str("Same")}}})
	if res.IDs["a"] != "task-aaaaaaaa" || res.IDs["b"] != "task-bbbbbbbb" {
		t.Fatalf("%+v", res)
	}
}

func TestSplitAndAddGiveRandomIDs(t *testing.T) {
	randomIDs(t)
	repo := captureRepo()
	doc, id, err := application.AddTaskDoc(repo.Plan, application.AddTask{Title: "Fix the login"})
	if err != nil || !generatedID.MatchString(id) {
		t.Fatalf("%q %v", id, err)
	}
	capture(t, repo, doc)
	split := func() ([]string, error) {
		_, parts, err := application.NewCaptureService(repo, application.NewAuditService(repo)).
			Split(id, []string{"One", "Two"}, true, application.CaptureOptions{Actor: "ana"})
		return parts, err
	}
	parts, err := split()
	if err != nil || len(parts) != 2 || !generatedID.MatchString(parts[0]) || !generatedID.MatchString(parts[1]) {
		t.Fatalf("%v %v", parts, err)
	}
	if _, err := split(); err == nil || !strings.Contains(err.Error(), parts[1]) {
		t.Fatalf("split twice: %v", err)
	}
}

// A refused capture wrote nothing, so it names new tasks as the caller did: an
// id made for one would not exist.
func TestARefusedCaptureNamesTasksAsTheCallerDid(t *testing.T) {
	randomIDs(t)
	res := capture(t, captureRepo(), application.CaptureDoc{Tasks: []application.CaptureTask{
		{ID: "x", Title: str("X"), DependsOn: &[]string{"y"}},
		{ID: "y", Title: str("Y"), DependsOn: &[]string{"x"}},
		{Title: str("No name"), DependsOn: &[]string{"nowhere"}},
	}})
	if res.Applied || len(res.Rejected) == 0 {
		t.Fatalf("%+v", res)
	}
	for _, r := range res.Rejected {
		if text := r.Item + " " + r.Reason; regexp.MustCompile(`task-[0-9a-f]{8}`).MatchString(text) {
			t.Errorf("names an id that was never written: %s", text)
		}
	}
}

func TestCreatedTasksKeepTheOrderTheyWereGivenIn(t *testing.T) {
	ids := []string{"task-cccccccc", "task-aaaaaaaa", "task-bbbbbbbb"}
	application.MakeTaskID = func(string) string { id := ids[0]; ids = ids[1:]; return id }
	t.Cleanup(func() { application.MakeTaskID = namedIDs })
	res := capture(t, captureRepo(), application.CaptureDoc{Tasks: []application.CaptureTask{{Title: str("1")}, {Title: str("2")}, {Title: str("3")}}})
	want := []string{"task:task-cccccccc", "task:task-aaaaaaaa", "task:task-bbbbbbbb"}
	if !slices.Equal(res.Created, want) {
		t.Errorf("created %v", res.Created)
	}
}
