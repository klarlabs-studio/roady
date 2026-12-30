package cli

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// With -C the commits are those of the project, not of the folder the command
// runs in, even when that is a repository that names the same task.
func TestGitCommandsReadTheProjectsCommits(t *testing.T) {
	project := privateProject(t)
	for name, value := range map[string]string{"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.com",
		"GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.com"} {
		t.Setenv(name, value)
	}
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput() // #nosec G204 -- fixed words of the test
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if out, err := runRoady(t, "tasks:\n  - {id: one, title: One thing}\n  - {id: two, title: Another matter}\n", "capture"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	run(t, "triage", "accept", "one", "--priority", "high", "--label", "bug")
	run(t, "plan", "approve")
	git(project, "add", ".")
	git(project, "commit", "-q", "-m", "chore: start")
	// The project has no remote: it names its default branch.
	git(project, "config", "roady.defaultBranch", git(project, "rev-parse", "--abbrev-ref", "HEAD"))

	elsewhere := t.TempDir()
	git(elsewhere, "init", "-q")
	git(elsewhere, "commit", "-q", "--allow-empty", "-m", "feat: not ours [roady:one]")
	t.Chdir(elsewhere)

	// The commands print to stdout themselves.
	there := func(args ...string) string {
		t.Helper()
		var err error
		var out string
		printed := captureStdout(t, func() { out, err = roady(t, append([]string{"-C", project}, args...)...) })
		if err != nil {
			t.Errorf("%v: %v", args, err)
		}
		return printed + out
	}
	if out := there("git", "sync"); strings.Contains(out, "Task one") {
		t.Errorf("took a commit of the current folder:\n%s", out)
	}
	git(project, "commit", "-q", "--allow-empty", "-m", "feat: ours [roady:one]")
	ours := git(project, "rev-parse", "HEAD")
	if out := there("git", "sync"); !strings.Contains(out, "completed via "+ours[:8]) {
		t.Errorf("did not take the commit of the project:\n%s", out)
	}
	if out := there("git", "link", "HEAD", "two"); !strings.Contains(out, ours[:8]) {
		t.Errorf("linked another commit than %s:\n%s", ours[:8], out)
	}
	if err := os.WriteFile(project+"/work.txt", []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	git(project, "add", "work.txt")
	git(project, "commit", "-q", "-m", "feat: work nobody named")
	if out := there("git", "suggest"); !strings.Contains(out, "work nobody named") {
		t.Errorf("suggests from another history:\n%s", out)
	}
}
