package planning

import (
	"fmt"
	"time"
)

// PlanReconciler is a domain service that handles merging proposed tasks
// with existing plan state.
type PlanReconciler struct{}

// NewPlanReconciler creates a new PlanReconciler instance.
func NewPlanReconciler() *PlanReconciler {
	return &PlanReconciler{}
}

// ReconcileOptions contains options for the reconciliation process.
type ReconcileOptions struct {
	SpecID     string
	ExistingID string    // Existing plan ID to preserve
	CreatedAt  time.Time // Original creation time to preserve
}

// Reconcile merges proposed tasks with the existing plan state.
// It preserves orphan tasks (tasks that exist in the old plan but not in proposed)
// and validates the resulting dependency graph.
func (r *PlanReconciler) Reconcile(existing *Plan, proposedTasks []Task, opts ReconcileOptions) (*Plan, error) {
	planID := fmt.Sprintf("plan-%s-%d", opts.SpecID, time.Now().Unix())
	createdAt := time.Now()

	currentTaskState := make(map[string]Task)

	if existing != nil {
		planID = existing.ID
		createdAt = existing.CreatedAt
		for _, t := range existing.Tasks {
			currentTaskState[t.ID] = t
		}
	}

	// Override with explicit options if provided
	if opts.ExistingID != "" {
		planID = opts.ExistingID
	}
	if !opts.CreatedAt.IsZero() {
		createdAt = opts.CreatedAt
	}

	newPlan := &Plan{
		ID:             planID,
		SpecID:         opts.SpecID,
		ApprovalStatus: ApprovalPending,
		CreatedAt:      createdAt,
		UpdatedAt:      time.Now(),
		Tasks:          make([]Task, 0),
	}
	labelled := newPlan
	if existing != nil {
		labelled = existing
		newPlan.LabelSet = existing.LabelSet.Clone()
		// The new plan replaces the one it was derived from, not a later one.
		newPlan.Version = existing.Version
	}

	// Process proposed tasks
	for _, proposed := range proposedTasks {
		if proposed.ID == "" || proposed.Title == "" {
			continue // Skip malformed proposed tasks
		}
		// Task already exists - use the proposed structure.
		// Execution state (Status/Path) is persisted separately in state.json.
		if proposed.DueDate == "" {
			proposed.DueDate = currentTaskState[proposed.ID].DueDate
		}
		// A decision about a task is made in triage, not proposed with a plan.
		// Proposed tasks are made from the spec, and the plan's approval decides
		// about them. Without a feature nothing would.
		if proposed.FeatureID == "" {
			return nil, fmt.Errorf("task %s belongs to no feature", proposed.ID)
		}
		proposed.Triage = currentTaskState[proposed.ID].Triage.Clone()
		proposed.PlanDecides()
		// No labels given keeps the task's own; an empty list clears them.
		if proposed.Labels == nil {
			proposed.Labels = currentTaskState[proposed.ID].Labels
		} else {
			labels, err := labelled.ApplyLabels(currentTaskState[proposed.ID].Labels, LabelChange{Set: &proposed.Labels})
			if err != nil {
				return nil, fmt.Errorf("task %s: %w", proposed.ID, err)
			}
			proposed.Labels = labels
		}
		delete(currentTaskState, proposed.ID)
		newPlan.Tasks = append(newPlan.Tasks, proposed)
	}

	// Keep Orphans (tasks that were manual or already exist but weren't in proposed)
	// In the order they had: a map's order would shuffle the plan on every run.
	var before []Task
	if existing != nil {
		before = existing.Tasks
	}
	for _, t := range before {
		orphan, left := currentTaskState[t.ID]
		delete(currentTaskState, t.ID)
		if !left || orphan.ID == "" || orphan.Title == "" {
			continue // Auto-clean hallucinations from history
		}
		orphan.Triage = orphan.Triage.Clone()
		newPlan.Tasks = append(newPlan.Tasks, orphan)
	}

	// Validate the dependency graph
	if err := newPlan.ValidateDAG(); err != nil {
		return nil, fmt.Errorf("invalid plan dependency graph: %w", err)
	}

	return newPlan, nil
}

// FilterValidTasks returns only tasks that are valid according to the given
// task and feature ID sets.
func (r *PlanReconciler) FilterValidTasks(tasks []Task, validTaskIDs, validFeatureIDs map[string]bool) []Task {
	result := make([]Task, 0, len(tasks))
	for _, t := range tasks {
		// Task is valid if it matches a requirement ID OR its feature ID
		// exists. A task with no feature is unplanned work, kept on purpose.
		if validTaskIDs[t.ID] || validFeatureIDs[t.FeatureID] || t.FeatureID == "" {
			result = append(result, t)
		}
	}
	return result
}
