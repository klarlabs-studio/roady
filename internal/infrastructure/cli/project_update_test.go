package cli

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/internal/infrastructure/wiring"
	"github.com/felixgeelhaar/roady/pkg/domain/provenance"
)

const eventsPath = ".roady/events.jsonl"

var taskIDInOutput = regexp.MustCompile(`task-[0-9a-z-]+`)

type updateFacts struct {
	Since      *string   `json:"since"`
	Done       *[]string `json:"done"`
	Added      *[]string `json:"added"`
	Canceled   *[]string `json:"canceled"`
	DatesMoved *[]struct {
		Milestone string `json:"milestone_id"`
		Field     string `json:"field"`
		From      string `json:"from"`
		To        string `json:"to"`
	} `json:"dates_moved"`
	Unknown []struct{ Field, Reason string } `json:"unknown"`
}

type postedUpdate struct {
	Health    string       `json:"health"`
	Text      string       `json:"text"`
	At        string       `json:"at"`
	By        string       `json:"by"`
	Agent     string       `json:"agent"`
	SessionID string       `json:"session_id"`
	AgeHours  *float64     `json:"age_hours"`
	Facts     *updateFacts `json:"facts"`
}

type shownProject struct {
	Update  *postedUpdate  `json:"update"`
	Earlier []postedUpdate `json:"earlier_updates"`
}

// updateRepo is an initialized repository and a runner that fails the test on
// an error.
func updateRepo(t *testing.T) func(args ...string) string {
	t.Helper()
	_, cleanup := withPlainTempDir(t)
	t.Cleanup(cleanup)
	run := func(args ...string) string {
		t.Helper()
		out, err := roady(t, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	run("init", "Sample")
	return run
}

func newProject(t *testing.T, run func(...string) string, name string) string {
	t.Helper()
	return projectIDFromText(t, run("project", "add", name, "--status", "planned"), "project")
}

func newTaskIn(t *testing.T, run func(...string) string, project, title string) string {
	t.Helper()
	id := taskIDInOutput.FindString(run("add", title, "--project", project, "--priority", "low", "--label", "bug", "--accept"))
	if id == "" {
		t.Fatalf("no id for %s", title)
	}
	return id
}

func showProject(t *testing.T, run func(...string) string, id string) shownProject {
	t.Helper()
	var p shownProject
	out := run("project", "show", id, "--json")
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatalf("show JSON: %v\n%s", err, out)
	}
	return p
}

func sameIDs(t *testing.T, name string, got *[]string, want ...string) {
	t.Helper()
	if got == nil {
		t.Errorf("%s is unknown, want %v", name, want)
		return
	}
	a, b := slices.Clone(*got), slices.Clone(want)
	slices.Sort(a)
	slices.Sort(b)
	if !slices.Equal(a, b) {
		t.Errorf("%s = %v, want %v", name, a, b)
	}
}

func TestProjectWithoutAnUpdateSaysSo(t *testing.T) {
	run := updateRepo(t)
	id := newProject(t, run, "Release")
	for _, args := range [][]string{{"project", "list"}, {"project", "show", id}} {
		out := run(args...)
		if !strings.Contains(out, "no update") || strings.Contains(strings.ToLower(out), "on track") {
			t.Errorf("%v = %s", args, out)
		}
	}
	if p := showProject(t, run, id); p.Update != nil || len(p.Earlier) != 0 {
		t.Errorf("update = %+v", p)
	}
}

func TestProjectUpdateCarriesTheFactsSinceTheLast(t *testing.T) {
	run := updateRepo(t)
	id := projectIDFromText(t, run("project", "add", "Release", "--status", "planned", "--target", "2027-02-01"), "project")
	done := newTaskIn(t, run, id, "Write it")
	gone := newTaskIn(t, run, id, "Drop it")
	run("task", "start", done)
	run("task", "complete", done)
	run("triage", "decline", gone, "--reason", "not needed")
	run("project", "edit", id, "--target", "2027-02-15")
	run("project", "edit", id, "--target", "2027-03-01")

	out := run("project", "update", id, "--health", "at-risk", "-m", "Late.\nStill possible.")
	if !strings.Contains(out, "At risk") {
		t.Errorf("update = %s", out)
	}
	first := showProject(t, run, id).Update
	if first == nil || first.Health != "at_risk" || first.Text != "Late.\nStill possible." || first.By == "" ||
		first.At == "" || first.AgeHours == nil || first.Facts == nil || first.Facts.Since == nil {
		t.Fatalf("first = %+v", first)
	}
	sameIDs(t, "done", first.Facts.Done, done)
	sameIDs(t, "added", first.Facts.Added, done, gone)
	sameIDs(t, "canceled", first.Facts.Canceled, gone)
	if d := first.Facts.DatesMoved; d == nil || len(*d) != 1 || (*d)[0].From != "2027-02-01" || (*d)[0].To != "2027-03-01" {
		t.Errorf("dates = %+v", d)
	}

	later := newTaskIn(t, run, id, "Ship it")
	run("project", "update", id, "--health", "on-track", "-m", "Recovered.")
	p := showProject(t, run, id)
	if p.Update.Health != "on_track" || len(p.Earlier) != 1 || p.Earlier[0].Text != "Late.\nStill possible." {
		t.Fatalf("show = %+v", p)
	}
	sameIDs(t, "done", p.Update.Facts.Done)
	sameIDs(t, "added", p.Update.Facts.Added, later)
	sameIDs(t, "canceled", p.Update.Facts.Canceled)

	text := run("project", "show", id)
	for _, want := range []string{"On track", "Recovered.", "just now", "Ship it", later, "Late."} {
		if !strings.Contains(text, want) {
			t.Errorf("show lacks %q:\n%s", want, text)
		}
	}
	if list := run("project", "list"); !strings.Contains(list, "On track") || strings.Contains(list, "no update") {
		t.Errorf("list = %s", list)
	}
}

func TestProjectUpdateRefusesBadInput(t *testing.T) {
	run := updateRepo(t)
	id := newProject(t, run, "Release")
	for name, args := range map[string][]string{
		"health":    {id, "--health", "fine", "-m", "x"},
		"no health": {id, "-m", "x"},
		"no text":   {id, "--health", "on-track"},
		"blank":     {id, "--health", "on-track", "-m", "  \n "},
		"escape":    {id, "--health", "on-track", "-m", "red \x1b[31m"},
		"bidi":      {id, "--health", "on-track", "-m", "a\u202eb"},
		"long":      {id, "--health", "on-track", "-m", strings.Repeat("a", 4001)},
		"private":   {id, "--health", "on-track", "-m", "see private-1a2b3c4d"},
		"project":   {"project-00000000", "--health", "on-track", "-m", "x"},
	} {
		if out, err := roady(t, append([]string{"project", "update"}, args...)...); err == nil {
			t.Errorf("%s was accepted: %s", name, out)
		}
	}
	if p := showProject(t, run, id); p.Update != nil {
		t.Errorf("a refused update was written: %+v", p.Update)
	}
}

// The log is a file anybody can edit, and a merge brings in other people's.
func TestProjectUpdateFromTheLogIsNotTrusted(t *testing.T) {
	run := updateRepo(t)
	id := newProject(t, run, "Release")
	line := `{"id":"x1","timestamp":"2026-01-02T03:04:05Z","action":"project.update_posted",` +
		`"actor":"eve\u001b[2J\nmallory","metadata":{"project_id":"` + id + `","health":"off_track",` +
		`"text":"bad\u001b]0;owned\u0007 news","agent":"a\u001bgent"}}` + "\n"
	f, err := os.OpenFile(eventsPath, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(line); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"project", "list"}, {"project", "show", id}, {"project", "show", id, "--json"},
		{"status", "--figures", "--json"}} {
		out := run(args...)
		if strings.ContainsAny(out, "\x1b\x07") || strings.Contains(out, `\u001b`) || strings.Contains(out, "\nmallory") {
			t.Errorf("%v = %q", args, out)
		}
	}
	if p := showProject(t, run, id); p.Update == nil || p.Update.Health != "off_track" {
		t.Fatalf("show = %+v", p)
	}
}

func TestProjectUpdateWithoutTasks(t *testing.T) {
	run := updateRepo(t)
	id := newProject(t, run, "Empty")
	run("project", "update", id, "--health", "on-track", "-m", "Nothing yet.")
	f := showProject(t, run, id).Update.Facts
	if f.Done == nil || f.Added == nil || f.Canceled == nil || f.DatesMoved == nil || len(f.Unknown) != 0 {
		t.Fatalf("facts = %+v", f)
	}
}

func TestProjectUpdateWithoutAnAuditLog(t *testing.T) {
	run := updateRepo(t)
	id := newProject(t, run, "Release")
	newTaskIn(t, run, id, "Write it")
	if err := os.Remove(eventsPath); err != nil {
		t.Fatal(err)
	}
	if out := run("project", "show", id); !strings.Contains(out, "no update") {
		t.Errorf("show = %s", out)
	}
	out := run("project", "update", id, "--health", "on-track", "-m", "Lost the log.")
	if !strings.Contains(out, "unknown") {
		t.Errorf("update = %s", out)
	}
	f := showProject(t, run, id).Update.Facts
	if f.Since != nil || f.Done != nil || f.Added != nil || f.Canceled != nil || f.DatesMoved != nil || len(f.Unknown) == 0 {
		t.Fatalf("facts = %+v", f)
	}
}

func TestProjectUpdateFactsFollowATaskThatMoved(t *testing.T) {
	run := updateRepo(t)
	from, to := newProject(t, run, "From"), newProject(t, run, "To")
	task := newTaskIn(t, run, from, "Wander")
	run("project", "update", from, "--health", "on-track", "-m", "a")
	run("project", "update", to, "--health", "on-track", "-m", "a")
	run("edit", task, "--project", to)
	run("task", "start", task)
	run("task", "complete", task)
	run("project", "update", from, "--health", "on-track", "-m", "b")
	run("project", "update", to, "--health", "on-track", "-m", "b")

	old := showProject(t, run, from).Update.Facts
	sameIDs(t, "old done", old.Done)
	sameIDs(t, "old added", old.Added)
	moved := showProject(t, run, to).Update.Facts
	sameIDs(t, "new done", moved.Done, task)
	sameIDs(t, "new added", moved.Added, task)
}

// A task reopened after it was done is not done.
func TestProjectUpdateDoesNotCountAReopenedTask(t *testing.T) {
	run := updateRepo(t)
	id := newProject(t, run, "Release")
	task := newTaskIn(t, run, id, "Again")
	run("task", "start", task)
	run("task", "complete", task)
	run("task", "reopen", task)
	run("project", "update", id, "--health", "on-track", "-m", "x")
	sameIDs(t, "done", showProject(t, run, id).Update.Facts.Done)
}

func TestProjectUpdateNeverCountsAPrivateTask(t *testing.T) {
	privateProject(t)
	run := func(args ...string) string {
		t.Helper()
		out, err := roady(t, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	id := projectIDFromText(t, run("project", "add", "Release", "--status", "planned"), "project")
	private := privateIDPattern.FindString(run("add", "Secret finding", "--private", "--priority", "low", "--label", "bug", "--accept"))
	run("task", "start", private)
	run("task", "complete", private)
	run("project", "update", id, "--health", "on-track", "-m", "x")
	for _, args := range [][]string{{"project", "show", id}, {"project", "show", id, "--json"}, {"project", "list", "--json"}} {
		if out := run(args...); strings.Contains(out, private) || strings.Contains(out, "Secret finding") {
			t.Errorf("%v = %s", args, out)
		}
	}
	if raw, err := os.ReadFile(eventsPath); err != nil || strings.Contains(string(raw), private) {
		t.Errorf("log names the private task (%v)", err)
	}
}

func asActor(t *testing.T, agent string) {
	t.Helper()
	for _, name := range provenance.AgentEnv() {
		t.Setenv(name, "")
	}
	t.Setenv("ROADY_AGENT", agent)
	t.Setenv("ROADY_SESSION_ID", "session-7")
	t.Setenv("ROADY_USER", "ana")
	wiring.SetProvenanceSurface(provenance.SurfaceCLI)
	t.Cleanup(func() { wiring.SetProvenanceSurface(provenance.SurfaceCLI) })
}

func TestProjectUpdateSaysWhetherAnAgentPostedIt(t *testing.T) {
	run := updateRepo(t)
	id := newProject(t, run, "Release")

	asActor(t, "")
	t.Setenv("ROADY_SESSION_ID", "")
	wiring.SetProvenanceSurface(provenance.SurfaceCLI)
	run("project", "update", id, "--health", "on-track", "-m", "mine")
	if u := showProject(t, run, id).Update; u.By != "ana" || u.Agent != "" || u.SessionID != "" {
		t.Errorf("person = %+v", u)
	}

	// A session roady made up for this one command is not the caller's.
	asActor(t, "claude-code")
	t.Setenv("ROADY_SESSION_ID", "")
	wiring.SetProvenanceSurface(provenance.SurfaceCLI)
	out := run("project", "update", id, "--health", "on-track", "-m", "the agent's")
	if u := showProject(t, run, id).Update; u.Agent != "claude-code" || u.SessionID != "" {
		t.Errorf("agent without a session = %+v", u)
	}
	if !strings.Contains(out, "ana, with claude-code") || strings.Contains(out, "session") {
		t.Errorf("update = %s", out)
	}

	asActor(t, "claude-code")
	run("project", "update", id, "--health", "on-track", "-m", "with a session")
	if u := showProject(t, run, id).Update; u.SessionID != "session-7" {
		t.Errorf("named session = %+v", u)
	}
	if out := run("project", "show", id); !strings.Contains(out, "ana, with claude-code") || strings.Contains(out, "session-7") {
		t.Errorf("show = %s", out)
	}
}

// A merge of two branches puts both logs' entries into one file, in the order
// git chose. The newest by time counts, and none is lost.
func TestProjectUpdateNewestIsByTimeNotByLine(t *testing.T) {
	run := updateRepo(t)
	id := newProject(t, run, "Release")
	run("project", "update", id, "--health", "off-track", "-m", "older")
	run("project", "update", id, "--health", "on-track", "-m", "newer")
	raw, err := os.ReadFile(eventsPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	lines[len(lines)-1], lines[len(lines)-2] = lines[len(lines)-2], lines[len(lines)-1]
	if err := os.WriteFile(eventsPath, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := showProject(t, run, id)
	if p.Update.Text != "newer" || len(p.Earlier) != 1 || p.Earlier[0].Text != "older" {
		t.Fatalf("show = %+v", p)
	}
}

func TestStatusFiguresReportTheNewestUpdate(t *testing.T) {
	run := updateRepo(t)
	with, without := newProject(t, run, "With"), newProject(t, run, "Without")
	run("project", "update", with, "--health", "off-track", "-m", "Stuck.")
	var figures struct {
		Projects []struct {
			ID     string        `json:"id"`
			Update *postedUpdate `json:"update"`
			Age    *float64      `json:"update_age_hours"`
		} `json:"projects"`
		Unknown []struct{ Field, Reason string } `json:"unknown"`
	}
	out := run("status", "--figures", "--json")
	if err := json.Unmarshal([]byte(out), &figures); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, p := range figures.Projects {
		switch {
		case p.ID == with && (p.Update == nil || p.Update.Health != "off_track" || p.Update.Text != "Stuck." || p.Age == nil):
			t.Errorf("with = %+v", p)
		case p.ID == without && (p.Update != nil || p.Age != nil):
			t.Errorf("without = %+v", p)
		}
	}
	reasons := map[string]string{}
	for _, u := range figures.Unknown {
		reasons[u.Field] = u.Reason
	}
	for _, field := range []string{"update", "update_age_hours"} {
		if reasons["projects."+without+"."+field] != "no update" || reasons["projects."+with+"."+field] != "" {
			t.Errorf("unknown %s = %v", field, reasons)
		}
	}
}

func TestNoProjectNoWordOfUpdates(t *testing.T) {
	run := updateRepo(t)
	run("add", "Plain work")
	for _, args := range [][]string{{"status"}, {"status", "--json"}, {"next"}} {
		if out := strings.ToLower(run(args...)); strings.Contains(out, "update") || strings.Contains(out, "project update") {
			t.Errorf("%v = %s", args, out)
		}
	}
}

// Another computer's clock may be ahead. What was just posted is still the
// answer, and an age from the future is not made up.
func TestProjectUpdateWithAClockAhead(t *testing.T) {
	run := updateRepo(t)
	id := newProject(t, run, "Release")
	line := `{"id":"x2","timestamp":"2999-01-02T03:04:05Z","action":"project.update_posted","actor":"bo",` +
		`"metadata":{"project_id":"` + id + `","health":"off_track","text":"from ahead"}}` + "\n"
	raw, err := os.ReadFile(eventsPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(eventsPath, append(raw, line...), 0o600); err != nil {
		t.Fatal(err)
	}
	out := run("project", "update", id, "--health", "on-track", "-m", "mine")
	if !strings.Contains(out, "mine") || strings.Contains(out, "from ahead") || !strings.Contains(out, "unknown") {
		t.Errorf("update = %s", out)
	}
	if list := run("project", "list"); !strings.Contains(list, "dated after now") {
		t.Errorf("list = %s", list)
	}
}
