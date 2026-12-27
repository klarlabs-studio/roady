package storage_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

func labelRepo(t *testing.T) (*storage.FilesystemRepository, string) {
	t.Helper()
	root := t.TempDir()
	repo := storage.NewFilesystemRepository(root)
	if err := repo.Initialize(); err != nil {
		t.Fatal(err)
	}
	return repo, filepath.Join(root, ".roady")
}

func savedPlan(t *testing.T, repo *storage.FilesystemRepository, labels ...string) {
	t.Helper()
	p := &planning.Plan{ID: "p", Tasks: []planning.Task{
		{ID: "a", Title: "A", Labels: labels}, {ID: "b", Title: "B"},
	}}
	if err := repo.SavePlan(p); err != nil {
		t.Fatal(err)
	}
	if len(labels) > 0 && len(p.Tasks[0].Labels) == 0 {
		t.Fatal("saving took the labels off the caller's plan")
	}
}

func labelsOf(t *testing.T, repo *storage.FilesystemRepository, id string) []string {
	t.Helper()
	p, err := repo.LoadPlan()
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range p.Tasks {
		if task.ID == id {
			return task.Labels
		}
	}
	t.Fatalf("no task %s", id)
	return nil
}

func TestLabelsRoundTrip(t *testing.T) {
	repo, _ := labelRepo(t)
	savedPlan(t, repo, "Bug", "P1")
	if got := labelsOf(t, repo, "a"); !reflect.DeepEqual(got, []string{"Bug", "P1"}) {
		t.Fatalf("labels %q", got)
	}
	if got := labelsOf(t, repo, "b"); got != nil {
		t.Fatalf("b got labels %q", got)
	}
}

// A roady that does not know labels decodes plan.json into its own struct and
// writes that back. Whatever it does not know is gone, so labels must not be
// only there.
func TestLabelsSurviveAnOlderRoadyRewritingThePlan(t *testing.T) {
	repo, dir := labelRepo(t)
	savedPlan(t, repo, "Bug")
	path := filepath.Join(dir, "plan.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var old struct {
		ID      string `json:"id"`
		SpecID  string `json:"spec_id"`
		Version int    `json:"version"`
		Tasks   []struct {
			ID       string `json:"id"`
			Title    string `json:"title"`
			Priority string `json:"priority"`
		} `json:"tasks"`
	}
	if err := json.Unmarshal(raw, &old); err != nil {
		t.Fatal(err)
	}
	old.Version++
	old.Tasks[0].Title = "Renamed by an older roady"
	out, _ := json.Marshal(old)
	if err := os.WriteFile(path, out, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := labelsOf(t, repo, "a"); !reflect.DeepEqual(got, []string{"Bug"}) {
		t.Fatalf("labels lost: %q", got)
	}
}

func TestPlanWithoutLabelsWritesNoTasksFile(t *testing.T) {
	repo, dir := labelRepo(t)
	savedPlan(t, repo)
	if _, err := os.Stat(filepath.Join(dir, "tasks.json")); !os.IsNotExist(err) {
		t.Fatalf("tasks.json exists: %v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "plan.json"))
	if strings.Contains(string(raw), "labels") {
		t.Fatalf("plan.json mentions labels: %s", raw)
	}
}

func TestLabelDefinitionsRoundTrip(t *testing.T) {
	repo, dir := labelRepo(t)
	savedPlan(t, repo)
	p, err := repo.LoadPlan()
	if err != nil {
		t.Fatal(err)
	}
	if err := p.DefineLabel(planning.Label{Name: "Flaky", Group: "Type", Description: "Fails now and then"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SavePlan(p); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "plan.json"))
	if strings.Contains(string(raw), "Flaky") {
		t.Fatalf("definitions are in plan.json: %s", raw)
	}
	again, err := repo.LoadPlan()
	if err != nil || !reflect.DeepEqual(again.LabelSet, p.LabelSet) {
		t.Fatalf("definitions %+v, want %+v (%v)", again.LabelSet, p.LabelSet, err)
	}
	// A caller that built its plan without definitions does not erase them.
	again.LabelSet = nil
	if err := repo.SavePlan(again); err != nil {
		t.Fatal(err)
	}
	if last, err := repo.LoadPlan(); err != nil || !reflect.DeepEqual(last.LabelSet, p.LabelSet) {
		t.Fatalf("definitions lost: %+v (%v)", last.LabelSet, err)
	}
}

// Git merges by line: one line per task, in id order, keeps apart branches
// that change tasks away from each other.
func TestTasksFileHasOneLinePerTaskInIDOrder(t *testing.T) {
	repo, dir := labelRepo(t)
	p := &planning.Plan{ID: "p", Tasks: []planning.Task{
		{ID: "task-b", Title: "B", Labels: []string{"Bug", "a & b"}},
		{ID: "task-c", Title: "C"},
		{ID: "task-a", Title: "A", Labels: []string{"Feature"}},
	}}
	if err := repo.SavePlan(p); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "tasks.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := `  "tasks": {
    "task-a": {"labels":["Feature"]},
    "task-b": {"labels":["Bug","a & b"]}
  }
}
`
	if !strings.HasSuffix(string(raw), want) {
		t.Fatalf("got:\n%s\nwant it to end with:\n%s", raw, want)
	}
	if !json.Valid(raw) {
		t.Fatalf("not valid JSON: %s", raw)
	}
	if got := labelsOf(t, repo, "task-b"); !reflect.DeepEqual(got, []string{"Bug", "a & b"}) {
		t.Fatalf("labels %q", got)
	}
}

// An older roady removes tasks from plan.json only. What tasks.json still
// says about them is ignored, and the next save drops it.
func TestLabelsOfATaskAnOlderRoadyRemovedAreDropped(t *testing.T) {
	repo, dir := labelRepo(t)
	savedPlan(t, repo, "Bug")
	raw := `{"id":"p","version":2,"tasks":[{"id":"b","title":"B"}]}`
	if err := os.WriteFile(filepath.Join(dir, "plan.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := repo.LoadPlan()
	if err != nil || len(p.Tasks) != 1 || p.Tasks[0].Labels != nil {
		t.Fatalf("plan %+v (%v)", p, err)
	}
	if err := repo.SavePlan(p); err != nil {
		t.Fatal(err)
	}
	left, err := os.ReadFile(filepath.Join(dir, "tasks.json"))
	if err != nil || strings.Contains(string(left), `"a"`) {
		t.Fatalf("the removed task is still there (%v): %s", err, left)
	}
}

func TestLabelDefinitionsInThePlanFileAreIgnored(t *testing.T) {
	repo, dir := labelRepo(t)
	raw := `{"id":"p","label_set":{"labels":[{"name":"x","description":"\u001b[2J"}]},"tasks":[{"id":"a","title":"A"}]}`
	if err := os.WriteFile(filepath.Join(dir, "plan.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if p, err := repo.LoadPlan(); err != nil || p.LabelSet != nil {
		t.Fatalf("label set %+v (%v)", p.LabelSet, err)
	}
}

func TestAMissingPlanDoesNotReplaceTheTasksFile(t *testing.T) {
	repo, dir := labelRepo(t)
	savedPlan(t, repo, "Bug")
	before, _ := os.ReadFile(filepath.Join(dir, "tasks.json"))
	if err := os.Remove(filepath.Join(dir, "plan.json")); err != nil {
		t.Fatal(err)
	}
	if err := repo.SavePlan(&planning.Plan{ID: "q"}); err == nil || !strings.Contains(err.Error(), "plan.json is missing") {
		t.Fatalf("err = %v", err)
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "tasks.json")); string(after) != string(before) {
		t.Fatalf("tasks.json changed:\n%s", after)
	}
}

func TestAnUnknownFieldIsRefusedAndNotDropped(t *testing.T) {
	repo, dir := labelRepo(t)
	savedPlan(t, repo)
	if err := os.WriteFile(filepath.Join(dir, "tasks.json"), []byte(`{"format":1,"tasks":{"a":{"related":["b"]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.LoadPlan(); err == nil || !strings.Contains(err.Error(), "related") {
		t.Fatalf("err = %v", err)
	}
}

func TestRepeatedStoredLabelsCountOnce(t *testing.T) {
	repo, dir := labelRepo(t)
	savedPlan(t, repo)
	if err := os.WriteFile(filepath.Join(dir, "tasks.json"), []byte(`{"format":1,"tasks":{"a":{"labels":["Bug","bug"]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := labelsOf(t, repo, "a"); !reflect.DeepEqual(got, []string{"Bug"}) {
		t.Fatalf("labels %q", got)
	}
}

func TestLabelsStayWhenThePlanCannotBeWritten(t *testing.T) {
	repo, dir := labelRepo(t)
	savedPlan(t, repo, "Bug")
	before, _ := os.ReadFile(filepath.Join(dir, "tasks.json"))
	p, err := repo.LoadPlan()
	if err != nil {
		t.Fatal(err)
	}
	p.Tasks[0].Labels = nil
	// A directory cannot be replaced by a file, so the plan's write fails.
	plan := filepath.Join(dir, "plan.json")
	if err := os.Remove(plan); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(plan, "in the way"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := repo.SavePlan(p); err == nil {
		t.Fatal("the save succeeded")
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "tasks.json")); string(after) != string(before) {
		t.Fatalf("labels changed without the plan:\n%s", after)
	}
}

func TestControlCharactersInStoredLabelsAreRefused(t *testing.T) {
	for name, content := range map[string]string{
		"task":        `{"format":1,"tasks":{"a":{"labels":["x\u001b[2J"]}}}`,
		"definition":  `{"format":1,"labels":[{"name":"x\ny"}]}`,
		"description": `{"format":1,"groups":[{"name":"x","description":"\u0007"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			repo, dir := labelRepo(t)
			savedPlan(t, repo)
			if err := os.WriteFile(filepath.Join(dir, "tasks.json"), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := repo.LoadPlan(); err == nil || !strings.Contains(err.Error(), "control character") {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestALaterFormatIsRefused(t *testing.T) {
	repo, dir := labelRepo(t)
	savedPlan(t, repo, "Bug")
	if err := os.WriteFile(filepath.Join(dir, "tasks.json"), []byte(`{"format": 99}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.LoadPlan(); err == nil || !strings.Contains(err.Error(), "newer roady") {
		t.Fatalf("want a refusal asking for a newer roady, got %v", err)
	}
}

func TestLabelsWrittenByHandIntoThePlanAreRead(t *testing.T) {
	repo, dir := labelRepo(t)
	raw := `{"id":"p","tasks":[{"id":"a","title":"A","labels":["bug"]}]}`
	if err := os.WriteFile(filepath.Join(dir, "plan.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := labelsOf(t, repo, "a"); !reflect.DeepEqual(got, []string{"bug"}) {
		t.Fatalf("labels %q", got)
	}
}

func TestAnUnreadableLabelFileIsReported(t *testing.T) {
	repo, dir := labelRepo(t)
	savedPlan(t, repo, "Bug")
	if err := os.WriteFile(filepath.Join(dir, "tasks.json"), []byte("<<<<<<< HEAD\n{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.LoadPlan(); err == nil || !strings.Contains(err.Error(), "tasks.json") {
		t.Fatalf("want an error naming tasks.json, got %v", err)
	}
}

func TestAStalePlanSaveLeavesLabelsAlone(t *testing.T) {
	repo, _ := labelRepo(t)
	savedPlan(t, repo, "Bug")
	stale := &planning.Plan{ID: "p", Tasks: []planning.Task{{ID: "a", Title: "A", Labels: []string{"wrong"}}}}
	if err := repo.SavePlan(stale); err == nil {
		t.Fatal("a stale save succeeded")
	}
	if got := labelsOf(t, repo, "a"); !reflect.DeepEqual(got, []string{"Bug"}) {
		t.Fatalf("labels %q", got)
	}
}
