package e2e

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A text that names a private task is refused before anything is written,
// whichever command carries it. Refused halfway, a change would be saved and
// missing in the log.
func TestATextThatNamesAPrivateTaskChangesNothing(t *testing.T) {
	const id = "private-4f9a1c2e"
	bin := roadyBinary(t)
	dir := t.TempDir()
	run := func(user, stdin string, args ...string) (string, error) {
		cmd := exec.Command(bin, args...) // #nosec G204 -- the binary under test
		cmd.Dir, cmd.Stdin = dir, strings.NewReader(stdin)
		cmd.Env = append(os.Environ(), "ROADY_USER="+user)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	must := func(stdin string, args ...string) {
		t.Helper()
		if out, err := run("ana", stdin, args...); err != nil {
			t.Fatalf("roady %v: %v\n%s", args, err, out)
		}
	}
	must("", "init", "p")
	must("features:\n  - id: f\n    title: F\n    requirements:\n      - {id: a, title: A, check: {run: cat note.txt}}\n      - {id: b, title: B}\n", "capture")
	must("", "plan", "approve")
	must("", "add", "Crash", "--id", "crash")
	for _, args := range [][]string{{"start", "task-a"}, {"start", "task-b"}, {"complete", "task-b"}} {
		must("", append([]string{"task"}, args...)...)
	}
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte(id), 0o600); err != nil {
		t.Fatal(err)
	}
	files := func() string {
		var all strings.Builder
		err := filepath.WalkDir(filepath.Join(dir, ".roady"), func(path string, d fs.DirEntry, err error) error {
			if err != nil || strings.HasSuffix(path, ".lock") {
				return err
			}
			var data []byte
			if !d.IsDir() {
				data, err = os.ReadFile(path) // #nosec G304 -- test directory
			}
			fmt.Fprintf(&all, "%s %x\n", path, sha256.Sum256(data))
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return all.String()
	}

	plan, err := json.Marshal(map[string]any{"hook_event_name": "PostToolUse", "tool_name": "ExitPlanMode", "cwd": dir,
		"tool_input": map[string]string{"plan": "# Do " + id + "\n\n1. One\n2. Two\n"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		user, stdin string
		args        []string
	}{
		{"ana", "tasks: [{id: n, title: New}]", []string{"capture", "--reason", "see " + id}},
		{"ana", "", []string{"add", "Like " + id}},
		{"ana", "", []string{"add", "Other", "--after", id}},
		{"ana", "", []string{"edit", "crash", "--description", "see " + strings.ToUpper(id)}},
		{"ana", "", []string{"triage", "decline", "crash", "--reason", "same as " + id}},
		{id, "", []string{"triage", "accept", "crash", "-p", "low", "--label", "bug"}},
		{"ana", "", []string{"split", "task-b", "One", "Two " + id}},
		{"ana", "", []string{"goal", "add", "See " + id}},
		{"ana", "", []string{"decide", "T", "--choice", "x " + id}},
		{"ana", "", []string{"label", "add", "Q", "-d", "for " + id}},
		{"ana", "", []string{"task", "block", "task-a", "-e", "waits for " + id}},
		{"ana", "", []string{"task", "complete", "task-a", "-e", id}},
		{"ana", "", []string{"task", "check", "task-a"}},
		{"ben", "", []string{"task", "stop", "task-a", "--override", "for " + id}},
		{"ana", "", []string{"task", "verify", "task-b", "--override", "see " + id}},
		{"ana", "", []string{"task", "accept", "task-b", "--reason", "see " + id}},
		{id, "", []string{"task", "reopen", "task-b"}},
		{"ana", "", []string{"init", "-P", id, "sub"}},
		{"ana", string(plan), []string{"hook", "plan-approved"}},
	} {
		before := files()
		out, err := run(tc.user, tc.stdin, tc.args...)
		if tc.args[0] != "hook" && err == nil { // a hook reports in its output
			t.Errorf("%v went through:\n%s", tc.args, out)
		}
		if !strings.Contains(strings.ToLower(out), "private") {
			t.Errorf("%v does not say why:\n%s", tc.args, out)
		}
		if files() != before {
			t.Errorf("%v wrote something:\n%s", tc.args, out)
			must("", "status")
		}
	}
}
