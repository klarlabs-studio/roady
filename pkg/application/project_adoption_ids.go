package application

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

type adoptionIDs struct {
	tasks, features, requirements, goals, decisions, constraints map[string]bool
	derivedFeatures, derivedRequirements                         map[string]bool
}

func newAdoptionIDs() adoptionIDs {
	return adoptionIDs{
		tasks: map[string]bool{}, features: map[string]bool{}, requirements: map[string]bool{},
		goals: map[string]bool{}, decisions: map[string]bool{}, constraints: map[string]bool{},
		derivedFeatures: map[string]bool{}, derivedRequirements: map[string]bool{},
	}
}

func collectAdoptionIDs(plan storage.AdoptionPlan, events []domain.Event) (adoptionIDs, error) {
	ids := newAdoptionIDs()
	if plan.Plan != nil {
		for _, task := range plan.Plan.Tasks {
			if task.ID == "" || ids.tasks[task.ID] {
				return ids, fmt.Errorf("plan has an empty or duplicate task id %q", task.ID)
			}
			ids.tasks[task.ID] = true
		}
	}
	for _, s := range []*spec.ProductSpec{plan.Spec, plan.Lock} {
		if err := ids.collectSpec(s); err != nil {
			return ids, err
		}
	}
	for id := range plan.State.TaskStates {
		ids.tasks[id] = true
	}
	for _, event := range events {
		for _, id := range adoptionEventTasks(event) {
			ids.tasks[id] = true
		}
	}
	return ids, nil
}

func (ids adoptionIDs) collectSpec(s *spec.ProductSpec) error {
	if s == nil {
		return nil
	}
	reqs := map[string]bool{}
	for _, f := range s.Features {
		ids.features[f.ID] = true
		if len(f.Requirements) == 0 {
			ids.derivedFeatures[f.ID] = true
		}
		for _, r := range f.Requirements {
			if reqs[r.ID] {
				return fmt.Errorf("spec has duplicate requirement id %q", r.ID)
			}
			reqs[r.ID], ids.requirements[r.ID], ids.derivedRequirements[r.ID] = true, true, true
		}
	}
	for _, g := range s.Goals {
		ids.goals[g.ID] = true
	}
	for _, d := range s.Decisions {
		ids.decisions[d.ID] = true
	}
	for _, c := range s.Constraints {
		ids.constraints[c.ID] = true
	}
	return nil
}

func adoptionEventTasks(event domain.Event) []string {
	var ids []string
	if id := metaString(event.Metadata, "task_id"); id != "" {
		ids = append(ids, id)
	}
	if strings.HasPrefix(event.Type, "task.") && event.AggregateID != "" {
		ids = append(ids, event.AggregateID)
	}
	changes, _ := event.Metadata["changes"].([]any)
	for _, change := range changes {
		fields, _ := change.(map[string]any)
		if id, ok := strings.CutPrefix(metaString(fields, "item"), "task:"); ok && id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func identityMap(set map[string]bool) map[string]string {
	out := make(map[string]string, len(set))
	for id := range set {
		out[id] = id
	}
	return out
}

func (a *projectAdoption) assignIDs(source adoptionIDs, report *AdoptedProject) error {
	report.Tasks = map[string]string{}
	report.Requirements = a.mapSpecIDs(report, source, source.requirements, a.ids.requirements, source.derivedRequirements)
	report.Features = a.mapSpecIDs(report, source, source.features, a.ids.features, source.derivedFeatures)
	for _, id := range slices.Sorted(maps.Keys(source.derivedFeatures)) {
		if source.derivedRequirements[id] && report.Features[id] != report.Requirements[id] {
			return fmt.Errorf("feature and requirement share id %q and would generate different task ids; give them distinct ids before adopting", id)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(source.tasks)) {
		if report.Tasks[id] == "" {
			report.Tasks[id] = adoptionID(id, report.Source, source.tasks, a.ids.tasks, nil)
		}
	}
	report.Goals = assignAdoptionIDs(report.Source, source.goals, a.ids.goals)
	report.Decisions = assignAdoptionIDs(report.Source, source.decisions, a.ids.decisions)
	report.Constraints = assignAdoptionIDs(report.Source, source.constraints, a.ids.constraints)
	return nil
}

func (a *projectAdoption) mapSpecIDs(report *AdoptedProject, source adoptionIDs, ids, used, derived map[string]bool) map[string]string {
	out := map[string]string{}
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		oldTask := "task-" + id
		if !derived[id] {
			out[id] = adoptionID(id, report.Source, ids, used, nil)
			continue
		}
		if report.Tasks[oldTask] != "" {
			// A feature and requirement with the same id share the implicit
			// task id. Keep the existing association when they can share it.
			next := strings.TrimPrefix(report.Tasks[oldTask], "task-")
			if !used[next] && (next == id || !ids[next]) {
				out[id], used[next] = next, true
				continue
			}
		}
		next := adoptionID(id, report.Source, ids, used, func(candidate string) bool {
			task := "task-" + candidate
			return a.ids.tasks[task] || (candidate != id && source.tasks[task])
		})
		out[id] = next
		if source.tasks[oldTask] && report.Tasks[oldTask] == "" {
			report.Tasks[oldTask] = "task-" + next
		}
		a.ids.tasks["task-"+next] = true
	}
	return out
}

func assignAdoptionIDs(name string, ids, used map[string]bool) map[string]string {
	out := map[string]string{}
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		out[id] = adoptionID(id, name, ids, used, nil)
	}
	return out
}

func adoptionID(id, name string, original, used map[string]bool, conflicts func(string) bool) string {
	free := func(candidate string) bool {
		return !used[candidate] && (conflicts == nil || !conflicts(candidate))
	}
	if free(id) {
		used[id] = true
		return id
	}
	base := id + "-" + name
	next := base
	for n := 2; !free(next) || original[next]; n++ {
		next = fmt.Sprintf("%s-%d", base, n)
	}
	used[next] = true
	return next
}

func checkLocalTaskDependencies(plan *planning.Plan) error {
	present := make(map[string]bool, len(plan.Tasks))
	for _, task := range plan.Tasks {
		present[task.ID] = true
	}
	for _, task := range plan.Tasks {
		for _, raw := range task.DependsOn {
			_, id, scoped := separatePlanDependency(raw)
			if !scoped && !present[id] {
				return fmt.Errorf("task %q has an unresolved local dependency %q; fix the reference before adopting", task.ID, id)
			}
		}
	}
	return nil
}

func separatePlanDependency(raw string) (target, id string, scoped bool) {
	raw = strings.TrimSpace(raw)
	// Plan generation prefixed requirement dependencies with "task-".
	body := strings.TrimPrefix(raw, "task-@")
	target, id, scoped = strings.Cut(strings.TrimPrefix(body, "@"), ":")
	if !scoped || target == "" || id == "" {
		return "", raw, false
	}
	return target, id, true
}

func scopedRequirementID(ids map[string]string, id string) string {
	if next := ids[id]; next != "" {
		return next
	}
	return ids[strings.TrimPrefix(id, "task-")]
}

func (a *projectAdoption) dependencies(source string, deps []string, localRequirements map[string]string, baseline bool) ([]string, error) {
	out := slices.Clone(deps)
	for i, raw := range out {
		out[i] = strings.TrimSpace(raw)
		target, id, scoped := separatePlanDependency(raw)
		if !scoped {
			target = source
		}
		if localRequirements != nil && !scoped {
			if next, ok := localRequirements[id]; ok {
				out[i] = next
			} else if !baseline || a.requirementTargets[id] {
				return nil, fmt.Errorf("unresolved local dependency %q; fix the reference before adopting", id)
			}
			continue
		}
		mapping := a.mappings[target]
		next := mapping.Tasks[id]
		if localRequirements != nil {
			next = scopedRequirementID(mapping.Requirements, id)
			if next == "" {
				next = scopedRequirementID(a.featureTargets[target], id)
			}
		} else if scoped && next == "" && a.featureTargets[target][id] != "" {
			next = mapping.Tasks["task-"+id]
		}
		if next != "" {
			out[i] = next
		} else if scoped && !baseline {
			return nil, fmt.Errorf("cannot convert dependency %q; adopt the referenced plan in the same run or fix the reference", raw)
		}
	}
	return out, nil
}
