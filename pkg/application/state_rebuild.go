package application

import (
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// StateRebuildService reconstructs execution state by replaying the event log.
//
// state.json is a whole-file JSON document, so two collaborators who both
// moved a task conflict on it in git even when their work does not actually
// disagree. events.jsonl does not have that problem: it is append-only and
// union-merges cleanly. Rebuilding makes the conflict trivial to resolve —
// take either side, replay, and the result is the same either way.
type StateRebuildService struct {
	repo domain.Repository
}

func NewStateRebuildService(repo domain.Repository) *StateRebuildService {
	return &StateRebuildService{repo: repo}
}

// RebuildResult reports what a replay produced.
type RebuildResult struct {
	EventsReplayed int
	TasksAffected  int
	Changed        []StateChange
}

// StateChange is one task whose rebuilt status differs from what was on disk.
type StateChange struct {
	TaskID string
	Title  string
	// ImportedFrom is the issue the title is from.
	ImportedFrom string
	From         planning.TaskStatus
	To           planning.TaskStatus
}

// Rebuild replays the log and returns the resulting state without saving.
func (s *StateRebuildService) Rebuild() (*planning.ExecutionState, *RebuildResult, error) {
	events, err := s.repo.LoadEvents()
	if err != nil {
		return nil, nil, fmt.Errorf("load events: %w", err)
	}

	current, err := s.repo.LoadState()
	var missing *planning.StateMissingError
	switch {
	case errors.As(err, &missing):
		// Rebuilding is how a lost state comes back; there is nothing on
		// disk to compare with.
		current = nil
	case err != nil:
		return nil, nil, fmt.Errorf("load state: %w", err)
	}

	planID := ""
	if current != nil {
		planID = current.ProjectID
	}

	rebuilt := planning.NewExecutionState(planID)
	result := &RebuildResult{}

	// Replay in recorded order. Events carry their own timestamps, and a
	// union merge can interleave branches, so sort rather than trusting
	// file order.
	ordered := make([]domain.Event, len(events))
	copy(ordered, events)
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].Timestamp.Before(ordered[j].Timestamp)
	})

	for i := range ordered {
		if applyEventToState(rebuilt, &ordered[i]) {
			result.EventsReplayed++
		}
	}

	// The log does not hold the markers for older releases.
	plan, err := s.repo.LoadPlan()
	if err != nil {
		return nil, nil, fmt.Errorf("load plan: %w", err)
	}
	rebuilt.MarkUndecided(plan)
	titles := plan.Titles()
	result.TasksAffected = len(rebuilt.TaskStates)

	// Report divergence so an operator can see what a rebuild would change
	// before committing to it.
	if current != nil {
		ids := map[string]bool{}
		for id := range current.TaskStates {
			ids[id] = true
		}
		for id := range rebuilt.TaskStates {
			ids[id] = true
		}

		sorted := make([]string, 0, len(ids))
		for id := range ids {
			sorted = append(sorted, id)
		}
		sort.Strings(sorted)

		for _, id := range sorted {
			was := current.GetTaskStatus(id)
			now := rebuilt.GetTaskStatus(id)
			if was != now {
				result.Changed = append(result.Changed, StateChange{TaskID: id, Title: titles[id].Text, ImportedFrom: titles[id].ImportedFrom, From: was, To: now})
			}
		}
	}

	return rebuilt, result, nil
}

// Save replays and persists the result.
func (s *StateRebuildService) Save() (*RebuildResult, error) {
	rebuilt, result, err := s.Rebuild()
	if err != nil {
		return nil, err
	}

	// SaveState implements optimistic locking by requiring the incoming
	// version to match what is on disk, then incrementing it itself. A
	// rebuild is authoritative over whatever is there, so it carries the
	// on-disk version forward rather than pre-incrementing.
	if current, cErr := s.repo.LoadState(); cErr == nil && current != nil {
		rebuilt.Version = current.Version
	}

	save := s.repo.SaveState
	if r, ok := s.repo.(interface {
		RestoreState(*planning.ExecutionState) error
	}); ok {
		save = r.RestoreState
	}
	if err := save(rebuilt); err != nil {
		return nil, fmt.Errorf("save state: %w", err)
	}

	return result, nil
}

// applyEventToState folds one event into the state, returning whether it was
// a task event the replay understood.
//
// A status is only as good as what it rests on, so the replay restores that
// too: check runs (task.check), evidence (task.evidence and completions),
// why a task is blocked, released claims and when work started and finished.
// A rebuild that restored statuses alone produced verified tasks without
// evidence (G2). Check output is not in the log and is not restored.
//
// Ownership is taken from task.started rather than from a dedicated
// assignment event, because that is what actually records who picked the work
// up. Later assignment events override it.
func applyEventToState(state *planning.ExecutionState, e *domain.Event) bool {
	taskID, _ := e.Metadata["task_id"].(string)
	if taskID == "" {
		return false
	}

	switch e.Action {
	case "task.started":
		setStatus(state, taskID, planning.StatusInProgress, e.Timestamp)
		if e.Actor != "" && e.Actor != "system" {
			state.SetTaskOwner(taskID, e.Actor)
		}
		return true

	case "task.completed":
		setStatus(state, taskID, planning.StatusDone, e.Timestamp)
		appendEvidence(state, taskID, metaString(e.Metadata, "evidence"))
		return true

	case "task.blocked":
		setStatus(state, taskID, planning.StatusBlocked, e.Timestamp)
		setBlock(state, taskID, e)
		return true

	case "task.unblocked":
		setStatus(state, taskID, planning.StatusPending, e.Timestamp)
		return true

	case "task.verified":
		setStatus(state, taskID, planning.StatusVerified, e.Timestamp)
		return true

	case "task.accepted":
		result, _ := state.GetTaskResult(taskID)
		if result.Status == planning.StatusDone {
			result.Accepted = &planning.Acceptance{By: e.Actor, Reason: metaString(e.Metadata, "reason"), At: e.Timestamp}
			state.TaskStates[taskID] = result
		}
		return true

	case "task.assign":
		if assignee := metaString(e.Metadata, "assignee"); assignee != "" {
			state.SetTaskOwner(taskID, assignee)
		}
		return true

	case "task.evidence":
		appendEvidence(state, taskID, metaString(e.Metadata, "evidence"))
		return true

	case "task.check":
		appendCheck(state, taskID, e)
		return true

	case "task.claim_expired":
		state.ReleaseClaim(taskID)
		return true

	case "task.transition":
		// The transition event carries the resulting status directly, which
		// is more reliable than re-deriving it from the event name.
		if status := metaString(e.Metadata, "status"); status != "" {
			setStatus(state, taskID, planning.TaskStatus(status), e.Timestamp)
			switch planning.TaskStatus(status) {
			case planning.StatusBlocked:
				setBlock(state, taskID, e)
			case planning.StatusVerified:
				if intent := metaString(e.Metadata, "intent"); intent != "" {
					r := state.TaskStates[taskID]
					r.VerifiedIntent = intent
					state.TaskStates[taskID] = r
				}
			}
		}
		// A claim released before took the owner with it; the move names
		// who finished.
		if unclaimed, _ := e.Metadata["unclaimed"].(bool); unclaimed {
			state.SetTaskOwner(taskID, "")
		} else if finisher := metaString(e.Metadata, "finished_by"); finisher != "" {
			state.SetTaskOwner(taskID, finisher)
		}
		// The note of a reopening is no evidence of an event: write it again.
		if metaString(e.Metadata, "event") == "reopen" {
			state.Reopen(taskID, e.Timestamp)
		}
		appendEvidence(state, taskID, metaString(e.Metadata, "evidence"))
		return true
	}

	return false
}

// setStatus applies a status as a live transition does: leaving a status
// ends what belonged to it (a claim, a block, an acceptance), work starts
// once and finishes when it is first done.
func setStatus(state *planning.ExecutionState, taskID string, status planning.TaskStatus, at time.Time) {
	state.SetTaskStatus(taskID, status)
	result := state.TaskStates[taskID]
	switch status {
	case planning.StatusInProgress:
		if result.StartedAt == nil {
			result.StartedAt = timePtr(at)
		}
		result.CompletedAt = nil
	case planning.StatusDone, planning.StatusVerified:
		if result.CompletedAt == nil {
			result.CompletedAt = timePtr(at)
		}
	case planning.StatusPending:
		result.CompletedAt = nil
	}
	state.TaskStates[taskID] = result
}

func timePtr(t time.Time) *time.Time { return &t }

// setBlock records why a task is blocked. The transition event carries the
// person and the kind; the coordinator's task.blocked carries the reason
// only, so a later transition event refines what it set.
func setBlock(state *planning.ExecutionState, taskID string, e *domain.Event) {
	result := state.TaskStates[taskID]
	block := planning.Block{Kind: planning.BlockKind(metaString(e.Metadata, "kind")), Detail: metaString(e.Metadata, "reason"), At: e.Timestamp}
	if e.Actor != "system" {
		block.By = e.Actor
	}
	if finisher := metaString(e.Metadata, "finished_by"); block.Kind == planning.BlockReview && finisher != "" {
		block.By = finisher
	}
	if block.Detail == "" && block.Kind == "" && block.By == "" && result.Block != nil {
		return
	}
	result.Block = &block
	state.TaskStates[taskID] = result
}

func appendCheck(state *planning.ExecutionState, taskID string, e *domain.Event) {
	result, _ := state.GetTaskResult(taskID)
	if result.Status == "" {
		result.Status = planning.StatusPending
	}
	passed, _ := e.Metadata["passed"].(bool)
	dirty, _ := e.Metadata["dirty"].(bool)
	code := 0
	switch v := e.Metadata["exit_code"].(type) {
	case float64:
		code = int(v)
	case int:
		code = v
	}
	result.Checks = append(result.Checks, planning.CheckResult{
		Kind:     metaString(e.Metadata, "kind"),
		Command:  metaString(e.Metadata, "command"),
		Passed:   passed,
		ExitCode: code,
		Commit:   metaString(e.Metadata, "commit"),
		Dirty:    dirty,
		By:       e.Actor,
		At:       e.Timestamp,
	})
	state.TaskStates[taskID] = result
}

func appendEvidence(state *planning.ExecutionState, taskID, evidence string) {
	if evidence == "" {
		return
	}
	result, _ := state.GetTaskResult(taskID)
	for _, existing := range result.Evidence {
		if existing == evidence {
			return
		}
	}
	result.Evidence = append(result.Evidence, evidence)
	state.TaskStates[taskID] = result
}
