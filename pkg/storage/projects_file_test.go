package storage_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

func TestProjectsFileRoundTrip(t *testing.T) {
	repo, dir := labelRepo(t)
	c := planning.NewProjectCatalog()
	c.Projects["project-abcdef02"] = planning.Project{Name: "Zulu", Status: "planned", Link: "https://example.test/plan"}
	c.Projects["project-abcdef01"] = planning.Project{Name: "Alpha", Status: "in_progress", Start: "2027-01-02"}
	c.Milestones["milestone-abcdef02"] = planning.Milestone{Project: "project-abcdef01", Name: "Zulu", Order: 2}
	c.Milestones["milestone-abcdef01"] = planning.Milestone{Project: "project-abcdef01", Name: "Alpha", Order: 1, Target: "2027-02-01"}
	c.Tasks["task-z"] = planning.Assignment{Project: "project-abcdef02"}
	c.Tasks["task-a"] = planning.Assignment{Project: "project-abcdef01", Milestone: "milestone-abcdef02"}
	if err := repo.SaveProjects(c); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, storage.ProjectsFile))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{`"project-abcdef01": {`, `"project-abcdef02": {`, `"milestone-abcdef01": {"project":"project-abcdef01"`, `"milestone-abcdef02": {"project":"project-abcdef01"`, `"task-a": {`, `"task-z": {`}
	for line := range strings.Lines(string(data)) {
		if len(want) > 0 && strings.HasPrefix(strings.TrimSpace(line), want[0]) {
			if !strings.HasSuffix(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line), ",")), "}") {
				t.Errorf("entry spans more than one line: %s", line)
			}
			want = want[1:]
		}
	}
	if len(want) > 0 {
		t.Errorf("missing or out of order: %v\n%s", want, data)
	}
	got, err := repo.LoadProjects()
	if err != nil || !reflect.DeepEqual(got, c) {
		t.Fatalf("round trip: %+v, %v", got, err)
	}
	// Writing a plan with none of the task ids keeps the project assignments.
	savedPlan(t, repo)
	if again, err := repo.LoadProjects(); err != nil || !reflect.DeepEqual(again, c) {
		t.Errorf("plan save changed the assignments: %+v, %v", again, err)
	}
}

func TestProjectsFileRejectsNewFormatAndFields(t *testing.T) {
	repo, dir := labelRepo(t)
	for _, tt := range []struct{ file, want string }{
		{`{"format":2}`, "format 2"},
		{`{"format":0}`, "format 0"},
		{`{"format":1,"extra":true}`, `unknown field "extra"`},
		{`{"format":1,"projects":{"a":{"name":"A","status":"planned","health":"on_track"}}}`, `unknown field "health"`},
		{`{"format":1,"tasks":{"task-a":{"project":"a","version":2}}}`, `unknown field "version"`},
	} {
		if err := os.WriteFile(filepath.Join(dir, storage.ProjectsFile), []byte(tt.file), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.LoadProjects(); err == nil || !strings.Contains(err.Error(), storage.ProjectsFile) || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: got %v, want %q", tt.file, err, tt.want)
		}
		if err := repo.SaveProjects(planning.NewProjectCatalog()); err == nil {
			t.Errorf("save accepted %s", tt.file)
		}
	}
}

func TestProjectsFileRefusesPrivateIDs(t *testing.T) {
	repo, dir := labelRepo(t)
	path := filepath.Join(dir, storage.ProjectsFile)
	c := planning.NewProjectCatalog()
	c.Projects["project-abcdef01"] = planning.Project{Name: "Summer", Status: "planned"}
	c.Tasks["private-87654321"] = planning.Assignment{Project: "project-abcdef01"}
	if err := repo.SaveProjects(c); err == nil || !strings.Contains(err.Error(), "private task") {
		t.Fatalf("want private task refusal, got %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("refusal created projects.json: %v", err)
	}
	raw := `{"format":1,"projects":{"project-abcdef01":{"name":"Summer","status":"planned"}},"tasks":{"private\u002d87654321":{"project":"project-abcdef01"}}}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.LoadProjects(); err == nil || !strings.Contains(err.Error(), "private task") {
		t.Fatalf("want private task refusal, got %v", err)
	}
}
