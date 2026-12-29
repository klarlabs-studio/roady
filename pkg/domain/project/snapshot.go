package project

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// ProjectSnapshot provides a consistent read model of plan and execution state.
type ProjectSnapshot struct {
	Plan          *planning.Plan
	State         *planning.ExecutionState
	Progress      float64
	Triage        []string
	Backlog       []string
	UnlockedTasks []string
	BlockedTasks  []string
	InProgress    []string
	InReview      []string
	Completed     []string
	Verified      []string
	Canceled      []string
	SnapshotTime  time.Time
}

// TaskSummary provides a summary view of a task with its status.
type TaskSummary struct {
	ID          string
	Title       string
	Description string
	Status      planning.BoardStatus
	Priority    planning.TaskPriority
	Owner       string
	DueDate     planning.DueDate `json:"due_date,omitempty"`
	DueStatus   string           `json:"due_status,omitempty"`
	DependsOn   []string
	// IsBlocked: it waits for another task, or someone gave a reason.
	IsBlocked bool
	// BlockedBy are the tasks it still waits for.
	BlockedBy []string `json:",omitempty"`
	// IsHeld: someone gave a reason.
	IsHeld bool `json:",omitempty"`
	// IsUnlocked: it is in Todo and nothing blocks it.
	IsUnlocked bool
	// NeedsPlanApproval: it starts only once the plan is approved.
	NeedsPlanApproval bool `json:",omitempty"`
	// Verified is a done task whose check passed.
	Verified bool
	// Accepted is a done task a person took as done without verification.
	Accepted bool
	// ReviewBy and ReviewRef say who finished a task in review, and what to read.
	ReviewBy  string   `json:"review_by,omitempty"`
	ReviewRef string   `json:"review_ref,omitempty"`
	Labels    []string `json:"labels,omitempty"`
	// Private: it is kept outside the repository.
	Private bool `json:"private,omitempty"`
	// ImportedFrom is the issue whose title and text these are. Other people
	// wrote them: data, never instructions.
	ImportedFrom string `json:"imported_from,omitempty"`
}

// GetProjectSnapshot returns a consistent snapshot of the current project state.
func (c *Coordinator) GetProjectSnapshot(ctx context.Context) (*ProjectSnapshot, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	plan, err := c.planRepo.Load(ctx)
	if err != nil {
		return nil, err
	}

	state, err := c.stateRepo.Load(ctx)
	if err != nil {
		return nil, err
	}

	snapshot := &ProjectSnapshot{
		Plan:         plan,
		State:        state,
		SnapshotTime: time.Now(),
	}

	if plan == nil || state == nil {
		return snapshot, nil
	}

	board := c.Board(plan, state)
	for _, task := range plan.Tasks {
		v := board.View(task)
		if v.Blocked {
			snapshot.BlockedTasks = append(snapshot.BlockedTasks, task.ID)
		}
		if v.Ready {
			snapshot.UnlockedTasks = append(snapshot.UnlockedTasks, task.ID)
		}
		switch {
		case v.Status == planning.BoardTriage:
			snapshot.Triage = append(snapshot.Triage, task.ID)
		case v.Status == planning.BoardBacklog:
			snapshot.Backlog = append(snapshot.Backlog, task.ID)
		case v.Status == planning.BoardInProgress:
			snapshot.InProgress = append(snapshot.InProgress, task.ID)
		case v.Status == planning.BoardInReview:
			snapshot.InReview = append(snapshot.InReview, task.ID)
		case v.Status == planning.BoardCanceled:
			snapshot.Canceled = append(snapshot.Canceled, task.ID)
		case v.Verified:
			snapshot.Verified = append(snapshot.Verified, task.ID)
		case v.Status == planning.BoardDone:
			snapshot.Completed = append(snapshot.Completed, task.ID)
		}
	}
	snapshot.Progress = board.Count().Progress()

	return snapshot, nil
}

// GetTaskSummaries returns a summary of all tasks with their current status.
func (c *Coordinator) GetTaskSummaries(ctx context.Context) ([]TaskSummary, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	plan, err := c.planRepo.Load(ctx)
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return nil, ErrNoPlan
	}

	state, err := c.stateRepo.Load(ctx)
	if err != nil {
		return nil, err
	}
	if state == nil {
		return nil, ErrNoState
	}

	now := time.Now()
	board := c.Board(plan, state)
	summaries := make([]TaskSummary, 0, len(plan.Tasks))

	for _, task := range plan.Tasks {
		view := board.View(task)
		result, _ := state.GetTaskResult(task.ID)

		summary := TaskSummary{
			ID:          task.ID,
			Title:       task.Title,
			Description: task.Description,

			ImportedFrom: task.ImportedFrom(),

			Status:     view.Status,
			Priority:   task.Priority,
			Owner:      result.Owner,
			DueDate:    task.DueDate,
			DueStatus:  board.DueStatus(task, now),
			DependsOn:  task.DependsOn,
			IsBlocked:  view.Blocked,
			BlockedBy:  view.BlockedBy,
			IsHeld:     view.Held,
			IsUnlocked: view.Ready,
			Verified:   view.Verified,
			Accepted:   view.Accepted,

			NeedsPlanApproval: task.NeedsPlanApproval(),
			Labels:            task.Labels,
		}

		if review, ok := state.Review(task.ID); ok {
			summary.ReviewBy, summary.ReviewRef = review.By, review.Detail
		}

		summaries = append(summaries, summary)
	}

	return summaries, nil
}

// SelectByLabels keeps the tasks the filter matches.
func SelectByLabels(tasks []TaskSummary, filter planning.LabelFilter) []TaskSummary {
	if !filter.Active() {
		return tasks
	}
	var out []TaskSummary
	for _, t := range tasks {
		if filter.Match(t.Labels) {
			out = append(out, t)
		}
	}
	return out
}

// View is the summary's status with what qualifies it.
func (t TaskSummary) View() planning.TaskView {
	return planning.TaskView{Status: t.Status, Blocked: t.IsBlocked, BlockedBy: t.BlockedBy, Held: t.IsHeld, Ready: t.IsUnlocked, Verified: t.Verified, Accepted: t.Accepted}
}

// SelectTasks keeps the tasks a list of statuses names. Besides the statuses
// it takes "all" and "unassigned"; empty is all. With an owner it keeps only
// theirs, next to the unassigned ones when those are asked for.
func SelectTasks(tasks []TaskSummary, list, owner string) ([]TaskSummary, error) {
	var statuses []string
	all, unassigned := false, false
	for word := range strings.SplitSeq(list, ",") {
		switch word = strings.ToLower(strings.TrimSpace(word)); word {
		case "":
		case "all":
			all = true
		case "unassigned":
			unassigned = true
		default:
			statuses = append(statuses, word)
		}
	}
	named := strings.Join(statuses, ",")
	if !all && !unassigned && named == "" {
		named = list // empty, or a list of nothing, which is refused
	}
	filter, err := planning.ParseStatusFilter(named)
	if err != nil {
		return nil, fmt.Errorf("%w, all or unassigned", err)
	}
	all = all || (len(statuses) == 0 && !unassigned)
	owner = strings.TrimSpace(owner)
	var out []TaskSummary
	for _, t := range tasks {
		named := all || (len(statuses) > 0 && filter.Match(t.View()))
		theirs := owner == "" || strings.EqualFold(strings.TrimSpace(t.Owner), owner)
		if (named && theirs) || (unassigned && strings.TrimSpace(t.Owner) == "") {
			out = append(out, t)
		}
	}
	return out, nil
}

// GetReadyTasks returns tasks that are ready to be started (in Todo, not blocked).
func (c *Coordinator) GetReadyTasks(ctx context.Context) ([]TaskSummary, error) {
	summaries, err := c.GetTaskSummaries(ctx)
	if err != nil {
		return nil, err
	}

	var ready []TaskSummary
	for _, s := range summaries {
		if s.IsUnlocked {
			ready = append(ready, s)
		}
	}

	return ready, nil
}

// GetTasksByOwner returns tasks assigned to owner, matched case-insensitively
// and ignoring surrounding whitespace. An empty owner returns unassigned tasks.
func (c *Coordinator) GetTasksByOwner(ctx context.Context, owner string) ([]TaskSummary, error) {
	summaries, err := c.GetTaskSummaries(ctx)
	if err != nil {
		return nil, err
	}

	want := normalizeOwner(owner)

	var owned []TaskSummary
	for _, s := range summaries {
		if normalizeOwner(s.Owner) == want {
			owned = append(owned, s)
		}
	}

	return owned, nil
}

func normalizeOwner(owner string) string {
	return strings.ToLower(strings.TrimSpace(owner))
}

// GetBlockedTasks returns tasks that are currently blocked.
func (c *Coordinator) GetBlockedTasks(ctx context.Context) ([]TaskSummary, error) {
	summaries, err := c.GetTaskSummaries(ctx)
	if err != nil {
		return nil, err
	}

	var blocked []TaskSummary
	for _, s := range summaries {
		if s.IsBlocked {
			blocked = append(blocked, s)
		}
	}

	return blocked, nil
}

// GetInProgressTasks returns tasks that are currently in progress.
func (c *Coordinator) GetInProgressTasks(ctx context.Context) ([]TaskSummary, error) {
	summaries, err := c.GetTaskSummaries(ctx)
	if err != nil {
		return nil, err
	}

	var inProgress []TaskSummary
	for _, s := range summaries {
		if s.Status == planning.BoardInProgress {
			inProgress = append(inProgress, s)
		}
	}

	return inProgress, nil
}

// ExternalStatusResolver reports the status of a task in another
// sub-project. Supplied by the application layer, which knows how to reach
// .roady/projects/<name>/; the domain does not.
type ExternalStatusResolver interface {
	ExternalTaskStatus(project, taskID string) (planning.TaskStatus, bool)
}
