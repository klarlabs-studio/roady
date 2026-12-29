package application_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/provenance"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// agentIn is one roady process of a named agent in a given session.
func agentIn(dir, session string) (*application.TaskService, *storage.FilesystemRepository) {
	repo := storage.NewFilesystemRepository(dir)
	audit := application.NewAuditService(repo)
	if session != "" {
		audit.SetProvenance(provenance.Context{SessionID: session, SessionGiven: true})
	}
	return application.NewTaskService(repo, audit, application.NewPolicyService(repo)), repo
}

// Only the live holder completes, blocks or stops a claimed task; anyone
// else is refused and told who holds it (G5).
func TestOnlyTheHolderMovesAClaimedTask(t *testing.T) {
	dir := claimsProject(t, "1h", "task-a")
	alpha, _ := agentIn(dir, "a1")
	beta, repo := agentIn(dir, "b1")
	if err := alpha.TransitionTask("task-a", "start", "alpha", ""); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []string{"complete", "block", "stop"} {
		err := beta.TransitionTask("task-a", ev, "beta", "x")
		var notHolder *planning.NotHolderError
		if !errors.As(err, &notHolder) {
			t.Fatalf("beta %s: want NotHolderError, got %v", ev, err)
		}
		if !strings.Contains(err.Error(), "alpha") || !strings.Contains(err.Error(), "--override") {
			t.Errorf("beta %s: the refusal names the holder and the override: %v", ev, err)
		}
	}
	if st, _ := repo.LoadState(); st.GetTaskStatus("task-a") != planning.StatusInProgress {
		t.Fatalf("a refused transition changed the task: %s", st.GetTaskStatus("task-a"))
	}
	if err := alpha.TransitionTask("task-a", "complete", "alpha", "Commit: abc"); err != nil {
		t.Fatalf("the holder completes: %v", err)
	}
}

// A holder whose claim ran out and was taken over has lost the task: it can
// no longer complete it (the stale holder is fenced off).
func TestExpiredHolderCannotCompleteTheTaskItLost(t *testing.T) {
	dir := claimsProject(t, "1h", "task-a")
	alpha, repo := agentIn(dir, "a1")
	beta, _ := agentIn(dir, "b1")
	if err := alpha.TransitionTask("task-a", "start", "alpha", ""); err != nil {
		t.Fatal(err)
	}
	expireLease(t, repo, "task-a")
	if err := beta.TransitionTask("task-a", "start", "beta", ""); err != nil {
		t.Fatalf("takeover: %v", err)
	}
	err := alpha.TransitionTask("task-a", "complete", "alpha", "x")
	var notHolder *planning.NotHolderError
	if !errors.As(err, &notHolder) || notHolder.Holder != "beta" {
		t.Fatalf("stale holder complete: want NotHolderError naming beta, got %v", err)
	}
}

// A claim whose lease ran out, not yet taken over, is no longer live: its
// holder reclaims it with start before moving it, unless the move ends the
// work (lapsed_claim_test.go).
func TestLapsedClaimMustBeReclaimed(t *testing.T) {
	dir := claimsProject(t, "1h", "task-a")
	alpha, repo := agentIn(dir, "a1")
	if err := alpha.TransitionTask("task-a", "start", "alpha", ""); err != nil {
		t.Fatal(err)
	}
	expireLease(t, repo, "task-a")
	err := alpha.TransitionTask("task-a", "stop", "alpha", "")
	if err == nil || !strings.Contains(err.Error(), "expired") || !strings.Contains(err.Error(), "roady task start task-a") {
		t.Fatalf("stop on a lapsed claim: %v", err)
	}
}

// A named holder is the same holder in a new session: after a restart it
// renews its claim, and the lease moves to the new session (G6).
func TestHolderRenewsAfterRestart(t *testing.T) {
	dir := claimsProject(t, "1h", "task-a")
	before, repo := agentIn(dir, "a1")
	if err := before.TransitionTask("task-a", "start", "alpha", ""); err != nil {
		t.Fatal(err)
	}
	after, _ := agentIn(dir, "a2")
	lease, err := after.RenewClaim("task-a", "alpha")
	if err != nil {
		t.Fatalf("renew after restart: %v", err)
	}
	if lease.Session != "a2" {
		t.Errorf("the lease stays with the old session: %+v", lease)
	}
	events, _ := repo.LoadEvents()
	handoff := false
	for _, e := range events {
		if e.Action == "task.claim_renewed" && e.Metadata["from_session"] == "a1" && e.Metadata["to_session"] == "a2" {
			handoff = true
		}
	}
	if !handoff {
		t.Error("the session handoff is not in the audit log")
	}
	if err := after.TransitionTask("task-a", "complete", "alpha", "Commit: abc"); err != nil {
		t.Fatalf("complete after restart: %v", err)
	}
}

// A plain CLI user has no declared session: every invocation mints one.
// Their claim is theirs across invocations.
func TestCLIHolderRenewsAcrossInvocations(t *testing.T) {
	dir := claimsProject(t, "1h", "task-a")
	repo := storage.NewFilesystemRepository(dir)
	first := application.NewAuditService(repo)
	first.SetProvenance(provenance.Context{SessionID: "minted-1"})
	svc := application.NewTaskService(repo, first, application.NewPolicyService(repo))
	if err := svc.TransitionTask("task-a", "start", "alpha", ""); err != nil {
		t.Fatal(err)
	}
	second := application.NewAuditService(repo)
	second.SetProvenance(provenance.Context{SessionID: "minted-2"})
	svc2 := application.NewTaskService(repo, second, application.NewPolicyService(repo))
	if _, err := svc2.RenewClaim("task-a", "alpha"); err != nil {
		t.Fatalf("renew from a second invocation: %v", err)
	}
}

// Agents that declare no name share the anonymous identity; the session is
// what tells them apart, so one never moves the other's claim.
func TestAnonymousAgentsAreToldApartBySession(t *testing.T) {
	dir := claimsProject(t, "1h", "task-a")
	one, _ := agentIn(dir, "s1")
	two, _ := agentIn(dir, "s2")
	if err := one.TransitionTask("task-a", "start", planning.AnonymousHolder, ""); err != nil {
		t.Fatal(err)
	}
	err := two.TransitionTask("task-a", "complete", planning.AnonymousHolder, "x")
	if err == nil || !strings.Contains(err.Error(), "session") {
		t.Fatalf("another anonymous session completed the task: %v", err)
	}
	if strings.Contains(err.Error(), "not "+planning.AnonymousHolder) {
		t.Errorf("confusing refusal: %v", err)
	}
	if _, err := two.RenewClaim("task-a", planning.AnonymousHolder); err == nil {
		t.Error("another anonymous session renewed the claim")
	}
}

// A person can move someone else's claimed task with an explicit override,
// and the override, its reason and the holder it overrode are audited.
func TestPersonOverridesAClaimWithAReason(t *testing.T) {
	dir := claimsProject(t, "1h", "task-a")
	alpha, repo := agentIn(dir, "a1")
	person, _ := agentIn(dir, "")
	if err := alpha.TransitionTask("task-a", "start", "alpha", ""); err != nil {
		t.Fatal(err)
	}
	if err := person.OverridingClaim("alpha crashed; finishing by hand").TransitionTask("task-a", "complete", "felix", "Commit: abc"); err != nil {
		t.Fatalf("override: %v", err)
	}
	events, _ := repo.LoadEvents()
	found := false
	for _, e := range events {
		if e.Action == "task.transition" && e.Metadata["event"] == "complete" {
			found = e.Metadata["claim_override"] == "alpha crashed; finishing by hand" && e.Metadata["claim_holder"] == "alpha"
		}
	}
	if !found {
		t.Error("the override is not audited with its reason and the holder")
	}
}

func expireLease(t *testing.T, repo *storage.FilesystemRepository, taskID string) {
	t.Helper()
	st, err := repo.LoadState()
	if err != nil {
		t.Fatal(err)
	}
	r := st.TaskStates[taskID]
	r.Lease.ExpiresAt = time.Now().Add(-time.Second)
	st.TaskStates[taskID] = r
	if err := repo.SaveState(st); err != nil {
		t.Fatal(err)
	}
}

// Outside a shared state (here: not a git repository), starting a task and
// the brief both say the claim is visible in this checkout only (G11).
func TestClaimsSayWhereCoordinationEnds(t *testing.T) {
	dir := claimsProject(t, "1h", "task-a")
	svc, _ := agentIn(dir, "")
	if err := svc.TransitionTask("task-a", "start", "alpha", ""); err != nil {
		t.Fatal(err)
	}
	if note := svc.CoordinationNote(); !strings.Contains(note, "this checkout only") {
		t.Fatalf("note: %q", note)
	}
	brief, err := svc.Brief(t.Context(), "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(brief.Render(), "this checkout only") {
		t.Errorf("the brief does not say where claims reach:\n%s", brief.Render())
	}
}
