package storage_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

func triageRepo(t *testing.T, files map[string]string) (*storage.FilesystemRepository, string) {
	t.Helper()
	root := t.TempDir()
	repo := storage.NewFilesystemRepository(root)
	if err := repo.Initialize(); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".roady")
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return repo, dir
}

// An older roady rewrites plan.json without the fields it does not know. The
// decision is in tasks.json, so it survives that.
func TestDecisionsAreStoredNextToThePlan(t *testing.T) {
	repo, dir := triageRepo(t, nil)
	at := time.Date(2026, 12, 27, 18, 0, 0, 0, time.UTC)
	want := map[string]*planning.Triage{
		"waiting":  {Status: planning.TriageWaiting, Since: at, Needs: []string{planning.NeedsPriority}, SnoozedUntil: "2027-01-15"},
		"accepted": {Status: planning.TriageAccepted, Since: at, AcceptedBy: "ana", AcceptedAt: &at},
		"backlog":  {Status: planning.TriageBacklog, Since: at, Planned: true},
		"canceled": {Status: planning.TriageCanceled, Since: at, CanceledBy: "ben", Reason: "Out of scope"},
		"old":      nil,
	}
	plan := &planning.Plan{ID: "p"}
	for id, tr := range want {
		plan.Tasks = append(plan.Tasks, planning.Task{ID: id, Title: id, Triage: tr})
	}
	if err := repo.SavePlan(plan); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "plan.json")) // #nosec G304 -- test directory
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "triage") {
		t.Errorf("the decision is in plan.json:\n%s", raw)
	}
	got, err := repo.LoadPlan()
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range got.Tasks {
		if !reflect.DeepEqual(task.Triage, want[task.ID]) {
			t.Errorf("%s: %+v, want %+v", task.ID, task.Triage, want[task.ID])
		}
	}
}

func TestReadingDecisions(t *testing.T) {
	const plan = `{"id":"p","tasks":[{"id":"a","title":"A"%s}]}`
	for name, tc := range map[string]struct {
		inPlan, tasks string
		want          planning.BoardStatus
		refused       string
	}{
		"a file with labels only":      {"", `{"format":1,"tasks":{"a":{"labels":["Bug"]}}}`, planning.BoardTodo, ""},
		"in triage":                    {"", `{"format":2,"tasks":{"a":{"triage":{"status":"triage","since":"2026-12-27T18:00:00Z"}}}}`, planning.BoardTriage, ""},
		"written into plan.json":       {`,"triage":{"status":"canceled","since":"2026-12-27T18:00:00Z"}`, `{"format":2,"tasks":{}}`, planning.BoardTodo, ""},
		"a status roady does not know": {"", `{"format":2,"tasks":{"a":{"triage":{"status":"later","since":"2026-12-27T18:00:00Z"}}}}`, "", "later"},
		"a field roady does not know":  {"", `{"format":2,"tasks":{"a":{"triage":{"status":"triage","since":"2026-12-27T18:00:00Z","votes":3}}}}`, "", "votes"},
		"control characters":           {"", `{"format":2,"tasks":{"a":{"triage":{"status":"accepted","since":"2026-12-27T18:00:00Z","accepted_by":"x\u001b[2J"}}}}`, "", "a"},
	} {
		repo, _ := triageRepo(t, map[string]string{"plan.json": strings.Replace(plan, "%s", tc.inPlan, 1), "tasks.json": tc.tasks})
		p, err := repo.LoadPlan()
		if tc.want == "" {
			if err == nil || !strings.Contains(err.Error(), tc.refused) {
				t.Errorf("%s: want a refusal naming %q, got %v", name, tc.refused, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := planning.NewBoard(p, nil).StatusOf("a"); got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}
