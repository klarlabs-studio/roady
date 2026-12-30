package application_test

import (
	"os"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

func TestPolicyService_CheckCompliance(t *testing.T) {
	tempDir, _ := os.MkdirTemp("", "roady-policy-test-*")
	defer func() { _ = os.RemoveAll(tempDir) }()

	repo := storage.NewFilesystemRepository(tempDir)
	_ = repo.Initialize()

	// Setup: Policy with MaxWIP = 1
	_ = repo.SavePolicy(&domain.PolicyConfig{MaxWIP: 1})

	// Setup: Plan with 2 InProgress tasks
	plan := &planning.Plan{
		Tasks: []planning.Task{
			{ID: "t1"},
			{ID: "t2"},
		},
	}
	if err := repo.SavePlan(plan); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveState(&planning.ExecutionState{
		TaskStates: map[string]planning.TaskResult{
			"t1": {Status: planning.StatusInProgress},
			"t2": {Status: planning.StatusInProgress},
		},
	}); err != nil {
		t.Fatal(err)
	}

	service := application.NewPolicyService(repo)
	violations, err := service.CheckCompliance()
	if err != nil {
		t.Fatal(err)
	}

	if len(violations) != 1 {
		t.Errorf("Expected 1 violation, got %d", len(violations))
	}
}

func TestPolicyService_ValidateTransition_WIP(t *testing.T) {
	repo := &MockRepo{
		Policy: &domain.PolicyConfig{MaxWIP: 1},
		Plan: &planning.Plan{
			Tasks: []planning.Task{
				{ID: "t1"},
				{ID: "t2"},
			},
		},
		State: &planning.ExecutionState{
			TaskStates: map[string]planning.TaskResult{
				"t2": {Status: planning.StatusInProgress},
			},
		},
	}
	service := application.NewPolicyService(repo)
	if err := service.ValidateTransition("t1", "start"); err == nil {
		t.Fatal("expected WIP limit error")
	}
}

func TestPolicyService_ValidateTransition_Dependency(t *testing.T) {
	repo := &MockRepo{
		Plan: &planning.Plan{
			Tasks: []planning.Task{
				{ID: "t1", DependsOn: []string{"t2"}},
				{ID: "t2"},
			},
		},
		State: &planning.ExecutionState{
			TaskStates: map[string]planning.TaskResult{
				"t2": {Status: planning.StatusPending},
			},
		},
	}
	service := application.NewPolicyService(repo)
	if err := service.ValidateTransition("t1", "start"); err == nil {
		t.Fatal("expected dependency error")
	}
}
