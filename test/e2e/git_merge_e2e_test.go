package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// checkout is a working copy with roady in it, used through the real binary
// and real git.
type checkout struct {
	t    *testing.T
	dir  string
	user string
}

func newCheckout(t *testing.T) checkout {
	t.Helper()
	t.Parallel() // each has a repository of its own
	c := checkout{t, filepath.Join(t.TempDir(), "repo"), "ana"}
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	c.git("init", "-q", "-b", "main")
	c.roady("init", "pilot", "--non-interactive", "--template", "minimal")
	c.add("Base one", "base-one")
	c.add("Base two", "base-two")
	c.commit("start")
	return c
}

func (c checkout) run(name string, args ...string) (string, error) {
	args, id := named(args)
	cmd := exec.Command(name, args...)
	cmd.Dir = c.dir
	cmd.Env = append(os.Environ(), "ROADY_USER="+c.user, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME="+c.user, "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME="+c.user, "GIT_COMMITTER_EMAIL=t@example.com", "GIT_EDITOR=true")
	cmd.Env = append(cmd.Env, id...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (c checkout) git(args ...string) string {
	c.t.Helper()
	out, err := c.run("git", args...)
	if err != nil {
		c.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return out
}

func (c checkout) roady(args ...string) string {
	c.t.Helper()
	out, err := c.run(builtRoady, args...)
	if err != nil {
		c.t.Fatalf("roady %v: %v\n%s", args, err, out)
	}
	return out
}

func (c checkout) add(title, id string) {
	c.t.Helper()
	c.roady("add", title, "--id", id, "-p", "medium", "--label", "bug", "--accept")
}

func (c checkout) commit(msg string) {
	c.t.Helper()
	c.git("add", "-A")
	c.git("commit", "-q", "-m", msg)
}

// stops merges and expects git to give up.
func (c checkout) stops(args ...string) {
	c.t.Helper()
	if out, err := c.run("git", args...); err == nil {
		c.t.Fatalf("git %v did not conflict, so this proves nothing:\n%s", args, out)
	}
}

func (c checkout) has(want ...string) {
	c.t.Helper()
	list := c.roady("task", "list")
	for _, id := range want {
		if !strings.Contains(list, id) {
			c.t.Errorf("%s is gone:\n%s", id, list)
		}
	}
	if left := c.git("diff", "--name-only", "--diff-filter=U"); left != "" {
		c.t.Errorf("still unmerged: %s", left)
	}
	if out := c.roady("audit", "verify", "--baseline", "HEAD"); strings.Contains(strings.ToLower(out), "violation") {
		c.t.Errorf("audit log: %s", out)
	}
}

func TestMergeBranchesThatBothAddTasks(t *testing.T) {
	c := newCheckout(t)
	c.git("switch", "-q", "-c", "topic")
	c.add("Topic work", "topic-task")
	c.roady("edit", "base-one", "--title", "Base one, renamed")
	c.commit("topic")
	c.git("switch", "-q", "main")
	c.add("Main work", "main-task")
	c.roady("edit", "base-one", "-p", "high")
	c.commit("main")

	c.stops("merge", "topic")
	if out := c.roady("git", "resolve"); !strings.Contains(out, "Merged and staged") {
		t.Errorf("%s", out)
	}
	c.has("topic-task", "main-task", "base-two")
	if out := c.roady("task", "list"); !strings.Contains(out, "Base one, renamed") {
		t.Errorf("their title is gone:\n%s", out)
	}
	c.git("commit", "-q", "--no-edit")
	c.roady("task", "start", "topic-task")
}

func TestMergeAsksWhenBothChangedTheSame(t *testing.T) {
	c := newCheckout(t)
	c.git("switch", "-q", "-c", "topic")
	c.roady("edit", "base-one", "--title", "Their title")
	c.commit("topic")
	c.git("switch", "-q", "main")
	c.roady("edit", "base-one", "--title", "Our title")
	c.commit("main")

	c.stops("merge", "topic")
	before, _ := os.ReadFile(filepath.Join(c.dir, ".roady", "plan.json"))
	out, err := c.run(builtRoady, "git", "resolve")
	if err == nil || !strings.Contains(out, "Our title") || !strings.Contains(out, "Their title") {
		t.Errorf("want both titles and a refusal: %v\n%s", err, out)
	}
	if after, _ := os.ReadFile(filepath.Join(c.dir, ".roady", "plan.json")); string(after) != string(before) {
		t.Error("written although nobody decided")
	}
	c.roady("git", "resolve", "--prefer", "theirs")
	c.has("base-one")
	if out := c.roady("task", "list"); !strings.Contains(out, "Their title") {
		t.Errorf("%s", out)
	}
}

// After a squash merge git no longer knows what the branch already has.
func TestMergeAfterASquash(t *testing.T) {
	c := newCheckout(t)
	c.git("switch", "-q", "-c", "topic")
	c.add("First", "first")
	c.commit("first")
	c.git("switch", "-q", "main")
	c.git("merge", "-q", "--squash", "topic")
	c.git("commit", "-q", "-m", "first (#1)")
	c.git("switch", "-q", "topic")
	c.add("Second", "second")
	c.commit("second")
	c.git("switch", "-q", "main")
	c.add("Third", "third")
	c.commit("third")

	c.stops("merge", "topic")
	c.roady("git", "resolve")
	c.has("first", "second", "third")
	if n := strings.Count(c.roady("task", "list"), "first"); n != 1 {
		t.Errorf("first is there %d times", n)
	}
}

func TestMergeWorktrees(t *testing.T) {
	c := newCheckout(t)
	other := checkout{t, filepath.Join(filepath.Dir(c.dir), "other"), "ben"}
	c.git("worktree", "add", "-q", "-b", "topic", other.dir)

	c.roady("task", "start", "base-one")
	other.roady("task", "start", "base-two")
	if out, err := other.run(builtRoady, "task", "start", "base-one"); err == nil {
		t.Errorf("both work on base-one:\n%s", out)
	}
	c.roady("task", "complete", "base-one")
	c.add("Main work", "main-task")
	c.commit("main")
	other.roady("task", "complete", "base-two")
	other.add("Topic work", "topic-task")
	other.commit("topic")

	c.stops("merge", "topic")
	c.roady("git", "resolve")
	c.has("main-task", "topic-task")
	if out := c.roady("task", "list", "--status", "done"); !strings.Contains(out, "base-one") || !strings.Contains(out, "base-two") {
		t.Errorf("finished work is open again:\n%s", out)
	}
}

func TestMergeClones(t *testing.T) {
	c := newCheckout(t)
	other := checkout{t, filepath.Join(filepath.Dir(c.dir), "clone"), "ben"}
	c.git("clone", "-q", c.dir, other.dir)

	other.roady("task", "start", "base-two")
	other.roady("task", "complete", "base-two")
	other.roady("task", "start", "base-one")
	other.commit("clone")
	c.roady("task", "start", "base-one")
	c.roady("task", "complete", "base-one")
	c.commit("main")

	c.git("fetch", "-q", other.dir, "main")
	c.stops("merge", "FETCH_HEAD")
	// Both worked on base-one, and only a person knows which counts.
	if out, err := c.run(builtRoady, "git", "resolve"); err == nil || !strings.Contains(out, `base-one, state: ours "done", theirs "in_progress"`) || strings.Contains(out, "base-two") {
		t.Errorf("%v\n%s", err, out)
	}
	c.roady("git", "resolve", "--prefer", "ours")
	c.has("base-one")
	if out := c.roady("task", "list", "--status", "done"); !strings.Contains(out, "base-one") || !strings.Contains(out, "base-two") {
		t.Errorf("finished work is open again:\n%s", out)
	}
}

// Two people take over the same new work, as an import of the same issues does.
// They agree on everything but the moment, so nobody has to decide.
func TestMergeTheSameNewTask(t *testing.T) {
	c := newCheckout(t)
	other := checkout{t, filepath.Join(filepath.Dir(c.dir), "clone"), "ben"}
	c.git("clone", "-q", c.dir, other.dir)
	for _, side := range []checkout{other, c} {
		side.roady("add", "New work", "--id", "task-gh-1")
		side.commit("take over")
		time.Sleep(10 * time.Millisecond)
	}
	c.git("fetch", "-q", other.dir, "main")
	c.stops("merge", "FETCH_HEAD")
	if out := c.roady("git", "resolve"); !strings.Contains(out, "Merged and staged") {
		t.Errorf("%s", out)
	}
	c.has("task-gh-1", "base-one")
	c.commit("merged")

	// One branch accepts it, while the other goes on without knowing.
	c.git("switch", "-qc", "topic")
	c.roady("triage", "accept", "task-gh-1", "-p", "high", "--label", "bug")
	c.commit("accept")
	c.git("switch", "-q", "main")
	c.add("Main work", "main-work")
	c.roady("add", "Main question", "--id", "main-question")
	c.commit("main")
	c.stops("merge", "topic")
	c.roady("git", "resolve")
	c.has("task-gh-1", "main-work", "main-question")
	c.roady("task", "start", "task-gh-1")
	if out, err := c.run(builtRoady, "task", "start", "main-question"); err == nil {
		t.Errorf("started a task nobody accepted:\n%s", out)
	}
}

// A pull without a conflict does not reach the state the worktrees share. The
// log has the other clone's work, and a rebuild brings it in.
func TestPullFromACloneAndRebuild(t *testing.T) {
	c := newCheckout(t)
	c.roady("task", "start", "base-one") // the shared state exists from here on
	c.commit("started")
	other := checkout{t, filepath.Join(filepath.Dir(c.dir), "clone"), "ben"}
	c.git("clone", "-q", c.dir, other.dir)
	other.roady("task", "start", "base-two")
	other.roady("task", "complete", "base-two")
	other.commit("clone")

	c.git("fetch", "-q", other.dir, "main")
	c.git("merge", "-q", "--ff-only", "FETCH_HEAD")
	c.roady("state", "rebuild")
	if out := c.roady("task", "list", "--status", "done"); !strings.Contains(out, "base-two") {
		t.Errorf("the other clone finished base-two, and nothing says so:\n%s", out)
	}
	if out := c.roady("task", "list", "--status", "in_progress"); !strings.Contains(out, "base-one") {
		t.Errorf("our own claim is gone:\n%s", out)
	}
}

func TestRebaseStopsAndResolves(t *testing.T) {
	c := newCheckout(t)
	c.git("switch", "-q", "-c", "topic")
	c.add("Topic work", "topic-task")
	c.commit("topic")
	c.git("switch", "-q", "main")
	c.add("Main work", "main-task")
	c.commit("main")
	c.git("switch", "-q", "topic")
	c.stops("rebase", "main")
	c.roady("git", "resolve")
	c.git("rebase", "--continue")
	c.has("topic-task", "main-task")
}

// settled expects nothing of roady's left to commit but the merge itself.
func (c checkout) settled(files ...string) {
	c.t.Helper()
	if out := c.git("diff", "--name-only"); out != "" {
		c.t.Errorf("written but not staged:\n%s", out)
	}
	for _, f := range files {
		raw, err := os.ReadFile(filepath.Join(c.dir, ".roady", f))
		if err != nil || strings.Contains(string(raw), "<<<<<<<") {
			c.t.Errorf("%s: %v\n%s", f, err, raw)
		}
	}
}

// A file one side deleted looks resolved, as git leaves no marker in it.
func TestResolveAsksAboutADeletedFile(t *testing.T) {
	c := newCheckout(t)
	c.git("switch", "-qc", "topic")
	c.git("rm", "-q", ".roady/tasks.json")
	c.git("commit", "-qm", "delete")
	c.git("switch", "-q", "main")
	c.roady("edit", "base-one", "--priority", "high", "--label", "feature")
	c.commit("change")
	c.stops("merge", "topic")
	if out, err := c.run(builtRoady, "git", "resolve"); err == nil || !strings.Contains(out, "tasks.json was deleted on one side") {
		t.Errorf("%v\n%s", err, out)
	}
	if left := c.git("diff", "--name-only", "--diff-filter=U"); !strings.Contains(left, "tasks.json") {
		t.Error("the deletion was settled without a word")
	}
}

// Only the labels disagree, so only tasks.json stops. plan.json is written all
// the same, and both are in the merge.
func TestResolveStagesEverythingItWrites(t *testing.T) {
	c := newCheckout(t)
	c.git("switch", "-qc", "topic")
	c.roady("edit", "base-one", "--label", "feature")
	c.commit("feature")
	c.git("switch", "-q", "main")
	c.roady("edit", "base-one", "--label", "security")
	c.commit("security")
	c.stops("merge", "topic")
	c.roady("git", "resolve", "--prefer", "theirs")
	c.settled("plan.json", "tasks.json", "state.json", "events.jsonl")
	if out := c.roady("task", "list"); !strings.Contains(out, "{Feature}") {
		t.Errorf("%s", out)
	}
}

// What is recorded between the stop and the resolve stays, and so does a line
// that was there twice before: the audit has to report it.
func TestResolveLosesNoEvent(t *testing.T) {
	c := newCheckout(t)
	log := filepath.Join(c.dir, ".roady", "events.jsonl")
	c.git("rm", "-q", "--cached", "--ignore-unmatch", ".gitattributes")
	if err := os.WriteFile(filepath.Join(c.dir, ".gitattributes"), []byte(".roady/events.jsonl merge=text\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.commit("merge the log by line")
	c.git("switch", "-qc", "topic")
	c.add("Topic", "topic-work")
	c.commit("topic")
	c.git("switch", "-q", "main")
	c.add("Main", "main-work")
	c.commit("main")
	c.stops("merge", "topic")
	late := `{"id":"late-event","type":"note","action":"note","actor":"ben","timestamp":"2026-12-28T00:00:00Z"}`
	f, err := os.OpenFile(log, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(late + "\n"); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	c.roady("git", "resolve")
	c.settled("plan.json", "events.jsonl")
	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{late, "topic-work", "main-work"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("%s is not in the log", want)
		}
	}
}

// Done means the check passed. A check the other side changed did not.
func TestResolveReopensWorkWhoseCheckChanged(t *testing.T) {
	c := newCheckout(t)
	other := checkout{t, filepath.Join(filepath.Dir(c.dir), "clone"), "ben"}
	c.git("clone", "-q", c.dir, other.dir)
	other.roady("edit", "base-one", "--check-run", "false")
	other.add("Ben", "ben-work")
	other.commit("another check")
	c.roady("task", "start", "base-one")
	c.roady("task", "complete", "base-one")
	c.add("Ana", "ana-work")
	c.commit("done")
	c.git("fetch", "-q", other.dir, "main")
	c.stops("merge", "FETCH_HEAD")
	if out, err := c.run(builtRoady, "git", "resolve"); err == nil || !strings.Contains(out, "check of finished work") {
		t.Fatalf("%v\n%s", err, out)
	}
	if out := c.roady("git", "resolve", "--prefer", "theirs"); !strings.Contains(out, "Open again, because their check changed: base-one") {
		t.Errorf("%s", out)
	}
	c.settled("plan.json", "state.json")
	if out := c.roady("task", "list", "--status", "done"); strings.Contains(out, "base-one") {
		t.Errorf("done with a check it never passed:\n%s", out)
	}
	c.roady("state", "rebuild")
	if out := c.roady("task", "list", "--status", "done"); strings.Contains(out, "base-one") {
		t.Errorf("done again after a rebuild:\n%s", out)
	}
}

// One side removed the task, the other changed only its labels: git merges
// tasks.json by itself, and the change must not vanish with the task.
func TestResolveSeesAChangeInTheOtherFile(t *testing.T) {
	c := newCheckout(t)
	path := filepath.Join(c.dir, ".roady", "plan.json")
	c.git("switch", "-qc", "topic")
	c.roady("edit", "base-one", "--label", "feature")
	c.commit("label")
	c.git("switch", "-q", "main")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var plan map[string]any
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatal(err)
	}
	plan["tasks"] = plan["tasks"].([]any)[1:]
	plan["version"] = plan["version"].(float64) + 5
	if raw, err = json.MarshalIndent(plan, "", "  "); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	c.commit("remove a task")
	c.stops("merge", "topic")
	out, err := c.run(builtRoady, "git", "resolve")
	if err == nil || !strings.Contains(out, "base-one, removed") {
		t.Errorf("%v\n%s", err, out)
	}
}

// Without markers in the file somebody may have settled it, or git may not
// merge the text at all. Neither goes through unseen.
func TestResolveWithoutMarkers(t *testing.T) {
	sides := func(t *testing.T, attributes string) checkout {
		t.Helper()
		c := newCheckout(t)
		if err := os.WriteFile(filepath.Join(c.dir, ".gitattributes"), []byte(attributes), 0o600); err != nil {
			t.Fatal(err)
		}
		c.commit("attributes")
		c.git("switch", "-qc", "topic")
		c.add("Topic", "topic-work")
		c.commit("topic")
		c.git("switch", "-q", "main")
		c.add("Main", "main-work")
		c.commit("main")
		c.stops("merge", "topic")
		return c
	}
	t.Run("binary", func(t *testing.T) {
		c := sides(t, ".roady/plan.json binary\n.roady/tasks.json binary\n.roady/events.jsonl merge=union\n")
		c.roady("git", "resolve")
		c.has("topic-work", "main-work")
	})
	t.Run("by hand", func(t *testing.T) {
		c := sides(t, ".roady/events.jsonl merge=union\n")
		c.git("checkout", "-q", "--ours", ".roady/tasks.json")
		path := filepath.Join(c.dir, ".roady", "tasks.json")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		mine := strings.Replace(string(raw), `"labels":["Bug"]`, `"labels":["Security"]`, 1)
		if err := os.WriteFile(path, []byte(mine), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := c.run(builtRoady, "git", "resolve"); err == nil || !strings.Contains(out, "tasks.json has changes of yours beside the conflict") {
			t.Errorf("%v\n%s", err, out)
		}
		c.git("add", ".roady/tasks.json")
		c.roady("git", "resolve")
		c.settled("plan.json", "tasks.json")
		if out := c.roady("task", "list"); !strings.Contains(out, "{Security}") || !strings.Contains(out, "topic-work") {
			t.Errorf("the settled file was replaced:\n%s", out)
		}
	})
}

// Git merged the plan by itself and stopped only on the state: the check is
// another one all the same.
func TestResolveChecksFinishedWorkAlsoInACleanPlan(t *testing.T) {
	c := newCheckout(t)
	other := checkout{t, filepath.Join(filepath.Dir(c.dir), "clone"), "ben"}
	c.git("clone", "-q", c.dir, other.dir)
	other.roady("edit", "base-one", "--check-run", "false")
	other.roady("task", "start", "base-two")
	other.commit("another check")
	c.roady("task", "start", "base-one")
	c.roady("task", "complete", "base-one")
	c.commit("done")
	c.git("fetch", "-q", other.dir, "main")
	c.stops("merge", "FETCH_HEAD")
	if left := c.git("diff", "--name-only", "--diff-filter=U"); strings.Contains(left, "plan.json") {
		t.Fatalf("the plan stopped too, so this proves nothing:\n%s", left)
	}
	if out, err := c.run(builtRoady, "git", "resolve"); err == nil || !strings.Contains(out, "check of finished work") {
		t.Fatalf("%v\n%s", err, out)
	}
	if out := c.roady("git", "resolve", "--prefer", "ours"); strings.Contains(out, "Open again") {
		t.Errorf("the check it passed was kept, so it is still done:\n%s", out)
	}
	c.settled("plan.json", "state.json")
	if out := c.roady("task", "list", "--status", "done"); !strings.Contains(out, "base-one") {
		t.Errorf("%s", out)
	}
}

// What the merge did not touch is not roady's to stage.
func TestResolveLeavesUnrelatedChangesAlone(t *testing.T) {
	c := newCheckout(t)
	other := checkout{t, filepath.Join(filepath.Dir(c.dir), "clone"), "ben"}
	c.git("clone", "-q", c.dir, other.dir)
	other.roady("task", "start", "base-two")
	other.commit("theirs")
	c.roady("task", "start", "base-one")
	c.commit("ours")
	path := filepath.Join(c.dir, ".roady", "plan.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(raw, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	c.git("fetch", "-q", other.dir, "main")
	c.stops("merge", "FETCH_HEAD")
	if out, err := c.run(builtRoady, "git", "resolve"); err == nil || !strings.Contains(out, "plan.json has changes that are neither committed nor staged") {
		t.Errorf("%v\n%s", err, out)
	}
	if out := c.git("diff", "--name-only"); !strings.Contains(out, "plan.json") {
		t.Errorf("staged somebody's unfinished change:\n%s", out)
	}
}

// A step that fails puts the conflicts back, so the same command works later.
func TestResolveCanRunAgain(t *testing.T) {
	c := newCheckout(t)
	other := checkout{t, filepath.Join(filepath.Dir(c.dir), "clone"), "ben"}
	c.git("clone", "-q", c.dir, other.dir)
	other.add("Ben", "ben-work")
	other.roady("task", "start", "base-two")
	other.commit("theirs")
	c.add("Ana", "ana-work")
	c.roady("task", "start", "base-one")
	c.commit("ours")
	c.git("fetch", "-q", other.dir, "main")
	c.stops("merge", "FETCH_HEAD")
	lock := filepath.Join(c.dir, ".git", "index.lock")
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := c.run(builtRoady, "git", "resolve"); err == nil || !strings.Contains(out, "run it again") {
		t.Fatalf("%v\n%s", err, out)
	}
	if raw, err := os.ReadFile(filepath.Join(c.dir, ".roady", "events.jsonl")); err != nil || strings.Contains(string(raw), "git.merge_resolved") {
		t.Errorf("the log tells of a merge that did not happen: %v", err)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	c.git("status") // the lock kept roady from telling git that nothing changed
	c.git("merge", "--abort")
	if out := c.roady("task", "list", "--status", "in_progress"); strings.Contains(out, "base-two") {
		t.Errorf("a merge that did not happen left its work in the shared state:\n%s", out)
	}
	c.stops("merge", "FETCH_HEAD")
	c.roady("git", "resolve")
	c.settled("plan.json", "tasks.json", "state.json", "events.jsonl")
	c.has("ben-work", "ana-work")
	if out := c.roady("task", "list", "--status", "in_progress"); !strings.Contains(out, "base-one") || !strings.Contains(out, "base-two") {
		t.Errorf("%s", out)
	}
}

// Somebody changed and staged the file git had merged by itself.
func TestResolveKeepsAStagedChange(t *testing.T) {
	c := newCheckout(t)
	c.git("switch", "-qc", "topic")
	c.roady("edit", "base-one", "--label", "feature")
	c.commit("feature")
	c.git("switch", "-q", "main")
	c.roady("edit", "base-one", "--label", "security")
	c.commit("security")
	c.stops("merge", "topic")
	if left := c.git("diff", "--name-only", "--diff-filter=U"); strings.Contains(left, "plan.json") {
		t.Skip("the plan stopped as well")
	}
	path := filepath.Join(c.dir, ".roady", "plan.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(raw), "Base two", "My new title", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	c.git("add", ".roady/plan.json")
	c.roady("git", "resolve", "--prefer", "ours")
	if out := c.roady("task", "list"); !strings.Contains(out, "My new title") {
		t.Errorf("the staged title is gone:\n%s", out)
	}
}

// Git merged state.json by itself and stopped on the plan. The worktrees share
// a state of their own, so the other clone's work has to be brought into it.
func TestResolveBringsFinishedWorkFromACleanState(t *testing.T) {
	c := newCheckout(t)
	other := checkout{t, filepath.Join(filepath.Dir(c.dir), "clone"), "ben"}
	c.git("clone", "-q", c.dir, other.dir)
	other.roady("task", "start", "base-two")
	other.roady("task", "complete", "base-two")
	other.roady("edit", "base-one", "--title", "Their title")
	other.commit("theirs")
	c.roady("edit", "base-one", "--title", "Our title")
	c.commit("ours")
	c.git("fetch", "-q", other.dir, "main")
	c.stops("merge", "FETCH_HEAD")
	if left := c.git("diff", "--name-only", "--diff-filter=U"); strings.Contains(left, "state.json") {
		t.Fatalf("the state stopped too, so this proves nothing:\n%s", left)
	}
	c.roady("git", "resolve", "--prefer", "ours")
	c.settled("plan.json", "state.json")
	if out := c.roady("task", "list", "--status", "done"); !strings.Contains(out, "base-two") {
		t.Errorf("their finished work is not there:\n%s", out)
	}
}

// Somebody has begun to settle the file: one change is made, a marker is left.
func TestResolveKeepsAHalfSettledFile(t *testing.T) {
	c := newCheckout(t)
	c.git("switch", "-qc", "topic")
	c.add("Topic", "topic-work")
	c.commit("topic")
	c.git("switch", "-q", "main")
	c.add("Main", "main-work")
	c.commit("main")
	c.stops("merge", "topic")
	path := filepath.Join(c.dir, ".roady", "plan.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	mine := strings.Replace(string(raw), "Base two", "My new title", 1)
	if err := os.WriteFile(path, []byte(mine), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := c.run(builtRoady, "git", "resolve"); err == nil || !strings.Contains(out, "plan.json has changes of yours") {
		t.Errorf("%v\n%s", err, out)
	}
	if now, err := os.ReadFile(path); err != nil || string(now) != mine {
		t.Errorf("the file was touched: %v", err)
	}
	c.git("checkout", "--merge", "--", ".roady/plan.json")
	c.roady("git", "resolve")
	c.has("topic-work", "main-work")
}

// Agents go on while the merge is stopped, and their claims write state.json.
func TestResolveAfterWorkWentOn(t *testing.T) {
	c := newCheckout(t)
	tree := checkout{t, filepath.Join(filepath.Dir(c.dir), "tree"), "ben"}
	c.git("worktree", "add", "-q", tree.dir, "-b", "side")
	c.git("switch", "-qc", "topic")
	c.add("Topic", "topic-work")
	c.commit("topic")
	c.git("switch", "-q", "main")
	c.add("Main", "main-work")
	c.commit("main")
	c.stops("merge", "topic")
	tree.roady("task", "start", "base-one")
	c.roady("git", "resolve")
	c.settled("plan.json", "tasks.json", "state.json")
	if out := c.roady("task", "list", "--status", "in_progress"); !strings.Contains(out, "base-one") {
		t.Errorf("the claim of the other worktree is gone:\n%s", out)
	}
}

// Git merges the approval of one side with new work of the other line by line.
// Nobody has approved the two together.
func TestResolveDoesNotApproveUnseenWork(t *testing.T) {
	for _, crlf := range []string{"false", "true"} { // as git checks out on Windows
		t.Run("autocrlf="+crlf, func(t *testing.T) { doesNotApproveUnseenWork(t, crlf) })
	}
}

func doesNotApproveUnseenWork(t *testing.T, crlf string) {
	c := newCheckout(t)
	c.git("config", "core.autocrlf", crlf)
	if out := c.roady("status"); !strings.Contains(out, "Plan status: pending") {
		t.Fatalf("approved from the start, so this proves nothing:\n%s", out)
	}
	other := checkout{t, filepath.Join(filepath.Dir(c.dir), "clone"), "ben"}
	c.git("clone", "-q", c.dir, other.dir)
	other.roady("edit", "base-two", "--check-run", "true")
	other.roady("task", "start", "base-two")
	other.commit("theirs")
	c.roady("plan", "approve")
	c.roady("task", "start", "base-one")
	c.commit("ours")
	c.git("fetch", "-q", other.dir, "main")
	c.stops("merge", "FETCH_HEAD")
	out := c.roady("git", "resolve", "--prefer", "ours")
	if !strings.Contains(out, "The merged plan is pending") {
		t.Errorf("%s", out)
	}
	c.settled("plan.json", "state.json")
}

// A project may keep the audit log out of git. Then there is nothing to stage
// for it, and above all not the rest of the repository.
func TestResolveStagesNothingElse(t *testing.T) {
	c := newCheckout(t)
	if err := os.WriteFile(filepath.Join(c.dir, ".gitignore"), []byte(".roady/events.jsonl\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code := filepath.Join(c.dir, "code.txt")
	if err := os.WriteFile(code, []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.git("rm", "-q", "--cached", ".roady/events.jsonl")
	c.commit("the log stays here")
	c.git("switch", "-qc", "topic")
	c.add("Topic", "topic-work")
	c.commit("topic")
	c.git("switch", "-q", "main")
	c.add("Main", "main-work")
	c.commit("main")
	c.stops("merge", "topic")
	if err := os.WriteFile(code, []byte("unfinished\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.dir, "secret.txt"), []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.roady("git", "resolve")
	if staged := c.git("diff", "--cached", "--name-only"); strings.Contains(staged, "code.txt") || strings.Contains(staged, "secret.txt") {
		t.Errorf("staged somebody's files:\n%s", staged)
	}
}

// Another worktree has started the task, and the other clone has finished it.
// The checkout's log knows nothing of the first, so it settles nothing.
func TestResolveAsksAboutWorkInAnotherWorktree(t *testing.T) {
	c := newCheckout(t)
	tree := checkout{t, filepath.Join(filepath.Dir(c.dir), "tree"), "ana"}
	c.git("worktree", "add", "-q", tree.dir, "-b", "side")
	other := checkout{t, filepath.Join(filepath.Dir(c.dir), "clone"), "ben"}
	c.git("clone", "-q", c.dir, other.dir)
	tree.roady("task", "start", "base-one")
	other.roady("task", "start", "base-one")
	other.roady("task", "complete", "base-one")
	other.roady("edit", "base-two", "--title", "Their title")
	other.commit("theirs")
	c.roady("edit", "base-two", "--title", "Our title")
	c.git("checkout", "-q", "--", ".roady/state.json")
	c.commit("ours")
	c.git("fetch", "-q", other.dir, "main")
	c.stops("merge", "FETCH_HEAD")
	if out, err := c.run(builtRoady, "git", "resolve"); err == nil || !strings.Contains(out, `base-one, state: ours "in_progress", theirs "done"`) {
		t.Errorf("%v\n%s", err, out)
	}
	c.roady("git", "resolve", "--prefer", "ours")
	if out := c.roady("task", "list", "--status", "in_progress"); !strings.Contains(out, "base-one") {
		t.Errorf("the claim is gone:\n%s", out)
	}
	if staged := c.git("show", ":.roady/state.json"); !strings.Contains(staged, `"in_progress"`) || strings.Contains(staged, `"done"`) {
		t.Errorf("the commit would say something else than the state:\n%s", staged)
	}
}

// Without the other side's log nothing says who is right.
func TestResolveDoesNotTrustHalfALog(t *testing.T) {
	c := newCheckout(t)
	if err := os.WriteFile(filepath.Join(c.dir, ".gitignore"), []byte(".roady/events.jsonl\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.git("rm", "-q", "--cached", ".roady/events.jsonl")
	c.commit("the log stays here")
	other := checkout{t, filepath.Join(filepath.Dir(c.dir), "clone"), "ben"}
	c.git("clone", "-q", c.dir, other.dir)
	other.roady("task", "start", "base-one")
	other.roady("task", "complete", "base-one")
	other.commit("theirs")
	c.roady("task", "start", "base-one")
	c.commit("ours")
	c.git("fetch", "-q", other.dir, "main")
	c.stops("merge", "FETCH_HEAD")
	if out, err := c.run(builtRoady, "git", "resolve"); err == nil || !strings.Contains(out, `base-one, state: ours "in_progress", theirs "done"`) {
		t.Errorf("%v\n%s", err, out)
	}
	c.roady("git", "resolve", "--prefer", "theirs")
	if out := c.roady("task", "list", "--status", "done"); !strings.Contains(out, "base-one") {
		t.Errorf("%s", out)
	}
}

// Git merges the new project ID by itself, but only into the checkout's copy.
func TestResolveSharesANewProjectID(t *testing.T) {
	c := newCheckout(t)
	mirror := filepath.Join(c.dir, ".roady", "state.json")
	id := regexp.MustCompile(`"project_id": "[^"]*"`)
	c.git("switch", "-qc", "topic")
	c.roady("edit", "base-two", "--title", "Their title")
	raw, err := os.ReadFile(mirror)
	if err != nil {
		t.Fatal(err)
	}
	if !id.Match(raw) {
		t.Fatalf("no project ID, so this proves nothing:\n%s", raw)
	}
	if err := os.WriteFile(mirror, id.ReplaceAll(raw, []byte(`"project_id": "renamed"`)), 0o600); err != nil {
		t.Fatal(err)
	}
	c.commit("topic")
	c.git("switch", "-q", "main")
	c.roady("edit", "base-two", "--title", "Our title")
	c.commit("main")
	c.stops("merge", "topic")
	if out := c.roady("git", "resolve", "--prefer", "ours"); !strings.Contains(out, "plan.json, state.json") {
		t.Errorf("it writes state.json too:\n%s", out)
	}
	shared, err := filepath.Glob(filepath.Join(c.dir, ".git", "roady", "*", "state.json"))
	if err != nil || len(shared) != 1 {
		t.Fatalf("%v %v", shared, err)
	}
	if raw, err := os.ReadFile(shared[0]); err != nil || !strings.Contains(string(raw), `"project_id": "renamed"`) {
		t.Errorf("%v\n%s", err, raw)
	}
}

// Taking one side of the log leaves half the story.
func TestResolveDoesNotTrustALogSettledToOneSide(t *testing.T) {
	c := newCheckout(t)
	other := checkout{t, filepath.Join(filepath.Dir(c.dir), "clone"), "ben"}
	c.git("clone", "-q", c.dir, other.dir)
	other.roady("task", "start", "base-one")
	other.roady("task", "complete", "base-one")
	other.commit("theirs")
	c.roady("task", "start", "base-one")
	c.commit("ours")
	c.git("fetch", "-q", other.dir, "main")
	c.stops("merge", "FETCH_HEAD")
	c.git("checkout", "--ours", "--", ".roady/events.jsonl")
	c.git("add", ".roady/events.jsonl")
	if out, err := c.run(builtRoady, "git", "resolve"); err == nil || !strings.Contains(out, `base-one, state: ours "in_progress", theirs "done"`) {
		t.Errorf("%v\n%s", err, out)
	}
}

// A tasks.json git does not know has no copy anywhere else.
func TestResolveLeavesAnUntrackedFile(t *testing.T) {
	c := newCheckout(t)
	c.git("rm", "-q", "--cached", ".roady/tasks.json")
	c.git("commit", "-q", "-m", "without tasks.json")
	c.git("switch", "-qc", "topic")
	c.roady("edit", "base-one", "--title", "Topic")
	c.git("commit", "-qam", "topic")
	c.git("switch", "-q", "main")
	c.roady("edit", "base-one", "--title", "Main")
	c.git("commit", "-qam", "main")
	c.stops("merge", "topic")
	path := filepath.Join(c.dir, ".roady", "tasks.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := c.run(builtRoady, "git", "resolve", "--prefer", "ours"); err == nil || !strings.Contains(out, "tasks.json has changes that are neither committed nor staged") {
		t.Errorf("%v\n%s", err, out)
	}
	if now, err := os.ReadFile(path); err != nil || string(now) != string(before) {
		t.Errorf("it was written: %v", err)
	}
}

// Ours removes a task, theirs builds on it. Only one of the two answers holds,
// so the question comes before the check.
func TestResolveAsksBeforeItChecks(t *testing.T) {
	c := newCheckout(t)
	c.git("switch", "-qc", "topic")
	c.roady("edit", "base-one", "--title", "Changed")
	c.roady("add", "Built on it", "--id", "on-top", "--after", "base-one", "-p", "medium", "--label", "bug", "--accept")
	c.commit("topic")
	c.git("switch", "-q", "main")
	path := filepath.Join(c.dir, ".roady", "plan.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var plan map[string]any
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatal(err)
	}
	tasks, _ := plan["tasks"].([]any)
	plan["tasks"] = slices.DeleteFunc(tasks, func(t any) bool { return t.(map[string]any)["id"] == "base-one" })
	if raw, err = json.MarshalIndent(plan, "", "  "); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	c.commit("main")
	c.stops("merge", "topic")
	if out, err := c.run(builtRoady, "git", "resolve"); err == nil || !strings.Contains(out, `ours "removed", theirs "changed"`) {
		t.Errorf("%v\n%s", err, out)
	}
	if out, err := c.run(builtRoady, "git", "resolve", "--prefer", "ours"); err == nil || !strings.Contains(out, "would not hold") {
		t.Errorf("%v\n%s", err, out)
	}
	c.roady("git", "resolve", "--prefer", "theirs")
	c.has("base-one", "on-top")
}

// A project has a log before it has a plan.
func TestResolveWithoutAPlan(t *testing.T) {
	c := newCheckout(t)
	c.git("rm", "-q", ".roady/plan.json", ".roady/tasks.json")
	c.commit("no plan")
	record := func(line string) {
		f, err := os.OpenFile(filepath.Join(c.dir, ".roady", "events.jsonl"), os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(line + "\n"); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		c.commit(line)
	}
	c.git("switch", "-qc", "topic")
	record(`{"action":"topic"}`)
	c.git("switch", "-q", "main")
	record(`{"action":"main"}`)
	c.stops("merge", "topic")
	if out := c.roady("git", "resolve"); !strings.Contains(out, "Merged and staged: events.jsonl") {
		t.Errorf("%s", out)
	}
	c.settled("events.jsonl")
}

// Labels and decisions belong to the tasks of a plan.
func TestResolveNeedsThePlanOfATasksFile(t *testing.T) {
	c := newCheckout(t)
	c.git("rm", "-q", ".roady/plan.json")
	c.commit("no plan")
	path := filepath.Join(c.dir, ".roady", "tasks.json")
	write := func(text string) {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		c.commit(text)
	}
	c.git("switch", "-qc", "topic")
	write("{\"topic\": 1}\n")
	c.git("switch", "-q", "main")
	write("{\"main\": 1}\n")
	c.stops("merge", "topic")
	if out, err := c.run(builtRoady, "git", "resolve"); err == nil || !strings.Contains(out, "plan.json is missing on") {
		t.Errorf("%v\n%s", err, out)
	}
}

// An older roady kept the labels in plan.json. The merge moves them, and the
// commit needs the file they go to.
func TestResolveStagesANewTasksFile(t *testing.T) {
	c := newCheckout(t)
	path := filepath.Join(c.dir, ".roady", "plan.json")
	change := func(message, from, to string) {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(string(raw), from) != 1 {
			t.Fatalf("%q is not in the plan once:\n%s", from, raw)
		}
		if err := os.WriteFile(path, []byte(strings.Replace(string(raw), from, to, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		c.commit(message)
	}
	c.git("rm", "-q", ".roady/tasks.json")
	change("older", `"title": "Base one",`, `"title": "Base one", "labels": ["bug"],`)
	c.git("switch", "-qc", "topic")
	change("topic", `"title": "Base one",`, `"title": "Topic",`)
	c.git("switch", "-q", "main")
	change("main", `"title": "Base one",`, `"title": "Main",`)
	c.stops("merge", "topic")
	c.roady("git", "resolve", "--prefer", "ours")
	if staged := c.git("show", ":.roady/tasks.json"); !strings.Contains(staged, `"bug"`) {
		t.Errorf("the commit has no labels:\n%s", staged)
	}
}

// Without the common version a removed task would look like a new one.
func TestResolveNeedsTheCommonVersion(t *testing.T) {
	for _, command := range []string{"merge", "cherry-pick"} {
		t.Run(command, func(t *testing.T) {
			c := newCheckout(t)
			c.git("switch", "-qc", "topic")
			c.add("Topic", "topic-work")
			c.commit("topic")
			c.git("switch", "-q", "main")
			c.add("Main", "main-work")
			c.commit("main")
			c.stops(command, "topic")
			base := strings.TrimSpace(c.git("merge-base", "main", "topic"))
			if err := os.Remove(filepath.Join(c.dir, ".git", "objects", base[:2], base[2:])); err != nil {
				t.Fatal(err)
			}
			if out, err := c.run(builtRoady, "git", "resolve"); err == nil || strings.Contains(out, "Merged and staged") || !strings.Contains(out, "Error: git ") {
				t.Errorf("%v\n%s", err, out)
			}
		})
	}
}

func TestResolveWithoutACommonVersion(t *testing.T) {
	c := newCheckout(t)
	c.git("switch", "-q", "--orphan", "topic")
	c.roady("init", "pilot", "--non-interactive", "--template", "minimal")
	c.add("Topic", "topic-work")
	c.commit("topic")
	c.git("switch", "-q", "main")
	c.stops("merge", "--allow-unrelated-histories", "topic")
	c.roady("git", "resolve", "--prefer", "ours")
	c.has("base-one", "topic-work")
}
