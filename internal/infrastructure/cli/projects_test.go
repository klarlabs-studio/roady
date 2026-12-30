package cli

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

func TestProjectIDCommands(t *testing.T) {
	_, cleanup := withPlainTempDir(t)
	t.Cleanup(cleanup)
	t.Setenv("ROADY_WORKSPACE", "")
	run := func(t *testing.T, args ...string) string {
		t.Helper()
		out, err := roady(t, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	run(t, "init", "Sample")
	t.Run("names are not lookup keys", func(t *testing.T) {
		first := projectIDFromText(t, run(t, "project", "add", "Release 1", "--status", "planned"), "project")
		second := projectIDFromText(t, run(t, "project", "add", "Release 1", "--status", "planned"), "project")
		if first == second {
			t.Fatalf("duplicate id %q", first)
		}
		if list := run(t, "project", "list"); strings.Count(list, "Release 1") != 2 || !strings.Contains(list, first) || !strings.Contains(list, second) {
			t.Fatalf("list = %s", list)
		}
		run(t, "project", "edit", first, "--name", "Renamed")
		if show := run(t, "project", "show", first); !strings.Contains(show, "Renamed ("+first+")") {
			t.Fatalf("show = %s", show)
		}
	})
	t.Run("json and milestone assignment", func(t *testing.T) {
		type created struct {
			ID string `json:"id"`
		}
		var project, milestone created
		out := run(t, "project", "add", "Schedule", "--status", "planned", "--json")
		if err := json.Unmarshal([]byte(out), &project); err != nil {
			t.Fatalf("project add JSON = %s: %v", out, err)
		}
		projectIDFromText(t, project.ID, "project")
		out = run(t, "project", "milestone", "add", project.ID, "Review", "--json")
		if err := json.Unmarshal([]byte(out), &milestone); err != nil {
			t.Fatalf("milestone add JSON = %s: %v", out, err)
		}
		projectIDFromText(t, milestone.ID, "milestone")
		run(t, "add", "Write notes", "--milestone", milestone.ID)
		run(t, "project", "milestone", "edit", milestone.ID, "--name", "Final review")
		if show := run(t, "project", "show", project.ID); !strings.Contains(show, "Final review ("+milestone.ID+")") || !strings.Contains(show, "task-write-notes") {
			t.Fatalf("show = %s", show)
		}
		run(t, "project", "milestone", "remove", milestone.ID)
		if tasks := run(t, "task", "list", "--project", project.ID, "--milestone="); !strings.Contains(tasks, "task-write-notes") {
			t.Fatalf("list after removal = %s", tasks)
		}
	})
	t.Run("invalid ids give guidance", func(t *testing.T) {
		for _, args := range [][]string{{"project", "show", "Release 1"}, {"add", "Notes", "--project", "Release 1"}, {"task", "list", "--milestone", "Review"}} {
			_, err := roady(t, args...)
			if err == nil || !strings.Contains(err.Error(), "id") || !strings.Contains(err.Error(), "roady project list") {
				t.Errorf("%v: want an id error with list guidance, got %v", args, err)
			}
		}
	})
}

func projectIDFromText(t *testing.T, out, kind string) string {
	t.Helper()
	id := strings.TrimSpace(out)
	if !regexp.MustCompile(`^` + kind + `-[0-9a-f]{8}$`).MatchString(id) {
		t.Fatalf("expected a %s id, got %q", kind, out)
	}
	return id
}

func TestProjectSummaryRoundsProgressDown(t *testing.T) {
	for _, tt := range []struct {
		done int
		want string
	}{
		{199, "199/200 done (99%)"},
		{200, "200/200 done (100%)"},
	} {
		var out strings.Builder
		printProjectSummary(&out, application.ProjectSummary{
			ID:       "summer",
			Project:  planning.Project{Name: "Summer", Status: "in_progress"},
			Progress: application.ProjectProgress{Done: tt.done, Total: 200},
		})
		if !strings.Contains(out.String(), tt.want) {
			t.Errorf("want %q, got %q", tt.want, out.String())
		}
	}
}

func TestProjectShowNamesTheMilestoneOfATask(t *testing.T) {
	var out strings.Builder
	printProject(&out, application.ProjectView{
		ProjectSummary: application.ProjectSummary{ID: "project-0000000a", Project: planning.Project{Name: "Summer", Status: "planned"}},
		Milestones:     []application.MilestoneView{{ID: "milestone-0000000b", Milestone: planning.Milestone{Name: "Beta"}}},
		Tasks:          []application.ProjectTask{{ID: "task-gate", Title: "Check the gate", Status: planning.BoardDone, Milestone: "milestone-0000000b"}},
	})
	if !strings.Contains(out.String(), "Check the gate (Beta)") {
		t.Errorf("want the milestone's name beside the task:\n%s", out.String())
	}
}
