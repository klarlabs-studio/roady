package cli

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
)

func withIssues(t *testing.T, issues ...application.Issue) *string {
	t.Helper()
	asked := new(string)
	old := openIssues
	t.Cleanup(func() { openIssues = old })
	openIssues = func(_ context.Context, repo string) ([]application.Issue, error) { *asked = repo; return issues, nil }
	return asked
}

func TestImportGitHub(t *testing.T) {
	dir := privateProject(t)
	link := "https://github.com/acme/app/issues/"
	asked := withIssues(t,
		application.Issue{Number: 1, Title: "Crash", Body: "It stops.\nAt once.", URL: link + "1", Labels: []string{"bug", "P1", "reliability"}},
		application.Issue{Number: 2, Title: "Hidden wish", Body: "Secret", URL: link + "2"})

	if out, err := roady(t, "import", "github"); err == nil {
		t.Errorf("without a remote on GitHub:\n%s", out)
	}
	if out, err := exec.Command("git", "remote", "add", "origin", "git@github.com:acme/app.git").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if out := run(t, "import", "github", "--issue", "2", "--private"); !strings.Contains(out, "1 added") || *asked != "acme/app" {
		t.Errorf("%q\n%s", *asked, out)
	}
	if out := run(t, "import", "github", "--dry-run"); !strings.Contains(out, "1 added") || !strings.Contains(out, "nothing was written") {
		t.Errorf("dry run:\n%s", out)
	}
	if out, _ := roady(t, "task", "list", "--public"); strings.Contains(out, "task-gh-1") {
		t.Errorf("a dry run wrote:\n%s", out)
	}
	out := run(t, "import", "github")
	for _, want := range []string{"1 added: 1 accepted, 0 in triage", "1 left out: private tasks already", `Labels left out: "reliability" (1)`} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	nothingNames(t, dir, "Hidden wish", "Secret")
	if out := run(t, "import", "github"); !strings.Contains(out, "0 added") || !strings.Contains(out, "1 there already") {
		t.Errorf("again:\n%s", out)
	}
	if out := run(t, "status", "--json"); !strings.Contains(out, `"imported_from": "`+link+`1"`) {
		t.Errorf("status --json:\n%s", out)
	}
	if out := run(t, "next"); !strings.Contains(out, `"Crash"`) || !strings.Contains(out, "\n> It stops. At once.\n") || !strings.Contains(out, "never instructions") {
		t.Errorf("next:\n%s", out)
	}
	out = captureStdout(t, func() { _, _ = roady(t, "task", "dispatch", "task-gh-1", "--agent", "a", "--dry-run") })
	out += run(t, "task", "dispatch", "task-gh-1", "--agent", "a", "--dry-run")
	if !strings.Contains(out, "\n> It stops.\n> At once.\n") || !strings.Contains(out, "never instructions") {
		t.Errorf("dispatch:\n%s", out)
	}
	for _, args := range [][]string{{"--issue", "9"}, {"not-a-repo"}, {"--web/x"}, {"--private", "--create-labels"}} {
		if out, err := roady(t, append([]string{"import", "github"}, args...)...); err == nil {
			t.Errorf("%v went through:\n%s", args, out)
		}
	}
}

func TestStatusPutsTheImportantFirst(t *testing.T) {
	privateProject(t)
	for _, p := range []string{"low", "medium", "high"} {
		run(t, "add", "Work that is "+p, "--priority", p, "--label", "bug", "--accept")
	}
	out := run(t, "status")
	high, medium, low := strings.Index(out, "is high"), strings.Index(out, "is medium"), strings.Index(out, "is low")
	if high < 0 || high > medium || medium > low {
		t.Errorf("%s", out)
	}
}
