package planning

import "strings"

// Kinds of things a task can be made from. Task.MadeFrom is one of them with
// the id behind it, and is how the same thing finds its task again: the id of
// a task is random and its title can change.
const (
	FromRequirement = "requirement:"
	FromFeature     = "feature:"
	FromStep        = "step:" // a step of an imported plan file: plan/step
)

// NewTaskID returns the id for a new task. It is random, as that of a project
// or milestone, so it says nothing about the title and needs no counter.
func NewTaskID() string { return randomID("task-") }

// TaskMadeFrom is the index of the task made from key, -1 when there is none.
// Tasks from before the link was recorded have none, and are known by the id
// that was built from the same thing. A canceled task still matches, so that
// it is not made a second time.
func (p *Plan) TaskMadeFrom(key string) int {
	_, name, _ := strings.Cut(key, ":")
	old := "task-" + strings.ReplaceAll(name, "/", "-")
	linked, unlinked := -1, -1
	for i, t := range p.Tasks {
		switch {
		case t.MadeFrom == key:
			if t.Triage == nil || t.Triage.Status != TriageCanceled {
				return i
			}
			linked = i
		case t.MadeFrom == "" && t.ID == old:
			unlinked = i
		}
	}
	if linked >= 0 {
		return linked
	}
	return unlinked
}

// RequirementID is the requirement the task may have been made from, "" when
// it was made from something else. For a task from before the link was
// recorded it is read from the id: check that the requirement exists.
func (t Task) RequirementID() string {
	if t.MadeFrom != "" {
		id, ok := strings.CutPrefix(t.MadeFrom, FromRequirement)
		if !ok {
			return ""
		}
		return id
	}
	id, ok := strings.CutPrefix(t.ID, "task-")
	if !ok {
		return ""
	}
	return id
}
