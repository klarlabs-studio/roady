package application_test

import (
	"errors"
	"testing"
	"time"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/project"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// lapse lets ana's claim on a run out; released also lets somebody's next
// command free the task.
func lapse(t *testing.T, released bool) (*MockRepo, *application.TaskService) {
	t.Helper()
	repo, svc := reviewProject(t)
	must(t, svc.TransitionTask("a", "start", "ana", ""))
	repo.State.TaskStates["a"].Lease.ExpiresAt = time.Now().Add(-time.Minute)
	if released {
		ids, err := svc.ReleaseExpiredClaims("ben")
		must(t, err)
		if len(ids) != 1 || repo.State.GetTaskStatus("a") != planning.StatusPending || repo.State.TaskStates["a"].Owner != "" {
			t.Fatalf("a claim nobody works on still ends: %v %+v", ids, repo.State.TaskStates["a"])
		}
	}
	return repo, svc
}

func TestTheLastHolderFinishesALapsedClaim(t *testing.T) {
	for _, released := range []bool{false, true} {
		repo, svc := lapse(t, released)
		must(t, svc.TransitionTask("a", "complete", "ana", ""))
		if r := repo.State.TaskStates["a"]; r.Status != planning.StatusDone || r.Owner != "ana" || r.Lease != nil {
			t.Errorf("released=%v complete: %+v", released, r)
		}

		repo, svc = lapse(t, released)
		must(t, svc.Submit("a", "ana", ""))
		if review, ok := repo.State.Review("a"); !ok || review.By != "ana" {
			t.Errorf("released=%v submit: %+v", released, repo.State.TaskStates["a"])
		}
	}
}

func TestALapsedClaimIsOnlyTheLastHoldersToFinish(t *testing.T) {
	for name, since := range map[string]func(*application.TaskService){
		"somebody else":  nil,
		"ben started it": func(s *application.TaskService) { must(t, s.TransitionTask("a", "start", "ben", "")) },
		"ben started, stopped": func(s *application.TaskService) {
			must(t, s.TransitionTask("a", "start", "ben", ""))
			must(t, s.TransitionTask("a", "stop", "ben", ""))
		},
		"blocked since": func(s *application.TaskService) {
			must(t, s.TransitionTask("a", "block", "ben", "waiting"))
			must(t, s.TransitionTask("a", "unblock", "ben", ""))
		},
	} {
		for _, released := range []bool{false, true} {
			if since == nil && released {
				continue
			}
			if name == "blocked since" && !released {
				continue // only a released task can be blocked by another
			}
			_, svc := lapse(t, released)
			who := "ana"
			if since == nil {
				who = "ben"
			} else {
				since(svc)
			}
			if err := svc.TransitionTask("a", "complete", who, ""); err == nil {
				t.Errorf("%s (released=%v): %s completed it", name, released, who)
			}
			if err := svc.Submit("a", who, ""); err == nil {
				t.Errorf("%s (released=%v): %s submitted it", name, released, who)
			}
		}
	}
}

// takenMeanwhile lets somebody claim the task between the look at the state
// and the save.
type takenMeanwhile struct {
	*storage.FilesystemRepository
	take func()
}

func (r *takenMeanwhile) LoadState() (*planning.ExecutionState, error) {
	s, err := r.FilesystemRepository.LoadState()
	if take := r.take; take != nil {
		r.take = nil
		take()
	}
	return s, err
}

func TestFinishingALapsedClaimLosesToAStartInBetween(t *testing.T) {
	disk := storage.NewFilesystemRepository(t.TempDir())
	must(t, disk.Initialize())
	must(t, disk.SavePlan(&planning.Plan{ID: "p1", ApprovalStatus: planning.ApprovalApproved, Tasks: []planning.Task{{ID: "a", Title: "A"}}}))
	state := planning.NewExecutionState("p1")
	state.TaskStates["a"] = planning.TaskResult{Status: planning.StatusPending,
		Lease: &planning.Lease{Holder: "ana", ExpiresAt: time.Now().Add(-time.Minute)}}
	must(t, disk.SaveState(state))

	repo := &takenMeanwhile{FilesystemRepository: disk}
	coordinator := application.NewProjectCoordinator(repo, nil)
	repo.take = func() {
		other := application.NewProjectCoordinator(disk, nil)
		must(t, other.StartTask(t.Context(), "a", "ben"))
	}
	_, err := coordinator.CompleteTaskAs(t.Context(), "a", "", project.Claimant{Name: "ana", FinishLapsed: true})
	var conflict *planning.ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("want a conflict, got %v", err)
	}
	now, err := disk.LoadState()
	must(t, err)
	if r := now.TaskStates["a"]; r.Status != planning.StatusInProgress || r.Owner != "ben" {
		t.Errorf("ben keeps the task: %+v", r)
	}
}

// Moved to the backlog since, it is not the old holder's to finish.
func TestALapsedClaimDoesNotReachIntoTheBacklog(t *testing.T) {
	repo, svc := lapse(t, true)
	must(t, repo.Plan.Tasks[0].MoveTo(planning.BoardBacklog, time.Now(), planning.BoardTodo))
	if err := svc.TransitionTask("a", "complete", "ana", ""); err == nil {
		t.Error("completed")
	}
	if err := svc.Submit("a", "ana", ""); err == nil {
		t.Error("submitted")
	}
}

func TestRebuildKeepsWhoFinishedAReleasedTask(t *testing.T) {
	for _, event := range []string{"complete", "submit"} {
		repo, svc := lapse(t, true)
		if event == "submit" {
			must(t, svc.Submit("a", "ana", ""))
		} else {
			must(t, svc.TransitionTask("a", "complete", "ana", ""))
		}
		rebuilt, _, err := application.NewStateRebuildService(repo).Rebuild()
		must(t, err)
		if got := rebuilt.TaskStates["a"].Owner; got != "ana" {
			t.Errorf("%s: owner %q", event, got)
		}
	}
}
