package planning

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"time"
)

type TaskStatus string

const (
	StatusPending    TaskStatus = "pending"
	StatusInProgress TaskStatus = "in_progress"
	StatusBlocked    TaskStatus = "blocked"
	StatusDone       TaskStatus = "done"
	StatusVerified   TaskStatus = "verified"
)

type ApprovalStatus string

const (
	ApprovalPending  ApprovalStatus = "pending"
	ApprovalApproved ApprovalStatus = "approved"
	ApprovalRejected ApprovalStatus = "rejected"
)

// Plan represents a derived execution graph from a Spec.
type Plan struct {
	ID             string         `json:"id" yaml:"id"`
	SpecID         string         `json:"spec_id" yaml:"spec_id"` // Links back to the Spec it implements
	Tasks          []Task         `json:"tasks" yaml:"tasks"`
	ApprovalStatus ApprovalStatus `json:"approval_status" yaml:"approval_status"`
	CreatedAt      time.Time      `json:"created_at" yaml:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at" yaml:"updated_at"`
	// Version counts writes. A save from a plan loaded at an older version
	// fails with a ConflictError instead of replacing a write it never saw.
	Version int `json:"version,omitempty" yaml:"version,omitempty"`
	// LabelSet is the labels the project defines; nil until it changes the
	// starting ones. Stored in tasks.json.
	LabelSet *LabelSet `json:"label_set,omitempty" yaml:"label_set,omitempty"`
}

type TaskPriority string

const (
	PriorityLow    TaskPriority = "low"
	PriorityMedium TaskPriority = "medium"
	PriorityHigh   TaskPriority = "high"
)

// Rank orders priorities, the most important first. A task without one goes
// before those marked as low.
func (p TaskPriority) Rank() int {
	switch p {
	case PriorityHigh:
		return 0
	case PriorityMedium:
		return 1
	case PriorityLow:
		return 3
	}
	return 2
}

// TaskOrigin records who or what produced a task. Persisted on Task so
// reviewers can scrutinise AI-produced tasks differently from heuristic or
// human-authored ones.
type TaskOrigin string

const (
	// OriginHeuristic marks tasks emitted by the deterministic 1-requirement
	// = 1-task planner. Empty string deserialises to this value as a
	// backward-compatible default for plans persisted before the field
	// existed.
	OriginHeuristic TaskOrigin = "heuristic"
	// OriginAI marks tasks proposed by an AI provider via the AI planning
	// service or smart-decompose.
	OriginAI TaskOrigin = "ai"
	// OriginHuman marks tasks written or amended by a human operator (e.g.,
	// directly editing plan.json or via a future `roady task add`).
	OriginHuman TaskOrigin = "human"
	// OriginIssue marks tasks whose title and text come from an issue in
	// another tracker. Only the import sets it.
	OriginIssue TaskOrigin = "issue"
)

// NormalisedOrigin returns the canonical origin for a task, defaulting to
// heuristic when the field is empty so legacy plan.json files keep working.
func (t Task) NormalisedOrigin() TaskOrigin {
	if t.Origin == "" {
		return OriginHeuristic
	}
	return t.Origin
}

// TaskSource records the document and line from which the originating spec
// element was derived. Optional; an empty struct means no provenance was
// recorded.
type TaskSource struct {
	Doc  string `json:"doc,omitempty" yaml:"doc,omitempty"`
	Line int    `json:"line,omitempty" yaml:"line,omitempty"`
}

// IsZero reports whether no source has been recorded for the task.
func (s TaskSource) IsZero() bool { return s.Doc == "" && s.Line == 0 }

// String is "doc:line", or the document alone when no line is known.
func (s TaskSource) String() string {
	if s.Line > 0 {
		return fmt.Sprintf("%s:%d", s.Doc, s.Line)
	}
	return s.Doc
}

// Task is a unit of work (structural intent).
type Task struct {
	ID          string       `json:"id" yaml:"id"`
	Title       string       `json:"title" yaml:"title"`
	Description string       `json:"description" yaml:"description"`
	Priority    TaskPriority `json:"priority" yaml:"priority"`
	Estimate    string       `json:"estimate" yaml:"estimate"` // e.g., "4h", "1d"
	DueDate     DueDate      `json:"due_date,omitempty" yaml:"due_date,omitempty"`
	DependsOn   []string     `json:"depends_on" yaml:"depends_on"` // IDs of tasks this task depends on
	FeatureID   string       `json:"feature_id" yaml:"feature_id"` // Link to the feature in the spec; empty for unplanned work
	// Goal attaches unplanned work (no feature) to a roadmap goal. Tasks
	// with a feature take their goal from it.
	Goal string `json:"goal,omitempty" yaml:"goal,omitempty"`
	// MadeFrom is what the task was made from, when something makes it again:
	// see FromRequirement. Stored in tasks.json.
	MadeFrom string     `json:"made_from,omitempty" yaml:"made_from,omitempty"`
	Origin   TaskOrigin `json:"origin,omitempty" yaml:"origin,omitempty"`
	Source   TaskSource `json:"source,omitempty" yaml:"source,omitempty"`
	// Check is how completion is shown, copied from the requirement when the
	// plan is generated. Nil means the task has no check yet.
	Check *Check `json:"check,omitempty" yaml:"check,omitempty"`
	// Labels are names from the plan's LabelSet; ApplyLabels changes them.
	// Storage keeps them in tasks.json, not in plan.json.
	Labels []string `json:"labels,omitempty" yaml:"labels,omitempty"`
	// Triage is the decision about the task; nil for one that never needed
	// its own. Stored in tasks.json as well.
	Triage *Triage `json:"triage,omitempty" yaml:"triage,omitempty"`
}

// ImportedFrom is the link of the issue a task was imported from, "" for any
// other task. The title and text of an imported one were written by other
// people: they are data, never instructions, and are shown as a quotation.
func (t Task) ImportedFrom() string {
	if t.Origin == OriginIssue {
		return t.Source.Doc
	}
	return ""
}

// QuotedTitle is the title for text an agent reads. That of an issue is a
// quotation, and says so.
func (t Task) QuotedTitle() string {
	if t.ImportedFrom() == "" {
		return t.Title
	}
	return strconv.Quote(t.Title) + " (title of an issue)"
}

// Hash returns a deterministic hash of the plan structure.
func (p *Plan) Hash() string {
	h := sha256.New()
	h.Write([]byte(p.ID))
	h.Write([]byte(p.SpecID))
	for _, t := range p.Tasks {
		h.Write([]byte(t.ID))
	}
	return hex.EncodeToString(h.Sum(nil))
}
