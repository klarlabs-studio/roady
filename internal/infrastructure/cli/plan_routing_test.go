package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

// These commands use the repository plan even when a separate plan exists.
func TestPlanWritesStayInRepositoryPlan(t *testing.T) {
	const sub = "orchard"
	captureDoc := `features:
  - id: captured
    title: Captured feature
    requirements:
      - id: captured-req
        title: Captured requirement
`
	planFile := "# Plan\n\n1. Imported step one\n2. Imported step two\n"

	tests := []struct {
		name  string
		setup [][]string
		stdin string
		args  []string
		file  string
		want  string
	}{
		{name: "goal add", args: []string{"goal", "add", "Water the beds"}, file: "spec.yaml", want: "goal-water-the-beds"},
		{name: "add", args: []string{"add", "Check the gate"}, file: "plan.json", want: "task-check-the-gate"},
		{name: "capture", stdin: captureDoc, args: []string{"capture"}, file: "plan.json", want: "task-captured-req"},
		{name: "spec add", args: []string{"spec", "add", "Garden feature", "A feature"}, file: "spec.yaml", want: "Garden feature"},
		{name: "plan import", args: []string{"plan", "import", "PLANFILE"}, file: "plan.json", want: "Imported step one"},
		{
			name:  "edit",
			setup: [][]string{{"add", "Check the gate"}},
			args:  []string{"edit", "task-check-the-gate", "--title", "Check both gates"},
			file:  "plan.json", want: "Check both gates",
		},
		{
			name:  "goal edit",
			setup: [][]string{{"goal", "add", "Water the beds"}},
			args:  []string{"goal", "edit", "goal-water-the-beds", "--horizon", "later"},
			file:  "spec.yaml", want: "later",
		},
		{
			name:  "triage decline",
			setup: [][]string{{"add", "Check the gate"}},
			args:  []string{"triage", "decline", "task-check-the-gate", "--reason", "Not needed"},
			file:  "tasks.json", want: "Not needed",
		},
		{
			name:  "task start",
			setup: [][]string{{"add", "Check the gate"}, {"triage", "accept", "task-check-the-gate", "-p", "high", "--label", "bug"}},
			args:  []string{"task", "start", "task-check-the-gate"},
			file:  "state.json", want: "in_progress",
		},
		{
			name:  "spec lock",
			setup: [][]string{{"spec", "add", "Locked feature", "A feature"}},
			args:  []string{"spec", "lock"},
			file:  "spec.lock.json", want: "Locked feature",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir, cleanup := withPlainTempDir(t)
			defer cleanup()
			t.Setenv("ROADY_USER", "tester")

			projectPath = ""
			t.Cleanup(func() {
				projectPath, editTitle = "", ""
				editCmd.Flags().VisitAll(func(f *pflag.Flag) { f.Changed = false })
			})

			if _, err := runRoady(t, "", "init", "root", "--non-interactive", "--template", "minimal"); err != nil {
				t.Fatalf("init root: %v", err)
			}
			separate := filepath.Join(dir, ".roady", "projects", sub)
			if err := os.MkdirAll(separate, 0o700); err != nil {
				t.Fatal(err)
			}
			for _, step := range tc.setup {
				if out, err := runRoady(t, "", step...); err != nil {
					t.Fatalf("setup %v: %v\n%s", step, err, out)
				}
			}

			args := append([]string(nil), tc.args...)
			for i, a := range args {
				if a == "PLANFILE" {
					p := filepath.Join(dir, "plan.md")
					if err := os.WriteFile(p, []byte(planFile), 0o600); err != nil {
						t.Fatal(err)
					}
					args[i] = p
				}
			}
			out, err := runRoady(t, tc.stdin, args...)
			if err != nil {
				t.Fatalf("%v: %v\n%s", args, err, out)
			}

			got, err := os.ReadFile(filepath.Join(dir, ".roady", tc.file)) // #nosec G304 -- test fixture
			if err != nil || !strings.Contains(string(got), tc.want) {
				t.Errorf("%s lacks %q (%v):\n%s", tc.file, tc.want, err, got)
			}
			entries, err := os.ReadDir(separate)
			if err != nil || len(entries) != 0 {
				t.Errorf("separate plan was changed: %v, %v", entries, err)
			}
		})
	}
}

func TestPlanReadsAgreeWithWrites(t *testing.T) {
	_, cleanup := withPlainTempDir(t)
	defer cleanup()
	t.Setenv("ROADY_USER", "tester")

	projectPath = ""
	t.Cleanup(func() { projectPath = "" })

	steps := [][]string{
		{"init", "root", "--non-interactive", "--template", "minimal"},
		{"goal", "add", "Water the beds"},
		{"add", "Check the gate"},
	}
	for _, s := range steps {
		if out, err := runRoady(t, "", s...); err != nil {
			t.Fatalf("%v: %v\n%s", s, err, out)
		}
	}

	reads := []struct {
		args []string
		want string
	}{
		{[]string{"goal", "list"}, "Water the beds"},
		{[]string{"task", "list"}, "task-check-the-gate"},
		{[]string{"status"}, "Check the gate"},
		{[]string{"status"}, "Audit Trail: .roady/events.jsonl"},
	}
	for _, r := range reads {
		t.Run(strings.Join(r.args, " "), func(t *testing.T) {
			out, err := runRoady(t, "", r.args...)
			if err != nil {
				t.Fatalf("%v: %v\n%s", r.args, err, out)
			}
			if !strings.Contains(out, r.want) {
				t.Errorf("%v lacks %q:\n%s", r.args, r.want, out)
			}

		})
	}
}
