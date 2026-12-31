package e2e

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// stateFile is state.json as every release reads it.
type stateFile struct {
	ProjectID  string                    `json:"project_id"`
	Version    int                       `json:"version"`
	TaskStates map[string]map[string]any `json:"task_states"`
}

func readState(t *testing.T, path string) stateFile {
	t.Helper()
	var s stateFile
	if err := json.Unmarshal(readAdoptionFile(t, path), &s); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return s
}

// copied is the state.json of the checkout, shared the one the worktrees of
// its repository share.
func (c checkout) copied() stateFile {
	c.t.Helper()
	return readState(c.t, filepath.Join(c.dir, ".roady", "state.json"))
}

func (c checkout) shared() stateFile {
	c.t.Helper()
	common := strings.TrimSpace(c.git("rev-parse", "--path-format=absolute", "--git-common-dir"))
	return readState(c.t, filepath.Join(common, "roady", ".roady", "state.json"))
}

func (c checkout) worktree(name, user string) checkout {
	c.t.Helper()
	other := checkout{c.t, filepath.Join(filepath.Dir(c.dir), name), user}
	c.git("worktree", "add", "-q", "-b", name, other.dir)
	return other
}

func ids(s stateFile) []string { return slices.Sorted(maps.Keys(s.TaskStates)) }

func wantIDs(t *testing.T, what string, s stateFile, want ...string) {
	t.Helper()
	slices.Sort(want)
	if got := ids(s); !slices.Equal(got, want) {
		t.Errorf("%s has the states of %v, want %v", what, got, want)
	}
}

// work starts a new task, so that it has a state.
func (c checkout) work(title, id string) {
	c.t.Helper()
	c.add(title, id)
	c.roady("task", "start", id)
}

// addState writes a state of another branch's task into the checkout's copy,
// as releases up to 0.34.0 did.
func (c checkout) addState(id string) {
	c.t.Helper()
	path := filepath.Join(c.dir, ".roady", "state.json")
	var s map[string]any
	if err := json.Unmarshal(readAdoptionFile(c.t, path), &s); err != nil {
		c.t.Fatal(err)
	}
	s["task_states"].(map[string]any)[id] = map[string]any{"status": "in_progress", "path": "", "elapsed_minutes": 0}
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		c.t.Fatal(err)
	}
}

// dropFeature puts a task under a feature the spec does not have, so that
// prune removes it.
func (c checkout) dropFeature(id string) {
	c.t.Helper()
	path := filepath.Join(c.dir, ".roady", "plan.json")
	var plan map[string]any
	if err := json.Unmarshal(readAdoptionFile(c.t, path), &plan); err != nil {
		c.t.Fatal(err)
	}
	for _, t := range plan["tasks"].([]any) {
		if task := t.(map[string]any); task["id"] == id {
			task["feature_id"] = "gone"
		}
	}
	raw, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		c.t.Fatal(err)
	}
}

func TestAWorktreeCopyHasOnlyItsOwnTasks(t *testing.T) {
	c := newCheckout(t)
	other := c.worktree("other", "ben")
	third := c.worktree("third", "cleo")

	other.work("Paint the fence", "fence")
	third.work("Water the plants", "plants")

	wantIDs(t, "third's copy", third.copied(), "plants")
	wantIDs(t, "the shared state", third.shared(), "fence", "plants")
	// other has not written since, and keeps its own.
	wantIDs(t, "other's copy", other.copied(), "fence")

	// A claim is still seen everywhere.
	other.roady("task", "start", "base-one")
	if out, err := third.run(builtRoady, "task", "start", "base-one"); err == nil {
		t.Errorf("both work on base-one:\n%s", out)
	}
}

// Another branch in the same checkout has other tasks.
func TestTheCopyFollowsThePlanOfTheBranch(t *testing.T) {
	c := newCheckout(t)
	c.git("switch", "-qc", "topic")
	c.work("Paint the fence", "fence")
	c.commit("fence")
	c.git("switch", "-q", "main")

	c.roady("task", "start", "base-one")
	wantIDs(t, "main's copy", c.copied(), "base-one")
	wantIDs(t, "the shared state", c.shared(), "base-one", "fence")

	// A task that waits for triage is marked in the state before the plan has it.
	c.roady("add", "Water the plants", "--id", "plants")
	wantIDs(t, "the copy after an add", c.copied(), "base-one", "plants")

	c.commit("main")
	c.git("switch", "-q", "topic")
	if out := c.roady("task", "list", "--status", "in_progress"); !strings.Contains(out, "fence") {
		t.Errorf("the branch lost its claim:\n%s", out)
	}
}

func TestPruneWithWorktreesKeepsTheSharedState(t *testing.T) {
	c := newCheckout(t)
	c.roady("task", "start", "base-two")
	c.commit("started")
	other := c.worktree("other", "ben")

	c.dropFeature("base-two")
	c.roady("plan", "prune")

	if out := c.roady("task", "list"); strings.Contains(out, "base-two") {
		t.Fatalf("not pruned, so this proves nothing:\n%s", out)
	}
	wantIDs(t, "the copy", c.copied())
	wantIDs(t, "the shared state", c.shared(), "base-two")
	if out := other.roady("task", "list", "--status", "in_progress"); !strings.Contains(out, "base-two") {
		t.Errorf("the other worktree lost its claim:\n%s", out)
	}
}

func TestLeftoverStatesGoWithTheNextWrite(t *testing.T) {
	const said = "not in this plan"
	for name, write := range map[string][]string{
		"a write of the state": {"task", "start", "base-two"},
		"a write of the plan":  {"edit", "base-one", "--title", "Base one, renamed"},
	} {
		t.Run(name, func(t *testing.T) {
			c := newCheckout(t)
			c.roady("task", "start", "base-one")
			c.addState("elsewhere")
			c.commit("as an older release leaves it")

			if out := c.roady(write...); strings.Count(out, said) != 1 {
				t.Errorf("want it said once:\n%s", out)
			}
			if _, there := c.copied().TaskStates["elsewhere"]; there {
				t.Error("the leftover is still in the copy")
			}
			if out := c.roady("task", "complete", "base-one"); strings.Contains(out, said) {
				t.Errorf("said again:\n%s", out)
			}
		})
	}
}

func TestMergeBranchesThatBothStartNewTasks(t *testing.T) {
	c := newCheckout(t)
	other := c.worktree("other", "ben")
	third := c.worktree("third", "cleo")
	other.work("Paint the fence", "fence")
	other.commit("fence")
	third.work("Water the plants", "plants")
	third.commit("plants")
	wantIDs(t, "other's commit", other.copied(), "fence")
	wantIDs(t, "third's commit", third.copied(), "plants")

	c.git("merge", "-q", "other")
	c.stops("merge", "third")
	// Each has its own task only, so nobody has to decide.
	if out := c.roady("git", "resolve"); !strings.Contains(out, "Merged and staged") {
		t.Errorf("%s", out)
	}
	c.settled("plan.json", "state.json")
	wantIDs(t, "the merged copy", c.copied(), "fence", "plants")
	c.git("commit", "-q", "--no-edit")

	if out := c.roady("doctor"); !strings.Contains(out, "Everything looks good") {
		t.Errorf("doctor:\n%s", out)
	}
	if out := c.roady("drift", "detect"); !strings.Contains(out, "No drift detected") {
		t.Errorf("drift:\n%s", out)
	}
}

// A committed file has a leftover, which one branch has dropped since. The
// merge must not take that for a task whose state is to go.
func TestResolveKeepsTheSharedStateOfOtherTasks(t *testing.T) {
	c := newCheckout(t)
	away := c.worktree("away", "dora")
	away.work("Sweep the path", "path")
	c.roady("task", "start", "base-one")
	c.roady("task", "complete", "base-one")
	c.addState("path")
	c.commit("as an older release leaves it")

	c.git("switch", "-qc", "topic")
	c.work("Paint the fence", "fence")
	c.commit("topic")
	c.git("switch", "-q", "main")
	c.work("Water the plants", "plants")
	c.commit("main")

	c.stops("merge", "topic")
	c.roady("git", "resolve")
	wantIDs(t, "the merged copy", c.copied(), "base-one", "fence", "plants")
	wantIDs(t, "the shared state", c.shared(), "base-one", "fence", "path", "plants")
}

func TestWithoutWorktreesTheCopyIsTheSharedState(t *testing.T) {
	c := newCheckout(t)
	c.roady("task", "start", "base-one")
	c.roady("add", "Water the plants", "--id", "plants")

	wantIDs(t, "the copy", c.copied(), "base-one", "plants")
	if a, b := c.copied(), c.shared(); a.Version != b.Version || !slices.Equal(ids(a), ids(b)) {
		t.Errorf("copy %+v, shared %+v", a, b)
	}

	// Prune drops the state of what it removes.
	c.dropFeature("base-one")
	c.roady("plan", "prune")
	wantIDs(t, "the shared state", c.shared(), "plants")
}

// Without a shared state the file in the checkout is the only one, and roady
// takes nothing out of it.
func TestAStateKeptInTheCheckoutStaysWhole(t *testing.T) {
	c := newCheckout(t)
	policy := filepath.Join(c.dir, ".roady", "policy.yaml")
	f, err := os.OpenFile(policy, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("shared_state: false\n"); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	c.roady("task", "start", "base-one")
	c.addState("elsewhere")

	if out := c.roady("task", "start", "base-two"); strings.Contains(out, "not in this plan") {
		t.Errorf("%s", out)
	}
	wantIDs(t, "state.json", c.copied(), "base-one", "base-two", "elsewhere")
}

// An older release reads the same fields, and takes the copy for the state
// where nothing is shared yet, as in a new clone.
func TestTheCopyReadsAsBefore(t *testing.T) {
	c := newCheckout(t)
	other := c.worktree("other", "ben")
	other.work("Paint the fence", "fence")
	c.roady("task", "start", "base-one")
	c.commit("started")

	copied, shared := c.copied(), c.shared()
	if copied.ProjectID != shared.ProjectID || copied.Version != shared.Version {
		t.Errorf("copy %+v, shared %+v", copied, shared)
	}
	clone := checkout{t, filepath.Join(filepath.Dir(c.dir), "clone"), "ana"}
	c.git("clone", "-q", c.dir, clone.dir)
	if out := clone.roady("task", "list", "--status", "in_progress"); !strings.Contains(out, "base-one") {
		t.Errorf("%s", out)
	}
	clone.roady("task", "complete", "base-one")
}

func TestPrivateTasksStayOutOfTheCopy(t *testing.T) {
	c := newCheckout(t)
	c.worktree("other", "ben")
	data := t.TempDir()
	private := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(builtRoady, args...) // #nosec G204 -- the binary under test
		cmd.Dir = c.dir
		cmd.Env = append(os.Environ(), "ROADY_USER="+c.user, "XDG_DATA_HOME="+data)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("roady %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	added := private("add", "Secret errand", "--private", "--accept", "-p", "low", "--label", "bug")
	id := regexp.MustCompile(`private-[0-9a-f]{8}`).FindString(added)
	if id == "" {
		t.Fatalf("no private task id:\n%s", added)
	}
	private("task", "start", id)
	private("task", "start", "base-one")

	wantIDs(t, "the copy", c.copied(), "base-one")
	wantIDs(t, "the shared state", c.shared(), "base-one")
	if out := private("task", "list", "--status", "in_progress", "--private"); !strings.Contains(out, "Secret errand") {
		t.Errorf("the private task lost its state:\n%s", out)
	}
}
