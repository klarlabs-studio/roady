package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

// snapshotRootProject hashes every file of the root project under .roady/,
// leaving out the sub-projects, so a test can prove a sub-project command
// did not touch it.
func snapshotRootProject(t *testing.T, root string) map[string]string {
	t.Helper()
	base := filepath.Join(root, ".roady")
	snap := map[string]string{}
	err := filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(base, path)
		if d.IsDir() {
			if rel == "projects" {
				return filepath.SkipDir
			}
			return nil
		}
		raw, err := os.ReadFile(path) // #nosec G304 -- test fixture
		if err != nil {
			return err
		}
		sum := sha256.Sum256(raw)
		snap[rel] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot root project: %v", err)
	}
	return snap
}

func TestAuditLogPath(t *testing.T) {
	for project, want := range map[string]string{
		"":                 ".roady/events.jsonl",
		"learning-journey": ".roady/projects/learning-journey/events.jsonl",
	} {
		if got := auditLogPath(project); got != want {
			t.Errorf("auditLogPath(%q) = %q, want %q", project, got, want)
		}
	}
}

func readSubFile(t *testing.T, root, project, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, ".roady", "projects", project, name)) // #nosec G304 -- test fixture
	if err != nil {
		t.Fatalf("read %s of %s: %v", name, project, err)
	}
	return string(raw)
}

// Issue #154: every project-scoped command must read and write the project
// --project (or ROADY_PROJECT) names, and leave the root project as it was.
func TestProjectFlagScopesEveryWrite(t *testing.T) {
	const sub = "learning-journey"
	captureDoc := `features:
  - id: captured
    title: Captured feature
    requirements:
      - id: captured-req
        title: Captured requirement
`
	planFile := "# Plan\n\n1. Imported step one\n2. Imported step two\n"

	tests := []struct {
		name   string
		setup  [][]string // run in the sub-project before the snapshot
		stdin  string
		args   []string // run with -P <sub>
		file   string   // the sub-project file the write must land in
		want   string
		viaEnv bool // select the sub-project with ROADY_PROJECT instead of -P
	}{
		{name: "goal add", args: []string{"goal", "add", "Sub goal"}, file: "spec.yaml", want: "goal-sub-goal"},
		{name: "add", args: []string{"add", "Sub task"}, file: "plan.json", want: "task-sub-task"},
		{name: "add via ROADY_PROJECT", args: []string{"add", "Env task"}, file: "plan.json", want: "task-env-task", viaEnv: true},
		{name: "capture", stdin: captureDoc, args: []string{"capture"}, file: "plan.json", want: "task-captured-req"},
		{name: "spec add", args: []string{"spec", "add", "Sub feature", "A feature"}, file: "spec.yaml", want: "Sub feature"},
		{name: "plan import", args: []string{"plan", "import", "PLANFILE"}, file: "plan.json", want: "Imported step one"},
		{
			name:  "edit",
			setup: [][]string{{"add", "Sub task"}},
			args:  []string{"edit", "task-sub-task", "--title", "Renamed sub task"},
			file:  "plan.json", want: "Renamed sub task",
		},
		{
			name:  "goal edit",
			setup: [][]string{{"goal", "add", "Sub goal"}},
			args:  []string{"goal", "edit", "goal-sub-goal", "--horizon", "later"},
			file:  "spec.yaml", want: "later",
		},
		{
			name:  "triage decline",
			setup: [][]string{{"add", "Sub task"}},
			args:  []string{"triage", "decline", "task-sub-task", "--reason", "Not needed"},
			file:  "tasks.json", want: "Not needed",
		},
		{
			name:  "task start",
			setup: [][]string{{"add", "Sub task"}, {"triage", "accept", "task-sub-task", "-p", "high", "--label", "bug"}},
			args:  []string{"task", "start", "task-sub-task"},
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
			t.Setenv("ROADY_PROJECT", "")
			subProjectFlag, projectPath = "", ""
			t.Cleanup(func() {
				subProjectFlag, projectPath, editTitle = "", "", ""
				editCmd.Flags().VisitAll(func(f *pflag.Flag) { f.Changed = false })
			})

			if _, err := runRoady(t, "", "init", "root", "--non-interactive", "--template", "minimal"); err != nil {
				t.Fatalf("init root: %v", err)
			}
			if _, err := runRoady(t, "", "-P", sub, "init", "--non-interactive", "--template", "minimal"); err != nil {
				t.Fatalf("init %s: %v", sub, err)
			}
			for _, step := range tc.setup {
				if out, err := runRoady(t, "", append([]string{"-P", sub}, step...)...); err != nil {
					t.Fatalf("setup %v: %v\n%s", step, err, out)
				}
			}
			subProjectFlag = ""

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
			if tc.viaEnv {
				t.Setenv("ROADY_PROJECT", sub)
			} else {
				args = append([]string{"-P", sub}, args...)
			}

			before := snapshotRootProject(t, dir)
			out, err := runRoady(t, tc.stdin, args...)
			if err != nil {
				t.Fatalf("%v: %v\n%s", args, err, out)
			}

			if got := readSubFile(t, dir, sub, tc.file); !strings.Contains(got, tc.want) {
				t.Errorf("%s of %s lacks %q:\n%s", tc.file, sub, tc.want, got)
			}
			after := snapshotRootProject(t, dir)
			for name, sum := range after {
				if before[name] != sum {
					t.Errorf("root project file %s changed", name)
				}
			}
			for name := range before {
				if _, ok := after[name]; !ok {
					t.Errorf("root project file %s removed", name)
				}
			}
		})
	}
}

// Reads agree with the writes: status, goal list and task list of the
// sub-project show what was captured there, and the root project shows none
// of it.
func TestProjectFlagReadsAgreeWithWrites(t *testing.T) {
	const sub = "learning-journey"
	_, cleanup := withPlainTempDir(t)
	defer cleanup()
	t.Setenv("ROADY_USER", "tester")
	t.Setenv("ROADY_PROJECT", "")
	subProjectFlag, projectPath = "", ""
	t.Cleanup(func() { subProjectFlag, projectPath = "", "" })

	steps := [][]string{
		{"init", "root", "--non-interactive", "--template", "minimal"},
		{"-P", sub, "init", "--non-interactive", "--template", "minimal"},
		{"-P", sub, "goal", "add", "Sub goal"},
		{"-P", sub, "add", "Sub task"},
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
		{[]string{"goal", "list"}, "Sub goal"},
		{[]string{"task", "list"}, "task-sub-task"},
		{[]string{"status"}, "Sub task"},
	}
	for _, r := range reads {
		t.Run(strings.Join(r.args, " "), func(t *testing.T) {
			out, err := runRoady(t, "", append([]string{"-P", sub}, r.args...)...)
			if err != nil {
				t.Fatalf("-P %s %v: %v\n%s", sub, r.args, err, out)
			}
			if !strings.Contains(out, r.want) {
				t.Errorf("-P %s %v lacks %q:\n%s", sub, r.args, r.want, out)
			}
			subProjectFlag = ""
			out, _ = runRoady(t, "", r.args...)
			if strings.Contains(out, r.want) {
				t.Errorf("root %v shows %q from the sub-project:\n%s", r.args, r.want, out)
			}
		})
	}
}

// A sub-project that was never initialised gets the init hint rather than
// the root project's state.
func TestEmptyStateHintForMissingSubProject(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".roady"), 0o750); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(dir, ".roady", "projects", "ghost")
	step, ok := emptyStateHintForProject(dir, base, "ghost")
	if !ok || step.Stage != "no-project" || step.Command != "roady --project ghost init" {
		t.Fatalf("got %+v, %v", step, ok)
	}
}

// Building a workspace with wiring.NewWorkspace targets the root project
// whatever --project says, which is how #154 happened. Commands go through
// workspaceFor; the one repository-wide read is listed here on purpose.
func TestCLIBuildsWorkspacesForTheSelectedProject(t *testing.T) {
	allowed := map[string]int{"hook.go": 1} // plan_files_allow is repository-wide
	fset := token.NewFileSet()
	sources, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]int{}
	for _, name := range sources {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "NewWorkspace" {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == "wiring" {
				found[name]++
				if found[name] > allowed[name] {
					t.Errorf("%s: wiring.NewWorkspace ignores --project; use workspaceFor",
						fset.Position(call.Pos()))
				}
			}
			return true
		})
	}
}
