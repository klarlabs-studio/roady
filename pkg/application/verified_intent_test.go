package application_test

import (
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// Verifying a task records which revision of its requirement it proved, and
// reopening it forgets that again.
func TestVerifyRecordsTheIntentItProved(t *testing.T) {
	dir := claimsProject(t, "off", "task-r")
	repo := storage.NewFilesystemRepository(dir)
	sp := &spec.ProductSpec{ID: "s", Title: "S", Features: []spec.Feature{{ID: "f", Title: "F",
		Requirements: []spec.Requirement{{ID: "r", Title: "R must hold"}}}}}
	if err := repo.SaveSpec(sp); err != nil {
		t.Fatal(err)
	}
	svc, _ := agent(dir)
	for _, ev := range []string{"start", "complete", "verify"} {
		if err := svc.TransitionTask("task-r", ev, "alice", "Commit: abc"); err != nil {
			t.Fatalf("%s: %v", ev, err)
		}
	}
	st, _ := repo.LoadState()
	want := sp.Features[0].Requirements[0].IntentHash()
	if got := st.TaskStates["task-r"].VerifiedIntent; got != want {
		t.Fatalf("verified_intent = %q, want %q", got, want)
	}

	if err := svc.TransitionTask("task-r", "reopen", "alice", ""); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	st, _ = repo.LoadState()
	if r := st.TaskStates["task-r"]; r.Status == planning.StatusVerified || r.VerifiedIntent != "" {
		t.Errorf("reopened task kept its verification: %+v", r)
	}
}
