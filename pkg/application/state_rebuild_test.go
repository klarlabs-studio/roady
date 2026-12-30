package application

import (
	"testing"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

func evt(min int, action, actor string, meta map[string]any) domain.Event {
	return domain.Event{
		ID:        action + "-" + actor + "-" + time.Duration(min).String(),
		Timestamp: time.Date(2026, 8, 1, 9, min, 0, 0, time.UTC),
		Action:    action,
		Actor:     actor,
		Metadata:  meta,
	}
}

func TestApplyEventToState(t *testing.T) {
	tests := []struct {
		name       string
		event      domain.Event
		wantStatus planning.TaskStatus
		wantOwner  string
		wantApply  bool
	}{
		{
			name:       "started sets in_progress and owner",
			event:      evt(1, "task.started", "alice", map[string]any{"task_id": "t1"}),
			wantStatus: planning.StatusInProgress,
			wantOwner:  "alice",
			wantApply:  true,
		},
		{
			name:       "system actor does not become the owner",
			event:      evt(1, "task.started", "system", map[string]any{"task_id": "t1"}),
			wantStatus: planning.StatusInProgress,
			wantApply:  true,
		},
		{
			name:       "completed sets done",
			event:      evt(2, "task.completed", "system", map[string]any{"task_id": "t1"}),
			wantStatus: planning.StatusDone,
			wantApply:  true,
		},
		{
			name:       "blocked",
			event:      evt(3, "task.blocked", "system", map[string]any{"task_id": "t1"}),
			wantStatus: planning.StatusBlocked,
			wantApply:  true,
		},
		{
			name:       "unblocked returns to pending",
			event:      evt(4, "task.unblocked", "system", map[string]any{"task_id": "t1"}),
			wantStatus: planning.StatusPending,
			wantApply:  true,
		},
		{
			name:       "transition trusts the recorded status",
			event:      evt(5, "task.transition", "alice", map[string]any{"task_id": "t1", "status": "verified"}),
			wantStatus: planning.StatusVerified,
			wantApply:  true,
		},
		{
			name:      "assignment sets owner without touching status",
			event:     evt(6, "task.assign", "cli", map[string]any{"task_id": "t1", "assignee": "bob"}),
			wantOwner: "bob",
			wantApply: true,
		},
		{
			name:      "event without a task id is ignored",
			event:     evt(7, "plan.approved", "cli", map[string]any{"plan_id": "p1"}),
			wantApply: false,
		},
		{
			name:      "unknown task action is ignored",
			event:     evt(8, "task.something_new", "cli", map[string]any{"task_id": "t1"}),
			wantApply: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state := planning.NewExecutionState("p")

			applied := applyEventToState(state, &tt.event)

			if applied != tt.wantApply {
				t.Fatalf("applied = %v, want %v", applied, tt.wantApply)
			}
			if !tt.wantApply {
				return
			}
			if tt.wantStatus != "" && state.GetTaskStatus("t1") != tt.wantStatus {
				t.Errorf("status = %q, want %q", state.GetTaskStatus("t1"), tt.wantStatus)
			}
			if tt.wantOwner != "" {
				result, _ := state.GetTaskResult("t1")
				if result.Owner != tt.wantOwner {
					t.Errorf("owner = %q, want %q", result.Owner, tt.wantOwner)
				}
			}
		})
	}
}

// rebuildRepo serves events and state for the replay.
type rebuildRepo struct {
	domainWorkspaceRepo
	events []domain.Event
	plan   *planning.Plan
	state  *planning.ExecutionState
	saved  *planning.ExecutionState
}

func (r *rebuildRepo) LoadEvents() ([]domain.Event, error)          { return r.events, nil }
func (r *rebuildRepo) LoadPlan() (*planning.Plan, error)            { return r.plan, nil }
func (r *rebuildRepo) LoadState() (*planning.ExecutionState, error) { return r.state, nil }
func (r *rebuildRepo) SaveState(s *planning.ExecutionState) error   { r.saved = s; return nil }

func TestRebuildReplaysInTimestampOrder(t *testing.T) {
	// A union merge can interleave branches, so file order is not history
	// order. Feeding them out of order must still land on the right state.
	repo := &rebuildRepo{
		state: planning.NewExecutionState("p"),
		events: []domain.Event{
			evt(3, "task.completed", "system", map[string]any{"task_id": "t1", "evidence": "abc"}),
			evt(1, "task.started", "alice", map[string]any{"task_id": "t1"}),
			evt(2, "task.blocked", "system", map[string]any{"task_id": "t2"}),
		},
	}

	rebuilt, result, err := NewStateRebuildService(repo).Rebuild()
	if err != nil {
		t.Fatalf("Rebuild: %v", err)
	}

	if got := rebuilt.GetTaskStatus("t1"); got != planning.StatusDone {
		t.Errorf("t1 = %q, want done (completed is later than started)", got)
	}
	if got := rebuilt.GetTaskStatus("t2"); got != planning.StatusBlocked {
		t.Errorf("t2 = %q, want blocked", got)
	}
	if result.EventsReplayed != 3 {
		t.Errorf("EventsReplayed = %d, want 3", result.EventsReplayed)
	}

	r1, _ := rebuilt.GetTaskResult("t1")
	if len(r1.Evidence) != 1 || r1.Evidence[0] != "abc" {
		t.Errorf("evidence = %v, want [abc]", r1.Evidence)
	}
}

func TestRebuildIsIdempotent(t *testing.T) {
	events := []domain.Event{
		evt(1, "task.started", "alice", map[string]any{"task_id": "t1"}),
		evt(2, "task.completed", "system", map[string]any{"task_id": "t1", "evidence": "abc"}),
	}
	repo := &rebuildRepo{state: planning.NewExecutionState("p"), events: events}
	svc := NewStateRebuildService(repo)

	first, _, _ := svc.Rebuild()
	second, _, _ := svc.Rebuild()

	if first.GetTaskStatus("t1") != second.GetTaskStatus("t1") {
		t.Error("replaying twice must produce the same state")
	}
	r, _ := second.GetTaskResult("t1")
	if len(r.Evidence) != 1 {
		t.Errorf("evidence must not accumulate on repeat replay: %v", r.Evidence)
	}
}

func TestRebuildReportsDivergence(t *testing.T) {
	current := planning.NewExecutionState("p")
	current.TaskStates["t1"] = planning.TaskResult{Status: planning.StatusPending}

	repo := &rebuildRepo{
		state: current,
		events: []domain.Event{
			evt(1, "task.started", "alice", map[string]any{"task_id": "t1"}),
			evt(2, "task.completed", "system", map[string]any{"task_id": "t1"}),
		},
	}

	_, result, err := NewStateRebuildService(repo).Rebuild()
	if err != nil {
		t.Fatalf("Rebuild: %v", err)
	}

	if len(result.Changed) != 1 {
		t.Fatalf("expected 1 divergence, got %v", result.Changed)
	}
	if result.Changed[0].From != planning.StatusPending || result.Changed[0].To != planning.StatusDone {
		t.Errorf("unexpected change: %+v", result.Changed[0])
	}
}

func TestSaveCarriesDiskVersionForward(t *testing.T) {
	// SaveState requires the incoming version to match disk and increments
	// it itself; pre-incrementing produces a spurious conflict.
	current := planning.NewExecutionState("p")
	current.Version = 7

	repo := &rebuildRepo{
		state:  current,
		events: []domain.Event{evt(1, "task.started", "alice", map[string]any{"task_id": "t1"})},
	}

	if _, err := NewStateRebuildService(repo).Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if repo.saved == nil {
		t.Fatal("nothing was saved")
	}
	if repo.saved.Version != 7 {
		t.Errorf("saved version = %d, want 7 (disk version carried forward)", repo.saved.Version)
	}
}

func TestRebuildReplaysAcceptance(t *testing.T) {
	st := planning.NewExecutionState("p")
	replay := func(e domain.Event) { applyEventToState(st, &e) }
	replay(evt(1, "task.transition", "a", map[string]any{"task_id": "t", "status": "done"}))
	replay(evt(2, "task.accepted", "felix", map[string]any{"task_id": "t", "reason": "history"}))
	if a := st.TaskStates["t"].Accepted; a == nil || a.By != "felix" || a.Reason != "history" {
		t.Fatalf("acceptance not replayed: %+v", a)
	}
	replay(evt(3, "task.transition", "a", map[string]any{"task_id": "t", "status": "pending"}))
	if st.TaskStates["t"].Accepted != nil {
		t.Error("a reopen kept the acceptance")
	}
}

// A rebuild restores what a status rests on, not just the status: the check
// runs, the evidence, why a task is blocked and when work started and
// finished. Without them a rebuilt task read "verified" with no evidence.
func TestRebuildKeepsWhatStatusesRestOn(t *testing.T) {
	state := planning.NewExecutionState("p")
	events := []domain.Event{
		evt(1, "task.transition", "alice", map[string]any{"task_id": "t1", "event": "start", "status": "in_progress"}),
		evt(2, "task.transition", "alice", map[string]any{"task_id": "t1", "event": "complete", "status": "done", "evidence": ""}),
		evt(3, "task.evidence", "git-automation", map[string]any{"task_id": "t1", "evidence": "Commit: abc123"}),
		evt(4, "task.check", "alice", map[string]any{"task_id": "t1", "kind": "run", "command": "test -f x", "passed": false, "exit_code": float64(1), "commit": "abc123", "dirty": true}),
		evt(5, "task.check", "alice", map[string]any{"task_id": "t1", "kind": "run", "command": "test -f x", "passed": true, "exit_code": float64(0), "commit": "abc123"}),
		evt(6, "task.transition", "alice", map[string]any{"task_id": "t1", "event": "verify", "status": "verified"}),
		evt(7, "task.blocked", "system", map[string]any{"task_id": "t2", "reason": "needs the export format"}),
		evt(7, "task.transition", "bob", map[string]any{"task_id": "t2", "event": "block", "status": "blocked", "reason": "needs the export format", "kind": "cannot-complete"}),
		evt(8, "task.transition", "carol", map[string]any{"task_id": "t3", "event": "start", "status": "in_progress"}),
		evt(9, "task.claim_expired", "roady", map[string]any{"task_id": "t3", "holder": "carol"}),
	}
	for i := range events {
		applyEventToState(state, &events[i])
	}

	t1 := state.TaskStates["t1"]
	if t1.Status != planning.StatusVerified {
		t.Fatalf("t1 status %s", t1.Status)
	}
	if len(t1.Evidence) != 1 || t1.Evidence[0] != "Commit: abc123" {
		t.Errorf("t1 evidence %v", t1.Evidence)
	}
	if len(t1.Checks) != 2 || t1.Checks[0].Passed || !t1.Checks[1].Passed {
		t.Fatalf("t1 checks %+v", t1.Checks)
	}
	c := t1.Checks[0]
	if c.Kind != "run" || c.Command != "test -f x" || c.ExitCode != 1 || c.Commit != "abc123" || !c.Dirty || c.By != "alice" || !c.At.Equal(events[3].Timestamp) {
		t.Errorf("t1 first check %+v", c)
	}
	if t1.StartedAt == nil || !t1.StartedAt.Equal(events[0].Timestamp) {
		t.Errorf("t1 started_at %v", t1.StartedAt)
	}
	if t1.CompletedAt == nil || !t1.CompletedAt.Equal(events[1].Timestamp) {
		t.Errorf("t1 completed_at %v (want the first completion)", t1.CompletedAt)
	}

	t2 := state.TaskStates["t2"]
	if t2.Status != planning.StatusBlocked || t2.Block == nil {
		t.Fatalf("t2 %+v", t2)
	}
	if t2.Block.Detail != "needs the export format" || t2.Block.Kind != planning.BlockKind("cannot-complete") || t2.Block.By != "bob" {
		t.Errorf("t2 block %+v", t2.Block)
	}

	t3 := state.TaskStates["t3"]
	if t3.Status != planning.StatusPending || t3.Owner != "" {
		t.Errorf("an expired claim is released on replay: %+v", t3)
	}
}

// Unblocking clears the block reason on replay, as it does live.
func TestRebuildUnblockClearsTheReason(t *testing.T) {
	state := planning.NewExecutionState("p")
	events := []domain.Event{
		evt(1, "task.transition", "bob", map[string]any{"task_id": "t2", "event": "block", "status": "blocked", "reason": "waiting"}),
		evt(2, "task.transition", "bob", map[string]any{"task_id": "t2", "event": "unblock", "status": "pending"}),
	}
	for i := range events {
		applyEventToState(state, &events[i])
	}
	if b := state.TaskStates["t2"].Block; b != nil {
		t.Errorf("block survived the unblock: %+v", b)
	}
}

// Without its note a rebuilt task that was reopened would be completed again
// by the mark of the work that was reopened.
func TestRebuildKeepsTheNoteOfAReopening(t *testing.T) {
	state := planning.NewExecutionState("p")
	events := []domain.Event{
		evt(1, "task.transition", "alice", map[string]any{"task_id": "t1", "event": "complete", "status": "done"}),
		evt(2, "task.evidence", "git-automation", map[string]any{"task_id": "t1", "evidence": "Commit: abc123"}),
		evt(3, "task.transition", "bob", map[string]any{"task_id": "t1", "event": "reopen", "status": "pending", "evidence": "the export is wrong"}),
	}
	for i := range events {
		applyEventToState(state, &events[i])
	}
	r := state.TaskStates["t1"]
	at, ok := r.LastReopen()
	if !ok || !at.Equal(events[2].Timestamp) || !r.LinkedBeforeReopen("Commit: abc123") {
		t.Errorf("%v %v %v", ok, at, r.Evidence)
	}
}
