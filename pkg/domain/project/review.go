package project

import (
	"context"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// SubmitTask puts finished work up for review: its claim ends and it waits to
// be read. who must hold the claim. ref is the commit or pull request to read,
// if given. It returns who finished the work.
func (c *Coordinator) SubmitTask(ctx context.Context, taskID, ref string, who Claimant) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	plan, state, err := c.load(ctx, taskID)
	if err != nil {
		return "", err
	}
	if _, ok := state.Review(taskID); ok {
		return "", &planning.InReviewError{TaskID: taskID}
	}
	if err := who.Check(state, taskID); err != nil {
		return "", err
	}
	if status := state.GetTaskStatus(taskID); status != planning.StatusInProgress && !c.finishesLapsed(plan, state, *findTask(plan, taskID), who) {
		return "", &TransitionError{TaskID: taskID, FromStatus: string(status), ToStatus: string(planning.BoardInReview), Event: "submit"}
	}

	finisher := state.TaskStates[taskID].Owner
	if finisher == "" {
		finisher = who.Name
	}
	// A claim released in the meantime took the owner with it.
	state.SetTaskOwner(taskID, finisher)
	state.SetTaskStatus(taskID, planning.StatusBlocked)
	result := state.TaskStates[taskID]
	result.Block = &planning.Block{Kind: planning.BlockReview, By: finisher, At: time.Now(), Detail: ref}
	state.TaskStates[taskID] = result
	if ref != "" {
		state.AddEvidence(taskID, ref)
	}
	return finisher, c.stateRepo.Save(ctx, state)
}

// ReturnOptions says what happens to a task handed back from review.
type ReturnOptions struct {
	// Unclaimed puts it back into Todo for anybody, instead of in progress
	// under a claim of who finished it.
	Unclaimed bool
	// Session and TTL shape that claim.
	Session string
	TTL     time.Duration
	// Note goes into the evidence, in the same save (planning.ReturnNote).
	Note string
}

// ReturnTask hands a task in review back and returns who had finished it.
func (c *Coordinator) ReturnTask(ctx context.Context, taskID string, opt ReturnOptions) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	plan, state, err := c.load(ctx, taskID)
	if err != nil {
		return "", err
	}
	review, ok := state.Review(taskID)
	if !ok {
		return "", &TransitionError{TaskID: taskID, FromStatus: string(state.GetTaskStatus(taskID)),
			ToStatus: string(planning.StatusInProgress), Event: "return"}
	}
	if opt.Unclaimed {
		state.SetTaskStatus(taskID, planning.StatusPending)
		state.SetTaskOwner(taskID, "")
		state.MarkUndecided(plan)
	} else {
		state.SetTaskStatus(taskID, planning.StatusInProgress)
		state.SetTaskOwner(taskID, review.By)
		state.Claim(taskID, review.By, opt.Session, opt.TTL, time.Now())
	}
	if opt.Note != "" {
		state.AddEvidence(taskID, opt.Note)
	}
	return review.By, c.stateRepo.Save(ctx, state)
}

// load reads the plan and state for a move of one of the plan's tasks.
func (c *Coordinator) load(ctx context.Context, taskID string) (*planning.Plan, *planning.ExecutionState, error) {
	state, err := c.stateRepo.Load(ctx)
	if err != nil {
		return nil, nil, err
	}
	plan, err := c.planRepo.Load(ctx)
	switch {
	case err != nil:
		return nil, nil, err
	case plan == nil:
		return nil, nil, ErrNoPlan
	case findTask(plan, taskID) == nil:
		return nil, nil, ErrTaskNotFound
	case state == nil:
		return nil, nil, ErrNoState
	}
	return plan, state, nil
}
