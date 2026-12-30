package cli

import (
	"os"
	"strings"
	"testing"
)

// status says no more than roady knows: no priority where nobody chose one,
// and no version, as the one in spec.yaml falls behind the releases.
func TestStatusSaysWhatIsKnown(t *testing.T) {
	_, cleanup := withPlainTempDir(t)
	defer cleanup()
	t.Setenv("ROADY_USER", "tester")
	resetStatusFlags()
	defer resetStatusFlags()

	run := func(args ...string) string {
		t.Helper()
		out, err := runRoady(t, "", args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	run("init", "loop")
	spec, err := os.ReadFile(".roady/spec.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(spec), "version: 0.1.0") {
		t.Fatalf("the spec of init:\n%s", spec)
	}

	// With a spec and no plan, every way to a plan is named.
	if err := os.Remove(".roady/plan.json"); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	out := run("status")
	for _, want := range []string{"roady capture", "roady add", "roady import github", "--ai prints a prompt"} {
		if !strings.Contains(out, want) {
			t.Errorf("want %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "AI provider") {
		t.Errorf("roady calls no model:\n%s", out)
	}

	run("add", "Nobody chose yet")
	out = run("status")
	if !strings.Contains(out, "Project: loop\n") {
		t.Errorf("no version:\n%s", out)
	}
	if !strings.Contains(out, "(Priority: none)") {
		t.Errorf("no priority:\n%s", out)
	}
	if out = run("status", "--priority", "medium"); strings.Contains(out, "Nobody chose yet") {
		t.Errorf("it is not of medium priority:\n%s", out)
	}
	resetStatusFlags()
	if out = run("status", "--json"); !strings.Contains(out, `"priority": ""`) {
		t.Errorf("json:\n%s", out)
	}
	resetStatusFlags()

	run("edit", "task-nobody-chose-yet", "--priority", "medium")
	if out = run("status"); !strings.Contains(out, "(Priority: medium)") {
		t.Errorf("a chosen priority shows:\n%s", out)
	}
}
