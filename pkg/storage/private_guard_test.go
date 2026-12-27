package storage_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/events"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

const privateID = "private-4f9a1c2e"

// Whatever writes into .roady, a private task does not get there: git would
// publish it.
func TestNothingWritesAPrivateTaskIntoTheRepository(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	repo := storage.NewFilesystemRepository(root)
	if err := repo.Initialize(); err != nil {
		t.Fatal(err)
	}
	public := planning.Task{ID: "public", Title: "Public"}
	if err := repo.SavePlan(&planning.Plan{ID: "p", Tasks: []planning.Task{public}}); err != nil {
		t.Fatal(err)
	}
	plan := func(change func(*planning.Plan)) func() error {
		return func() error {
			p, err := repo.LoadPlan()
			if err != nil {
				t.Fatal(err)
			}
			change(p)
			return repo.SavePlan(p)
		}
	}
	store, err := storage.NewFileEventStore(filepath.Join(root, ".roady"))
	if err != nil {
		t.Fatal(err)
	}
	for name, write := range map[string]func() error{
		"plan.json: a task":            plan(func(p *planning.Plan) { p.Tasks = append(p.Tasks, planning.Task{ID: privateID}) }),
		"plan.json: a dependency":      plan(func(p *planning.Plan) { p.Tasks[0].DependsOn = []string{privateID} }),
		"plan.json: a text":            plan(func(p *planning.Plan) { p.Tasks[0].Description = "see " + strings.ToUpper(privateID) + "." }),
		"plan.json: a line of its own": plan(func(p *planning.Plan) { p.Tasks[0].Description = "see\n" + privateID + "\tand\t" }),
		"plan.json: part of a word":    plan(func(p *planning.Plan) { p.Tasks[0].Description = "fix_" + privateID + "_now" }),
		"tasks.json": plan(func(p *planning.Plan) {
			p.Tasks[0].Triage = &planning.Triage{Status: planning.TriageCanceled, Reason: "Same as " + privateID}
		}),
		"state.json": func() error {
			s := planning.NewExecutionState("p")
			s.SetTaskStatus(privateID, planning.StatusDone)
			return repo.SaveState(s)
		},
		"events.jsonl": func() error {
			return repo.RecordEvent(domain.Event{ID: "1", Action: "task.started", Metadata: map[string]any{"task_id": privateID}})
		},
		"events.jsonl, projections": func() error {
			return store.Append(&events.BaseEvent{ID: "2", Type: "task.started", AggregateID_: privateID})
		},
		"spec.yaml":      func() error { return repo.SaveSpec(&spec.ProductSpec{ID: "s", Title: privateID}) },
		"spec.lock.json": func() error { return repo.SaveSpecLock(&spec.ProductSpec{ID: "s", Title: privateID}) },
	} {
		if err := write(); err == nil || !strings.Contains(err.Error(), "private") {
			t.Errorf("%s: written: %v", name, err)
		}
	}
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path) // #nosec G304 -- test directory
		if strings.Contains(strings.ToLower(string(data)), privateID) {
			t.Errorf("%s names the private task", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	// The words alone are fine.
	if err := plan(func(p *planning.Plan) {
		p.Tasks[0].Title = "Rotate the private-key, private-abc and private-4f9a1c2e77"
	})(); err != nil {
		t.Errorf("refused an ordinary text: %v", err)
	}
}

// A new sub-project must not carry a private id in its directory's name. One
// that has such a name already can still be opened.
func TestASubProjectNamedLikeAPrivateTask(t *testing.T) {
	root := t.TempDir()
	repo, err := storage.NewFilesystemRepositoryForProject(root, privateID)
	if err != nil {
		t.Fatalf("cannot be opened: %v", err)
	}
	if err := repo.Initialize(); err == nil {
		t.Error("created")
	}
	dir := filepath.Join(root, ".roady", "projects", privateID)
	if _, err := os.Stat(dir); err == nil {
		t.Error("the directory is there")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := repo.Initialize(); err != nil {
		t.Errorf("one that exists: %v", err)
	}
}
