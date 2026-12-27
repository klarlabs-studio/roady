package application

import (
	"fmt"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
)

// TitleLinkedTasks lists the plan's tasks whose feature_id names a feature by
// its title or a slug rather than its id, mapped to the id it resolves to.
// Plans written before writes repaired these links still hold them.
func TitleLinkedTasks(sp *spec.ProductSpec, plan *planning.Plan) map[string]string {
	if sp == nil || plan == nil {
		return nil
	}
	aliases := spec.NewFeatureAliases(sp.Features)
	out := map[string]string{}
	for _, t := range plan.Tasks {
		if t.FeatureID == "" || aliases.IsID(t.FeatureID) {
			continue
		}
		if id, ok := aliases.Resolve(t.FeatureID); ok {
			out[t.ID] = id
		}
	}
	return out
}

// planRewriter is a store that can save a plan without stamping it as
// updated, for corrections that do not change what the plan describes.
type planRewriter interface {
	RewritePlan(*planning.Plan) error
}

// RepairFeatureLinks points title-linked tasks at their feature ids and
// returns what it changed. The feature each task serves is the same before
// and after, so the plan keeps its approval and its updated_at: a repair is
// not a sign the plan still describes the work, and drift's staleness check
// must not read it as one.
func (s *PlanService) RepairFeatureLinks() (map[string]string, error) {
	sp, err := s.repo.LoadSpec()
	if err != nil {
		return nil, fmt.Errorf("load spec: %w", err)
	}
	plan, err := s.repo.LoadPlan()
	if err != nil {
		return nil, fmt.Errorf("load plan: %w", err)
	}
	fixes := TitleLinkedTasks(sp, plan)
	if len(fixes) == 0 {
		return nil, nil
	}
	for i := range plan.Tasks {
		if id, ok := fixes[plan.Tasks[i].ID]; ok {
			plan.Tasks[i].FeatureID = id
		}
	}
	save := s.repo.SavePlan
	if rw, ok := s.repo.(planRewriter); ok {
		save = rw.RewritePlan
	}
	if err := save(plan); err != nil {
		return nil, fmt.Errorf("save plan: %w", err)
	}
	if err := s.audit.Log("plan.links_repaired", "cli", map[string]any{
		"plan_id": plan.ID,
		"tasks":   fixes,
	}); err != nil {
		return fixes, fmt.Errorf("repaired, but the audit log was not written: %w", err)
	}
	return fixes, nil
}
