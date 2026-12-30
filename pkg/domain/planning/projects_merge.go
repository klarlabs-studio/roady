package planning

import (
	"maps"
	"slices"
)

// MergeProjects merges catalog entries by id. The two parts of an assignment
// travel together when both branches change it.
func MergeProjects(base, ours, theirs *ProjectCatalog, prefer MergeSide) (*ProjectCatalog, []MergeConflict) {
	m := &merger{prefer: prefer}
	out := &ProjectCatalog{
		Projects:   mergeProjectEntries(m, "project ", base.Projects, ours.Projects, theirs.Projects, mergeProject),
		Milestones: mergeProjectEntries(m, "milestone ", base.Milestones, ours.Milestones, theirs.Milestones, mergeMilestone),
		Tasks:      mergeProjectEntries(m, "task ", base.Tasks, ours.Tasks, theirs.Tasks, mergeAssignment),
	}
	return out, m.conflicts
}

func mergeProjectEntries[T comparable](m *merger, kind string, base, ours, theirs map[string]T, fields func(*merger, string, T, T, T) T) map[string]T {
	ids := maps.Clone(ours)
	if ids == nil {
		ids = map[string]T{}
	}
	maps.Copy(ids, theirs)
	out := make(map[string]T, len(ids))
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		b, inBase := base[id]
		o, inOurs := ours[id]
		t, inTheirs := theirs[id]
		item := kind + id
		switch {
		case inOurs && inTheirs && inBase:
			out[id] = fields(m, item, b, o, t)
		case inOurs && inTheirs:
			out[id] = mergeValue(m, item, "added", b, o, t)
		case inOurs && (!inBase || (o != b && !m.conflict(item, "removed", "changed", "removed"))):
			out[id] = o
		case inTheirs && (!inBase || (t != b && m.conflict(item, "removed", "removed", "changed"))):
			out[id] = t
		}
	}
	return out
}

func mergeProject(m *merger, id string, b, o, t Project) Project {
	return Project{
		Name:        mergeValue(m, id, "name", b.Name, o.Name, t.Name),
		Status:      mergeValue(m, id, "status", b.Status, o.Status, t.Status),
		Description: mergeValue(m, id, "description", b.Description, o.Description, t.Description),
		Lead:        mergeValue(m, id, "lead", b.Lead, o.Lead, t.Lead),
		Start:       mergeValue(m, id, "start", b.Start, o.Start, t.Start),
		Target:      mergeValue(m, id, "target", b.Target, o.Target, t.Target),
		Link:        mergeValue(m, id, "link", b.Link, o.Link, t.Link),
	}
}

func mergeMilestone(m *merger, id string, b, o, t Milestone) Milestone {
	return Milestone{
		Project:     mergeValue(m, id, "project", b.Project, o.Project, t.Project),
		Name:        mergeValue(m, id, "name", b.Name, o.Name, t.Name),
		Description: mergeValue(m, id, "description", b.Description, o.Description, t.Description),
		Target:      mergeValue(m, id, "target", b.Target, o.Target, t.Target),
		Order:       mergeValue(m, id, "order", b.Order, o.Order, t.Order),
	}
}

func mergeAssignment(m *merger, id string, b, o, t Assignment) Assignment {
	return mergeValue(m, id, "assignment", b, o, t)
}
