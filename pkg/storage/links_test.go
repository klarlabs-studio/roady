package storage_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/events"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// roady writes its own files, never what a link in their place leads to.
func TestNothingIsWrittenThroughALink(t *testing.T) {
	saveSpec := func(r *storage.FilesystemRepository) error { return r.SaveSpec(&spec.ProductSpec{ID: "p"}) }
	savePlan := func(r *storage.FilesystemRepository) error { return r.SavePlan(&planning.Plan{ID: "p"}) }
	saveState := func(r *storage.FilesystemRepository) error { return r.SaveState(planning.NewExecutionState("p")) }
	savePolicy := func(r *storage.FilesystemRepository) error { return r.SavePolicy(&domain.PolicyConfig{}) }
	appendEvent := func(r *storage.FilesystemRepository) error {
		store, err := storage.NewFileEventStore(r.ProjectBase())
		if err != nil {
			return err
		}
		return store.Append(&events.BaseEvent{Type: "x"})
	}
	for name, c := range map[string]struct {
		file    string
		write   func(*storage.FilesystemRepository) error
		refused bool // otherwise the link is replaced
	}{
		"spec lock file":  {"spec.yaml.lock", saveSpec, true},
		"plan lock file":  {"plan.json.lock", savePlan, true},
		"state lock file": {"state.json.lock", saveState, true},
		"event store":     {"events.jsonl", appendEvent, true},
		"recorded event":  {"events.jsonl", func(r *storage.FilesystemRepository) error { return r.RecordEvent(domain.Event{ID: "x"}) }, true},
		"spec":            {"spec.yaml", saveSpec, false},
		"plan":            {"plan.json", savePlan, false},
		"state":           {"state.json", saveState, false},
		"policy":          {"policy.yaml", savePolicy, false},
	} {
		for _, exists := range []bool{true, false} {
			repo := storage.NewFilesystemRepository(t.TempDir())
			if err := repo.Initialize(); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(t.TempDir(), "other")
			if exists {
				if err := os.WriteFile(target, []byte("{}"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(target, filepath.Join(repo.ProjectBase(), c.file)); err != nil {
				t.Skip("no links here:", err)
			}
			if err := c.write(repo); (err != nil) != c.refused {
				t.Errorf("%s (target exists: %v): %v", name, exists, err)
			}
			raw, err := os.ReadFile(target) // #nosec G304 -- the test's own file
			if exists && string(raw) != "{}" {
				t.Errorf("%s: written through the link: %q", name, raw)
			}
			if !exists && !os.IsNotExist(err) {
				t.Errorf("%s: made through the link", name)
			}
		}
	}
}
