package planning

import (
	"errors"
	"testing"
	"time"
)

func TestLeaseLifecycle(t *testing.T) {
	now := time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)
	s := NewExecutionState("p")
	s.SetTaskStatus("t", StatusInProgress)
	s.Claim("t", "Claude", "s1", time.Hour, now)
	l := s.TaskStates["t"].Lease
	if l == nil || !l.ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("claim: %+v", l)
	}
	if !l.HeldBy("claude", "s1") || !l.HeldBy("claude", "") || !l.HeldBy("claude", "s2") || l.HeldBy("codex", "s1") {
		t.Error("HeldBy: a named holder is case-insensitive and holds the claim in any session")
	}
	if l.Expired(now.Add(59*time.Minute)) || !l.Expired(now.Add(time.Hour)) {
		t.Error("Expired")
	}
	if ok, _ := s.RenewClaim("t", "claude", "s1", time.Hour, now.Add(30*time.Minute)); !ok {
		t.Fatal("renew failed")
	}
	if got := s.TaskStates["t"].Lease.ExpiresAt; !got.Equal(now.Add(90 * time.Minute)) {
		t.Errorf("renewed to %v", got)
	}
	renews := func(holder, session string, ttl time.Duration, at time.Time, id string) bool {
		ok, _ := s.RenewClaim(id, holder, session, ttl, at)
		return ok
	}
	if renews("codex", "", time.Hour, now, "t") || renews("claude", "", 0, now, "t") || renews("claude", "", time.Hour, now, "x") {
		t.Error("renewed what it should not")
	}
	if renews("claude", "s1", time.Hour, now.Add(3*time.Hour), "t") {
		t.Error("an expired lease was revived")
	}
	if ids := s.ExpiredClaims(now.Add(3 * time.Hour)); len(ids) != 1 || ids[0] != "t" {
		t.Errorf("ExpiredClaims = %v", ids)
	}
	s.ReleaseClaim("t")
	if r := s.TaskStates["t"]; r.Status != StatusPending || !r.Lease.Expired(now.Add(3*time.Hour)) || r.Owner != "" {
		t.Errorf("released: %+v", r)
	}
	s.ReleaseClaim("missing") // no panic, no entry
	if _, ok := s.TaskStates["missing"]; ok {
		t.Error("released a task that had no state")
	}

	s.Claim("t", "claude", "", 0, now)
	if s.TaskStates["t"].Lease != nil {
		t.Error("a zero ttl took a lease")
	}
	s.SetTaskStatus("t", StatusInProgress)
	s.Claim("t", "claude", "", time.Hour, now)
	s.SetTaskStatus("t", StatusDone)
	if s.TaskStates["t"].Lease != nil {
		t.Error("leaving in_progress kept the lease")
	}
}

func TestPruneKeepsUnplannedWork(t *testing.T) {
	tasks := []Task{{ID: "task-r", FeatureID: "f"}, {ID: "task-chore"}, {ID: "task-gone", FeatureID: "deleted"}}
	got := (&PlanReconciler{}).FilterValidTasks(tasks, map[string]bool{"task-r": true}, map[string]bool{"f": true})
	if len(got) != 2 || got[1].ID != "task-chore" {
		t.Errorf("kept %+v", got)
	}
}

// The anonymous identity is shared by every agent that gave no name, so its
// session is part of who holds the claim.
func TestAnonymousHolderIsQualifiedBySession(t *testing.T) {
	l := &Lease{Holder: AnonymousHolder, Session: "s1"}
	if !l.HeldBy(AnonymousHolder, "s1") || l.HeldBy(AnonymousHolder, "s2") || l.HeldBy("alpha", "s1") {
		t.Error("anonymous holder: the session must match")
	}
}

// A named holder renewing from a new session moves the lease there and says
// which session it left; a non-holder neither renews nor is told anything.
func TestRenewFromANewSessionHandsTheLeaseOver(t *testing.T) {
	now := time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)
	s := NewExecutionState("p")
	s.SetTaskStatus("t", StatusInProgress)
	s.Claim("t", "alpha", "a1", time.Hour, now)
	ok, from := s.RenewClaim("t", "alpha", "a2", time.Hour, now.Add(time.Minute))
	if !ok || from != "a1" || s.TaskStates["t"].Lease.Session != "a2" {
		t.Fatalf("renew from a new session: ok=%v from=%q lease=%+v", ok, from, s.TaskStates["t"].Lease)
	}
	if ok, from := s.RenewClaim("t", "alpha", "a2", time.Hour, now.Add(2*time.Minute)); !ok || from != "" {
		t.Errorf("renew in the same session reported a handoff from %q", from)
	}
}

func TestCheckHolder(t *testing.T) {
	now := time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)
	s := NewExecutionState("p")
	s.SetTaskStatus("t", StatusInProgress)
	s.Claim("t", "alpha", "", time.Hour, now)
	if err := s.CheckHolder("t", "Alpha", "x", now); err != nil {
		t.Errorf("holder: %v", err)
	}
	var notHolder *NotHolderError
	if err := s.CheckHolder("t", "beta", "", now); !errors.As(err, &notHolder) || notHolder.Expired {
		t.Errorf("non-holder: %v", err)
	}
	var lapsed *ClaimLapsedError
	if err := s.CheckHolder("t", "alpha", "", now.Add(2*time.Hour)); !errors.As(err, &lapsed) {
		t.Errorf("own lapsed claim: %v", err)
	}
	if err := s.CheckHolder("free", "beta", "", now); err != nil {
		t.Errorf("unclaimed task: %v", err)
	}
}
