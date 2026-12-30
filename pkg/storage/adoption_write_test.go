package storage

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

func TestAdoptRefusesAnExistingPrivateStore(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	repo := NewFilesystemRepository(t.TempDir())
	git := exec.CommandContext(t.Context(), "git", "init", "-q")
	git.Dir = repo.Root()
	if out, err := git.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	source := adoptionSource(repo, "orchard")
	if err := source.Initialize(); err != nil {
		t.Fatal(err)
	}
	private, err := CreatePrivate(source)
	if err != nil {
		t.Fatal(err)
	}
	plan := &planning.Plan{Tasks: []planning.Task{{ID: "private-00000001", Title: "Check gate"}}}
	if err := private.SavePlan(plan); err != nil {
		t.Fatal(err)
	}
	a := &Adoption{repo: repo}
	if err := a.readSource(t.Context(), "orchard"); err == nil || !strings.Contains(err.Error(), "private task store") {
		t.Fatalf("expected refusal for private tasks: %v", err)
	}
	after, err := private.LoadPlan()
	if err != nil || len(after.Tasks) != 1 || after.Tasks[0].ID != plan.Tasks[0].ID {
		t.Fatalf("private plan changed: %+v, %v", after, err)
	}
	if _, err := os.Stat(filepath.Join(repo.ProjectBase(), PlanFile)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expected no public plan: %v", err)
	}
}

func TestAdoptionRestoresWritesAndRetiredSourcesOnFailure(t *testing.T) {
	repo := NewFilesystemRepository(t.TempDir())
	first := filepath.Join(repo.ProjectBase(), ProjectsDir, "orchard")
	if err := os.MkdirAll(first, 0o700); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(repo.ProjectBase(), StateFile)
	plan := filepath.Join(repo.ProjectBase(), PlanFile)
	before := []byte("prior state")
	if err := os.WriteFile(state, before, 0o640); err != nil {
		t.Fatal(err)
	}
	a := &Adoption{
		repo: repo, names: []string{"orchard", "missing"},
		snapshot: map[string]adoptionFile{state: {data: before, mode: 0o640, exists: true}},
	}
	if err := a.publish(map[string][]byte{state: []byte("next state"), plan: []byte("new plan")}); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("want failure retiring missing source after earlier writes, got %v", err)
	}
	got, err := readAdoptionFile(state)
	if err != nil || !bytes.Equal(got.data, before) || got.mode != 0o640 {
		t.Fatalf("state was not restored: %+v, %v", got, err)
	}
	if _, err := os.Stat(plan); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("new plan was not removed: %v", err)
	}
	if _, err := os.Stat(first); err != nil {
		t.Errorf("first source was not restored: %v", err)
	}
	if backups, err := filepath.Glob(filepath.Join(repo.ProjectBase(), ProjectsDir, ".roady-adopt-*")); err != nil || len(backups) != 0 {
		t.Errorf("backups after rollback: %v, %v", backups, err)
	}
}

func TestAdoptionKeepsConcurrentWrites(t *testing.T) {
	for _, where := range []string{"original log", "replacement", "published log", "retired file", "shared state"} {
		t.Run(where, func(t *testing.T) {
			repo := NewFilesystemRepository(t.TempDir())
			dir := filepath.Join(repo.ProjectBase(), ProjectsDir, "orchard")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			log := filepath.Join(repo.ProjectBase(), EventsFile)
			path := log
			switch where {
			case "retired file":
				path = filepath.Join(dir, "usage.json")
			case "shared state":
				path = filepath.Join(repo.Root(), StateFile)
			}
			before := []byte("before\n")
			late := []byte("late\n")
			published := []byte("published\n")
			if err := os.WriteFile(path, before, 0o600); err != nil {
				t.Fatal(err)
			}
			snapshot, err := readAdoptionFile(path)
			if err != nil {
				t.Fatal(err)
			}
			replace := where == "replacement" || path != log
			if replace {
				if err := replaceFile(path, late, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if path != log {
				a := &Adoption{repo: repo, names: []string{"orchard"}, snapshot: map[string]adoptionFile{path: snapshot}}
				if where == "shared state" {
					a.sourceState = map[string]string{"orchard": path}
				}
				err = a.publish(map[string][]byte{log: published})
				if _, statErr := os.Stat(log); !errors.Is(statErr, fs.ErrNotExist) {
					t.Errorf("published log remained after rollback: %v", statErr)
				}
			} else {
				tx := &adoptionTransaction{}
				writer, openErr := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
				if openErr != nil {
					t.Fatal(openErr)
				}
				if err := tx.replace(path, published, snapshot); err != nil {
					t.Fatal(err)
				}
				switch where {
				case "original log":
					_, err = writer.Write(late)
				case "published log":
					err = os.WriteFile(path, append(bytes.Clone(published), late...), 0o600)
				}
				if err := errors.Join(err, writer.Close()); err != nil {
					t.Fatal(err)
				}
				err = tx.close(nil)
			}
			if err == nil || !strings.Contains(err.Error(), "during adoption") || !strings.Contains(err.Error(), "try again") {
				t.Errorf("wanted a retry after a concurrent write: %v", err)
			}
			want := late
			switch where {
			case "original log":
				want = append(bytes.Clone(before), late...)
			case "published log":
				want = before
				files, globErr := filepath.Glob(filepath.Join(repo.ProjectBase(), ".roady-adopt-*", "late"))
				if globErr != nil || len(files) != 1 {
					t.Errorf("expected one saved log: %v, %v", files, globErr)
				} else {
					saved, readErr := os.ReadFile(files[0])
					if readErr != nil || !bytes.Equal(saved, append(bytes.Clone(published), late...)) {
						t.Errorf("saved log changed: %q, %v", saved, readErr)
					}
					if err == nil || !strings.Contains(err.Error(), files[0]) {
						t.Errorf("error does not name saved log %s: %v", files[0], err)
					}
				}
			}
			got, readErr := os.ReadFile(path)
			if readErr != nil || !bytes.Equal(got, want) {
				t.Errorf("write was lost at %s: got %q, want %q (%v)", path, got, want, readErr)
			}
		})
	}
}
