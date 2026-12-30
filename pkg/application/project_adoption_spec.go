package application

import (
	"fmt"
	"slices"
	"strings"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

func appendSpec(dst, src *spec.ProductSpec) {
	dst.Features = append(dst.Features, src.Features...)
	dst.Goals = append(dst.Goals, src.Goals...)
	dst.Decisions = append(dst.Decisions, src.Decisions...)
	dst.Constraints = append(dst.Constraints, src.Constraints...)
}

func localRequirementIDs(input *spec.ProductSpec, plan *planning.Plan, ids AdoptedProject) map[string]string {
	local := map[string]string{}
	for _, task := range plan.Tasks {
		if id, ok := strings.CutPrefix(task.ID, "task-"); ok {
			local[id] = strings.TrimPrefix(translatedID(ids.Tasks, task.ID), "task-")
		}
	}
	for _, feature := range input.Features {
		if len(feature.Requirements) == 0 {
			local[feature.ID] = translatedID(ids.Features, feature.ID)
		}
		for _, requirement := range feature.Requirements {
			local[requirement.ID] = translatedID(ids.Requirements, requirement.ID)
		}
	}
	return local
}

func (a *projectAdoption) addRequirementTargets(plan storage.AdoptionPlan, ids AdoptedProject) {
	for _, id := range localRequirementIDs(plan.Spec, plan.Plan, ids) {
		a.requirementTargets[id] = true
	}
}

func (a *projectAdoption) translateSpec(input *spec.ProductSpec, plan *planning.Plan, ids AdoptedProject, baseline bool) (*spec.ProductSpec, error) {
	out := *input
	local := localRequirementIDs(input, plan, ids)
	out.Features = slices.Clone(input.Features)
	for i := range out.Features {
		f := &out.Features[i]
		f.ID, f.Goal = translatedID(ids.Features, f.ID), translatedID(ids.Goals, f.Goal)
		f.Requirements = slices.Clone(f.Requirements)
		for j := range f.Requirements {
			r := &f.Requirements[j]
			deps, err := a.dependencies(ids.Source, r.DependsOn, local, baseline)
			if err != nil {
				return nil, fmt.Errorf("requirement %q: %w", r.ID, err)
			}
			r.ID, r.Goal = translatedID(ids.Requirements, r.ID), translatedID(ids.Goals, r.Goal)
			r.DependsOn = deps
		}
	}
	out.Goals = slices.Clone(input.Goals)
	for i := range out.Goals {
		out.Goals[i].ID = translatedID(ids.Goals, out.Goals[i].ID)
	}
	out.Decisions = slices.Clone(input.Decisions)
	for i := range out.Decisions {
		d := &out.Decisions[i]
		d.ID, d.SupersededBy = translatedID(ids.Decisions, d.ID), translatedID(ids.Decisions, d.SupersededBy)
		d.Goals = translateIDs(ids.Goals, d.Goals)
		d.Features = translateIDs(ids.Features, d.Features)
		d.Requirements = translateIDs(ids.Requirements, d.Requirements)
		if ids.Source != "" && len(d.Goals)+len(d.Features)+len(d.Requirements) == 0 {
			for _, goal := range out.Goals {
				d.Goals = append(d.Goals, goal.ID)
			}
			for _, feature := range out.Features {
				d.Features = append(d.Features, feature.ID)
			}
			if !baseline && len(d.Goals)+len(d.Features) == 0 {
				a.warnRepositoryScope("Decision", d.ID, ids.Source)
			}
		}
	}
	out.Constraints = slices.Clone(input.Constraints)
	for i := range out.Constraints {
		out.Constraints[i].ID = translatedID(ids.Constraints, out.Constraints[i].ID)
		if !baseline {
			a.warnRepositoryScope("Constraint", out.Constraints[i].ID, ids.Source)
		}
	}
	return &out, nil
}

func (a *projectAdoption) warnRepositoryScope(kind, id, source string) {
	if source == "" {
		source = "the root plan"
	}
	a.report.Warnings = append(a.report.Warnings, fmt.Sprintf("%s %q from %s now applies to the whole repository.", kind, id, source))
}

func translatedID(ids map[string]string, id string) string {
	if moved := ids[id]; moved != "" {
		return moved
	}
	return id
}

func translateIDs(ids map[string]string, list []string) []string {
	out := slices.Clone(list)
	for i := range out {
		out[i] = translatedID(ids, out[i])
	}
	return out
}

func (a *projectAdoption) rewriteRootDependencies() error {
	if err := checkLocalTaskDependencies(a.root.Plan); err != nil {
		return fmt.Errorf("root plan: %w", err)
	}
	current, err := a.translateSpec(a.root.Spec, a.root.Plan, AdoptedProject{}, false)
	if err != nil {
		return err
	}
	lock, err := a.translateSpec(a.root.Lock, a.root.Plan, AdoptedProject{}, true)
	if err != nil {
		return err
	}
	intent := requirementIntents(a.root.Spec, current, nil)
	for i := range a.root.Plan.Tasks {
		t := &a.root.Plan.Tasks[i]
		deps, err := a.dependencies("", t.DependsOn, nil, false)
		if err != nil {
			return fmt.Errorf("root task %q: %w", t.ID, err)
		}
		t.DependsOn = deps
	}
	for id, result := range a.root.State.TaskStates {
		if next := intent[result.VerifiedIntent]; next != "" {
			result.VerifiedIntent = next
			a.root.State.TaskStates[id] = result
		}
	}
	a.root.Spec, a.root.Lock = current, lock
	return nil
}

func requirementIntents(before, after *spec.ProductSpec, ids map[string]string) map[string]string {
	out := map[string]string{}
	for _, f := range before.Features {
		for _, r := range f.Requirements {
			if next, _, ok := after.FindRequirement(translatedID(ids, r.ID)); ok {
				out[r.IntentHash()] = next.IntentHash()
			}
		}
	}
	return out
}

func (a *projectAdoption) mergeTasks(project AdoptedProject, source storage.AdoptionPlan, current *spec.ProductSpec) error {
	if err := checkLocalTaskDependencies(source.Plan); err != nil {
		return err
	}
	a.mergeLabels(project.Source, source.Plan.LabelSet)
	aliases := TitleLinkedTasks(source.Spec, source.Plan)
	for _, task := range source.Plan.Tasks {
		deps, err := a.dependencies(project.Source, task.DependsOn, nil, false)
		if err != nil {
			return fmt.Errorf("task %q: %w", task.ID, err)
		}
		if fixed := aliases[task.ID]; fixed != "" {
			task.FeatureID = fixed
		}
		task.ID, task.DependsOn = project.Tasks[task.ID], deps
		task.FeatureID = translatedID(project.Features, task.FeatureID)
		task.Goal = translatedID(project.Goals, task.Goal)
		task.MadeFrom = translateMadeFrom(project, task.MadeFrom)
		a.root.Plan.Tasks = append(a.root.Plan.Tasks, task)
		a.root.Catalog.Tasks[task.ID] = planning.Assignment{Project: project.ID}
	}
	intent := requirementIntents(source.Spec, current, project.Requirements)
	for id, result := range source.State.TaskStates {
		if next := intent[result.VerifiedIntent]; next != "" {
			result.VerifiedIntent = next
		}
		a.root.State.TaskStates[project.Tasks[id]] = result
	}
	return nil
}

func (a *projectAdoption) mergeLabels(source string, labels *planning.LabelSet) {
	if a.root.Plan.LabelSet == nil {
		a.root.Plan.LabelSet = planning.DefaultLabelSet()
	}
	if labels == nil {
		labels = planning.DefaultLabelSet()
	}
	root := a.root.Plan.LabelSet
	for _, group := range labels.Groups {
		i := slices.IndexFunc(root.Groups, func(g planning.LabelGroup) bool { return strings.EqualFold(g.Name, group.Name) })
		if i < 0 {
			root.Groups = append(root.Groups, group)
		} else if root.Groups[i] != group {
			a.warnLabel(source, group.Name)
		}
	}
	for _, label := range labels.Labels {
		i := slices.IndexFunc(root.Labels, func(l planning.Label) bool { return strings.EqualFold(l.Name, label.Name) })
		if i < 0 {
			root.Labels = append(root.Labels, label)
		} else if root.Labels[i] != label {
			a.warnLabel(source, label.Name)
		}
	}
}

func (a *projectAdoption) warnLabel(source, name string) {
	a.report.Warnings = append(a.report.Warnings, fmt.Sprintf("Label definition %q differs in %s. The earlier definition applies.", name, source))
}

// translateMadeFrom follows the requirement or feature a task was made from to
// its id in the repository plan.
func translateMadeFrom(ids AdoptedProject, made string) string {
	for kind, renamed := range map[string]map[string]string{planning.FromRequirement: ids.Requirements, planning.FromFeature: ids.Features} {
		if id, ok := strings.CutPrefix(made, kind); ok {
			return kind + translatedID(renamed, id)
		}
	}
	return made
}
