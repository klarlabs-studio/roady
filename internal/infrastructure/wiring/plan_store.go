package wiring

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// PlanStore bundles core infrastructure dependencies.
type PlanStore struct {
	Repo  *storage.FilesystemRepository
	Audit *application.AuditService
}

// NewPlanStore constructs a store scoped to the root project at <root>/.roady/.
func NewPlanStore(root string) *PlanStore {
	return planStoreOf(storage.NewFilesystemRepository(root))
}

// OpenPlanStore checks the plan files before returning the store.
func OpenPlanStore(root string) (*PlanStore, error) {
	store := NewPlanStore(root)
	if err := store.Repo.CheckFiles(); err != nil {
		return nil, err
	}
	return store, nil
}

func planStoreOf(repo *storage.FilesystemRepository) *PlanStore {
	auditSvc := application.NewAuditService(repo)
	// Every event recorded through this store carries the agent and
	// session behind it. The CLI builds task services from here rather than
	// from BuildAppServices, so stamping only the event-sourced service
	// would leave CLI-driven history unattributed.
	auditSvc.SetProvenance(AmbientProvenance())

	return &PlanStore{
		Repo:  repo,
		Audit: auditSvc,
	}
}

// Private returns the store of the project's private tasks, or nil when
// it has none.
func (w *PlanStore) Private() (*PlanStore, error) {
	repo, err := storage.OpenPrivate(w.Repo)
	if repo == nil || err != nil {
		return nil, err
	}
	if found, err := hasPlan(repo); !found || err != nil {
		return nil, err
	}
	return planStoreOf(repo), nil
}

// hasPlan reports whether the private tasks have a plan. None means that the
// first add never came to an end; with a trace of work it means a loss, and
// that is an error. So is a trace that cannot be looked at.
func hasPlan(repo *storage.FilesystemRepository) (bool, error) {
	worked := false // looked at first: a plan another process makes meanwhile is no loss
	for _, name := range []string{storage.EventsFile, storage.TasksFile} {
		if _, err := os.Stat(filepath.Join(repo.ProjectBase(), name)); !errors.Is(err, fs.ErrNotExist) {
			worked = true
		}
	}
	plan, err := repo.LoadPlan()
	if plan == nil && err == nil && worked {
		err = fmt.Errorf("the plan of the private tasks is missing in %s: restore plan.json there", repo.ProjectBase())
	}
	return plan != nil, err
}

// CreatePrivate returns the store of the project's private tasks, making
// it when there is none.
func (w *PlanStore) CreatePrivate() (*PlanStore, error) {
	repo, err := storage.CreatePrivate(w.Repo)
	if err != nil {
		return nil, err
	}
	return planStoreOf(repo), seedPrivate(repo)
}

// seedPrivate gives the private tasks what every roady project has. A spec
// needs a feature, though private tasks belong to none.
func seedPrivate(repo *storage.FilesystemRepository) error {
	const name = "private"
	if found, err := hasPlan(repo); found || err != nil {
		return err
	}
	sp := &spec.ProductSpec{ID: name, Title: "Private tasks", Features: []spec.Feature{{ID: name, Title: "Private tasks"}}}
	if err := repo.SaveSpec(sp); err != nil {
		return err
	}
	if err := repo.SaveSpecLock(sp); err != nil {
		return err
	}
	// When another process is first, its files count.
	var conflict *planning.ConflictError
	if state, err := repo.LoadState(); err != nil {
		return err
	} else if state.ProjectID != name {
		if err := repo.SaveState(planning.NewExecutionState(name)); err != nil && !errors.As(err, &conflict) {
			return err
		}
	}
	// The plan comes last: with it the rest is there.
	err := repo.SavePlan(&planning.Plan{ID: name, SpecID: name, ApprovalStatus: planning.ApprovalApproved, Tasks: []planning.Task{}})
	if errors.As(err, &conflict) {
		return nil
	}
	return err
}
