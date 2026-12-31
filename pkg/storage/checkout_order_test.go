package storage

import (
	"os"
	"path/filepath"
	"testing"
)

// Somebody adds a task while the checkout is being read. An update's window
// ends with the newest entry read, so the plan must have every task the log
// that was read speaks of, or the task is never reported.
func TestReadCheckoutHasEveryTaskItsLogNames(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, RoadyDir)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(PlanFile, `{"id":"p","tasks":[]}`)
	write(EventsFile, "")
	added := false
	c, err := readCheckout(root, func(string) {
		if added {
			return
		}
		added = true // as a writer does it: the plan first, then the log
		write(PlanFile, `{"id":"p","tasks":[{"id":"task-new"}]}`)
		write(EventsFile, `{"id":"e","action":"task.added","timestamp":"2026-12-31T10:00:00Z","metadata":{"task_id":"task-new"}}`+"\n")
	})
	if err != nil {
		t.Fatal(err)
	}
	planned := map[string]bool{}
	for _, task := range c.plan.Tasks {
		planned[task.ID] = true
	}
	for _, e := range c.events {
		if id, _ := e.Metadata["task_id"].(string); id != "" && !planned[id] {
			t.Errorf("the log names %s, which the plan read does not have", id)
		}
	}
}
