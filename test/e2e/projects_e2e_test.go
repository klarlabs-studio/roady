package e2e

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func (c checkout) addProjectID(name string, flags ...string) string {
	c.t.Helper()
	return strings.TrimSpace(c.roady(append([]string{"project", "add", name}, flags...)...))
}

func (c checkout) addMilestoneID(project, name string, flags ...string) string {
	c.t.Helper()
	return strings.TrimSpace(c.roady(append([]string{"project", "milestone", "add", project, name}, flags...)...))
}

func TestNoProjectOutput(t *testing.T) {
	dir := t.TempDir()
	c := checkout{t, dir, "ana"}
	c.roady("init", "pilot", "--non-interactive", "--template", "minimal")
	c.add("Prepare notes", "task-notes")
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"status"}, `Project: pilot
Spec features: 1
Plan status: pending
Plan tasks: 1
- Todo:        1
- In Progress: 0
- Blocked:     0 (of the ones above)
- Done:        0

Overall Progress: 0.0% (0/1 tasks finished)

Task Overview
----------------
[ ] [todo       ] task-notes  Prepare notes                            (Priority: medium) {Bug}

Audit Trail: .roady/events.jsonl
`},
		{[]string{"task", "list"}, "Tasks (all): 1\n  [todo]          task-notes                       Prepare notes {Bug}\n"},
		{[]string{"next"}, "Roady — no task in progress; start this next (`roady task start task-notes`)\n" + `task-notes [todo, medium] Prepare notes {Bug}
Done when: no acceptance check defined
Note: claims are kept in this checkout only: other checkouts, clones and machines do not see them, so they do not stop work on the same task elsewhere
- commit with the subject "Prepare notes [roady:task-notes]" (or your own words; the mark counts in a subject or on a line of its own), then ` + "`roady git sync`" + `
- if it cannot be done as specified, say so: ` + "`roady task block task-notes --reason spec-conflict|cannot-complete -e \"why\"`" + `, never weaken a check to pass
- record new plans or tasks with ` + "`roady capture`" + `, not in markdown files
`},
	} {
		if got := c.roady(tt.args...); got != tt.want {
			t.Errorf("%v output changed\ngot  %q\nwant %q", tt.args, got, tt.want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".roady", "projects.json")); !os.IsNotExist(err) {
		t.Fatalf("projects.json should not exist: %v", err)
	}
}

func TestProjectCommands(t *testing.T) {
	c := newCheckout(t)
	summer := c.addProjectID("Summer release", "--status", "Planned", "--start", "2027-01-02", "--target", "2027-06-02", "--lead", "Ana")
	autumn := c.addProjectID("Autumn release", "--status", "Backlog")
	review := c.addMilestoneID(summer, "Review", "--order", "2")
	c.roady("project", "milestone", "edit", review, "--name", "Final review", "--target", "2027-05-01")
	planFile := filepath.Join(c.dir, ".roady", "plan.json")
	before := checkoutFiles(t, c.dir)[planFile]
	c.roady("edit", "base-one", "--project", summer, "--milestone", review)
	c.roady("edit", "base-two", "--project="+summer)
	if checkoutFiles(t, c.dir)[planFile] != before {
		t.Fatal("assigning tasks changed the plan")
	}
	c.roady("add", "Extra notes", "--id", "extra", "--project", summer, "--milestone", review)
	c.roady("triage", "decline", "extra", "--reason", "Done elsewhere")
	c.roady("task", "start", "base-one")
	c.roady("task", "complete", "base-one")
	c.roady("task", "start", "base-two")

	cmd := exec.Command(builtRoady, "project", "edit", summer, "--name", "First release", "--status", "In Progress", "--lead=")
	cmd.Dir = c.dir
	cmd.Env = append(os.Environ(), "ROADY_USER=ana", "ROADY_AGENT=planning-agent", "ROADY_SESSION_ID=planning-session")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("project edit: %v\n%s", err, out)
	}
	show := c.roady("project", "show", summer)
	for _, want := range []string{"First release", "Final review", "no update", "1/2 done", "1 started", "base-one", "base-two"} {
		if !strings.Contains(show, want) {
			t.Errorf("show should include %q:\n%s", want, show)
		}
	}
	list := c.roady("project", "list")
	for _, want := range []string{"First release", "1/2 done", "1 started", "Autumn release", "no tasks", summer, autumn} {
		if !strings.Contains(list, want) {
			t.Errorf("list should include %q:\n%s", want, list)
		}
	}
	var shows struct {
		ID, Name, Status, Lead string
		Progress               struct{ Done, Total, Started int }
	}
	if out := c.roady("project", "show", summer, "--json"); json.Unmarshal([]byte(out), &shows) != nil ||
		shows.ID != summer || shows.Name != "First release" || shows.Status != "in_progress" || shows.Lead != "" ||
		shows.Progress.Done != 1 || shows.Progress.Total != 2 || shows.Progress.Started != 1 {
		t.Errorf("show JSON: %s", out)
	}
	var projects []json.RawMessage
	if out := c.roady("project", "list", "--json"); json.Unmarshal([]byte(out), &projects) != nil || len(projects) != 2 {
		t.Errorf("list JSON: %s", out)
	}

	c.roady("edit", "base-one", "--milestone=")
	list = c.roady("task", "list", "--milestone", review)
	if strings.Contains(list, "base-one") || strings.Contains(list, "base-two") || !strings.Contains(list, "extra") {
		t.Errorf("milestone filter: %s", list)
	}
	if out := c.roady("project", "milestone", "remove", review); !strings.Contains(out, "1 task") {
		t.Errorf("remove should report the task count: %s", out)
	}
	c.roady("edit", "base-two", "--project=")
	list = c.roady("task", "list", "--project", summer, "--milestone=")
	if !strings.Contains(list, "base-one") || strings.Contains(list, "base-two") || !strings.Contains(list, "extra") {
		t.Errorf("project filter: %s", list)
	}
	log, err := os.ReadFile(filepath.Join(c.dir, ".roady", "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	milestoneAudit := map[string][2]string{
		"project.milestone.added":   {"Summer release", "Review"},
		"project.milestone.edited":  {"Summer release", "Final review"},
		"project.milestone.removed": {"First release", "Final review"},
	}
	var found, assigned, cleared bool
	for line := range strings.Lines(string(log)) {
		var event struct {
			Action, Actor string
			Metadata      map[string]any
		}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatal(err)
		}
		if event.Action == "project.edited" {
			found = event.Actor == "ana" && event.Metadata["agent"] == "planning-agent" && event.Metadata["session_id"] == "planning-session"
			before, _ := event.Metadata["before"].(map[string]any)
			if event.Metadata["project_id"] != summer || event.Metadata["project_name"] != "First release" || before["name"] != "Summer release" {
				t.Errorf("project edit snapshot: %v", event.Metadata)
			}
		}
		if names, ok := milestoneAudit[event.Action]; ok {
			if event.Metadata["project_id"] != summer || event.Metadata["milestone_id"] != review ||
				event.Metadata["project_name"] != names[0] || event.Metadata["milestone_name"] != names[1] {
				t.Errorf("%s snapshot: %v", event.Action, event.Metadata)
			}
		}
		if event.Action == "project.task_assigned" && event.Metadata["task_id"] == "base-one" {
			before, _ := event.Metadata["before"].(map[string]any)
			after, _ := event.Metadata["after"].(map[string]any)
			assigned = assigned || matchesAssignmentSnapshot(after, summer, review, "Summer release")
			cleared = cleared || matchesAssignmentSnapshot(before, summer, review, "First release")
		}
	}
	if !found {
		t.Fatalf("project edit has no event with its actor, agent and session")
	}
	if !assigned || !cleared {
		t.Error("assignment events should record the project name at the time of each event")
	}
	if out := c.roady("audit", "verify"); !strings.Contains(out, "intact") {
		t.Errorf("the log of project changes does not verify:\n%s", out)
	}
	for action, count := range map[string]int{
		"project.added": 2, "project.edited": 1, "project.milestone.added": 1,
		"project.milestone.edited": 1, "project.milestone.removed": 1, "project.task_assigned": 5,
	} {
		if got := strings.Count(string(log), `"action":"`+action+`"`); got != count {
			t.Errorf("%s: got %d audit events, want %d", action, got, count)
		}
	}
}

func matchesAssignmentSnapshot(snapshot map[string]any, project, milestone, projectName string) bool {
	return snapshot["project"] == project && snapshot["milestone"] == milestone &&
		snapshot["project_name"] == projectName && snapshot["milestone_name"] == "Final review"
}

func TestProjectRefusalsLeaveFilesAlone(t *testing.T) {
	c := newCheckout(t)
	summer := c.addProjectID("Summer", "--status", "Planned")
	autumn := c.addProjectID("Autumn", "--status", "Backlog")
	review := c.addMilestoneID(autumn, "Review")
	separate := filepath.Join(c.dir, ".roady", "projects", "garden")
	if err := os.MkdirAll(separate, 0o700); err != nil {
		t.Fatal(err)
	}
	garden := c.addProjectID("Garden", "--status", "Backlog")
	c.roady("edit", "base-two", "--project", garden)
	private := c.roady("add", "Personal note", "--private")
	privateID := regexp.MustCompile(`private-[0-9a-f]{8}`).FindString(private)
	if privateID == "" {
		t.Fatal(private)
	}
	before := checkoutFiles(t, c.dir)
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"project", "add", "No status"}, "status"},
		{[]string{"project", "add", "Bad date", "--status", "Planned", "--target", "2027-02-29"}, "YYYY-MM-DD"},
		{[]string{"project", "edit", summer, "--start", "2027-02-03", "--target", "2027-02-02"}, "before"},
		{[]string{"add", "New task", "--project", "missing"}, "roady project list"},
		{[]string{"add", "New task", "--milestone", "review"}, "roady project list"},
		{[]string{"edit", "base-one", "--title", "Changed", "--project", summer, "--milestone", review}, "milestone"},
		{[]string{"add", "Private task", "--private", "--project", summer}, "private task"},
		{[]string{"edit", privateID, "--project", summer}, "private task"},
		{[]string{"project", "edit", summer, "--description", privateID}, "private task"},
		{[]string{"add", "Wrong place", "--project", "garden"}, "roady project adopt"},
		{[]string{"edit", "base-one", "--project", "garden"}, "roady project adopt"},
		{[]string{"task", "list", "--project", "garden"}, "roady project adopt"},
		{[]string{"project", "show", "garden"}, "invalid project id"},
		{[]string{"status", "--project", summer}, "roady project adopt"},
	} {
		out, err := c.run(builtRoady, tt.args...)
		if err == nil || !strings.Contains(out, tt.want) {
			t.Errorf("%v: want refusal with %q, got %v\n%s", tt.args, tt.want, err, out)
		}
		if !maps.Equal(before, checkoutFiles(t, c.dir)) {
			t.Fatalf("%v changed files on refusal", tt.args)
		}
	}
	c.roady("edit", "base-one", "--title", "Changed", "--project", summer, "--dry-run")
	if !maps.Equal(before, checkoutFiles(t, c.dir)) {
		t.Fatal("dry run wrote files")
	}
}

func TestResolveProjectsOnTwoBranches(t *testing.T) {
	c := newCheckout(t)
	summer := c.addProjectID("Summer", "--status", "Planned")
	c.commit("summer")
	c.git("switch", "-qc", "topic")
	c.roady("project", "edit", summer, "--lead", "Bea")
	c.roady("edit", "base-two", "--project", summer)
	c.commit("lead")
	c.git("switch", "-q", "main")
	c.roady("project", "edit", summer, "--target", "2027-06-02")
	c.roady("edit", "base-one", "--project", summer)
	c.commit("date")
	c.stops("merge", "topic")
	path := ".roady/projects.json"
	if out := c.git("diff", "--name-only", "--diff-filter=U"); !strings.Contains(out, path) {
		t.Fatalf("git did not stop on %s:\n%s", path, out)
	}
	c.roady("git", "resolve")
	staged := c.git("show", ":"+path)
	for _, want := range []string{"base-one", "base-two", "Bea", "2027-06-02"} {
		if !strings.Contains(staged, want) {
			t.Errorf("staged project file is missing %q:\n%s", want, staged)
		}
	}
	c.settled("projects.json")
}

func TestMergeProjectsWithTheSameName(t *testing.T) {
	c := newCheckout(t)
	c.git("switch", "-qc", "topic")
	theirs := c.addProjectID("Release 1", "--status", "planned")
	c.commit("topic release")
	c.git("switch", "-q", "main")
	ours := c.addProjectID("Release 1", "--status", "planned")
	c.commit("main release")
	if ours == theirs {
		t.Fatalf("both branches created %q", ours)
	}
	c.stops("merge", "topic")
	c.roady("git", "resolve")
	list := c.roady("project", "list")
	if strings.Count(list, "Release 1") != 2 || !strings.Contains(list, ours) || !strings.Contains(list, theirs) {
		t.Fatalf("merged projects: %s", list)
	}
}

func TestProjectOrphanAssignmentStaysHidden(t *testing.T) {
	c := newCheckout(t)
	summer := c.addProjectID("Summer", "--status", "Planned")
	review := c.addMilestoneID(summer, "Review")
	c.roady("edit", "base-one", "--project", summer, "--milestone", review)

	// Simulate a plan written by a release that knows nothing of projects.json.
	path := filepath.Join(c.dir, ".roady", "plan.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var plan map[string]json.RawMessage
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatal(err)
	}
	plan["tasks"] = json.RawMessage("[]")
	raw, err = json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if out := c.roady("project", "show", summer); strings.Contains(out, "base-one") || !strings.Contains(out, "no tasks") {
		t.Errorf("show lists a task that is gone: %s", out)
	}
	if out := c.roady("project", "milestone", "remove", review); !strings.Contains(out, "0 tasks") {
		t.Errorf("removed milestone counts a task that is gone: %s", out)
	}
	if raw, err := os.ReadFile(filepath.Join(c.dir, ".roady", "projects.json")); err != nil ||
		!strings.Contains(string(raw), `"base-one": {"project":"`+summer+`"}`) {
		t.Errorf("assignment should stay with its project: %s (%v)", raw, err)
	}
}

func TestResolveCompetingProjectAssignments(t *testing.T) {
	c := newCheckout(t)
	summer := c.addProjectID("Summer", "--status", "Planned")
	autumn := c.addProjectID("Autumn", "--status", "Planned")
	winter := c.addProjectID("Winter", "--status", "Planned")
	c.roady("edit", "base-one", "--project", summer)
	c.commit("summer")
	c.git("switch", "-qc", "topic")
	c.roady("edit", "base-one", "--project", autumn)
	c.commit("autumn")
	c.git("switch", "-q", "main")
	c.roady("edit", "base-one", "--project", winter)
	c.commit("winter")
	c.stops("merge", "topic")
	before := checkoutFiles(t, c.dir)
	if out, err := c.run(builtRoady, "git", "resolve"); err == nil || !strings.Contains(out, "base-one") || !strings.Contains(out, "assignment") {
		t.Errorf("want assignment conflict, got %v\n%s", err, out)
	}
	if !maps.Equal(before, checkoutFiles(t, c.dir)) {
		t.Fatal("unsettled resolve changed files")
	}
	c.roady("git", "resolve", "--prefer", "theirs")
	if raw := c.git("show", ":.roady/projects.json"); !strings.Contains(raw, `"base-one": {"project":"`+autumn+`"}`) {
		t.Errorf("their assignment should be staged: %s", raw)
	}
}

func TestUnknownProjectFieldRefusesTaskEdit(t *testing.T) {
	c := newCheckout(t)
	path := filepath.Join(c.dir, ".roady", "projects.json")
	raw := `{"format":1,"projects":{"project-abcdef01":{"name":"Summer","status":"planned","health":"on_track"}}}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	before := checkoutFiles(t, c.dir)
	if out, err := c.run(builtRoady, "edit", "base-one", "--title", "Changed", "--project", "project-abcdef01"); err == nil ||
		!strings.Contains(out, "projects.json") || !strings.Contains(out, `unknown field "health"`) {
		t.Errorf("want refusal of unknown field, got %v\n%s", err, out)
	}
	if !maps.Equal(before, checkoutFiles(t, c.dir)) {
		t.Fatal("refusal changed files")
	}
}

func TestPlainTaskListDoesNotReadProjects(t *testing.T) {
	c := newCheckout(t)
	want := c.roady("task", "list")
	path := filepath.Join(c.dir, ".roady", "projects.json")
	if err := os.WriteFile(path, []byte(`{"format":2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := c.run(builtRoady, "task", "list"); err != nil || out != want {
		t.Errorf("plain list changed: %v\n%s", err, out)
	}
	for _, flag := range []string{"--project=", "--milestone="} {
		if out, err := c.run(builtRoady, "task", "list", flag); err == nil || !strings.Contains(out, "has format 2") {
			t.Errorf("%s should refuse the format: %v\n%s", flag, err, out)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if out, err := c.run(builtRoady, "task", "list"); err != nil || out != want {
		t.Errorf("plain list changed with an unusable projects path: %v\n%s", err, out)
	}
	if out, err := c.run(builtRoady, "task", "list", "--project="); err == nil || !strings.Contains(out, "not an ordinary file") {
		t.Errorf("filtered list should refuse the path: %v\n%s", err, out)
	}
}

func TestProjectAddGuidanceAndHelp(t *testing.T) {
	c := newCheckout(t)
	before := checkoutFiles(t, c.dir)
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"project", "add", "Summer"}, "give the project a status: --status backlog, planned"},
		{[]string{"project", "add", "--status", "planned"}, "give the project a name"},
		{[]string{"project", "add", " ", "--status", "planned"}, "give the project a name"},
	} {
		out, err := c.run(builtRoady, tt.args...)
		if err == nil || !strings.Contains(out, tt.want) || strings.Contains(out, "projects.json") {
			t.Errorf("%v: want %q, got %v\n%s", tt.args, tt.want, err, out)
		}
	}
	if !maps.Equal(before, checkoutFiles(t, c.dir)) {
		t.Fatal("refusal changed files")
	}
	for _, tt := range []struct {
		args []string
		want []string
	}{
		{[]string{"project", "--help"}, []string{"Add a project", "Change a project"}},
		{[]string{"project", "milestone", "--help"}, []string{"Add a milestone", "Change a milestone"}},
	} {
		out := c.roady(tt.args...)
		for _, want := range tt.want {
			if !strings.Contains(out, want) {
				t.Errorf("%v: want %q\n%s", tt.args, want, out)
			}
		}
	}
}

func TestSplitProjectTask(t *testing.T) {
	c := newCheckout(t)
	summer := c.addProjectID("Summer", "--status", "planned")
	review := c.addMilestoneID(summer, "Review")
	c.roady("edit", "base-one", "--project", summer, "--milestone", review)
	before := checkoutFiles(t, c.dir)
	if out := c.roady("split", "base-one", "Draft", "Proof", "--dry-run"); !strings.Contains(out, "assignment:task-base-one-draft \"Draft\" (project "+summer+", milestone "+review+")") ||
		!strings.Contains(out, "assignment:task-base-one-proof \"Proof\" (project "+summer+", milestone "+review+")") {
		t.Errorf("dry run should show the parts' assignments:\n%s", out)
	}
	if !maps.Equal(before, checkoutFiles(t, c.dir)) {
		t.Fatal("dry run changed files")
	}
	c.roady("split", "base-one", "Draft", "Proof")
	assertSplitAssignments(t, c, summer, review, []string{"base-one", "task-base-one-draft", "task-base-one-proof"})
	c.roady("task", "start", "task-base-one-draft")
	c.roady("task", "complete", "task-base-one-draft")
	if out := c.roady("project", "show", summer); !strings.Contains(out, "1/3 done") {
		t.Errorf("finished part should count in progress:\n%s", out)
	}
	path := filepath.Join(c.dir, ".roady", "projects.json")
	want := checkoutFiles(t, c.dir)[path]
	if out := c.roady("split", "base-two", "Draw", "Paint"); strings.Contains(out, "assignment:") || checkoutFiles(t, c.dir)[path] != want {
		t.Errorf("unassigned split changed the catalog:\n%s", out)
	}
}

func TestCapturePrerequisitesLeavesThemUnassigned(t *testing.T) {
	c := newCheckout(t)
	summer := c.addProjectID("Summer", "--status", "planned")
	review := c.addMilestoneID(summer, "Review")
	c.roady("edit", "base-two", "--project", summer, "--milestone", review)
	peer := startMCP(t, roadyBinary(t), c.dir)
	args := map[string]any{
		"actor": "ana",
		"tasks": []map[string]any{
			{"id": "base-two", "depends_on": []string{"draft", "proof"}},
			{"id": "draft", "title": "Draft"},
			{"id": "proof", "title": "Proof"},
		},
	}
	before := checkoutFiles(t, c.dir)
	args["dry_run"] = true
	if out := callMCPTool(t, peer, "roady_capture", args); out.IsError ||
		strings.Contains(out.Text(), "assignment:") {
		t.Errorf("dry run should preview only task changes:\n%s", out.Text())
	}
	if !maps.Equal(before, checkoutFiles(t, c.dir)) {
		t.Fatal("MCP dry run changed files")
	}
	delete(args, "dry_run")
	if out := callMCPTool(t, peer, "roady_capture", args); out.IsError ||
		!strings.Contains(out.Text(), `"applied":true`) || strings.Contains(out.Text(), "assignment:") {
		t.Errorf("capture should save only task changes:\n%s", out.Text())
	}
	if out := c.roady("task", "list"); !strings.Contains(out, "draft") || !strings.Contains(out, "proof") {
		t.Errorf("the captured prerequisites should both be listed:\n%s", out)
	}
	if out := c.roady("task", "list", "--project", summer, "--milestone", review); !strings.Contains(out, "base-two") ||
		strings.Contains(out, "draft") || strings.Contains(out, "proof") {
		t.Errorf("only the original task should belong to the milestone:\n%s", out)
	}
	files := checkoutFiles(t, c.dir)
	path := filepath.Join(c.dir, ".roady", "projects.json")
	if files[path] != before[path] {
		t.Error("adding prerequisites changed projects.json")
	}
	log := filepath.Join(c.dir, ".roady", "events.jsonl")
	if strings.Count(files[log], `"action":"project.task_assigned"`) != strings.Count(before[log], `"action":"project.task_assigned"`) {
		t.Error("adding prerequisites wrote project assignment events")
	}
}

func assertSplitAssignments(t *testing.T, c checkout, summer, review string, ids []string) {
	t.Helper()
	list := c.roady("task", "list", "--project", summer, "--milestone", review)
	files := checkoutFiles(t, c.dir)
	log := files[filepath.Join(c.dir, ".roady", "events.jsonl")]
	for _, id := range ids {
		if !strings.Contains(list, " "+id+" ") {
			t.Errorf("%s should be in the milestone:\n%s", id, list)
		}
		audited := false
		for line := range strings.SplitSeq(log, "\n") {
			if strings.Contains(line, `"action":"project.task_assigned"`) &&
				strings.Contains(line, `"task_id":"`+id+`"`) && strings.Contains(line, `"milestone":"`+review+`"`) {
				audited = true
				break
			}
		}
		if !audited {
			t.Errorf("no assignment event for %s", id)
		}
	}
}

func TestSplitWithoutAssignmentAndRefusePrivateSplit(t *testing.T) {
	c := newCheckout(t)
	if out := c.roady("split", "base-one", "Draft", "Proof"); strings.Contains(out, "assignment:") {
		t.Errorf("unassigned split reported an assignment:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(c.dir, ".roady", "projects.json")); !os.IsNotExist(err) {
		t.Fatalf("unassigned split should not create projects.json: %v", err)
	}
	private := c.roady("add", "Personal note", "--private")
	id := regexp.MustCompile(`private-[0-9a-f]{8}`).FindString(private)
	if id == "" {
		t.Fatal(private)
	}
	before := checkoutFiles(t, c.dir)
	if out, err := c.run(builtRoady, "split", id, "Draft", "Proof"); err == nil || !strings.Contains(out, "a private task cannot be split") {
		t.Errorf("private split should be refused: %v\n%s", err, out)
	}
	if !maps.Equal(before, checkoutFiles(t, c.dir)) {
		t.Fatal("private split changed repository files")
	}
}
