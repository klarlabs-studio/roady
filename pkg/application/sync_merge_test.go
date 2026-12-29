package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// A mark completes a task only when the marked work is merged, whatever the
// task was doing: nobody submitting it does not make it any more merged.
func TestSyncCompletesOpenWorkOnlyWhenMerged(t *testing.T) {
	type git = func(...string)
	unmerged := func(g git) { g("config", "roady.defaultBranch", "main"); g("checkout", "-q", "work") }
	for name, tc := range map[string]struct {
		arrange func(git)
		was     planning.TaskStatus
		want    planning.TaskStatus
		says    string
	}{
		"in progress, unmerged": {unmerged, planning.StatusInProgress, planning.StatusInProgress, "not completed: work with its mark is not merged into main"},
		// Unmerged work does not start a task either: nobody would hold it.
		"not started, unmerged": {unmerged, planning.StatusPending, planning.StatusPending, "not merged into main"},
		"default unknown":       {func(g git) { g("config", "--unset", "roady.defaultBranch"); g("merge", "-q", "work") }, planning.StatusInProgress, planning.StatusInProgress, "default branch is unknown"},
		"merged": {func(g git) { g("config", "roady.defaultBranch", "main"); g("merge", "-q", "work") },
			planning.StatusInProgress, planning.StatusDone, "completed via"},
	} {
		t.Run(name, func(t *testing.T) {
			g := branchWithTwoTasks(t)
			tc.arrange(g)
			repo, svc := threeTaskService(t)
			repo.State.TaskStates["t1"] = planning.TaskResult{Status: tc.was}
			results, err := svc.SyncMarkers(5)
			must(t, err)
			out := strings.Join(results, "\n")
			if got := repo.State.GetTaskStatus("t1"); got != tc.want {
				t.Errorf("t1 is %s\n%s", got, out)
			}
			if !strings.Contains(out, tc.says) {
				t.Errorf("want %q:\n%s", tc.says, out)
			}
			if len(repo.State.TaskStates["t1"].Evidence) == 0 {
				t.Errorf("the commit is linked either way:\n%s", out)
			}
		})
	}
}

// The mark of the work that was reopened says nothing about the work to be
// done again.
func TestSyncDoesNotCompleteAReopenedTaskByItsOldMark(t *testing.T) {
	for name, reopen := range map[string]func(*application.TaskService) error{
		"task reopen": func(s *application.TaskService) error { return s.TransitionTask("t1", "reopen", "ben", "") },
		"ReopenTask":  func(s *application.TaskService) error { return s.ReopenTask(context.Background(), "t1") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("GIT_COMMITTER_DATE", time.Now().Add(-time.Hour).Format(time.RFC3339))
			g := branchWithTwoTasks(t)
			g("config", "roady.defaultBranch", "main")
			g("merge", "-q", "work")
			repo, svc := threeTaskService(t)
			_, err := svc.SyncMarkers(5)
			must(t, err)
			tasks := application.NewTaskService(repo, application.NewAuditService(repo), application.NewPolicyService(repo))
			must(t, reopen(tasks))

			results, err := svc.SyncMarkers(5)
			must(t, err)
			out := strings.Join(results, "\n")
			if got := repo.State.GetTaskStatus("t1"); got != planning.StatusPending {
				t.Fatalf("t1 is %s\n%s", got, out)
			}
			if !strings.Contains(out, "it was reopened after") {
				t.Errorf("say why:\n%s", out)
			}

			// Work committed after the reopening counts again.
			t.Setenv("GIT_COMMITTER_DATE", time.Now().Add(time.Minute).Format(time.RFC3339))
			g("commit", "-q", "--allow-empty", "-m", "again [roady:t1]")
			results, err = svc.SyncMarkers(5)
			must(t, err)
			if got := repo.State.GetTaskStatus("t1"); got != planning.StatusDone {
				t.Errorf("t1 is %s\n%s", got, strings.Join(results, "\n"))
			}
		})
	}
}

// reopenedMeanwhile reopens t1, as another worktree would, at a later read of
// the state.
type reopenedMeanwhile struct {
	*MockRepo
	after *int
}

func (r reopenedMeanwhile) LoadState() (*planning.ExecutionState, error) {
	if *r.after--; *r.after == 0 {
		r.State.Reopen("t1", time.Now())
	}
	return r.MockRepo.LoadState()
}

// Whenever a finished task is reopened while sync runs, the unmerged commit
// that sync is reading does not complete it.
func TestSyncDoesNotCompleteWhatIsReopenedWhileItRuns(t *testing.T) {
	for after := 1; after <= 12; after++ {
		g := branchWithTwoTasks(t)
		g("config", "roady.defaultBranch", "main")
		g("checkout", "-q", "work")
		g("commit", "-q", "--allow-empty", "-m", "more [roady:t1]")
		mock, _ := threeTaskService(t)
		mock.State.TaskStates["t1"] = planning.TaskResult{Status: planning.StatusDone}
		n := after
		repo := reopenedMeanwhile{mock, &n}
		svc := application.NewGitService(repo, "", application.NewTaskService(repo, application.NewAuditService(repo), application.NewPolicyService(repo)))
		results, err := svc.SyncMarkers(1)
		must(t, err)
		if n <= 0 && mock.State.GetTaskStatus("t1") == planning.StatusDone {
			t.Errorf("after %d: %s\n%+v", after, strings.Join(results, "\n"), mock.State.TaskStates["t1"])
		}
	}
}

// A commit linked before the reopening is the old work, whatever its date says.
func TestSyncDoesNotTrustTheDateOfACommitLinkedBeforeAReopening(t *testing.T) {
	t.Setenv("GIT_COMMITTER_DATE", time.Now().Add(time.Hour).Format(time.RFC3339))
	g := branchWithTwoTasks(t)
	g("merge", "-q", "work")
	repo, svc := threeTaskService(t)
	_, err := svc.SyncMarkers(5)
	must(t, err)
	repo.State.Reopen("t1", time.Now())
	results, err := svc.SyncMarkers(5)
	must(t, err)
	if got := repo.State.GetTaskStatus("t1"); got != planning.StatusPending {
		t.Errorf("t1 is %s\n%s", got, strings.Join(results, "\n"))
	}
}

// Nor does a merged old mark complete a task reopened while sync runs, beside
// another task that is open.
func TestSyncDoesNotCompleteByAnOldMarkWhatIsReopenedWhileItRuns(t *testing.T) {
	t.Setenv("GIT_COMMITTER_DATE", time.Now().Add(-time.Hour).Format(time.RFC3339))
	for after := 1; after <= 12; after++ {
		g := branchWithTwoTasks(t)
		g("merge", "-q", "work")
		mock, _ := threeTaskService(t)
		mock.State.TaskStates["t1"] = planning.TaskResult{Status: planning.StatusDone}
		n := after
		repo := reopenedMeanwhile{mock, &n}
		svc := application.NewGitService(repo, "", application.NewTaskService(repo, application.NewAuditService(repo), application.NewPolicyService(repo)))
		results, err := svc.SyncMarkers(5)
		must(t, err)
		if n <= 0 && mock.State.GetTaskStatus("t1") == planning.StatusDone {
			t.Errorf("after %d: %s", after, strings.Join(results, "\n"))
		}
	}
}

// planUnread fails one read of the plan.
type planUnread struct {
	*MockRepo
	after *int
}

func (r planUnread) LoadPlan() (*planning.Plan, error) {
	if *r.after--; *r.after == 0 {
		return nil, errors.New("plan.json is busy")
	}
	return r.MockRepo.LoadPlan()
}

// Whichever read of the plan fails, an unmerged commit completes nothing.
func TestSyncDoesNotSkipTheGateWhenThePlanCannotBeRead(t *testing.T) {
	for after := 1; after <= 8; after++ {
		g := branchWithTwoTasks(t)
		g("config", "roady.defaultBranch", "main")
		g("checkout", "-q", "work")
		mock, _ := threeTaskService(t)
		mock.State.TaskStates["t1"] = planning.TaskResult{Status: planning.StatusInProgress}
		n := after
		repo := planUnread{mock, &n}
		svc := application.NewGitService(repo, "", application.NewTaskService(repo, application.NewAuditService(repo), application.NewPolicyService(repo)))
		results, err := svc.SyncMarkers(5)
		must(t, err)
		if got := mock.State.GetTaskStatus("t1"); got == planning.StatusDone {
			t.Errorf("after %d: %s", after, strings.Join(results, "\n"))
		}
	}
}

// planGrows lacks t1 for the first reads of the plan.
type planGrows struct {
	*MockRepo
	without *int
}

func (r planGrows) LoadPlan() (*planning.Plan, error) {
	plan, err := r.MockRepo.LoadPlan()
	if *r.without > 0 {
		*r.without--
		short := *plan
		short.Tasks = plan.Tasks[1:]
		return &short, err
	}
	return plan, err
}

// A task added to the plan while sync runs is not completed past the gate.
func TestSyncDoesNotCompleteWhatEntersThePlanWhileItRuns(t *testing.T) {
	for without := 1; without <= 4; without++ {
		g := branchWithTwoTasks(t)
		g("config", "roady.defaultBranch", "main")
		g("checkout", "-q", "work")
		mock, _ := threeTaskService(t)
		n := without
		repo := planGrows{mock, &n}
		svc := application.NewGitService(repo, "", application.NewTaskService(repo, application.NewAuditService(repo), application.NewPolicyService(repo)))
		results, err := svc.SyncMarkers(5)
		must(t, err)
		if got := mock.State.GetTaskStatus("t1"); got == planning.StatusDone {
			t.Errorf("without %d: %s", without, strings.Join(results, "\n"))
		}
	}
}

// A mark from before the reopening can complete nothing, so it does not hold
// back the merged work done again either.
func TestSyncIsNotHeldBackByTheMarkOfReopenedWork(t *testing.T) {
	t.Setenv("GIT_COMMITTER_DATE", time.Now().Add(-time.Hour).Format(time.RFC3339))
	g := branchWithTwoTasks(t)
	g("config", "roady.defaultBranch", "main")
	repo, svc := threeTaskService(t)
	repo.State.Reopen("t1", time.Now())

	t.Setenv("GIT_COMMITTER_DATE", time.Now().Add(time.Minute).Format(time.RFC3339))
	g("commit", "-q", "--allow-empty", "-m", "again [roady:t1]")
	g("checkout", "-q", "work")
	g("merge", "-q", "--no-edit", "main")

	results, err := svc.SyncMarkers(9)
	must(t, err)
	if got := repo.State.GetTaskStatus("t1"); got != planning.StatusDone {
		t.Errorf("t1 is %s\n%s", got, strings.Join(results, "\n"))
	}
}
