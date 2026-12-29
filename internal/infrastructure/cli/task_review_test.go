package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Submit, return and complete through the real commands and files.
func TestReviewThroughTheCLI(t *testing.T) {
	_, cleanup := withPlainTempDir(t)
	defer cleanup()
	t.Setenv("ROADY_USER", "ana")

	run := func(args ...string) string {
		t.Helper()
		submitRef, submitOverride, returnReason, returnUnclaimed = "", "", "", false
		resetStatusFlags()
		out, err := runRoady(t, "", args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	wants := func(out string, parts ...string) {
		t.Helper()
		for _, p := range parts {
			if !strings.Contains(out, p) {
				t.Errorf("missing %q:\n%s", p, out)
			}
		}
	}
	run("init", "review")
	run("add", "Read me", "--id", "task-a", "--label", "bug", "-p", "high", "--accept")
	run("plan", "approve")
	run("task", "start", "task-a")
	run("task", "submit", "task-a", "--ref", "https://example.test/pr/1")

	wants(run("status"), "In Review:", "Read me (finished by ana; read https://example.test/pr/1)")
	wants(run("status", "--json"), `"status": "in_review"`, `"review_by": "ana"`)
	wants(run("status", "--snapshot", "--json"), `"in_review"`)
	wants(run("next"), "in review, not yours to start: task-a (finished by ana, read https://example.test/pr/1)")
	wants(run("task", "history", "task-a"), "submit: https://example.test/pr/1")

	run("task", "return", "task-a", "--reason", "no test")
	wants(run("next"), "Returned from review: no test (ana)")
	run("task", "submit", "task-a")
	run("state", "rebuild", "--dry-run")
	run("task", "complete", "task-a")
	wants(run("status"), "Done:")
}

// Files written by roady 0.32.0: nothing it blocked reads as in review, and a
// task submitted now is shown as in review and never as blocked.
func TestFilesOf032AndTheReviewBlock(t *testing.T) {
	old, err := filepath.Abs(filepath.Join("testdata", "v0.32.0"))
	if err != nil {
		t.Fatal(err)
	}
	dir, cleanup := withTempDir(t)
	defer cleanup()
	t.Setenv("ROADY_USER", "agent:roady")
	for _, name := range []string{"spec.yaml", "plan.json", "tasks.json", "state.json", "policy.yaml"} {
		data, err := os.ReadFile(filepath.Join(old, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".roady", name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := func() (s struct {
		Triage   []string `json:"triage"`
		Canceled []string `json:"canceled"`
		Blocked  []string `json:"blocked_tasks"`
		InReview []string `json:"in_review"`
	}) {
		t.Helper()
		resetStatusFlags()
		out, err := runRoady(t, "", "status", "--snapshot", "--json")
		if err != nil || json.Unmarshal([]byte(out), &s) != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		slices.Sort(s.Blocked)
		return s
	}

	before := snapshot()
	blocked := []string{"task-conflict", "task-impossible", "task-waiting"}
	if len(before.InReview) != 0 || !slices.Equal(before.Blocked, blocked) ||
		!slices.Equal(before.Triage, []string{"task-inbox"}) || !slices.Equal(before.Canceled, []string{"task-declined"}) {
		t.Fatalf("%+v", before)
	}
	for _, id := range append(blocked, "task-inbox", "task-declined") {
		returnReason, returnUnclaimed = "", false
		if _, err := runRoady(t, "", "task", "return", id, "--reason", "x"); err == nil {
			t.Errorf("%s was returned from review", id)
		}
	}

	for _, args := range [][]string{{"task", "unblock", "task-waiting"}, {"task", "start", "task-waiting"}, {"task", "submit", "task-waiting"}} {
		submitRef, submitOverride = "", ""
		if out, err := runRoady(t, "", args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	after := snapshot()
	if !slices.Equal(after.InReview, []string{"task-waiting"}) || !slices.Equal(after.Blocked, blocked[:2]) {
		t.Errorf("%+v", after)
	}
}

func TestStatusLimitHoldsForTheReviewList(t *testing.T) {
	_, cleanup := withPlainTempDir(t)
	defer cleanup()
	t.Setenv("ROADY_USER", "ana")
	for _, args := range [][]string{{"init", "limit"}, {"add", "One", "--id", "task-1", "--label", "bug", "-p", "high", "--accept"},
		{"add", "Two", "--id", "task-2", "--label", "bug", "-p", "high", "--accept"}, {"plan", "approve"},
		{"task", "start", "task-1"}, {"task", "submit", "task-1"}, {"task", "start", "task-2"}, {"task", "submit", "task-2"}} {
		resetStatusFlags()
		submitRef, submitOverride = "", ""
		if out, err := runRoady(t, "", args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	resetStatusFlags()
	out, err := runRoady(t, "", "status", "--limit", "1")
	if err != nil || strings.Count(out, "(finished by ana") != 1 || !strings.Contains(out, "1 more") {
		t.Errorf("%v\n%s", err, out)
	}
}
