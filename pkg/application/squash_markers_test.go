package application_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// branchWithTwoTasks leaves a repository on main with a branch "work" whose
// two commits name t1 and t2.
func branchWithTwoTasks(t *testing.T) (git func(args ...string)) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dir := t.TempDir()
	git = func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	commit := func(file, message string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(message), 0o600); err != nil {
			t.Fatal(err)
		}
		git("add", file)
		git("commit", "-q", "-m", message)
	}
	git("init", "-q", "-b", "main")
	git("config", "roady.defaultBranch", "main")
	commit("start", "start")
	git("checkout", "-q", "-b", "work")
	commit("one", "feat: one [roady:t1]\n\nWhy, and not to be confused with [roady:t3].")
	commit("two", "feat: two [roady:t2]")
	git("checkout", "-q", "main")
	t.Chdir(dir)
	return git
}

func threeTaskService(t *testing.T) (*MockRepo, *application.GitService) {
	t.Helper()
	repo := &MockRepo{
		Plan: &planning.Plan{
			ID: "p1", ApprovalStatus: planning.ApprovalApproved,
			Tasks: []planning.Task{{ID: "t1", Title: "One"}, {ID: "t2", Title: "Two"}, {ID: "t3", Title: "Three"}},
		},
		State:  planning.NewExecutionState("p1"),
		Policy: &domain.PolicyConfig{MaxWIP: 5},
	}
	audit := application.NewAuditService(repo)
	return repo, application.NewGitService(repo, "", application.NewTaskService(repo, audit, application.NewPolicyService(repo)))
}

// A squash merge keeps the branch's subjects in the body of one commit. Sync
// read only the subject, so none of the branch's tasks was completed.
func TestSyncFindsMarkersOfASquashMerge(t *testing.T) {
	for name, squash := range map[string]func(git func(...string)){
		// What GitHub writes for a pull request with several commits.
		"GitHub": func(git func(...string)) {
			git("merge", "-q", "--squash", "work")
			git("commit", "-q", "-m", "Add one and two (#7)", "-m",
				"* feat: one [roady:t1]\n\nWhy, and not to be confused with [roady:t3].\n\n* feat: two [roady:t2]")
		},
		// What git itself proposes after merge --squash.
		"git": func(git func(...string)) {
			git("merge", "-q", "--squash", "work")
			git("commit", "-q", "--no-edit")
		},
	} {
		t.Run(name, func(t *testing.T) {
			squash(branchWithTwoTasks(t))
			repo, svc := threeTaskService(t)
			results, err := svc.SyncMarkers(1)
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{"t1", "t2"} {
				if got := repo.State.GetTaskStatus(id); got != planning.StatusDone {
					t.Errorf("%s is %s", id, got)
				}
			}
			if got := repo.State.GetTaskStatus("t3"); got != planning.StatusPending {
				t.Errorf("t3 is only mentioned in a commit's text, but is %s", got)
			}
			if t.Failed() {
				t.Log(strings.Join(results, "\n"))
			}

			// The commit is claimed, so nobody is asked which task it served.
			suggestions, err := svc.Suggest(0)
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range suggestions {
				if s.Commit.Subject != "start" {
					t.Errorf("unclaimed: %+v", s.Commit)
				}
			}
		})
	}
}

// A marker in the text of an ordinary commit is prose, not a claim.
func TestSyncLeavesMarkersInACommitTextAlone(t *testing.T) {
	git := branchWithTwoTasks(t)
	git("commit", "-q", "--allow-empty", "-m", "docs: markers", "-m", "Write [roady:t1] in the subject.\n\n    git commit -m \"x [roady:t2]\"")
	repo, svc := threeTaskService(t)
	if _, err := svc.SyncMarkers(1); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"t1", "t2"} {
		if got := repo.State.GetTaskStatus(id); got != planning.StatusPending {
			t.Errorf("%s is %s", id, got)
		}
	}
}

// The second marker of a task counts when one in between finished what the
// first was waiting for.
func TestSyncReadsRepeatedMarkers(t *testing.T) {
	git := branchWithTwoTasks(t)
	git("commit", "-q", "--allow-empty", "-m", "both [roady:t1] [roady:t2] [roady:t1]")
	repo, svc := threeTaskService(t)
	repo.Plan.Tasks[0].DependsOn = []string{"t2"}
	if _, err := svc.SyncMarkers(1); err != nil {
		t.Fatal(err)
	}
	if got := repo.State.GetTaskStatus("t1"); got != planning.StatusDone {
		t.Errorf("t1 is %s", got)
	}
}

// The title of a squashed pull request comes after its commits: its task can
// wait for theirs.
func TestSyncReadsTheTitleOfASquashLast(t *testing.T) {
	git := branchWithTwoTasks(t)
	git("commit", "-q", "--allow-empty", "-m", "feat: all [roady:t3] (#7)", "-m", "* one [roady:t1]\n\n* two [roady:t2]")
	repo, svc := threeTaskService(t)
	repo.Plan.Tasks[2].DependsOn = []string{"t1", "t2"}
	if _, err := svc.SyncMarkers(1); err != nil {
		t.Fatal(err)
	}
	if got := repo.State.GetTaskStatus("t3"); got != planning.StatusDone {
		t.Errorf("t3 is %s", got)
	}
}

// The subject of a revert repeats the marker of the work it takes back.
func TestARevertCompletesNothing(t *testing.T) {
	git := branchWithTwoTasks(t)
	git("checkout", "-q", "work")
	git("revert", "--no-edit", "HEAD")
	repo, svc := threeTaskService(t)
	results, err := svc.SyncMarkers(1)
	if err != nil || len(results) != 1 || !strings.Contains(results[0], "it is in a revert") || repo.State.GetTaskStatus("t2") != planning.StatusPending {
		t.Errorf("%v %v, t2 is %s", err, results, repo.State.GetTaskStatus("t2"))
	}
}
