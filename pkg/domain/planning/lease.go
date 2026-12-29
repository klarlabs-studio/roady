package planning

import (
	"fmt"
	"strings"
	"time"
)

// Lease is a claim on an in-progress task that has to be kept alive. Starting
// a task takes one; activity by the holder renews it (roady next, a check, an
// explicit renew). A holder that crashes or walks away stops renewing, the
// lease runs out, and the task goes back to pending for someone else instead
// of staying "in progress" forever.
type Lease struct {
	Holder    string    `json:"holder"`
	Session   string    `json:"session,omitempty"`
	ExpiresAt time.Time `json:"expires_at"`
	RenewedAt time.Time `json:"renewed_at"`
}

// DefaultLeaseTTL is how long a claim lasts without renewal when policy does
// not say otherwise. The brief renews it at session start and after
// compaction, and the write-guard hook each time the agent writes a file, so
// an agent at work keeps its claim indefinitely.
const DefaultLeaseTTL = 2 * time.Hour

// Expired reports whether the lease has run out at now.
func (l *Lease) Expired(now time.Time) bool {
	return l != nil && !now.Before(l.ExpiresAt)
}

// AnonymousHolder is the identity of an agent that did not say who it is
// (an MCP call without actor). Every such agent shares it, so for this
// holder alone the session is part of the identity.
const AnonymousHolder = "ai-agent"

// IsAnonymousHolder reports whether holder is the shared anonymous identity.
func IsAnonymousHolder(holder string) bool {
	return strings.EqualFold(strings.TrimSpace(holder), AnonymousHolder)
}

// HeldBy reports whether holder, in session, holds the lease.
//
// A claim is held by an identity, the way a Kubernetes Lease is held by its
// holderIdentity: the same named holder in another session (a restarted
// agent, the next CLI invocation) is the same holder. Names compare
// case-insensitively, as owners do elsewhere. Only the anonymous identity is
// qualified by its session, since nothing else tells those agents apart:
// sessions must match when both are known. See docs/adr/0003-claim-ownership.md.
func (l *Lease) HeldBy(holder, session string) bool {
	if l == nil || !strings.EqualFold(strings.TrimSpace(l.Holder), strings.TrimSpace(holder)) {
		return false
	}
	if !IsAnonymousHolder(holder) {
		return true
	}
	return l.Session == "" || session == "" || l.Session == session
}

// NotHolderError refuses a transition of a claimed task by someone who does
// not hold the claim.
type NotHolderError struct {
	TaskID    string
	Holder    string
	ExpiresAt time.Time
	// Expired is set when the claim has run out but nobody took the task
	// over yet: it is no longer the holder's, and not the caller's either.
	Expired bool
	// OtherSession is set when caller and holder are both the anonymous
	// identity and differ only by session.
	OtherSession bool
}

func (e *NotHolderError) Error() string {
	switch {
	case e.Expired:
		return fmt.Sprintf("task %s was claimed by %s until %s; the claim has expired. Start it (`roady task start %s`) to take it over first",
			e.TaskID, e.Holder, e.ExpiresAt.Format(time.RFC3339), e.TaskID)
	case e.OtherSession:
		return fmt.Sprintf("task %s is claimed by another %s session until %s; agents that give no name are told apart by session. "+
			"Pass actor (or set ROADY_USER) so a claim survives a restart", e.TaskID, e.Holder, e.ExpiresAt.Format(time.RFC3339))
	}
	return fmt.Sprintf("task %s is claimed by %s until %s; only the holder can complete, block or stop it. "+
		"A person can override: roady task <complete|block|stop> %s --override \"<reason>\"",
		e.TaskID, e.Holder, e.ExpiresAt.Format(time.RFC3339), e.TaskID)
}

// ClaimLapsedError says the caller's own claim ran out: the task is no longer
// held by anyone until it is started again.
type ClaimLapsedError struct {
	TaskID    string
	ExpiresAt time.Time
}

func (e *ClaimLapsedError) Error() string {
	return fmt.Sprintf("your claim on %s expired at %s; run `roady task start %s` to reclaim it before moving it",
		e.TaskID, e.ExpiresAt.Format(time.RFC3339), e.TaskID)
}

// CheckHolder returns nil when holder, in session, may move taskID: the task
// is not under a claim (not in progress, or claims are off), or holder holds
// its live claim. Otherwise it returns a NotHolderError or, for the holder's
// own lapsed claim, a ClaimLapsedError.
func (s *ExecutionState) CheckHolder(taskID, holder, session string, now time.Time) error {
	r, ok := s.TaskStates[taskID]
	if !ok || r.Status != StatusInProgress || r.Lease == nil {
		return nil
	}
	l := r.Lease
	if l.HeldBy(holder, session) {
		if l.Expired(now) {
			return &ClaimLapsedError{TaskID: taskID, ExpiresAt: l.ExpiresAt}
		}
		return nil
	}
	sameName := strings.EqualFold(strings.TrimSpace(l.Holder), strings.TrimSpace(holder))
	return &NotHolderError{TaskID: taskID, Holder: l.Holder, ExpiresAt: l.ExpiresAt, Expired: l.Expired(now), OtherSession: sameName}
}

// Claim puts a lease on taskID for holder. A ttl of zero or less takes no
// lease: the claim then lasts until the task moves on, as before leases.
func (s *ExecutionState) Claim(taskID, holder, session string, ttl time.Duration, now time.Time) {
	result := s.TaskStates[taskID]
	if ttl <= 0 {
		result.Lease = nil
	} else {
		result.Lease = &Lease{Holder: holder, Session: session, ExpiresAt: now.Add(ttl), RenewedAt: now}
	}
	s.TaskStates[taskID] = result
}

// RenewClaim extends holder's unexpired lease on taskID and reports whether
// it did. It never revives an expired lease or renews someone else's. A
// holder renewing from a new session (after a restart) moves the lease to
// that session; the session it replaced is returned so the handoff can be
// recorded.
func (s *ExecutionState) RenewClaim(taskID, holder, session string, ttl time.Duration, now time.Time) (renewed bool, fromSession string) {
	result, ok := s.TaskStates[taskID]
	if !ok || result.Status != StatusInProgress || result.Lease == nil || ttl <= 0 {
		return false, ""
	}
	if !result.Lease.HeldBy(holder, session) || result.Lease.Expired(now) {
		return false, ""
	}
	lease := *result.Lease
	lease.ExpiresAt = now.Add(ttl)
	lease.RenewedAt = now
	if session != "" && lease.Session != session {
		fromSession, lease.Session = lease.Session, session
	}
	result.Lease = &lease
	s.TaskStates[taskID] = result
	return true, fromSession
}

// ExpiredClaims lists in-progress tasks whose lease has run out.
func (s *ExecutionState) ExpiredClaims(now time.Time) []string {
	var ids []string
	for id, r := range s.TaskStates {
		if r.Status == StatusInProgress && r.Lease.Expired(now) {
			ids = append(ids, id)
		}
	}
	return ids
}

// LapsedClaim reports whether holder's claim on taskID ran out and nobody has
// claimed or moved the task since: whether it was released meanwhile or not,
// the run-out lease is still on it. Whoever held it may finish the work.
func (s *ExecutionState) LapsedClaim(taskID, holder, session string, now time.Time) bool {
	r, ok := s.TaskStates[taskID]
	return ok && (r.Status == StatusInProgress || r.Status == StatusPending) &&
		r.Lease.Expired(now) && r.Lease.HeldBy(holder, session)
}

// ReleaseClaim returns an in-progress task to pending and unowned. The run-out
// lease stays as the record of who held it last (LapsedClaim) until someone
// claims or moves the task. Evidence and check history stay.
func (s *ExecutionState) ReleaseClaim(taskID string) {
	result, ok := s.TaskStates[taskID]
	if !ok {
		return
	}
	result.Status = StatusPending
	result.Owner = ""
	s.TaskStates[taskID] = result
	s.UpdatedAt = time.Now()
}
