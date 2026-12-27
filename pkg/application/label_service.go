package application

import (
	"fmt"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// LabelService defines the labels a project's tasks can carry. Which task
// carries which is a capture, like any other edit of a task.
type LabelService struct {
	repo  domain.WorkspaceRepository
	audit domain.AuditLogger
}

func NewLabelService(repo domain.WorkspaceRepository, audit domain.AuditLogger) *LabelService {
	return &LabelService{repo: repo, audit: audit}
}

// LabelList is what a project defines, with how many tasks carry each label.
type LabelList struct {
	Groups []planning.LabelGroup `json:"groups"`
	Labels []planning.LabelCount `json:"labels"`
}

// List returns the project's groups and labels.
func (s *LabelService) List() (*LabelList, error) {
	plan, err := s.repo.LoadPlan()
	if err != nil {
		return nil, fmt.Errorf("load plan: %w", err)
	}
	if plan == nil {
		plan = &planning.Plan{}
	}
	state, err := s.repo.LoadState()
	if err != nil {
		return nil, fmt.Errorf("load state: %w", err)
	}
	return &LabelList{
		Groups: append([]planning.LabelGroup{}, planning.LabelGroups(plan)...),
		Labels: append([]planning.LabelCount{}, planning.CountLabels(plan, state)...),
	}, nil
}

// Add defines a label.
func (s *LabelService) Add(actor string, l planning.Label) (bool, error) {
	return s.change("label.add", actor, map[string]any{"label": l.Name, "group": l.Group, "description": l.Description},
		func(p *planning.Plan) error { return p.DefineLabel(l) })
}

// AddGroup defines a label group.
func (s *LabelService) AddGroup(actor string, g planning.LabelGroup) (bool, error) {
	return s.change("label.add_group", actor, map[string]any{"group": g.Name, "description": g.Description},
		func(p *planning.Plan) error { return p.DefineGroup(g) })
}

// Edit changes a label or group; a new name reaches the tasks that carry it.
func (s *LabelService) Edit(actor, name string, e planning.LabelEdit) (bool, error) {
	if e == (planning.LabelEdit{}) {
		return false, fmt.Errorf("nothing to change: give a name, a group or a description")
	}
	meta := map[string]any{"label": name}
	for key, v := range map[string]*string{"name": e.Name, "group": e.Group, "description": e.Description} {
		if v != nil {
			meta[key] = *v
		}
	}
	return s.change("label.edit", actor, meta, func(p *planning.Plan) error { return p.EditLabel(name, e) })
}

// Remove removes a label no task carries, or a group without labels.
func (s *LabelService) Remove(actor, name string) (bool, error) {
	return s.change("label.remove", actor, map[string]any{"label": name},
		func(p *planning.Plan) error { return p.RemoveLabel(name) })
}

// change applies fn to the plan and records it, and reports whether anything
// changed. The plan's approval stays as it is: labels are no part of it.
func (s *LabelService) change(action, actor string, meta map[string]any, fn func(*planning.Plan) error) (bool, error) {
	changed := false
	err := retryOnConflict(s.repo, func() error {
		current, err := s.repo.LoadSpec()
		if err != nil {
			return fmt.Errorf("load spec: %w", err)
		}
		if current == nil {
			return fmt.Errorf("no spec found; run `roady init` first")
		}
		prev, err := s.repo.LoadPlan()
		if err != nil {
			return fmt.Errorf("load plan: %w", err)
		}
		next := clonePlan(prev, current.ID)
		if err := fn(next); err != nil {
			return err
		}
		if changed = prev == nil || !sameJSON(clonePlan(prev, current.ID), next); !changed {
			return nil
		}
		// The plan's work did not change, so its time stamp, which drift reads
		// as "still describes the work", must not either.
		if rw, ok := s.repo.(planRewriter); ok {
			return rw.RewritePlan(next)
		}
		return s.repo.SavePlan(next)
	})
	if err != nil || !changed || s.audit == nil {
		return changed && err == nil, err
	}
	if err := s.audit.Log(action, actor, meta); err != nil {
		return true, fmt.Errorf("write audit log: %w", err)
	}
	return true, nil
}
