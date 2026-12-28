package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
)

// Each file is replaced by a link to a good copy of itself, so only the link
// can be what a call complains about.
func TestProjectFilesAreOrdinaryFiles(t *testing.T) {
	load := map[string][]func(*FilesystemRepository) error{
		SpecFile:     {func(r *FilesystemRepository) error { _, err := r.LoadSpec(); return err }},
		SpecLockFile: {func(r *FilesystemRepository) error { _, err := r.LoadSpecLock(); return err }},
		PolicyFile:   {func(r *FilesystemRepository) error { _, err := r.LoadPolicy(); return err }},
		PlanFile: {
			func(r *FilesystemRepository) error { _, err := r.LoadPlan(); return err },
			func(r *FilesystemRepository) error { return r.SavePlan(&planning.Plan{ID: "p", Version: 1}) },
		},
		TasksFile: {func(r *FilesystemRepository) error { _, err := r.LoadPlan(); return err }},
		StateFile: {
			func(r *FilesystemRepository) error { _, err := r.LoadState(); return err },
			func(r *FilesystemRepository) error { return r.SaveState(&planning.ExecutionState{Version: 1}) },
		},
		EventsFile: {
			func(r *FilesystemRepository) error { _, err := r.LoadEvents(); return err },
			func(r *FilesystemRepository) error {
				path, err := r.ResolvePath(EventsFile)
				if err != nil {
					return err
				}
				_, err = (&FileEventStore{path: path}).loadEvents()
				return err
			},
		},
	}
	for name, calls := range load {
		t.Run(name, func(t *testing.T) {
			r := NewFilesystemRepository(t.TempDir())
			if err := r.Initialize(); err != nil {
				t.Fatal(err)
			}
			for _, err := range []error{
				r.SaveSpec(&spec.ProductSpec{ID: "s", Title: "S"}), r.SaveSpecLock(&spec.ProductSpec{ID: "s", Title: "S"}),
				r.SavePolicy(&domain.PolicyConfig{MaxWIP: 1}),
				r.SavePlan(&planning.Plan{ID: "p", Tasks: []planning.Task{{ID: "a", Labels: []string{"bug"}}}}),
				r.SaveState(planning.NewExecutionState("p")), r.RecordEvent(domain.Event{ID: "e", Action: "test"}),
			} {
				if err != nil {
					t.Fatal(err)
				}
			}
			for i, call := range calls[:1] {
				if err := call(r); err != nil {
					t.Fatalf("call %d before: %v", i, err)
				}
			}
			path, err := r.ResolvePath(name)
			if err != nil {
				t.Fatal(err)
			}
			elsewhere := filepath.Join(t.TempDir(), "copy")
			if err := os.Rename(path, elsewhere); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(elsewhere, path); err != nil {
				t.Skipf("no links here: %v", err)
			}
			for i, call := range calls {
				if err := call(r); err == nil || !strings.Contains(err.Error(), "not an ordinary file") {
					t.Errorf("call %d: %v", i, err)
				}
			}
		})
	}
}

// A new file must not be opened past openOwn.
func TestNothingElseOpensProjectFiles(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") || name == "shared_state.go" { // that one reads git's own files
			continue
		}
		raw, err := os.ReadFile(name) // #nosec G304 -- the package's own source
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(raw), "\n") {
			opens := strings.Contains(line, "os.ReadFile(") || strings.Contains(line, "os.Open(") || strings.Contains(line, "os.OpenFile(")
			openOwn := name == "lockfile.go" && strings.Contains(line, "return os.OpenFile(path, flag")
			if opens && !openOwn {
				t.Errorf("%s:%d: use readOwn or openOwn: %s", name, i+1, strings.TrimSpace(line))
			}
		}
	}
}
