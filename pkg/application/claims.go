package application

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/project"
	"github.com/felixgeelhaar/roady/pkg/domain/provenance"
)

// Claims keep parallel agents off each other's work and stop a crashed
// agent from holding a task forever. Starting a task takes a lease; the
// holder's activity renews it; an expired lease releases the task back to
// pending, recorded in the audit log.

// claimRetries bounds how often a start is retried after another process
// changed the state between load and save.
const claimRetries = 5

// leaseTTL is the claim length the project's policy asks for.
func (s *TaskService) leaseTTL() time.Duration {
	cfg, err := s.repo.LoadPolicy()
	if err != nil {
		return planning.DefaultLeaseTTL
	}
	return cfg.LeaseTTL(planning.DefaultLeaseTTL)
}

// claimSession is the session a claim by holder is bound to.
//
// A named holder's claim is bound to a session only when the caller
// declared one (ROADY_SESSION_ID, an MCP session_id): a session minted for
// one CLI invocation identifies that process, not the holder. The anonymous
// holder is told apart by session alone, so its claims always carry one,
// minted or not. See docs/adr/0003-claim-ownership.md.
func (s *TaskService) claimSession(holder string) string {
	p, ok := s.audit.(interface{ Provenance() provenance.Context })
	if !ok {
		return ""
	}
	prov := p.Provenance()
	if prov.SessionGiven || planning.IsAnonymousHolder(holder) {
		return prov.SessionID
	}
	return ""
}

// systemActors act on recorded evidence rather than a claim of their own:
// git sync completes the task a commit names. They are not checked against
// the holder.
var systemActors = map[string]bool{"git-automation": true}

// claimant is who is asking to move a claimed task.
func (s *TaskService) claimant(actor string) project.Claimant {
	if systemActors[actor] {
		return project.Claimant{CompletesReview: !s.sawMerge.IsZero(), Submitted: s.sawMerge}
	}
	return project.Claimant{Name: actor, Session: s.claimSession(actor), Override: s.claimOverride != "", CompletesReview: true}
}

// finisher is the claimant of a move that ends the work: it is also open to
// whoever held a claim that ran out, while nobody has taken the task since.
func (s *TaskService) finisher(actor string) project.Claimant {
	who := s.claimant(actor)
	who.FinishLapsed = who.Name != ""
	return who
}

// claimHolder is the holder of taskID's claim, if it is in progress under
// one; read for the audit record of an override.
func (s *TaskService) claimHolder(taskID string) string {
	if s.claimOverride == "" {
		return ""
	}
	st, err := s.repo.LoadState()
	if err != nil || st == nil {
		return ""
	}
	if r := st.TaskStates[taskID]; r.Status == planning.StatusInProgress && r.Lease != nil {
		return r.Lease.Holder
	}
	return ""
}

// withOverride adds an override of someone else's claim to an event.
func (s *TaskService) withOverride(meta map[string]interface{}, actor, holder string) map[string]interface{} {
	if s.claimOverride == "" || holder == "" || strings.EqualFold(holder, actor) {
		return meta
	}
	meta["claim_override"] = s.claimOverride
	meta["claim_holder"] = holder
	return meta
}

// logClaimHandoff records a holder's claim moving to a new session, as when
// an agent renews after a restart.
func (s *TaskService) logClaimHandoff(taskID, holder, from, to string) {
	if s.audit == nil || from == "" || from == to {
		return
	}
	_ = s.audit.Log("task.claim_renewed", holder, map[string]interface{}{
		"task_id":      taskID,
		"from_session": from,
		"to_session":   to,
	})
}

// claimTask starts taskID for owner under a lease. It retries when another
// process saved the state in between: the retry sees that process's claim
// and refuses, so two agents never both hold one task.
func (s *TaskService) claimTask(taskID, owner string) (*planning.Lease, error) {
	opt := project.ClaimOptions{Session: s.claimSession(owner), TTL: s.leaseTTL()}
	var lastErr error
	for i := 0; i < claimRetries; i++ {
		var replaced *planning.Lease
		// Under the intent lock, so nobody cancels the task between the look
		// at the plan and the claim.
		err := withIntentLock(s.repo, func() (err error) {
			replaced, err = s.coordinator.ClaimTask(context.Background(), taskID, owner, opt)
			return err
		})
		var conflict *planning.ConflictError
		if !errors.As(err, &conflict) {
			return replaced, err
		}
		lastErr = err
	}
	return nil, lastErr
}

// RenewClaim extends owner's claim on taskID. It fails when the task is
// not in progress under owner's live claim, so a holder learns it lost the
// task instead of carrying on unaware.
func (s *TaskService) RenewClaim(taskID, owner string) (*planning.Lease, error) {
	ttl, session := s.leaseTTL(), s.claimSession(owner)
	for i := 0; i < claimRetries; i++ {
		state, err := s.repo.LoadState()
		if err != nil {
			return nil, err
		}
		result, _ := state.GetTaskResult(taskID)
		switch {
		case result.Status != planning.StatusInProgress:
			return nil, fmt.Errorf("task %s is %s, not in progress; start it to claim it", taskID, orPending(result.Status))
		case result.Lease == nil:
			return nil, fmt.Errorf("task %s has no claim to renew (claims are off, or it was started before they existed)", taskID)
		}
		if err := state.CheckHolder(taskID, owner, session, time.Now()); err != nil {
			return nil, err
		}
		renewed, from := state.RenewClaim(taskID, owner, session, ttl, time.Now())
		if !renewed {
			return nil, &planning.ClaimLapsedError{TaskID: taskID, ExpiresAt: result.Lease.ExpiresAt}
		}
		err = s.repo.SaveState(state)
		var conflict *planning.ConflictError
		if errors.As(err, &conflict) {
			continue
		}
		if err != nil {
			return nil, err
		}
		s.logClaimHandoff(taskID, owner, from, session)
		lease := state.TaskStates[taskID].Lease
		return lease, nil
	}
	return nil, fmt.Errorf("could not renew the claim on %s: the state kept changing", taskID)
}

// Heartbeat renews the claims owner holds that are past half their length.
// It is cheap when there is nothing to renew: one read, no write.
func (s *TaskService) Heartbeat(owner string) { s.renewHeld(owner) }

// renewHeld renews every live claim owner holds. It is the heartbeat behind
// `roady next`: hooks run it at session start, after compaction and every
// few steps, so an agent at work keeps its claims without thinking about it.
func (s *TaskService) renewHeld(owner string) {
	if owner == "" {
		return
	}
	ttl, session := s.leaseTTL(), s.claimSession(owner)
	for i := 0; i < claimRetries; i++ {
		state, err := s.repo.LoadState()
		if err != nil || state == nil {
			return
		}
		now, renewed := time.Now(), false
		handoffs := map[string]string{}
		for id := range state.TaskStates {
			// Renewing on every brief would rewrite state.json each time;
			// once the lease is past half its length is often enough, unless
			// the holder came back in a new session.
			r := state.TaskStates[id]
			movesSession := r.Lease != nil && session != "" && r.Lease.Session != session
			if r.Lease != nil && r.Lease.ExpiresAt.Sub(now) > ttl/2 && !movesSession {
				continue
			}
			ok, from := state.RenewClaim(id, owner, session, ttl, now)
			if from != "" {
				handoffs[id] = from
			}
			renewed = ok || renewed
		}
		if !renewed {
			return
		}
		var conflict *planning.ConflictError
		err = s.repo.SaveState(state)
		if errors.As(err, &conflict) {
			continue
		}
		if err == nil {
			for id, from := range handoffs {
				s.logClaimHandoff(id, owner, from, session)
			}
		}
		return
	}
}

// ReleaseExpiredClaims returns every task whose claim has run out to
// pending and records each release. It returns the released task IDs.
func (s *TaskService) ReleaseExpiredClaims(actor string) ([]string, error) {
	for i := 0; i < claimRetries; i++ {
		state, err := s.repo.LoadState()
		if err != nil || state == nil {
			return nil, err
		}
		now := time.Now()
		ids := state.ExpiredClaims(now)
		if len(ids) == 0 {
			return nil, nil
		}
		sort.Strings(ids)
		leases := map[string]planning.Lease{}
		for _, id := range ids {
			leases[id] = *state.TaskStates[id].Lease
			state.ReleaseClaim(id)
		}
		err = s.repo.SaveState(state)
		var conflict *planning.ConflictError
		if errors.As(err, &conflict) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			s.logClaimExpired(id, leases[id], actor)
		}
		return ids, nil
	}
	return nil, nil
}

func (s *TaskService) logClaimExpired(taskID string, l planning.Lease, actor string) {
	if s.audit == nil {
		return
	}
	if actor == "" {
		actor = "roady"
	}
	_ = s.audit.Log("task.claim_expired", actor, map[string]interface{}{
		"task_id":    taskID,
		"holder":     l.Holder,
		"session":    l.Session,
		"expired_at": l.ExpiresAt.Format(time.RFC3339),
	})
}

func orPending(st planning.TaskStatus) planning.TaskStatus {
	if st == "" {
		return planning.StatusPending
	}
	return st
}

// CoordinationNote says how far this project's claims reach, or "" when every
// checkout that could work on it shares them. Start results and the brief
// carry it, so a claim in an uncoordinated checkout does not pass as safe.
func (s *TaskService) CoordinationNote() string {
	if r, ok := s.repo.(interface {
		CoordinationScope() planning.CoordinationScope
	}); ok {
		return r.CoordinationScope().Note()
	}
	return ""
}
