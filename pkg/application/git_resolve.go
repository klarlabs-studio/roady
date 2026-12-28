package application

import (
	"errors"
	"fmt"
	"slices"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// ResolveOptions say how to settle a stopped git merge.
type ResolveOptions struct {
	// Prefer settles what both sides changed differently; empty leaves it to
	// the caller.
	Prefer planning.MergeSide
	DryRun bool
	Actor  string
}

// ResolveResult says what became of the project's files in a stopped merge.
type ResolveResult struct {
	// Resolved files are written and staged; with DryRun, or when Applied is
	// false, they would be.
	Resolved []string `json:"resolved"`
	Applied  bool     `json:"applied"`
	// Conflicts are what both sides changed differently. Nothing is written
	// while one is open.
	Conflicts []planning.MergeConflict `json:"conflicts,omitempty"`
	// FromLog are the tasks both sides worked on; their state is what the
	// audit log of both sides says.
	FromLog []string `json:"from_log,omitempty"`
	// Others are unmerged files a person has to look at.
	Others       []string `json:"others,omitempty"`
	PlanApproval string   `json:"plan_approval,omitempty"`
}

// mergeRepo is a repository in git whose files a merge can stop on.
type mergeRepo interface {
	ReadUnmerged() (*storage.Unmerged, error)
	WriteMergedPlan(*planning.Plan) error
	WriteMergedEvents([]byte) error
	StageMerged([]string) error
}

// Resolve merges the project's files after a git merge stopped on them: by
// task and field, not by line. It writes all of them or none.
func (s *GitService) Resolve(opts ResolveOptions) (*ResolveResult, error) {
	repo, ok := s.repo.(mergeRepo)
	if !ok {
		return nil, errors.New("this project is not stored in files")
	}
	var result *ResolveResult
	err := withIntentLock(s.repo, func() error {
		var err error
		result, err = s.resolve(repo, opts)
		return err
	})
	return result, err
}

func (s *GitService) resolve(repo mergeRepo, opts ResolveOptions) (*ResolveResult, error) {
	un, err := repo.ReadUnmerged()
	if err != nil {
		return nil, err
	}
	slices.Sort(un.Files)
	slices.Sort(un.Others)
	result := &ResolveResult{Resolved: un.Files, Others: un.Others}
	if len(un.Files) == 0 {
		return result, nil
	}

	var plan *planning.Plan
	if un.Plan != nil {
		var conflicts []planning.MergeConflict
		if plan, conflicts, err = planning.MergePlans(un.Plan.Base, un.Plan.Ours, un.Plan.Theirs, opts.Prefer); err != nil {
			return nil, fmt.Errorf("the merged plan would not hold: %w; settle it on one of the branches and merge again", err)
		}
		result.Conflicts = append(result.Conflicts, conflicts...)
		result.PlanApproval = string(plan.ApprovalStatus)
	}
	var state *planning.ExecutionState
	if un.State != nil {
		var conflicts []planning.MergeConflict
		if state, conflicts, err = s.mergeStates(un, opts.Prefer); err != nil {
			return nil, err
		}
		for _, c := range conflicts {
			if c.Field == fromLog {
				result.FromLog = append(result.FromLog, c.Item)
			} else {
				result.Conflicts = append(result.Conflicts, c)
			}
		}
	}
	if opts.DryRun || (len(result.Conflicts) > 0 && opts.Prefer == "") {
		return result, nil
	}

	if un.Events != nil {
		if err := repo.WriteMergedEvents(un.Events); err != nil {
			return nil, err
		}
	}
	if plan != nil {
		if err := repo.WriteMergedPlan(plan); err != nil {
			return nil, err
		}
	}
	// The decisions that came with the plan need their markers in the state.
	merged, err := s.repo.LoadPlan()
	if err != nil {
		return nil, err
	}
	if state != nil {
		state.MarkUndecided(merged)
		if err := s.repo.SaveState(state); err != nil {
			return nil, fmt.Errorf("the plan is merged, the state is not: %w", err)
		}
	} else if err := markUndecided(s.repo, merged); err != nil {
		return nil, err
	}
	if err := s.taskSvc.audit.Log("git.merge_resolved", opts.Actor, map[string]any{
		"files": un.Files, "prefer": string(opts.Prefer), "conflicts": len(result.Conflicts),
	}); err != nil {
		return nil, fmt.Errorf("write audit log: %w", err)
	}
	if err := repo.StageMerged(append(slices.Clone(un.Files), storage.EventsFile)); err != nil {
		return nil, fmt.Errorf("the files are merged but not staged: %w", err)
	}
	result.Applied = true
	return result, nil
}

// fromLog is the field of a conflict the audit log settled.
const fromLog = "log"

// mergeStates merges the state. A task both sides worked on gets the state
// the log of both sides leads to, as `roady state rebuild` would give it.
func (s *GitService) mergeStates(un *storage.Unmerged, prefer planning.MergeSide) (*planning.ExecutionState, []planning.MergeConflict, error) {
	state, conflicts := planning.MergeStates(un.State.Base, un.State.Ours, un.State.Theirs, prefer)
	// SaveState compares with the file it replaces, which is ours.
	state.Version = un.State.Ours.Version
	if len(conflicts) == 0 {
		return state, nil, nil
	}
	// Lines git put between the versions of a conflict are no events, and are
	// skipped when the log is read.
	events, err := s.repo.LoadEvents()
	if err != nil {
		return nil, nil, fmt.Errorf("load events: %w", err)
	}
	logged := planning.NewExecutionState("")
	replay(logged, events)
	for i, c := range conflicts {
		if result, ok := logged.TaskStates[c.Item]; ok && c.Field == "state" {
			state.TaskStates[c.Item] = result
			conflicts[i].Field = fromLog
		}
	}
	return state, conflicts, nil
}
