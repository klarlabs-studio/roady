package application

import (
	"slices"
	"strconv"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
)

// An id that is not written is no id: the same capture, run again, makes
// another. So an answer to a dry run or a refused capture shows none, and says
// what each new task is instead. capture applies this to every answer, so that
// no caller has to.

// idsComeLater is the line such an answer carries.
const idsComeLater = "new tasks get their ids when it is written"

// unwritten maps every id the capture made to what to call the task instead:
// the caller's name, else its title, or the requirement it was made for.
func (n identified) unwritten(before, after *planning.Plan, sp *spec.ProductSpec) map[string]string {
	out := map[string]string{}
	for id, name := range n.fresh {
		out[id] = name
	}
	had := orEmptyPlan(before).Titles()
	has := map[string]bool{}
	for _, t := range after.Tasks {
		has[t.ID] = true
		if _, ok := had[t.ID]; ok {
			continue
		}
		if t.MadeFrom != "" && t.RequirementID() != "" {
			out[t.ID] = "(requirement " + t.RequirementID() + ")"
		} else if out[t.ID] == "" {
			out[t.ID] = strconv.Quote(t.Title)
		}
	}
	// A requirement without a task is written as task-<id> where one waits for
	// it, which no task has either.
	for _, f := range sp.Features {
		for _, r := range f.Requirements {
			for _, d := range r.DependsOn {
				if id := "task-" + d; dependencyTask(after, nil, d) == id && !has[id] {
					out[id] = "(requirement " + d + ")"
				}
			}
		}
	}
	return out
}

// leaveOut takes the made ids out of an answer to what was not written.
func (r *CaptureResult) leaveOut(made map[string]string) {
	r.TaskID, r.IDs = "", nil
	for _, items := range [][]string{r.Created, r.Updated} {
		for i := range items {
			items[i] = planning.Rename(items[i], made)
		}
	}
	for i := range r.Rejected {
		r.Rejected[i].Item = planning.Rename(r.Rejected[i].Item, made)
		r.Rejected[i].Reason = planning.Rename(r.Rejected[i].Reason, made)
	}
	for id := range made {
		delete(r.Titles, id)
		delete(r.TitlesImportedFrom, id)
	}
	r.Existing = slices.DeleteFunc(r.Existing, func(id string) bool { return made[id] != "" })
	if len(made) > 0 {
		r.Note = idsComeLater
	}
}

// answer finishes the answer about the capture: added is the task `roady add`
// is about, "" for any other capture.
func (r *CaptureResult) answer(added string, plan *planning.Plan, made map[string]string) {
	written := !r.DryRun && len(r.Rejected) == 0
	if added != "" && made[added] == "" && len(r.Rejected) == 0 {
		titles := r.Refs()
		titles[added] = plan.Titles()[added]
		r.SetTitles(titles)
		if !written && !r.Changed() && !slices.Contains(r.Existing, added) {
			r.Existing = append(r.Existing, added)
		}
	}
	if written {
		r.TaskID = added
	}
	if !written {
		r.leaveOut(made)
	}
}
