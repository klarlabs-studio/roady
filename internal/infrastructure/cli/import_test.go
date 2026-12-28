package cli

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/internal/infrastructure/github"
	"github.com/felixgeelhaar/roady/pkg/application"
)

func withIssues(t *testing.T, issues ...application.Issue) *string {
	t.Helper()
	asked := new(string)
	old, oldVisibility := openIssues, visibilityOf
	t.Cleanup(func() { openIssues, visibilityOf = old, oldVisibility })
	visibilityOf = func(context.Context, string) github.Visibility { return github.Public }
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

// Who may read the source decides where its issues may go.
func TestImportAsksWhoCanReadTheSource(t *testing.T) {
	const own, other = "acme/app", "acme/secret"
	for name, tc := range map[string]struct {
		seen   github.Visibility
		repo   string
		flag   string
		ok     bool
		says   string
		always bool // also without --dry-run
		push   string
	}{
		"public, own":                    {github.Public, own, "", true, "is public", false, ""},
		"public, other":                  {github.Public, other, "", true, "is public", false, ""},
		"private, own":                   {github.Private, own, "", true, "lies in the same repository", true, ""},
		"private, own, other case":       {github.Private, "Acme/App", "", true, "lies in the same repository", true, ""},
		"internal, own":                  {github.Internal, own, "", true, "lies in the same repository", true, ""},
		"unknown, own":                   {github.Unknown, own, "", true, "GitHub does not say", true, ""},
		"private, other":                 {github.Private, other, "", false, "is private, and this project is another repository", true, ""},
		"internal, other":                {github.Internal, other, "", false, "is internal, and this project is another repository", true, ""},
		"unknown, other":                 {github.Unknown, other, "", false, "GitHub does not say", true, ""},
		"private, other, outside":        {github.Private, other, "--private", true, "stay outside the repository", false, ""},
		"unknown, other, outside":        {github.Unknown, other, "--private", true, "stay outside the repository", false, ""},
		"private, other, on word":        {github.Private, other, "--publish-private-issues", true, "will be able to read its issues", true, ""},
		"unknown, other, on word":        {github.Unknown, other, "--publish-private-issues", true, "will be able to read its issues", true, ""},
		"private, own, pushed elsewhere": {github.Private, own, "", false, "or pushes to one", true, "https://github.com/acme/public.git"},
		"private, own, pushed by ssh":    {github.Private, own, "", true, "lies in the same repository", true, "git@github.com:acme/app.git"},
	} {
		t.Run(name, func(t *testing.T) {
			privateProject(t)
			if out, err := exec.Command("git", "remote", "add", "origin", "https://github.com/"+own+".git").CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
			if tc.push != "" {
				if out, err := exec.Command("git", "remote", "set-url", "--push", "origin", tc.push).CombinedOutput(); err != nil {
					t.Fatalf("%v %s", err, out)
				}
			}
			newPrivate(t, "So that a dry run finds the place")
			asked := withIssues(t, application.Issue{Number: 1, Title: "Theirs", URL: "https://github.com/" + tc.repo + "/issues/1"})
			visibilityOf = func(context.Context, string) github.Visibility { return tc.seen }
			for _, dry := range []bool{true, false} {
				args := []string{"import", "github", tc.repo}
				if tc.flag != "" {
					args = append(args, tc.flag)
				}
				if dry {
					args = append(args, "--dry-run")
				}
				*asked = ""
				var notes bytes.Buffer
				RootCmd.SetErr(&notes)
				out, err := roady(t, args...)
				RootCmd.SetErr(nil)
				said := notes.String()
				if err != nil {
					said += err.Error()
				}
				if (err == nil) != tc.ok || strings.Contains(said, tc.says) != (dry || tc.always) {
					t.Errorf("%v: %v %q\n%s", args, err, said, out)
				}
				if !tc.ok && *asked != "" {
					t.Errorf("%v read the issues before it refused", args)
				}
			}
		})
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
