package wiring

import (
	"fmt"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// AppServices exposes the application layer services wired together with a store.
type AppServices struct {
	PlanStore  *PlanStore
	Init       *application.InitService
	Spec       *application.SpecService
	Plan       *application.PlanService
	Drift      *application.DriftService
	Policy     *application.PolicyService
	Task       *application.TaskService
	Git        *application.GitService
	Audit      *application.EventSourcedAuditService // Event-sourced audit with dispatcher and projections
	Prompt     *application.PromptService            // Builds model prompts; Roady runs no inference
	AuditTrail *application.AuditTrailService        // Evidence trails for GRC review
	Dispatch   *application.DispatchService          // Hands a ready task to a subagent
	Capture    *application.CaptureService           // One write for intent of any size
}

// BuildAppServices constructs the workbench of services for a repo root.
//
// Roady runs no inference of its own: PromptService assembles the context a
// model needs and hands it to the caller, which already has one.
func BuildAppServices(root string) (*AppServices, error) {
	store, err := OpenPlanStore(root)
	if err != nil {
		return nil, err
	}
	return buildServices(store)
}

func buildServices(store *PlanStore) (*AppServices, error) {
	// Create event store and publisher for event-sourced audit.
	// Events live next to the project's other files.
	eventStore, err := store.Repo.EventStore()
	if err != nil {
		return nil, fmt.Errorf("create event store: %w", err)
	}
	auditSvc := application.NewEventSourcedAuditService(eventStore)
	// Every event this process records carries the agent and session behind
	// it, so an audit trail can answer which agent did what.
	auditSvc.SetProvenance(AmbientProvenance())

	// Create services in dependency order
	policySvc := application.NewPolicyService(store.Repo)
	planSvc := application.NewPlanService(store.Repo, auditSvc)
	taskSvc := application.NewTaskService(store.Repo, auditSvc, policySvc)
	driftSvc := application.NewDriftService(store.Repo, auditSvc, storage.NewCodebaseInspector(store.Repo.Root()), policySvc)
	// Staleness detection needs to know how far the repository has moved.
	driftSvc.SetActivityInspector(storage.NewGitActivityInspector(store.Repo.Root()))
	// The roadmap is rendered to ROADMAP.md at the repository root, or where
	// policy.yaml's roadmap says; a hand edit or a stale copy there is drift.
	pol, _ := store.Repo.LoadPolicy()
	driftSvc.SetRoadmapPath(application.RoadmapPath(store.Repo.Root(), pol))

	dispatchSvc := application.NewDispatchService(store.Repo, planSvc, taskSvc)
	// Attribute a dispatched claim to the subagent, not to the dispatcher.
	dispatchSvc.SetAuditProvenance(store.Audit, auditSvc)

	services := &AppServices{
		PlanStore:  store,
		Init:       application.NewInitService(store.Repo, auditSvc),
		Spec:       application.NewSpecService(store.Repo),
		Plan:       planSvc,
		Drift:      driftSvc,
		Policy:     policySvc,
		Task:       taskSvc,
		Capture:    application.NewCaptureService(store.Repo, auditSvc),
		Git:        application.NewGitService(store.Repo, store.Repo.Root(), taskSvc),
		Audit:      auditSvc,
		Prompt:     application.NewPromptService(store.Repo),
		AuditTrail: application.NewAuditTrailService(auditSvc, store.Audit, planSvc, store.Repo),
		Dispatch:   dispatchSvc,
	}

	return services, nil
}
