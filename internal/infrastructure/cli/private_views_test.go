package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/felixgeelhaar/roady/internal/infrastructure/wiring"
)

// privateAndPublic has one task of each kind, both ready to start, and one of
// each in triage.
func privateAndPublic(t *testing.T, privatePriority string) (dir, private, waiting string) {
	t.Helper()
	dir = privateProject(t)
	private = newPrivate(t, "Hidden work", "--priority", privatePriority, "--label", "bug", "--accept")
	waiting = newPrivate(t, "Hidden question")
	for _, args := range [][]string{
		{"add", "Public work", "--priority", "medium", "--label", "bug", "--accept"}, {"add", "Public question"},
	} {
		if out, err := roady(t, args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	return dir, private, waiting
}

func run(t *testing.T, args ...string) string {
	t.Helper()
	out, err := roady(t, args...)
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return out
}

func TestEveryViewShowsPrivateTasksToPeople(t *testing.T) {
	_, private, waiting := privateAndPublic(t, "high")
	for name, want := range map[string]string{
		"status": "Hidden work (private)", "status --ready": "Hidden work (private)", "next": private + " [todo, high] Hidden work (private)",
		"triage": waiting, "triage list": "Hidden question (private)", "task ready": "Hidden work (private)", "task unassigned": "Hidden work (private)",
	} {
		args := strings.Fields(name)
		if out := run(t, args...); !strings.Contains(out, want) {
			t.Errorf("%s does not have %q:\n%s", name, want, out)
		}
		if out := run(t, append(args, "--public")...); strings.Contains(out, "idden") || strings.Contains(out, "private-") {
			t.Errorf("%s --public:\n%s", name, out)
		}
	}
}

// What comes after the first task is the best of the rest, private or not.
func TestNextKeepsTheOrderBehindTheFirst(t *testing.T) {
	_, private, _ := privateAndPublic(t, "medium")
	run(t, "edit", "task-public-work", "--priority", "high")
	run(t, "add", "Public trifle", "--priority", "low", "--label", "bug", "--accept", "--due", "2027-01-01")
	if out := run(t, "next"); !strings.Contains(out, "task-public-work [") || !strings.Contains(out, "Then: "+private+" — Hidden work (private)") {
		t.Errorf("by priority:\n%s", out)
	}
	if out := run(t, "next", "--json", "--private"); strings.Count(out, `"private": true`) != 1 {
		t.Errorf("the mark of what comes next:\n%s", out)
	}
	if out := run(t, "next", "--sort-due"); !strings.Contains(out, "task-public-trifle [") || !strings.Contains(out, "Then: task-public-work") {
		t.Errorf("by deadline:\n%s", out)
	}
}

func TestStatusLimitsPrivateTasksTheSameWay(t *testing.T) {
	_, waiting, _ := privateAndPublic(t, "high")
	run(t, "task", "start", waiting)
	text, asked := run(t, "status", "--limit", "1"), run(t, "status", "--limit", "1", "--json", "--private")
	if strings.Contains(text, "Hidden work") != strings.Contains(asked, "Hidden work") || strings.Contains(text, "Hidden question") == strings.Contains(text, "Hidden work") {
		t.Errorf("text:\n%s\nJSON:\n%s", text, asked)
	}
	if out, err := roady(t, "status", "--snapshot", "--json", "--private"); err == nil {
		t.Errorf("a snapshot has no private tasks, and did not say so:\n%s", out)
	}
}

// The figures are the project's, in the text too.
func TestPrivateTasksAreNotInTheFigures(t *testing.T) {
	privateAndPublic(t, "high")
	with, without := run(t, "status"), run(t, "status", "--public")
	figures := func(out string) string { head, _, _ := strings.Cut(out, "Task Overview"); return head }
	if figures(with) != figures(without) || !strings.Contains(with, "Plan tasks: 2") {
		t.Errorf("with:\n%s\nwithout:\n%s", with, without)
	}
}

func TestEveryJSONSaysWhatItLeavesOut(t *testing.T) {
	_, private, waiting := privateAndPublic(t, "high")
	for name, tc := range map[string]struct {
		out int
		id  string
	}{"status": {2, private}, "status --ready": {1, private}, "status --limit 1": {2, waiting}, "next": {2, private}, "triage": {1, waiting}} {
		args := append(strings.Fields(name), "--json")
		var got struct {
			LeftOut int `json:"private_left_out"`
		}
		out := run(t, args...)
		if err := json.Unmarshal([]byte(out), &got); err != nil || got.LeftOut != tc.out || strings.Contains(out, "idden") || strings.Contains(out, "private-") {
			t.Errorf("%s: %v, want %d left out\n%s", name, err, tc.out, out)
		}
		asked := run(t, append(args, "--private")...)
		if !strings.Contains(asked, tc.id) || !strings.Contains(asked, `"private": true`) || strings.Contains(asked, "private_left_out") {
			t.Errorf("%s --private:\n%s", name, asked)
		}
		if none := run(t, append(args, "--public")...); strings.Contains(none, "private") {
			t.Errorf("%s --public:\n%s", name, none)
		}
	}
	var notes bytes.Buffer
	RootCmd.SetErr(&notes)
	defer RootCmd.SetErr(nil)
	if out := run(t, "task", "ready", "--json"); strings.Contains(out, "idden") || !strings.Contains(notes.String(), "1 private task left out") {
		t.Errorf("ready: %q\n%s", notes.String(), out)
	}
}

func TestNextOnAPrivateTask(t *testing.T) {
	dir, private, _ := privateAndPublic(t, "low")
	// The more important one first, whichever it is.
	if out := run(t, "next"); !strings.Contains(out, "task-public-work [todo, medium]") {
		t.Errorf("a low private task went first:\n%s", out)
	}
	// Nobody asked for what a hook tells an agent: it suggests no private task.
	run(t, "edit", private, "--priority", "high")
	if out := run(t, "hook", "session-start"); strings.Contains(out, "private-") || strings.Contains(out, "idden") || !strings.Contains(out, "task-public-work") {
		t.Errorf("the brief an agent gets before:\n%s", out)
	}
	run(t, "edit", private, "--priority", "low")
	run(t, "task", "start", private)
	out := run(t, "next")
	if !strings.HasPrefix(out, "Roady — current task\n"+private) || !strings.Contains(out, "Then: task-public-work") ||
		!strings.Contains(out, "keep its id, title and text out of commits, branches and pull requests") || strings.Contains(out, "[roady:") {
		t.Errorf("on a private task:\n%s", out)
	}
	if out := run(t, "hook", "session-start"); !strings.Contains(out, private) || strings.Contains(out, "[roady:") {
		t.Errorf("the brief an agent gets:\n%s", out)
	}
	if out := run(t, "next", "--json", "--private"); strings.Count(out, `"private": true`) != 1 {
		t.Errorf("the mark as JSON:\n%s", out)
	}
	run(t, "task", "start", "task-public-work")
	if out := run(t, "next", "--json", "--private"); strings.Count(out, `"private": true`) != 1 {
		t.Errorf("the mark of what is also in progress:\n%s", out)
	}
	if out := run(t, "next"); !strings.HasPrefix(out, "Roady — current task\ntask-public-work") || !strings.Contains(out, "Also in progress for you: "+private) {
		t.Errorf("on both:\n%s", out)
	}
	nothingNames(t, dir, private, "Hidden work", "Hidden question")
}

// A store that cannot be read costs one line, unless private tasks are asked for.
func TestViewsWithoutTheStore(t *testing.T) {
	dir, _, _ := privateAndPublic(t, "high")
	if err := os.WriteFile(filepath.Join(dir, ".git", "roady", ".roady", "private"), []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"status", "next", "triage", "task ready"} {
		var notes bytes.Buffer
		RootCmd.SetErr(&notes)
		out := run(t, strings.Fields(name)...)
		if !strings.Contains(out, "Public") || strings.Count(notes.String(), "Private tasks are left out") != 1 {
			t.Errorf("%s: %q\n%s", name, notes.String(), out)
		}
		if out, err := roady(t, append(strings.Fields(name), "--json", "--private")...); err == nil {
			t.Errorf("%s --json --private went through:\n%s", name, out)
		}
		RootCmd.SetErr(nil)
	}
}

// Every brief renews the claims of whoever asks, also one that only counts.
func TestJSONBriefRenewsThePrivateClaim(t *testing.T) {
	_, private, _ := privateAndPublic(t, "high")
	run(t, "task", "start", private)
	lease := func() time.Time {
		root, _ := os.Getwd()
		ws, err := wiring.NewPlanStore(root).Private()
		if err != nil {
			t.Fatal(err)
		}
		state, err := ws.Repo.LoadState()
		if err != nil || state.TaskStates[private].Lease == nil {
			t.Fatalf("%v %+v", err, state)
		}
		return state.TaskStates[private].Lease.ExpiresAt
	}
	root, _ := os.Getwd()
	ws, err := wiring.NewPlanStore(root).Private()
	if err != nil {
		t.Fatal(err)
	}
	state, err := ws.Repo.LoadState()
	if err != nil {
		t.Fatal(err)
	}
	state.TaskStates[private].Lease.ExpiresAt = time.Now().Add(time.Minute)
	if err := ws.Repo.SaveState(state); err != nil {
		t.Fatal(err)
	}
	before := lease()
	run(t, "next", "--json")
	if !lease().After(before) {
		t.Errorf("not renewed: %v", lease())
	}
}

func TestStatusRefusesAnUnknownLabelWithoutAPlan(t *testing.T) {
	dir := privateProject(t)
	newPrivate(t, "Hidden work", "--label", "bug")
	if out, err := roady(t, "status", "--label", "no-such-label"); err == nil {
		t.Errorf("went through:\n%s", out)
	}
	if err := os.Remove(filepath.Join(dir, ".roady", "spec.yaml")); err != nil {
		t.Fatal(err)
	}
	if out := run(t, "status"); !strings.Contains(out, "Hidden work (private)") {
		t.Errorf("without a spec:\n%s", out)
	}
	if out := run(t, "status", "--json"); !strings.Contains(out, `"private_left_out": 1`) {
		t.Errorf("without a spec, as JSON:\n%s", out)
	}
}

// A label only public tasks carry matches no private one, and is no error.
func TestStatusWithALabelOfPublicTasksOnly(t *testing.T) {
	dir, _, _ := privateAndPublic(t, "high")
	path := filepath.Join(dir, ".roady", "tasks.json")
	raw, err := os.ReadFile(path) // #nosec G304 -- the test's own project
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(raw), `"labels":["Bug"]`, `"labels":["Bug","stray"]`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	var notes bytes.Buffer
	RootCmd.SetErr(&notes)
	defer RootCmd.SetErr(nil)
	if out := run(t, "status", "--label", "stray"); !strings.Contains(out, "Public work") || strings.Contains(out, "idden") || notes.Len() > 0 {
		t.Errorf("%q\n%s", notes.String(), out)
	}
	if out := run(t, "status", "--no-label", "stray"); strings.Contains(out, "Public work") || !strings.Contains(out, "Hidden work") || notes.Len() > 0 {
		t.Errorf("--no-label: %q\n%s", notes.String(), out)
	}
}

// A project whose only tasks are private is not an empty project.
func TestViewsWithoutAPublicPlan(t *testing.T) {
	privateProject(t)
	private := newPrivate(t, "Hidden work", "--priority", "high", "--label", "bug", "--accept")
	for _, name := range []string{"status", "next", "task ready"} {
		if out := run(t, strings.Fields(name)...); !strings.Contains(out, "Hidden work (private)") {
			t.Errorf("%s:\n%s", name, out)
		}
	}
	if out := run(t, "next"); !strings.Contains(out, private) {
		t.Errorf("next:\n%s", out)
	}
	if out, err := roady(t, "status", "--snapshot", "--json", "--private"); err == nil {
		t.Errorf("snapshot:\n%s", out)
	}
	if out := run(t, "status", "--snapshot"); strings.Contains(out, "idden") {
		t.Errorf("snapshot as text:\n%s", out)
	}
	run(t, "add", "Hidden end", "--private", "--priority", "high", "--label", "bug", "--accept", "--after", private)
	run(t, "task", "start", private)
	run(t, "task", "complete", private)
	if out := run(t, "next", "--json", "--private"); strings.Count(out, `"private": true`) != 2 {
		t.Errorf("a task and what it waited for:\n%s", out)
	}
	run(t, "add", "Public question")
	if out := run(t, "status", "--ready"); strings.Contains(out, "No tasks match") {
		t.Errorf("one does:\n%s", out)
	}
}
