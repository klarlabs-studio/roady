package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

type assignFixture struct {
	t                      *testing.T
	server                 *Server
	repo                   *storage.FilesystemRepository
	one, two, inOne, inTwo string
}

func newAssignFixture(t *testing.T) assignFixture {
	t.Helper()
	root := setupCoordinatorTestServer(t).root
	server, err := NewServer(root)
	if err != nil {
		t.Fatal(err)
	}
	f := assignFixture{t: t, server: server, repo: storage.NewFilesystemRepository(root)}
	svc := application.NewProjectService(f.repo, application.NewAuditService(f.repo), "ana")
	add := func(name string) (string, string) {
		status := "planned"
		project, err := svc.ChangeProject("", true, application.ProjectEdit{Name: &name, Status: &status})
		if err != nil {
			t.Fatal(err)
		}
		milestone, err := svc.ChangeMilestone(project, "", true, application.MilestoneEdit{Name: &name})
		if err != nil {
			t.Fatal(err)
		}
		return project, milestone
	}
	f.one, f.inOne = add("One")
	f.two, f.inTwo = add("Two")
	return f
}

func (f assignFixture) capture(dry bool, tasks ...application.CaptureTask) (string, *application.CaptureResult) {
	f.t.Helper()
	res, err := f.server.handleCapture(context.Background(), CaptureArgs{Tasks: tasks, DryRun: dry})
	if err != nil {
		f.t.Fatal(err)
	}
	result, _ := res.(*application.CaptureResult)
	data, err := json.Marshal(res)
	if err != nil {
		f.t.Fatal(err)
	}
	return string(data), result
}

func (f assignFixture) assignment(task string) planning.Assignment {
	f.t.Helper()
	c, err := f.repo.LoadProjects()
	if err != nil {
		f.t.Fatal(err)
	}
	return c.Tasks[task]
}

func (f assignFixture) files() string {
	f.t.Helper()
	var all strings.Builder
	for _, name := range []string{"plan.json", "tasks.json", "projects.json", "events.jsonl"} {
		data, err := os.ReadFile(filepath.Join(f.repo.ProjectBase(), name))
		if err != nil && !os.IsNotExist(err) {
			f.t.Fatal(err)
		}
		all.Write(data)
	}
	return all.String()
}

func ref(v string) *string { return &v }

func TestCapturePutsTasksIntoProjects(t *testing.T) {
	f := newAssignFixture(t)
	out, result := f.capture(false,
		application.CaptureTask{ID: "a", Title: ref("In a project"), ProjectID: ref(f.one)},
		application.CaptureTask{ID: "b", Title: ref("In a milestone"), MilestoneID: ref(f.inTwo)},
		application.CaptureTask{ID: "t1", ProjectID: ref(f.one), MilestoneID: ref(f.inOne)},
	)
	if result == nil || !result.Applied {
		t.Fatalf("capture = %s", out)
	}
	for task, want := range map[string]planning.Assignment{
		result.IDs["a"]: {Project: f.one},
		result.IDs["b"]: {Project: f.two, Milestone: f.inTwo},
		"t1":            {Project: f.one, Milestone: f.inOne},
	} {
		if got := f.assignment(task); got != want {
			t.Errorf("%s = %+v, want %+v", task, got, want)
		}
	}
	// An edit that names neither leaves them; an empty one clears.
	f.capture(false, application.CaptureTask{ID: "t1", Title: ref("Renamed")})
	if got := f.assignment("t1"); got.Milestone != f.inOne {
		t.Errorf("after an edit: %+v", got)
	}
	f.capture(false, application.CaptureTask{ID: "t1", MilestoneID: ref("")})
	if got := f.assignment("t1"); got != (planning.Assignment{Project: f.one}) {
		t.Errorf("milestone cleared: %+v", got)
	}
	f.capture(false, application.CaptureTask{ID: "t1", ProjectID: ref("")})
	if got := f.assignment("t1"); got != (planning.Assignment{}) {
		t.Errorf("project cleared: %+v", got)
	}
}

func TestCaptureRefusesAWrongAssignmentAndWritesNothing(t *testing.T) {
	f := newAssignFixture(t)
	before := f.files()
	for name, task := range map[string]application.CaptureTask{
		"unknown project": {ID: "n", Title: ref("New"), ProjectID: ref("project-00000000")},
		"unknown mile":    {ID: "n", Title: ref("New"), MilestoneID: ref("milestone-00000000")},
		"they differ":     {ID: "n", Title: ref("New"), ProjectID: ref(f.one), MilestoneID: ref(f.inTwo)},
		"existing":        {ID: "t1", Title: ref("Renamed"), ProjectID: ref("project-00000000")},
		"private":         {ID: "private-1a2b3c4d", ProjectID: ref(f.one)},
	} {
		out, result := f.capture(false, task)
		if result != nil && (result.Applied || len(result.Rejected) == 0 || len(result.IDs) != 0) {
			t.Errorf("%s: %s", name, out)
		}
		if f.files() != before {
			t.Fatalf("%s wrote something: %s", name, out)
		}
	}
}

func TestADryRunAssignsNothingAndNamesNoNewID(t *testing.T) {
	f := newAssignFixture(t)
	before := f.files()
	out, result := f.capture(true, application.CaptureTask{ID: "n", Title: ref("New"), ProjectID: ref(f.one)})
	if result == nil || len(result.Rejected) != 0 || strings.Contains(out, "task-") {
		t.Errorf("dry run = %s", out)
	}
	if f.files() != before {
		t.Error("a dry run wrote")
	}
}

// Agent, session and actor go into the log that is committed.
func TestWritingToolsRefuseABadIdentity(t *testing.T) {
	f := newAssignFixture(t)
	s, ctx := f.server, context.Background()
	for _, bad := range []string{"private-1a2b3c4d", "red \x1b[31m", "two\nlines", "a\u202eb"} {
		before := f.files()
		for name, call := range map[string]func() (any, error){
			"task start agent":   func() (any, error) { return s.handleTask(ctx, TaskArgs{Action: "start", TaskID: "t1", Agent: bad}) },
			"task start session": func() (any, error) { return s.handleTask(ctx, TaskArgs{Action: "start", TaskID: "t1", SessionID: bad}) },
			"task dispatch": func() (any, error) {
				return s.handleTask(ctx, TaskArgs{Action: "dispatch", TaskID: "t1", Agent: "sub", SessionID: bad})
			},
			"task submit": func() (any, error) {
				return s.handleTask(ctx, TaskArgs{Action: "submit", TaskID: "t3", Ref: "abc", Agent: bad})
			},
			"capture actor": func() (any, error) {
				return s.handleCapture(ctx, CaptureArgs{Actor: bad, Tasks: []application.CaptureTask{{ID: "n", Title: ref("New")}}})
			},
			"label": func() (any, error) { return s.handleLabel(ctx, LabelArgs{Action: "add", Name: "x", Agent: bad}) },
			"triage": func() (any, error) {
				return s.handleTriage(ctx, TriageArgs{Action: "decline", TaskID: "t1", Reason: "no", Agent: bad})
			},
			"git link": func() (any, error) {
				return s.handleGit(ctx, GitArgs{Action: "link", Commit: "HEAD", TaskID: "t1", Agent: bad})
			},
			"project add": func() (any, error) {
				return s.handleProject(ctx, ProjectArgs{Action: "add", Name: ref("P"), Status: ref("planned"), Agent: bad})
			},
			"project update": func() (any, error) {
				return s.handleProject(ctx, ProjectArgs{Action: "update", ProjectID: f.one, Health: "on-track", Text: "x", SessionID: bad})
			},
			"milestone": func() (any, error) {
				return s.handleProject(ctx, ProjectArgs{Action: "milestones", MilestoneAction: "remove", MilestoneID: f.inOne, SessionID: bad})
			},
		} {
			res, err := call()
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if !isToolError(res) || !strings.Contains(resultText(res), "nothing was") {
				t.Errorf("%s accepted %q: %s", name, bad, resultText(res))
			}
		}
		if f.files() != before {
			t.Fatalf("%q was written somewhere", bad)
		}
	}
}

func TestProjectShowSaysATitleCameFromAnIssue(t *testing.T) {
	f := newAssignFixture(t)
	const issue = "https://example.invalid/issues/7"
	plan, err := f.repo.LoadPlan()
	if err != nil {
		t.Fatal(err)
	}
	plan.Tasks[0].Origin, plan.Tasks[0].Source = planning.OriginIssue, planning.TaskSource{Doc: issue}
	if err := f.repo.SavePlan(plan); err != nil {
		t.Fatal(err)
	}
	f.capture(false, application.CaptureTask{ID: "t1", ProjectID: ref(f.one)})
	call := func(a ProjectArgs) string {
		res, err := f.server.handleProject(context.Background(), a)
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	posted := call(ProjectArgs{Action: "update", ProjectID: f.one, Health: "on-track", Text: "x"})
	if !strings.Contains(posted, `"titles_imported_from":{"t1":"`+issue+`"}`) {
		t.Errorf("update = %s", posted)
	}
	if out := call(ProjectArgs{Action: "show", ProjectID: f.one}); !strings.Contains(out, `"imported_from":"`+issue+`"`) {
		t.Errorf("show = %s", out)
	}
	if out := call(ProjectArgs{Action: "list"}); !strings.Contains(out, `"titles_imported_from"`) {
		t.Errorf("list = %s", out)
	}
}

// Each handler that takes a name and writes checks it itself, however it is
// reached.
func TestEveryWritingHandlerRefusesABadIdentity(t *testing.T) {
	f := newAssignFixture(t)
	s, ctx := f.server, context.Background()
	plan := filepath.Join(f.repo.Root(), "notes.md")
	if err := os.WriteFile(plan, []byte("# Notes\n\n- [ ] One step\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	const bad = "private-1a2b3c4d"
	before := f.files()
	for name, call := range map[string]func() (any, error){
		"plan import": func() (any, error) { return s.handlePlanImport(ctx, PlanImportArgs{Path: plan, Actor: bad}) },
		"task check":  func() (any, error) { return s.handleTaskCheck(ctx, TaskCheckArgs{TaskID: "t1", Actor: bad}) },
		"transition actor": func() (any, error) {
			return s.handleTransitionTask(ctx, TransitionTaskArgs{TaskID: "t1", Event: "start", Actor: bad})
		},
		"transition session": func() (any, error) {
			return s.handleTransitionTask(ctx, TransitionTaskArgs{TaskID: "t1", Event: "start", SessionID: bad})
		},
		"dispatch": func() (any, error) {
			return s.handleDispatchTask(ctx, DispatchTaskArgs{TaskID: "t1", Agent: "sub", Session: bad})
		},
		"next": func() (any, error) { return s.handleNext(ctx, NextArgs{Owner: bad}) },
	} {
		res, err := call()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !isToolError(res) || !strings.Contains(resultText(res), "refused") {
			t.Errorf("%s accepted it: %s", name, resultText(res))
		}
	}
	if f.files() != before {
		t.Error("the name was written somewhere")
	}
}
