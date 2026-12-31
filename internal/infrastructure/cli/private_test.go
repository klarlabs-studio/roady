package cli

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

var privateIDPattern = regexp.MustCompile(`private-[0-9a-f]{8}`)

// privateProject is an initialized project in a git repository, with a data
// directory of its own.
func privateProject(t *testing.T) string {
	t.Helper()
	dir, cleanup := withPlainTempDir(t)
	t.Cleanup(cleanup)
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("LOCALAPPDATA", data)
	t.Setenv("ROADY_USER", "tester")
	if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if _, err := roady(t, "init", "app"); err != nil {
		t.Fatal(err)
	}
	return dir
}

// roady runs a command with every flag at its default: they are package state
// in cobra, and a test must leave none behind.
func roady(t *testing.T, args ...string) (string, error) {
	t.Helper()
	defer resetFlags(RootCmd)
	resetFlags(RootCmd)
	return runRoady(t, "", args...)
}

func resetFlags(cmd *cobra.Command) {
	reset := func(f *pflag.Flag) {
		if slice, ok := f.Value.(pflag.SliceValue); ok {
			_ = slice.Replace(nil)
		} else if f.Changed {
			_ = f.Value.Set(f.DefValue)
		}
		f.Changed = false
	}
	cmd.Flags().VisitAll(reset)
	cmd.PersistentFlags().VisitAll(reset) // -C stays set otherwise
	for _, c := range cmd.Commands() {
		resetFlags(c)
	}
}

func newPrivate(t *testing.T, args ...string) string {
	t.Helper()
	out, err := roady(t, append([]string{"add", "--private"}, args...)...)
	id := privateIDPattern.FindString(out)
	if err != nil || id == "" {
		t.Fatalf("add --private %v: %v\n%s", args, err, out)
	}
	return id
}

// nothingNames fails when a file git could publish names one of the texts.
func nothingNames(t *testing.T, dir string, texts ...string) {
	t.Helper()
	for _, place := range []string{".roady", filepath.Join(".git", "roady")} {
		err := filepath.WalkDir(filepath.Join(dir, place), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			raw, err := os.ReadFile(path) // #nosec G304 -- the test's own repository
			for _, text := range texts {
				if strings.Contains(string(raw), text) || strings.Contains(path, text) {
					t.Errorf("%s names %q", path, text)
				}
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestAPrivateTaskFromStartToEnd(t *testing.T) {
	dir := privateProject(t)
	commit := func() string {
		t.Helper()
		out, err := exec.Command("sh", "-c", "git add -A && git -c user.name=t -c user.email=t@example.com -c commit.gpgsign=false commit -qm work && git rev-parse HEAD").CombinedOutput()
		if err != nil {
			t.Fatalf("commit: %v %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}()
	id := newPrivate(t, "Rotate the hidden key", "-d", "Nobody may know", "--priority", "high", "--label", "bug", "--accept", "--check-run", "true")
	for _, args := range [][]string{
		{"task", "start", id}, {"task", "renew", id}, {"task", "check", id}, {"edit", id, "--priority", "low"},
		{"task", "complete", id, "--evidence", commit}, {"task", "verify", id}, {"task", "history", id},
	} {
		out, err := roady(t, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if strings.Contains(out, "[roady:") {
			t.Errorf("%v asks for a commit marker:\n%s", args, out)
		}
	}
	nothingNames(t, dir, id, "Rotate the hidden key", "Nobody may know")

	out, err := roady(t, "task", "list")
	if err != nil || !strings.Contains(out, id) || !strings.Contains(out, "(private)") || !strings.Contains(out, "Rotate the hidden key") {
		t.Errorf("list: %v\n%s", err, out)
	}
	if out, err := roady(t, "add", "Public work"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err = roady(t, "task", "list", "--public")
	if err != nil || strings.Contains(out, id) || strings.Contains(out, "hidden") {
		t.Errorf("list --public: %v\n%s", err, out)
	}
}

func TestAPrivateTaskIsDecidedInTriage(t *testing.T) {
	dir := privateProject(t)
	id := newPrivate(t, "Ask the lawyer")
	if _, err := roady(t, "task", "start", id); err == nil {
		t.Error("started before anyone accepted it")
	}
	if out, err := roady(t, "triage", "accept", id, "--priority", "high", "--label", "feature"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := roady(t, "task", "start", id); err != nil {
		t.Error(err)
	}
	nothingNames(t, dir, id, "Ask the lawyer")
}

// Scripts and agents read JSON and pass it on, so private tasks are in it only
// on request, and what is left out is said without a title.
func TestJSONHasPrivateTasksOnRequestOnly(t *testing.T) {
	privateProject(t)
	id := newPrivate(t, "Hidden work", "--label", "security")
	newPrivate(t, "Other hidden work")
	if out, err := roady(t, "task", "list", "--json"); err == nil {
		t.Errorf("without a public plan it is an error, as without private tasks:\n%s", out)
	}
	if out, err := roady(t, "add", "Public work"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	list := func(args ...string) (ids []string, notes string) {
		t.Helper()
		var stderr bytes.Buffer
		RootCmd.SetErr(&stderr)
		defer RootCmd.SetErr(nil)
		out, err := roady(t, append([]string{"task", "list", "--json"}, args...)...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		var tasks []struct {
			ID      string
			Private bool `json:"private"`
		}
		if err := json.Unmarshal([]byte(out), &tasks); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		for _, task := range tasks {
			if task.Private != strings.HasPrefix(task.ID, "private-") {
				t.Errorf("mark of %+v", task)
			}
			ids = append(ids, task.ID)
		}
		return ids, stderr.String()
	}
	ids, notes := list()
	if len(ids) != 1 || ids[0] != "task-public-work" || !strings.Contains(notes, "2 private tasks left out") || strings.Contains(notes, "idden") {
		t.Errorf("%v %q", ids, notes)
	}
	if ids, notes = list("--label", "security"); len(ids) != 0 || !strings.Contains(notes, "1 private task left out") {
		t.Errorf("only what the filters match counts: %v %q", ids, notes)
	}
	if ids, notes = list("--private", "--label", "security"); len(ids) != 1 || ids[0] != id || notes != "" {
		t.Errorf("--private: %v %q", ids, notes)
	}
	if ids, notes = list("--public"); len(ids) != 1 || notes != "" {
		t.Errorf("--public: %v %q", ids, notes)
	}
	if _, err := roady(t, "task", "list", "--public", "--private"); err == nil {
		t.Error("--public and --private")
	}
}

// The labels are the project's, also those defined after the first private task.
func TestAPrivateTaskHasTheProjectsLabels(t *testing.T) {
	dir := privateProject(t)
	id := newPrivate(t, "Hidden work")
	if out, err := roady(t, "add", "Public work"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := roady(t, "label", "add", "legal"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := roady(t, "edit", id, "--add-label", "legal"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err := roady(t, "task", "list", "--label", "legal")
	if err != nil || !strings.Contains(out, id) || strings.Contains(out, "Public work") {
		t.Errorf("%v\n%s", err, out)
	}
	nothingNames(t, dir, id, "Hidden work")
}

func TestADryRunMakesNoPlaceForPrivateTasks(t *testing.T) {
	dir := privateProject(t)
	out, err := roady(t, "add", "Hidden work", "--private", "--dry-run", "--json")
	if err == nil || !strings.Contains(err.Error(), "first private task") || strings.TrimSpace(out) != "" {
		t.Errorf("%v\n%s", err, out)
	}
	if made, _ := filepath.Glob(filepath.Join(os.Getenv("XDG_DATA_HOME"), "roady", "private", "*")); len(made) > 0 {
		t.Errorf("made %v", made)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "roady", ".roady", "private")); !os.IsNotExist(err) {
		t.Errorf("pointer: %v", err)
	}
	newPrivate(t, "Hidden work")
	if out, err = roady(t, "add", "More of it", "--private", "--dry-run"); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	if out, _ = roady(t, "task", "list"); strings.Contains(out, "More of it") {
		t.Errorf("a dry run added it:\n%s", out)
	}
}

// Adding the same title again changes nothing, as for any task.
func TestAPrivateTaskIsAddedOnce(t *testing.T) {
	privateProject(t)
	if a, b := newPrivate(t, "Same thing"), newPrivate(t, "Same thing"); a != b {
		t.Errorf("%s and %s", a, b)
	}
	if a, b := newPrivate(t, "Same thing"), newPrivate(t, "Same thing", "--json"); a != b {
		t.Errorf("as JSON: %s and %s", a, b)
	}
	if a, b := newPrivate(t, "Same thing"), newPrivate(t, "Another"); a == b {
		t.Errorf("two titles, one id %s", a)
	}
}

// What would tie it to the public plan, or say something there, is refused.
func TestWhatAPrivateTaskCannotHave(t *testing.T) {
	dir := privateProject(t)
	id := newPrivate(t, "Hidden work")
	if out, err := roady(t, "add", "Public work"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, args := range [][]string{
		{"add", "x", "--private", "--feature", "core-foundation"}, {"add", "x", "--private", "--goal", "g"}, {"add", "x", "--private", "--id", "task-x"},
		{"add", "x", "--private", "--after", "task-public-work"}, {"add", "x", "--private", "--label", "hush", "--create-labels"},
		{"edit", id, "--add-label", "hush", "--create-labels"},
		{"move", id, "--feature", "core-foundation"}, {"split", id, "one", "two"}, {"task", "dispatch", id},
		{"task", "start", "private-00000000"}, {"task", "accept", id, "task-public-work", "--reason", "r"},
	} {
		if out, err := roady(t, args...); err == nil {
			t.Errorf("%v went through:\n%s", args, out)
		}
	}
	nothingNames(t, dir, id, "Hidden work", "hush")
}

// A store that cannot be read stops private work only, and says so once.
func TestPublicWorkGoesOnWithoutTheStore(t *testing.T) {
	dir := privateProject(t)
	id := newPrivate(t, "Hidden work")
	if err := os.WriteFile(filepath.Join(dir, ".git", "roady", ".roady", "private"), []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := roady(t, "add", "Public work"); err != nil {
		t.Errorf("add: %v\n%s", err, out)
	}
	out, err := roady(t, "task", "list")
	if err != nil || !strings.Contains(out, "Public work") {
		t.Errorf("list: %v\n%s", err, out)
	}
	if out, err := roady(t, "task", "list", "--json", "--private"); err == nil {
		t.Errorf("asked for private tasks, and got a list without them:\n%s", out)
	}
	if _, err := roady(t, "task", "start", id); err == nil {
		t.Error("started")
	}
}
