package cli

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

var (
	initiativeIDPattern = regexp.MustCompile(`initiative-[0-9a-f]{8}`)
	projectIDPattern    = regexp.MustCompile(`project-[0-9a-f]{8}`)
)

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=T", "-c", "user.email=t@example.com",
		"-c", "commit.gpgsign=false"}, args...)...) // #nosec G204 -- fixed test commands
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func mustRoady(t *testing.T, args ...string) string {
	t.Helper()
	out, err := roady(t, args...)
	if err != nil {
		t.Fatalf("roady %v: %v\n%s", args, err, out)
	}
	return out
}

// planRepo is a repository at dir with a plan, a project and one task in it.
func planRepo(t *testing.T, dir, origin, name string) (project, task string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "init", "-q")
	if origin != "" {
		gitIn(t, dir, "remote", "add", "origin", origin)
	}
	t.Chdir(dir)
	mustRoady(t, "init", "app")
	project = projectIDPattern.FindString(mustRoady(t, "project", "add", name, "--status", "planned"))
	mustRoady(t, "add", "Work on "+name, "--project", project)
	task = regexp.MustCompile(`task-[a-z0-9-]+`).FindString(mustRoady(t, "project", "show", project, "--json"))
	if project == "" || task == "" {
		t.Fatalf("no project or task: %q %q", project, task)
	}
	return project, task
}

// world is two repositories, a private and a public one, a place that is in no
// repository, and a data directory of its own.
type world struct {
	base, away, one, two, p1, p2, task1 string
}

func twoRepos(t *testing.T) world {
	t.Helper()
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("LOCALAPPDATA", data)
	t.Setenv("ROADY_USER", "tester")
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := world{base: base, away: filepath.Join(base, "away"), one: filepath.Join(base, "one"), two: filepath.Join(base, "two")}
	if err := os.Mkdir(w.away, 0o700); err != nil {
		t.Fatal(err)
	}
	w.p1, w.task1 = planRepo(t, w.one, "git@example.com:acme/private.git", "Server")
	w.p2, _ = planRepo(t, w.two, "https://user:s3cret@example.com/acme/public.git", "Client")
	t.Chdir(w.away)
	return w
}

func newInitiative(t *testing.T, name string) string {
	t.Helper()
	id := initiativeIDPattern.FindString(mustRoady(t, "initiative", "add", name, "--status", "active"))
	if id == "" {
		t.Fatal("no initiative id")
	}
	return id
}

// both is an initiative with the project of each repository.
func (w world) both(t *testing.T) string {
	t.Helper()
	id := newInitiative(t, "Secret push")
	mustRoady(t, "initiative", "edit", id, "--add-project", w.p1, "-C", w.one)
	mustRoady(t, "initiative", "edit", id, "--add-project", w.p2, "-C", w.two)
	return id
}

type shownInitiative struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Update *struct {
		Health   string `json:"health"`
		Projects []struct {
			Project string   `json:"project"`
			Done    []string `json:"done"`
		} `json:"projects"`
	} `json:"update"`
	Progress struct{ Done, Total int } `json:"progress"`
	Missing  int                       `json:"not_readable"`
	Projects []struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Readable bool   `json:"readable"`
		Path     string `json:"path"`
		Reason   string `json:"reason"`
		LastRead string `json:"last_read"`
		Progress *struct{ Done, Total int }
		Update   *struct{ Health string }
	} `json:"projects"`
}

func show(t *testing.T, id string) shownInitiative {
	t.Helper()
	var out shownInitiative
	text := mustRoady(t, "initiative", "show", id, "--json")
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	return out
}

func treeText(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		raw, err := os.ReadFile(path) // #nosec G304,G122 -- the test's own files
		b.WriteString(path + "\n")
		b.Write(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestInitiativeAcrossTwoRepositories(t *testing.T) {
	w := twoRepos(t)
	id := w.both(t)

	got := show(t, id)
	if got.Name != "Secret push" || got.Status != "active" || got.Update != nil || len(got.Projects) != 2 || got.Missing != 0 || got.Progress.Total != 2 {
		t.Fatalf("show = %+v", got)
	}
	text := mustRoady(t, "initiative", "show", id)
	for _, want := range []string{"no update", "Server", "Client", "0/2 done"} {
		if !strings.Contains(text, want) {
			t.Errorf("show lacks %q:\n%s", want, text)
		}
	}
	if list := mustRoady(t, "initiative", "list"); !strings.Contains(list, id) || !strings.Contains(list, "no update") {
		t.Errorf("list = %s", list)
	}

	// The first update says what happened since each project was added; the
	// next one only what happened after it.
	t.Chdir(w.one)
	mustRoady(t, "triage", "accept", w.task1, "--priority", "high", "--label", "feature")
	mustRoady(t, "plan", "approve")
	mustRoady(t, "task", "start", w.task1)
	mustRoady(t, "task", "complete", w.task1, "--evidence", "done")
	mustRoady(t, "project", "update", w.p1, "--health", "on-track", "-m", "Fine here.")
	t.Chdir(w.away)
	before := treeText(t, w.one) + treeText(t, w.two)
	out := mustRoady(t, "initiative", "update", id, "--health", "at-risk", "-m", "Client is behind.")
	if !strings.Contains(out, w.task1) || !strings.Contains(out, "At risk") {
		t.Errorf("update = %s", out)
	}
	mustRoady(t, "initiative", "update", id, "--health", "on-track", "-m", "Better.")
	got = show(t, id)
	if got.Update == nil || got.Update.Health != "on_track" || got.Progress.Done != 1 {
		t.Fatalf("show = %+v", got)
	}
	for _, p := range got.Update.Projects {
		if len(p.Done) != 0 {
			t.Errorf("told twice: %+v", p)
		}
	}
	for _, p := range got.Projects {
		if p.ID == w.p1 && (p.Update == nil || p.Update.Health != "on_track") {
			t.Errorf("health of the project = %+v", p.Update)
		}
		if p.ID == w.p2 && p.Update != nil {
			t.Errorf("client has no update, got %+v", p.Update)
		}
	}
	text = mustRoady(t, "initiative", "show", id)
	if !strings.Contains(text, "Client is behind.") {
		t.Errorf("the earlier update is gone:\n%s", text)
	}

	// Nothing was written into a repository, and nothing there names it.
	after := treeText(t, w.one) + treeText(t, w.two)
	if after != before {
		t.Error("an initiative command changed a repository")
	}
	for _, secret := range []string{id, "Secret push"} {
		if strings.Contains(after, secret) {
			t.Errorf("a repository names %q", secret)
		}
	}
	store := treeText(t, filepath.Join(os.Getenv("XDG_DATA_HOME"), "roady"))
	if strings.Contains(store, "s3cret") || strings.Contains(mustRoady(t, "initiative", "show", id, "--json"), "s3cret") {
		t.Error("the password of the remote is stored or shown")
	}
	for _, dir := range []string{w.one, w.two} {
		t.Chdir(dir)
		for _, args := range [][]string{{"status"}, {"next"}, {"project", "list"}, {"git", "suggest"}} {
			if out, _ := roady(t, args...); strings.Contains(out, "Secret push") || strings.Contains(out, id) {
				t.Errorf("roady %v names the initiative:\n%s", args, out)
			}
		}
	}
}

func TestInitiativeProjectNotReadable(t *testing.T) {
	w := twoRepos(t)
	id := w.both(t)
	mustRoady(t, "initiative", "update", id, "--health", "on-track", "-m", "Both fine.")

	if err := os.RemoveAll(w.two); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.one, ".roady", "plan.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := show(t, id)
	if got.Missing != 2 || got.Progress.Total != 0 {
		t.Fatalf("show = %+v", got)
	}
	for _, p := range got.Projects {
		if p.Readable || p.Progress != nil || p.Update != nil || p.LastRead == "" || p.Reason == "" || p.Name == "" {
			t.Errorf("not readable project = %+v", p)
		}
	}
	text := mustRoady(t, "initiative", "show", id)
	for _, want := range []string{"Server", "Client", "not readable here, last read on ", "2 of 2 projects are not readable here"} {
		if !strings.Contains(text, want) {
			t.Errorf("show lacks %q:\n%s", want, text)
		}
	}
	out := mustRoady(t, "initiative", "update", id, "--health", "off-track", "-m", "Blind.")
	if !strings.Contains(out, "unknown") {
		t.Errorf("facts should be unknown:\n%s", out)
	}
	// Taking out a project needs no checkout.
	mustRoady(t, "initiative", "edit", id, "--remove-project", w.p2)
	if got = show(t, id); len(got.Projects) != 1 {
		t.Errorf("projects = %+v", got.Projects)
	}
}

func TestInitiativeFindsARepository(t *testing.T) {
	t.Run("moved folder", func(t *testing.T) {
		w := twoRepos(t)
		id := w.both(t)
		moved := filepath.Join(w.base, "moved")
		if err := os.Rename(w.one, moved); err != nil {
			t.Fatal(err)
		}
		if got := show(t, id); got.Missing != 1 {
			t.Fatalf("missing = %d", got.Missing)
		}
		t.Chdir(moved) // a command run there finds it again
		if got := show(t, id); got.Missing != 0 {
			t.Fatalf("missing = %d", got.Missing)
		}
		t.Chdir(w.away)
		if got := show(t, id); got.Missing != 0 {
			t.Fatalf("not remembered: missing = %d", got.Missing)
		}
	})
	t.Run("another remote at the folder", func(t *testing.T) {
		w := twoRepos(t)
		id := w.both(t)
		gitIn(t, w.one, "remote", "set-url", "origin", "git@example.com:other/fork.git")
		if got := show(t, id); got.Missing != 1 {
			t.Fatalf("missing = %d", got.Missing)
		}
		gitIn(t, w.one, "remote", "set-url", "origin", "https://example.com/acme/private")
		if got := show(t, id); got.Missing != 0 {
			t.Fatalf("https and ssh are one repository: missing = %d", got.Missing)
		}
	})
	t.Run("no remote", func(t *testing.T) {
		w := twoRepos(t)
		lone := filepath.Join(w.base, "lone")
		project, _ := planRepo(t, lone, "", "Alone")
		t.Chdir(w.away)
		id := newInitiative(t, "Lone")
		mustRoady(t, "initiative", "edit", id, "--add-project", project, "-C", lone)
		if got := show(t, id); got.Missing != 0 {
			t.Fatalf("missing = %d", got.Missing)
		}
		moved := lone + "-moved"
		if err := os.Rename(lone, moved); err != nil {
			t.Fatal(err)
		}
		t.Chdir(moved) // without a remote roady cannot know it is the same one
		if got := show(t, id); got.Missing != 1 {
			t.Fatalf("missing = %d", got.Missing)
		}
		mustRoady(t, "initiative", "edit", id, "--add-project", project)
		if got := show(t, id); got.Missing != 0 || len(got.Projects) != 1 {
			t.Fatalf("show = %+v", got)
		}
	})
	t.Run("two clones", func(t *testing.T) {
		w := twoRepos(t)
		id := w.both(t)
		second := filepath.Join(w.base, "second")
		if err := os.CopyFS(second, os.DirFS(w.one)); err != nil {
			t.Fatal(err)
		}
		t.Chdir(second)
		mustRoady(t, "project", "edit", w.p1, "--name", "Server, second clone")
		t.Chdir(w.away)
		if got := show(t, id); got.Projects[0].Name != "Server" {
			t.Errorf("the clone it was added from counts: %+v", got.Projects[0])
		}
		mustRoady(t, "initiative", "edit", id, "--add-project", w.p1, "-C", second)
		if got := show(t, id); len(got.Projects) != 2 || got.Projects[0].Name != "Server, second clone" {
			t.Errorf("adding again switches the clone: %+v", got.Projects)
		}
	})
	t.Run("linked worktree", func(t *testing.T) {
		w := twoRepos(t)
		gitIn(t, w.one, "add", "-A")
		gitIn(t, w.one, "commit", "-qm", "plan")
		linked := filepath.Join(w.base, "linked")
		gitIn(t, w.one, "worktree", "add", "-q", linked)
		id := newInitiative(t, "Linked")
		mustRoady(t, "initiative", "edit", id, "--add-project", w.p1, "-C", linked)
		gitIn(t, w.one, "worktree", "remove", "--force", linked)
		if got := show(t, id); got.Missing != 0 {
			t.Errorf("the main checkout has it: %+v", got.Projects)
		}
	})
}

func TestInitiativeFieldsAndRefusals(t *testing.T) {
	w := twoRepos(t)
	if out := mustRoady(t, "initiative", "list"); !strings.Contains(out, "No initiatives") {
		t.Errorf("list = %s", out)
	}
	if made, _ := filepath.Glob(filepath.Join(os.Getenv("XDG_DATA_HOME"), "roady", "private", "*")); len(made) > 0 {
		t.Errorf("listing made %v", made)
	}
	id := newInitiative(t, "Same name")
	if other := newInitiative(t, "Same name"); other == id {
		t.Error("names may clash, ids may not")
	}
	mustRoady(t, "initiative", "edit", id, "--name", "New name", "--status", "completed", "--owner", "ana", "--target", "2027-02-01", "-d", "Why")
	text := mustRoady(t, "initiative", "show", id)
	for _, want := range []string{"New name", "Completed", "ana", "2027-02-01", "Why"} {
		if !strings.Contains(text, want) {
			t.Errorf("show lacks %q:\n%s", want, text)
		}
	}
	for _, args := range [][]string{
		{"initiative", "add", "x"},
		{"initiative", "add", "x", "--status", "backlog"},
		{"initiative", "add", " ", "--status", "active"},
		{"initiative", "edit", id, "--target", "soon"},
		{"initiative", "edit", "initiative-ffffffff", "--name", "x"},
		{"initiative", "edit", id, "--add-project", "project-ffffffff", "-C", w.one},
		{"initiative", "edit", id, "--add-project", w.task1, "-C", w.one},
		{"initiative", "edit", id, "--add-project", w.p1},
		{"initiative", "edit", id, "--remove-project", w.p1},
		{"initiative", "update", id, "--health", "great", "-m", "x"},
		{"initiative", "update", id, "--health", "on-track", "-m", " "},
		{"initiative", "show", "nothing"},
	} {
		if out, err := roady(t, args...); err == nil {
			t.Errorf("roady %v was accepted:\n%s", args, out)
		}
	}
}

// The figures name an initiative only when it is asked for.
func TestInitiativeFigures(t *testing.T) {
	w := twoRepos(t)
	id := w.both(t)
	t.Chdir(w.one)
	if out := mustRoady(t, "status", "--figures", "--json"); strings.Contains(out, id) || strings.Contains(out, "Secret push") {
		t.Errorf("figures name an initiative nobody asked for:\n%s", out)
	}
	if err := os.RemoveAll(w.two); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Initiatives []struct {
			ID, Name string
			Projects []struct {
				Project struct {
					ID    string
					Tasks map[string]int
				}
				Tasks []struct{ ID string }
			}
			NotReadable []struct {
				ID, Name string
				LastRead string `json:"last_read"`
				Reason   string
			} `json:"not_readable"`
		}
	}
	out := mustRoady(t, "status", "--figures", "--json", "--initiative", id)
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(got.Initiatives) != 1 || got.Initiatives[0].ID != id {
		t.Fatalf("figures = %s", out)
	}
	i := got.Initiatives[0]
	if len(i.Projects) != 1 || i.Projects[0].Project.ID != w.p1 || len(i.Projects[0].Tasks) != 1 ||
		len(i.NotReadable) != 1 || i.NotReadable[0].ID != w.p2 || i.NotReadable[0].LastRead == "" {
		t.Errorf("figures = %s", out)
	}
	for _, args := range [][]string{
		{"status", "--figures", "--json", "--initiative", "initiative-ffffffff"},
		{"status", "--initiative", id},
		{"status", "--figures", "--json", "--initiative", id, "--project", w.p1},
		{"status", "--figures", "--json", "--initiative", id, "--public"},
	} {
		if out, err := roady(t, args...); err == nil {
			t.Errorf("roady %v was accepted:\n%s", args, out)
		}
	}
}

// A fork has the same project ids. Taking one out must say which.
func TestInitiativeRemoveFromAFork(t *testing.T) {
	w := twoRepos(t)
	fork := filepath.Join(w.base, "fork")
	if err := os.CopyFS(fork, os.DirFS(w.one)); err != nil {
		t.Fatal(err)
	}
	gitIn(t, fork, "remote", "set-url", "origin", "git@example.com:other/fork.git")
	id := w.both(t)
	mustRoady(t, "initiative", "edit", id, "--add-project", w.p1, "-C", fork)
	if out, err := roady(t, "initiative", "edit", id, "--remove-project", w.p1); err == nil {
		t.Fatalf("removed without saying which:\n%s", out)
	}
	mustRoady(t, "initiative", "edit", id, "--remove-project", w.p1, "-C", fork)
	got := show(t, id)
	if len(got.Projects) != 2 || got.Projects[0].ID != w.p1 {
		t.Errorf("projects = %+v", got.Projects)
	}
}

// What another repository holds is text somebody else wrote.
func TestInitiativeCleansWhatItReads(t *testing.T) {
	w := twoRepos(t)
	id := w.both(t)
	const trick = `\u001b[2J\u202e`
	for _, name := range []string{"plan.json", "projects.json", "events.jsonl"} {
		for _, path := range []string{filepath.Join(w.one, ".roady", name), filepath.Join(w.one, ".git", "roady", ".roady", name)} {
			raw, err := os.ReadFile(path) // #nosec G304 -- the test's own files
			if err != nil {
				continue
			}
			changed := strings.ReplaceAll(string(raw), "Work on Server", "Work"+trick)
			if err := os.WriteFile(path, []byte(changed), 0o600); err != nil { // #nosec G703 -- the test's own files
				t.Fatal(err)
			}
		}
	}
	for _, args := range [][]string{
		{"initiative", "update", id, "--health", "on-track", "-m", "x"},
		{"initiative", "show", id},
		{"initiative", "show", id, "--json"},
		{"status", "--figures", "--json", "--initiative", id, "-C", w.two},
	} {
		if out := mustRoady(t, args...); strings.ContainsAny(out, "\x1b\u202e") || strings.Contains(out, `\u001b`) {
			t.Errorf("roady %v passes it on:\n%q", args, out)
		}
	}
	plan := filepath.Join(w.one, ".roady", "plan.json")
	raw, err := os.ReadFile(plan) // #nosec G304 -- the test's own file
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plan, []byte(strings.ReplaceAll(string(raw), "task-work-on-server", "task-"+trick)), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := show(t, id); got.Missing != 1 {
		t.Errorf("a task id with control characters was read: %+v", got)
	}
}

// Every string another checkout holds is somebody else's text, whichever way it
// leaves: list, show, JSON, an update and the figures.
func TestInitiativeCleansEveryStringOfAnotherCheckout(t *testing.T) {
	w := twoRepos(t)
	id := w.both(t)
	const (
		trick  = "\x1b[2J\u202e\u200f\u009b"
		issue  = "https://example.com/acme/private/issues/7"
		marked = "Zed" // shows that the text itself arrived
	)
	rewrite := func(name string, change func(string) string) {
		path := filepath.Join(w.one, ".roady", name)
		raw, err := os.ReadFile(path) // #nosec G304 -- the test's own files
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(change(string(raw))), 0o600); err != nil { // #nosec G703 -- the test's own files
			t.Fatal(err)
		}
	}
	raw, err := json.Marshal(map[string]any{
		"id": "crafted", "action": "project.update_posted", "actor": "by" + trick + marked,
		"timestamp": time.Now().Add(time.Second).Format(time.RFC3339Nano),
		"metadata": map[string]any{
			"project_id": w.p1, "health": "on_track", "text": "text" + trick + marked,
			"agent": "agent" + trick + marked, "surface": "mcp",
			"session_id": "session" + trick + marked, "session_given": true,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	rewrite("events.jsonl", func(s string) string { return s + string(raw) + "\n" })
	// The task is one imported from an issue, with a crafted link.
	fromIssue(t, w.one, issue+trick)
	clean := func(args ...string) string {
		t.Helper()
		out := mustRoady(t, args...)
		if strings.ContainsAny(out, "\x1b\u202e\u200f\u009b") || strings.Contains(out, `\u001b`) || strings.Contains(out, `\u009b`) {
			t.Errorf("roady %v passes it on:\n%q", args, out)
		}
		return out
	}
	clean("initiative", "list")
	clean("initiative", "list", "--json")
	clean("initiative", "show", id)
	if out := clean("initiative", "show", id, "--json"); !strings.Contains(out, marked) {
		t.Errorf("the crafted update was not read:\n%s", out)
	}
	clean("initiative", "update", id, "--health", "on-track", "-m", "x")
	clean("status", "--figures", "--json", "--initiative", id, "-C", w.two)
}

// A remote can write a direction mark as %E2%80%AE.
func TestInitiativeRefusesAHiddenCharacterInARemote(t *testing.T) {
	w := twoRepos(t)
	gitIn(t, w.one, "remote", "set-url", "origin", "https://example.com/acme/%E2%80%AEetavirp")
	id := newInitiative(t, "x")
	out, err := roady(t, "initiative", "edit", id, "--add-project", w.p1, "-C", w.one)
	if err == nil {
		t.Errorf("accepted:\n%s\n%q", out, mustRoady(t, "initiative", "show", id, "--json"))
	}
}

// fromIssue makes the first task of the plan in dir one imported from link.
func fromIssue(t *testing.T, dir, link string) {
	t.Helper()
	path := filepath.Join(dir, ".roady", "plan.json")
	raw, err := os.ReadFile(path) // #nosec G304 -- the test's own file
	if err != nil {
		t.Fatal(err)
	}
	var plan map[string]any
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatal(err)
	}
	task := plan["tasks"].([]any)[0].(map[string]any)
	task["origin"], task["source"] = "issue", map[string]any{"doc": link}
	if raw, err = json.Marshal(plan); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil { // #nosec G703 -- the test's own file
		t.Fatal(err)
	}
}

// The title of an imported task says that it is one, as in a project update.
func TestInitiativeUpdateSaysWhichTitlesAreImported(t *testing.T) {
	w := twoRepos(t)
	id := w.both(t)
	const issue = "https://example.com/acme/private/issues/7"
	fromIssue(t, w.one, issue)
	t.Chdir(w.one)
	mustRoady(t, "triage", "accept", w.task1, "--priority", "high", "--label", "feature")
	mustRoady(t, "plan", "approve")
	mustRoady(t, "task", "start", w.task1)
	mustRoady(t, "task", "complete", w.task1, "--evidence", "done")
	text := mustRoady(t, "initiative", "update", id, "--health", "on-track", "-m", "Done.")
	if !strings.Contains(text, "issue") {
		t.Errorf("the text does not say the title is an issue's:\n%s", text)
	}
	out := mustRoady(t, "initiative", "show", id, "--json")
	if !strings.Contains(out, `"titles_imported_from"`) || !strings.Contains(out, issue) {
		t.Errorf("show --json = %s", out)
	}
}

// A damaged clone stays the chosen one: the clone a command runs in does not
// take its place. Only a folder that is gone, or holds another repository, is
// followed by a new location.
func TestInitiativeDamagedCloneStaysChosen(t *testing.T) {
	plan := func(dir string) string { return filepath.Join(dir, ".roady", "plan.json") }
	for name, damage := range map[string]func(t *testing.T, dir string){
		"damaged plan": func(t *testing.T, dir string) {
			if err := os.WriteFile(plan(dir), []byte("{"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"no plan for now": func(t *testing.T, dir string) {
			if err := os.Rename(filepath.Join(dir, ".roady"), filepath.Join(dir, "aside")); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := twoRepos(t)
			id := w.both(t)
			second := filepath.Join(w.base, "second")
			if err := os.CopyFS(second, os.DirFS(w.one)); err != nil {
				t.Fatal(err)
			}
			damage(t, w.one)
			t.Chdir(second)
			p := show(t, id).Projects[0]
			if p.Readable || p.Reason == "" || p.Path != w.one {
				t.Errorf("project = %+v", p)
			}
		})
	}
	t.Run("another repository without a plan", func(t *testing.T) {
		w := twoRepos(t)
		id := w.both(t)
		second := filepath.Join(w.base, "second")
		if err := os.CopyFS(second, os.DirFS(w.one)); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(w.one); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(w.one, 0o700); err != nil {
			t.Fatal(err)
		}
		gitIn(t, w.one, "init", "-q")
		gitIn(t, w.one, "remote", "add", "origin", "git@example.com:other/thing.git")
		t.Chdir(second)
		if p := show(t, id).Projects[0]; !p.Readable || p.Path != second {
			t.Errorf("project = %+v", p)
		}
	})
}

// A fork has the same task ids, and its own titles.
func TestInitiativeTitlesArePerProject(t *testing.T) {
	w := twoRepos(t)
	fork := filepath.Join(w.base, "fork")
	if err := os.CopyFS(fork, os.DirFS(w.one)); err != nil {
		t.Fatal(err)
	}
	gitIn(t, fork, "remote", "set-url", "origin", "git@example.com:other/fork.git")
	id := newInitiative(t, "Forked")
	mustRoady(t, "initiative", "edit", id, "--add-project", w.p1, "-C", w.one)
	mustRoady(t, "initiative", "edit", id, "--add-project", w.p1, "-C", fork)
	for _, dir := range []string{w.one, fork} {
		t.Chdir(dir)
		if dir == fork {
			mustRoady(t, "edit", w.task1, "--title", "Forked work")
		}
		mustRoady(t, "triage", "accept", w.task1, "--priority", "high", "--label", "feature")
		mustRoady(t, "plan", "approve")
		mustRoady(t, "task", "start", w.task1)
		mustRoady(t, "task", "complete", w.task1, "--evidence", "done")
	}
	t.Chdir(w.away)
	text := mustRoady(t, "initiative", "update", id, "--health", "on-track", "-m", "Both.")
	for _, want := range []string{"Work on Server", "Forked work"} {
		if !strings.Contains(text, want) {
			t.Errorf("update lacks %q:\n%s", want, text)
		}
	}
	var got struct {
		Update struct {
			Projects []struct{ Titles map[string]string }
		}
	}
	if err := json.Unmarshal([]byte(mustRoady(t, "initiative", "show", id, "--json")), &got); err != nil {
		t.Fatal(err)
	}
	if p := got.Update.Projects; len(p) != 2 || p[0].Titles[w.task1] != "Work on Server" || p[1].Titles[w.task1] != "Forked work" {
		t.Errorf("titles = %+v", p)
	}
}

// What a reader wants first comes first, and projects with nothing new take
// one line.
func TestInitiativeShowReadsFromTheTop(t *testing.T) {
	w := twoRepos(t)
	id := w.both(t)
	out := mustRoady(t, "initiative", "update", id, "--health", "on-track", "-m", "Quiet week.")
	if !strings.Contains(out, "Nothing new: Server, Client\n") || strings.Contains(out, "Done: none") {
		t.Errorf("update = %s", out)
	}
	text := mustRoady(t, "initiative", "show", id)
	at := -1
	for _, want := range []string{"Secret push (", "Quiet week.", "\nProjects\n", "Nothing new: Server, Client"} {
		next := strings.Index(text, want)
		if next <= at {
			t.Fatalf("%q is missing or too early:\n%s", want, text)
		}
		at = next
	}
	// What is unknown stays spelled out for each project.
	if err := os.RemoveAll(w.two); err != nil {
		t.Fatal(err)
	}
	out = mustRoady(t, "initiative", "update", id, "--health", "on-track", "-m", "One is gone.")
	for _, want := range []string{"Nothing new: Server\n", "Client (" + w.p2 + ")\n", "unknown, not readable here"} {
		if !strings.Contains(out, want) {
			t.Errorf("update lacks %q:\n%s", want, out)
		}
	}
}

// A repository whose remote changed is added again as the same project: what
// was told before is not told again, and the stored update stays as it was.
func TestInitiativeKeepsAProjectThroughANewRemote(t *testing.T) {
	w := twoRepos(t)
	id := w.both(t)
	t.Chdir(w.one)
	mustRoady(t, "triage", "accept", w.task1, "--priority", "high", "--label", "feature")
	mustRoady(t, "plan", "approve")
	mustRoady(t, "task", "start", w.task1)
	mustRoady(t, "task", "complete", w.task1, "--evidence", "done")
	t.Chdir(w.away)
	if out := mustRoady(t, "initiative", "update", id, "--health", "on-track", "-m", "One."); !strings.Contains(out, w.task1) {
		t.Fatalf("update = %s", out)
	}
	for _, remote := range []string{"git@example.com:new/home.git", "git@example.com:newer/home.git"} {
		gitIn(t, w.one, "remote", "set-url", "origin", remote)
		mustRoady(t, "initiative", "edit", id, "--add-project", w.p1, "-C", w.one)
		if out := mustRoady(t, "initiative", "update", id, "--health", "on-track", "-m", "Moved."); strings.Contains(out, w.task1) {
			t.Errorf("after %s the task is reported again:\n%s", remote, out)
		}
	}
	got := show(t, id)
	if len(got.Projects) != 2 || got.Missing != 0 {
		t.Errorf("projects = %+v", got.Projects)
	}
	var shown struct {
		Earlier []struct {
			Projects []struct {
				Remote string
				Done   []string
				Titles map[string]string
			}
		} `json:"earlier_updates"`
	}
	if err := json.Unmarshal([]byte(mustRoady(t, "initiative", "show", id, "--json")), &shown); err != nil {
		t.Fatal(err)
	}
	first := shown.Earlier[len(shown.Earlier)-1].Projects[0]
	if first.Remote != "example.com/acme/private" || len(first.Done) != 1 || first.Titles[w.task1] != "Work on Server" {
		t.Errorf("the first update = %+v", first)
	}
}
