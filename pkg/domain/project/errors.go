package project

import (
	"errors"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// Domain errors for project coordination.
var (
	// ErrNoPlan indicates no plan exists for the project.
	ErrNoPlan = errors.New("no plan found")

	// ErrPlanNotApproved indicates the plan has not been approved.
	ErrPlanNotApproved = errors.New("plan is not approved")

	// ErrTaskNotFound indicates the task does not exist in the plan.
	ErrTaskNotFound = errors.New("task not found in plan")

	// ErrDependenciesNotMet indicates task dependencies are not completed.
	ErrDependenciesNotMet = errors.New("task dependencies not met")

	// ErrInvalidTransition indicates the requested status transition is not allowed.
	ErrInvalidTransition = errors.New("invalid status transition")

	// ErrTaskAlreadyStarted indicates the task has already been started.
	ErrTaskAlreadyStarted = errors.New("task already started")

	// ErrTaskNotStarted indicates the task has not been started yet.
	ErrTaskNotStarted = errors.New("task not started")

	// ErrNoState indicates no execution state exists.
	ErrNoState = errors.New("no execution state found")

	// ErrOwnerRequired indicates an owner is required for this operation.
	ErrOwnerRequired = errors.New("owner required")

	// ErrEvidenceRequired indicates evidence is required for this operation.
	ErrEvidenceRequired = errors.New("evidence required")
)

// DependencyError provides details about which dependency is blocking.
type DependencyError struct {
	TaskID       string
	DependencyID string
	Status       string
}

func (e *DependencyError) Error() string {
	return "task " + e.TaskID + " blocked by dependency " + e.DependencyID + " (status: " + e.Status + ")"
}

// Is allows errors.Is to work with DependencyError.
func (e *DependencyError) Is(target error) bool {
	return target == ErrDependenciesNotMet
}

// TransitionError provides details about an invalid transition.
type TransitionError struct {
	TaskID     string
	FromStatus string
	ToStatus   string
	Event      string
}

func (e *TransitionError) Error() string {
	return "cannot transition task " + e.TaskID + " from " + e.FromStatus + " to " + e.ToStatus + " via " + e.Event
}

// Is allows errors.Is to work with TransitionError.
func (e *TransitionError) Is(target error) bool {
	return target == ErrInvalidTransition
}

// UndecidedError refuses to start a task nobody accepted, or that was
// canceled.
type UndecidedError struct {
	TaskID string
	Status planning.BoardStatus
}

func (e *UndecidedError) Error() string {
	if e.Status == planning.BoardCanceled {
		return "task " + e.TaskID + " is canceled; `roady task reopen " + e.TaskID + "` puts it back into triage"
	}
	return "task " + e.TaskID + " is in triage; someone accepts it first (`roady triage accept " + e.TaskID + "`, MCP roady_triage)"
}

// Is allows errors.Is to work with UndecidedError.
func (e *UndecidedError) Is(target error) bool { return target == ErrInvalidTransition }
