package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

func (r *FilesystemRepository) SavePlan(p *planning.Plan) error {
	// Stamp the write here, at the one funnel every plan mutation passes
	// through, rather than leaving each caller to remember. Approving a plan
	// rewrote plan.json without touching UpdatedAt, so a plan could be modified
	// while its timestamp stayed months old — and drift, which reads exactly
	// this field to decide whether the repository has left the plan behind,
	// then reported it stale at critical severity and pointed the operator at a
	// regeneration they did not need. A field that only some writers maintain
	// is a field that lies. See issue #76.
	p.UpdatedAt = time.Now()
	return r.writePlan(p, nil)
}

// RewritePlan saves a correction that leaves what the plan describes as it
// was — repaired feature links — without stamping it as updated. SavePlan's
// stamp says the plan was touched now, and drift reads it as "the plan still
// describes the work"; a repair says nothing of the kind, and stamping it hid
// 79 days of staleness on mcp-go.
func (r *FilesystemRepository) RewritePlan(p *planning.Plan) error {
	return r.writePlan(p, nil)
}

// SavePlanWithProjects saves the optional assignment with its plan. The
// caller holds the intent lock. A failed plan write restores both side files.
func (r *FilesystemRepository) SavePlanWithProjects(p *planning.Plan, c *planning.ProjectCatalog, stamp bool) error {
	if stamp {
		p.UpdatedAt = time.Now()
	}
	return r.writePlan(p, c)
}

func (r *FilesystemRepository) writePlan(p *planning.Plan, projects *planning.ProjectCatalog) error {
	path, err := r.ResolvePath(PlanFile)
	if err != nil {
		return err
	}
	extrasPath, err := r.ResolvePath(TasksFile)
	if err != nil {
		return err
	}
	// Two processes capturing at once each loaded the plan, added their task
	// and wrote the file: the last writer won and the other capture, already
	// reported as a success, was gone (G1). The version check and the write
	// now happen under the lock, as for state.json, and the file is replaced
	// atomically so a reader never sees half of it.
	return withFileLock(path, func() error {
		var before map[string]bool // the tasks of the plan being replaced
		if existing, err := readOwn(path); err == nil {
			before, _ = taskIDs(existing)
			var disk struct {
				Version int `json:"version"`
			}
			if jsonErr := json.Unmarshal(existing, &disk); jsonErr == nil && disk.Version != p.Version {
				return &planning.ConflictError{Expected: p.Version, Actual: disk.Version}
			}
		} else if !os.IsNotExist(err) {
			return fmt.Errorf("failed to read plan file: %w", err)
		}
		stored, err := readTaskExtras(extrasPath)
		if err != nil {
			return err
		}
		if _, err := os.Stat(path); os.IsNotExist(err) && stored != nil {
			// The caller loaded no plan, so it never saw what tasks.json holds
			// and would replace it.
			return fmt.Errorf("%s is there but %s is missing: restore it (git checkout), or remove %s to start over", TasksFile, PlanFile, TasksFile)
		}
		p.Version++
		bare, extras := detachTaskExtras(p, stored)
		data, err := json.MarshalIndent(bare, "", "  ")
		if err != nil {
			p.Version--
			return fmt.Errorf("failed to marshal plan: %w", err)
		}
		undo, err := writeTaskExtras(extrasPath, extras, r.write)
		if err != nil {
			p.Version--
			return err
		}
		var undoProjects func() error
		if projects != nil {
			undoProjects, err = r.writeProjects(projects, false)
			if err != nil {
				p.Version--
				return errors.Join(err, undo())
			}
		}
		if err := r.write(path, data); err != nil {
			p.Version--
			if undoProjects != nil {
				err = errors.Join(err, undoProjects())
			}
			return errors.Join(err, undo())
		}
		r.followPlan(before)
		return nil
	})
}

// WithIntentLock runs fn while no other roady process changes this project's
// intent: spec.yaml, plan.json and spec.lock.json. A use case that reads
// them, decides and writes them back holds it for the whole sequence, so a
// concurrent writer waits instead of being overwritten.
func (r *FilesystemRepository) WithIntentLock(fn func() error) error {
	path, err := r.ResolvePath(IntentLockFile)
	if err != nil {
		return err
	}
	return withFileLock(path, fn)
}

func (r *FilesystemRepository) LoadPlan() (*planning.Plan, error) {
	if _, err := os.Stat(r.root); err != nil {
		return nil, fmt.Errorf("root directory does not exist: %w", err)
	}

	path, err := r.ResolvePath(PlanFile)
	if err != nil {
		return nil, err
	}

	data, err := readOwn(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil // Return nil, nil to indicate no plan exists yet
		}
		return nil, fmt.Errorf("failed to read plan file: %w", err)
	}

	var p planning.Plan
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("failed to unmarshal plan (after a merge that stopped, run `roady git resolve`): %w", err)
	}

	extrasPath, err := r.ResolvePath(TasksFile)
	if err != nil {
		return nil, err
	}
	extras, err := readTaskExtras(extrasPath)
	if err != nil {
		return nil, err
	}
	if err := attachTaskExtras(&p, extras); err != nil {
		return nil, err
	}
	if r.IsPrivate() {
		// The labels are the project's; private tasks define none.
		public, err := r.publicRepo.LoadPlan()
		if err != nil {
			return nil, err
		}
		p.LabelSet = nil
		if public != nil {
			p.LabelSet = public.LabelSet
		}
	}

	return &p, nil
}
