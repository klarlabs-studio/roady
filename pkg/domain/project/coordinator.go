// Package project provides aggregate coordination for Plan and ExecutionState.
package project

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// PlanRepository defines the interface for plan persistence.
type PlanRepository interface {
	Load(ctx context.Context) (*planning.Plan, error)
	Save(ctx context.Context, plan *planning.Plan) error
}

// StateRepository defines the interface for execution state persistence.
type StateRepository interface {
	Load(ctx context.Context) (*planning.ExecutionState, error)
	Save(ctx context.Context, state *planning.ExecutionState) error
}

// EventPublisher defines the interface for publishing domain events.
type EventPublisher interface {
	PublishPlanApproved(ctx context.Context, planID, approver string) error
	PublishTaskStarted(ctx context.Context, taskID, owner string) error
	PublishTaskCompleted(ctx context.Context, taskID, evidence string) error
	PublishTaskBlocked(ctx context.Context, taskID, reason string) error
	PublishTaskUnblocked(ctx context.Context, taskID string) error
}

// Coordinator provides atomic operations across Plan and ExecutionState aggregates.
// It ensures consistency between the two aggregates and handles cross-cutting concerns.
type Coordinator struct {
	mu        sync.RWMutex
	planRepo  PlanRepository
	stateRepo StateRepository
	publisher EventPublisher

	// externalResolver answers cross-project dependency lookups. Optional:
	// a nil resolver makes external dependencies block, which is the safe
	// reading when their status cannot be confirmed.
	externalResolver ExternalStatusResolver
}

// SetExternalResolver supplies cross-project dependency resolution.
func (c *Coordinator) SetExternalResolver(r ExternalStatusResolver) {
	c.externalResolver = r
}

// NewCoordinator creates a new Coordinator.
func NewCoordinator(planRepo PlanRepository, stateRepo StateRepository, publisher EventPublisher) *Coordinator {
	return &Coordinator{
		planRepo:  planRepo,
		stateRepo: stateRepo,
		publisher: publisher,
	}
}

// ApprovePlan atomically approves the plan and initializes task states.
func (c *Coordinator) ApprovePlan(ctx context.Context, approver string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	plan, err := c.planRepo.Load(ctx)
	if err != nil {
		return err
	}
	if plan == nil {
		return ErrNoPlan
	}

	// Check if already approved
	if plan.ApprovalStatus.IsApproved() {
		return nil // Already approved, no-op
	}

	// Check transition is allowed
	if !plan.ApprovalStatus.CanTransitionTo(planning.ApprovalApproved) {
		return ErrInvalidTransition
	}

	// Update plan status
	plan.ApprovalStatus = planning.ApprovalApproved
	if err := c.planRepo.Save(ctx, plan); err != nil {
		return err
	}

	// Initialize execution state with all tasks in pending status
	state, err := c.stateRepo.Load(ctx)
	if err != nil {
		return err
	}
	if state == nil {
		state = planning.NewExecutionState(plan.ID)
	}

	// Initialize all tasks to pending
	for _, task := range plan.Tasks {
		if _, exists := state.TaskStates[task.ID]; !exists {
			state.TaskStates[task.ID] = planning.TaskResult{
				Status: planning.StatusPending,
			}
		}
	}

	if err := c.stateRepo.Save(ctx, state); err != nil {
		return err
	}

	// Publish event (fire-and-forget, errors logged internally)
	if c.publisher != nil {
		_ = c.publisher.PublishPlanApproved(ctx, plan.ID, approver)
	}

	return nil
}

// StartTask validates dependencies and starts a task.
func (c *Coordinator) StartTask(ctx context.Context, taskID, owner string) error {
	_, err := c.ClaimTask(ctx, taskID, owner, ClaimOptions{})
	return err
}

// ClaimOptions shapes the claim starting a task takes.
type ClaimOptions struct {
	Session string
	// TTL is the lease length; zero takes no lease.
	TTL time.Duration
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// ClaimedError is returned when a task is in progress under someone else's
// live claim.
type ClaimedError struct {
	TaskID    string
	Holder    string
	ExpiresAt time.Time
}

func (e *ClaimedError) Error() string {
	return fmt.Sprintf("task %s is claimed by %s until %s", e.TaskID, e.Holder, e.ExpiresAt.Format(time.RFC3339))
}

// ClaimTask starts a task for owner and puts a lease on it. A task still
// in progress under a lease that has run out is taken over; the lease it
// replaced is returned so the takeover can be recorded.
func (c *Coordinator) ClaimTask(ctx context.Context, taskID, owner string, opt ClaimOptions) (*planning.Lease, error) {
	if owner == "" {
		return nil, ErrOwnerRequired
	}
	now := time.Now
	if opt.Now != nil {
		now = opt.Now
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	// The state first: a decision made after it was read is either in the plan
	// read next, or has changed the state and makes the save below fail.
	state, err := c.stateRepo.Load(ctx)
	if err != nil {
		return nil, err
	}
	plan, err := c.planRepo.Load(ctx)
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return nil, ErrNoPlan
	}

	// Find task in plan
	task := findTask(plan, taskID)
	if task == nil {
		return nil, ErrTaskNotFound
	}
	if task.NeedsPlanApproval() && !plan.ApprovalStatus.IsApproved() {
		return nil, ErrPlanNotApproved
	}
	if state == nil {
		return nil, ErrNoState
	}

	if _, ok := state.Review(taskID); ok {
		return nil, &planning.InReviewError{TaskID: taskID}
	}

	board := c.Board(plan, state)
	if s := board.Status(*task); s == planning.BoardTriage || s == planning.BoardCanceled {
		return nil, &UndecidedError{TaskID: taskID, Status: s}
	}

	// Check current status allows starting. A claim that has run out no
	// longer holds the task: it can be taken over.
	currentStatus := state.GetTaskStatus(taskID)
	var replaced *planning.Lease
	if result, _ := state.GetTaskResult(taskID); currentStatus == planning.StatusInProgress && result.Lease != nil {
		if !result.Lease.Expired(now()) {
			if !result.Lease.HeldBy(owner, opt.Session) {
				return nil, &ClaimedError{TaskID: taskID, Holder: result.Lease.Holder, ExpiresAt: result.Lease.ExpiresAt}
			}
		} else {
			// Work goes on whatever this branch says about the task, but
			// nobody new starts what it has not accepted.
			if s, undecided := task.Undecided(); undecided {
				return nil, &UndecidedError{TaskID: taskID, Status: s}
			}
			replaced = result.Lease
			currentStatus = planning.StatusPending
		}
	}
	if !currentStatus.CanTransitionWith("start") {
		return nil, &TransitionError{
			TaskID:     taskID,
			FromStatus: string(currentStatus),
			ToStatus:   string(planning.StatusInProgress),
			Event:      "start",
		}
	}

	// Validate dependencies
	if open := board.OpenDependencies(*task); len(open) > 0 {
		return nil, &DependencyError{
			TaskID:       taskID,
			DependencyID: open[0],
			Status:       string(board.StatusOf(open[0])),
		}
	}

	// Update state
	state.SetTaskStatus(taskID, planning.StatusInProgress)
	state.SetTaskOwner(taskID, owner)
	state.StartTask(taskID)
	state.Claim(taskID, owner, opt.Session, opt.TTL, now())

	if err := c.stateRepo.Save(ctx, state); err != nil {
		return nil, err
	}

	// Publish event (fire-and-forget, errors logged internally)
	if c.publisher != nil {
		_ = c.publisher.PublishTaskStarted(ctx, taskID, owner)
	}

	return replaced, nil
}

// Claimant is who asks to move a claimed task. The holder check runs on the
// state it is about to change, inside the same load and versioned save, so a
// claim taken over in between cannot slip past it. A zero Claimant skips the
// check: callers that act on recorded evidence (a commit naming the task).
type Claimant struct {
	Name    string
	Session string
	// Override lets a person move the task whoever holds it; the caller
	// records why.
	Override bool
	// FinishLapsed allows the move to the last holder of a claim that ran
	// out, as long as nobody has claimed the task since.
	FinishLapsed bool
	// CompletesReview allows completing a task in review: a person or agent
	// saying so, or git sync that has seen the work merged. Automation that
	// has not looked must not, also when the task was submitted a moment ago.
	CompletesReview bool
	// Submitted, when set, is the one submission the completion was judged
	// for: the task must still be waiting with it when the state is saved.
	Submitted time.Time
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// Check returns nil when who may move taskID in state (see Claimant).
func (who Claimant) Check(state *planning.ExecutionState, taskID string) error {
	if who.Name == "" || who.Override {
		return nil
	}
	now := time.Now
	if who.Now != nil {
		now = who.Now
	}
	if who.lapsed(state, taskID) {
		return nil
	}
	return state.CheckHolder(taskID, who.Name, who.Session, now())
}

// lapsed reports whether who is here to finish on their own run-out claim.
func (who Claimant) lapsed(state *planning.ExecutionState, taskID string) bool {
	now := time.Now
	if who.Now != nil {
		now = who.Now
	}
	return who.FinishLapsed && state.LapsedClaim(taskID, who.Name, who.Session, now())
}

// finishesLapsed reports whether who finishes task on their own run-out claim:
// nobody has claimed it since, and nobody has taken it out of Todo.
func (c *Coordinator) finishesLapsed(plan *planning.Plan, state *planning.ExecutionState, task planning.Task, who Claimant) bool {
	if !who.lapsed(state, task.ID) {
		return false
	}
	status := c.Board(plan, state).Status(task)
	return status == planning.BoardTodo || status == planning.BoardInProgress
}

// CompleteTask completes a task and returns newly unlocked task IDs, without
// checking who holds its claim.
func (c *Coordinator) CompleteTask(ctx context.Context, taskID, evidence string) ([]string, error) {
	return c.CompleteTaskAs(ctx, taskID, evidence, Claimant{CompletesReview: true})
}

// CompleteTaskAs completes a task for who, who must hold its live claim
// (unless overriding), and returns newly unlocked task IDs.
func (c *Coordinator) CompleteTaskAs(ctx context.Context, taskID, evidence string, who Claimant) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	plan, err := c.planRepo.Load(ctx)
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return nil, ErrNoPlan
	}

	task := findTask(plan, taskID)
	if task == nil {
		return nil, ErrTaskNotFound
	}

	state, err := c.stateRepo.Load(ctx)
	if err != nil {
		return nil, err
	}
	if state == nil {
		return nil, ErrNoState
	}

	if err := who.Check(state, taskID); err != nil {
		return nil, err
	}

	// Check current status allows completion. Reviewed work is completed by
	// whoever read it, or who finished it.
	currentStatus := state.GetTaskStatus(taskID)
	review, inReview := state.Review(taskID)
	if !who.Submitted.IsZero() && (!inReview || !review.At.Equal(who.Submitted)) {
		return nil, fmt.Errorf("%s was returned or submitted again meanwhile", taskID)
	}
	if inReview && !who.CompletesReview {
		return nil, &planning.InReviewError{TaskID: taskID}
	}
	lapsed := c.finishesLapsed(plan, state, *task, who)
	if !inReview && !lapsed && !currentStatus.CanTransitionWith("complete") {
		return nil, &TransitionError{
			TaskID:     taskID,
			FromStatus: string(currentStatus),
			ToStatus:   string(planning.StatusDone),
			Event:      "complete",
		}
	}

	// Update state. A released task has no owner any more.
	if lapsed {
		state.SetTaskOwner(taskID, who.Name)
	}
	state.SetTaskStatus(taskID, planning.StatusDone)
	state.CompleteTask(taskID)
	if evidence != "" {
		state.AddEvidence(taskID, evidence)
	}

	if err := c.stateRepo.Save(ctx, state); err != nil {
		return nil, err
	}

	// Publish event (fire-and-forget, errors logged internally)
	if c.publisher != nil {
		_ = c.publisher.PublishTaskCompleted(ctx, taskID, evidence)
	}

	// Find newly unlocked tasks
	unlocked := c.findUnlockedTasks(plan, state)

	return unlocked, nil
}

// BlockTask blocks a task with a reason.
func (c *Coordinator) BlockTask(ctx context.Context, taskID, reason string) error {
	return c.BlockTaskWith(ctx, taskID, planning.Block{Detail: reason, At: time.Now()})
}

// AcceptTasks records a person's acceptance of finished tasks without
// verification. It is all or nothing: if any task cannot be accepted, none is.
func (c *Coordinator) AcceptTasks(ctx context.Context, taskIDs []string, a planning.Acceptance) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	state, err := c.stateRepo.Load(ctx)
	if err != nil {
		return err
	}
	if state == nil {
		return ErrNoState
	}
	var refused []string
	for _, id := range taskIDs {
		if err := state.Accept(id, a); err != nil {
			refused = append(refused, err.Error())
		}
	}
	if len(refused) > 0 {
		return fmt.Errorf("nothing was accepted:\n  %s", strings.Join(refused, "\n  "))
	}
	return c.stateRepo.Save(ctx, state)
}

// BlockTaskWith blocks a task and records why.
func (c *Coordinator) BlockTaskWith(ctx context.Context, taskID string, why planning.Block) error {
	return c.BlockTaskAs(ctx, taskID, why, Claimant{})
}

// BlockTaskAs blocks a task for who, who must hold its live claim when it is
// claimed (unless overriding).
func (c *Coordinator) BlockTaskAs(ctx context.Context, taskID string, why planning.Block, who Claimant) error {
	reason := why.Detail
	c.mu.Lock()
	defer c.mu.Unlock()

	state, err := c.stateRepo.Load(ctx)
	if err != nil {
		return err
	}
	if state == nil {
		return ErrNoState
	}

	if err := who.Check(state, taskID); err != nil {
		return err
	}

	if _, ok := state.Review(taskID); ok {
		return &planning.InReviewError{TaskID: taskID}
	}

	currentStatus := state.GetTaskStatus(taskID)
	if !currentStatus.CanTransitionWith("block") {
		return &TransitionError{
			TaskID:     taskID,
			FromStatus: string(currentStatus),
			ToStatus:   string(planning.StatusBlocked),
			Event:      "block",
		}
	}

	state.SetTaskStatus(taskID, planning.StatusBlocked)
	result := state.TaskStates[taskID]
	result.Block = &why
	state.TaskStates[taskID] = result
	if err := c.stateRepo.Save(ctx, state); err != nil {
		return err
	}

	// Publish event (fire-and-forget, errors logged internally)
	if c.publisher != nil {
		_ = c.publisher.PublishTaskBlocked(ctx, taskID, reason)
	}

	return nil
}

// UnblockTask unblocks a previously blocked task.
func (c *Coordinator) UnblockTask(ctx context.Context, taskID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	state, err := c.stateRepo.Load(ctx)
	if err != nil {
		return err
	}
	if state == nil {
		return ErrNoState
	}

	if _, ok := state.Review(taskID); ok {
		return &planning.InReviewError{TaskID: taskID}
	}

	currentStatus := state.GetTaskStatus(taskID)
	if !currentStatus.CanTransitionWith("unblock") {
		return &TransitionError{
			TaskID:     taskID,
			FromStatus: string(currentStatus),
			ToStatus:   string(planning.StatusPending),
			Event:      "unblock",
		}
	}
	var plan *planning.Plan
	if c.planRepo != nil {
		if plan, err = c.planRepo.Load(ctx); err != nil {
			return fmt.Errorf("load plan: %w", err)
		}
	}

	state.SetTaskStatus(taskID, planning.StatusPending)
	// In the same save: an older roady could start a task nobody accepted.
	state.MarkUndecided(plan)
	if err := c.stateRepo.Save(ctx, state); err != nil {
		return err
	}

	// Publish event (fire-and-forget, errors logged internally)
	if c.publisher != nil {
		_ = c.publisher.PublishTaskUnblocked(ctx, taskID)
	}

	return nil
}

// ReopenTask transitions a Done or Verified task back to Pending so it can
// be picked up and started again. Useful when a completion was premature or
// new evidence shows the task is not actually finished.
func (c *Coordinator) ReopenTask(ctx context.Context, taskID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	state, err := c.stateRepo.Load(ctx)
	if err != nil {
		return err
	}
	if state == nil {
		return ErrNoState
	}

	if _, ok := state.Review(taskID); ok {
		return &planning.InReviewError{TaskID: taskID}
	}

	currentStatus := state.GetTaskStatus(taskID)
	if !currentStatus.CanTransitionWith("reopen") {
		return &TransitionError{
			TaskID:     taskID,
			FromStatus: string(currentStatus),
			ToStatus:   string(planning.StatusPending),
			Event:      "reopen",
		}
	}

	state.SetTaskStatus(taskID, planning.StatusPending)
	if err := c.stateRepo.Save(ctx, state); err != nil {
		return err
	}

	// Fire-and-forget; reuse the unblock event since both land in Pending and
	// signal "this task is back in flight".
	if c.publisher != nil {
		_ = c.publisher.PublishTaskUnblocked(ctx, taskID)
	}

	return nil
}

// VerifyTask marks a completed task as verified.
func (c *Coordinator) VerifyTask(ctx context.Context, taskID, verifier string) error {
	return c.VerifyTaskAgainst(ctx, taskID, verifier, "")
}

// VerifyTaskAgainst verifies a task and records intent, the revision of its
// requirement the verification proved (empty when it has none).
func (c *Coordinator) VerifyTaskAgainst(ctx context.Context, taskID, verifier, intent string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	state, err := c.stateRepo.Load(ctx)
	if err != nil {
		return err
	}
	if state == nil {
		return ErrNoState
	}

	if _, ok := state.Review(taskID); ok {
		return &planning.InReviewError{TaskID: taskID}
	}

	currentStatus := state.GetTaskStatus(taskID)
	if !currentStatus.CanTransitionWith("verify") {
		return &TransitionError{
			TaskID:     taskID,
			FromStatus: string(currentStatus),
			ToStatus:   string(planning.StatusVerified),
			Event:      "verify",
		}
	}

	state.SetTaskStatus(taskID, planning.StatusVerified)
	if intent != "" {
		r := state.TaskStates[taskID]
		r.VerifiedIntent = intent
		state.TaskStates[taskID] = r
	}
	return c.stateRepo.Save(ctx, state)
}

// GetPlan returns the current plan.
func (c *Coordinator) GetPlan(ctx context.Context) (*planning.Plan, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.planRepo.Load(ctx)
}

// GetState returns the current execution state.
func (c *Coordinator) GetState(ctx context.Context) (*planning.ExecutionState, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.stateRepo.Load(ctx)
}

// findUnlockedTasks returns task IDs that can now be started.
func (c *Coordinator) findUnlockedTasks(plan *planning.Plan, state *planning.ExecutionState) []string {
	var unlocked []string
	board := c.Board(plan, state)
	for _, task := range plan.Tasks {
		if board.View(task).Ready {
			unlocked = append(unlocked, task.ID)
		}
	}
	return unlocked
}

// Board reads plan and state with the other projects the plan refers to.
func (c *Coordinator) Board(plan *planning.Plan, state *planning.ExecutionState) *planning.Board {
	b := planning.NewBoard(plan, state)
	if c.externalResolver != nil {
		b.External = func(project, taskID string) bool {
			status, found := c.externalResolver.ExternalTaskStatus(project, taskID)
			return found && status.IsComplete()
		}
	}
	return b
}

// findTask looks up a task in the plan by ID.
func findTask(plan *planning.Plan, taskID string) *planning.Task {
	for i := range plan.Tasks {
		if plan.Tasks[i].ID == taskID {
			return &plan.Tasks[i]
		}
	}
	return nil
}
