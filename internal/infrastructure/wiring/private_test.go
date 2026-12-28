package wiring

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// Several agents add the same finding at the same moment, to a project that
// has no private tasks yet.
func TestOnePrivateTaskPerTitle(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("LOCALAPPDATA", data)
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil { // #nosec G204 -- the test's own folder
		t.Fatalf("%v %s", err, out)
	}
	if err := NewWorkspace(root).Repo.Initialize(); err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 6)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ws, err := NewWorkspace(root).CreatePrivate()
			if err != nil {
				t.Error(err)
				return
			}
			result, id, err := application.NewCaptureService(ws.Repo, ws.Audit).AddPrivate(application.AddTask{Title: "Same finding"}, application.CaptureOptions{Actor: "a"})
			if err != nil || len(result.Rejected) > 0 {
				t.Errorf("%+v %v", result, err)
			}
			ids[i] = id
		}()
	}
	wg.Wait()
	for _, id := range ids {
		if id != ids[0] || !planning.IsPrivateID(id) {
			t.Fatalf("ids %v", ids)
		}
	}
	ws, err := NewWorkspace(root).Private()
	if err != nil {
		t.Fatal(err)
	}
	refused, _, err := application.NewCaptureService(ws.Repo, ws.Audit).AddPrivate(application.AddTask{Title: "x", Labels: []string{"no-such-label"}}, application.CaptureOptions{Actor: "a"})
	if err == nil && (len(refused.Rejected) == 0 || refused.TaskID != "") {
		t.Errorf("a refused task has an id: %+v", refused)
	}
	if plan, err := ws.Repo.LoadPlan(); err != nil || len(plan.Tasks) != 1 {
		t.Errorf("%+v %v", plan, err)
	}

	// A plan that is gone is a loss when there was work, and otherwise a first
	// add that was cut off. Looking makes nothing in either case.
	dir := ws.Repo.ProjectBase()
	if err := os.Remove(filepath.Join(dir, "plan.json")); err != nil {
		t.Fatal(err)
	}
	if ws, err := NewWorkspace(root).Private(); err == nil || !strings.Contains(err.Error(), dir) {
		t.Errorf("a lost plan: %v %v", ws, err)
	}
	if _, err := NewWorkspace(root).CreatePrivate(); err == nil || !strings.Contains(err.Error(), dir) {
		t.Errorf("adding over a lost plan: %v", err)
	}
	for _, name := range []string{"events.jsonl", "tasks.json"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
		if name == "events.jsonl" { // the tasks' own file still tells
			_, looking := NewWorkspace(root).Private()
			_, adding := NewWorkspace(root).CreatePrivate()
			if looking == nil || adding == nil {
				t.Errorf("a lost plan and history: %v, %v", looking, adding)
			}
		}
	}
	if ws, err := NewWorkspace(root).Private(); ws != nil || err != nil {
		t.Errorf("a cut off add: %v %v", ws, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "plan.json")); !os.IsNotExist(err) {
		t.Errorf("made by looking: %v", err)
	}
}
