package application

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
)

// MakeTaskID makes the id of a new task. Tests replace it to get ids they can
// name. roady ignores what it is given: what the task is made for, as
// "name:<name in the capture>", a made_from key, or words such as its title.
var MakeTaskID = func(madeFor string) string { return planning.NewTaskID() }

// idSource gives new tasks ids that no task of the plan has.
type idSource struct {
	taken map[string]bool
	make  func(name string) string
}

// newIDs takes the ids of plan as used. Private tasks have their own ids.
func newIDs(plan *planning.Plan, private bool) *idSource {
	s := &idSource{taken: map[string]bool{}, make: MakeTaskID}
	if private {
		s.make = func(string) string { return planning.NewPrivateID() }
	}
	if plan != nil {
		for _, t := range plan.Tasks {
			s.taken[t.ID] = true
		}
	}
	return s
}

func (s *idSource) next(name string) string {
	id := s.make(name)
	for s.taken[id] {
		id = s.make("")
	}
	s.taken[id] = true
	return id
}

// identifyDerived gives the tasks made from the spec their ids. They arrive
// without one, naming in MadeFrom what each was made from, and in DependsOn the
// requirements it waits for. One that was made before keeps its task.
func identifyDerived(existing *planning.Plan, generated []planning.Task) []planning.Task {
	existing = orEmptyPlan(existing)
	ids := newIDs(existing, false)
	made := map[string]string{} // what it was made from -> task id
	used := map[string]bool{}
	out := append([]planning.Task{}, generated...)
	for i := range out {
		t := &out[i]
		key := t.MadeFrom
		if j := existing.TaskMadeFrom(key); j >= 0 && !used[existing.Tasks[j].ID] {
			t.ID, t.MadeFrom = existing.Tasks[j].ID, existing.Tasks[j].MadeFrom
		} else {
			t.ID = ids.next(key)
		}
		used[t.ID] = true
		made[key] = t.ID
	}
	for i := range out {
		deps := make([]string, len(out[i].DependsOn))
		for j, d := range out[i].DependsOn {
			deps[j] = dependencyTask(existing, made, d)
		}
		out[i].DependsOn = deps
	}
	return out
}

// dependencyTask is the task of the requirement, or feature without any, that
// another waits for. One that has no task stays as task-<id>, which the check
// of the plan reports, and keeps a reference into a separate plan as it was.
func dependencyTask(plan *planning.Plan, made map[string]string, id string) string {
	id = strings.TrimSpace(id)
	// A requirement first, then a feature without any; in what is being made,
	// then in the plan.
	for _, kind := range []string{planning.FromRequirement, planning.FromFeature} {
		if task, ok := made[kind+id]; ok {
			return task
		}
	}
	for _, kind := range []string{planning.FromRequirement, planning.FromFeature} {
		if i := plan.TaskMadeFrom(kind + id); i >= 0 {
			return plan.Tasks[i].ID
		}
	}
	return "task-" + id
}

// requirementTaskID is the id of the requirement's task, "" when it has none.
func requirementTaskID(plan *planning.Plan, requirement string) string {
	if plan == nil {
		return ""
	}
	if i := plan.TaskMadeFrom(planning.FromRequirement + requirement); i >= 0 {
		return plan.Tasks[i].ID
	}
	return ""
}

// identified is a capture's tasks with their real ids.
type identified struct {
	tasks []CaptureTask
	// names maps the names the capture gave tasks to their ids.
	names map[string]string
	// linked are the names the spec gives to tasks that are there.
	linked map[string]string
	// added is the id of the task `roady add` is about; addedAs the name its
	// entry had, when that was not yet the id.
	added, addedAs string
	// sameTitle are the tasks an entry was taken for because of its title.
	sameTitle []string
	// fresh maps each id made here to what the caller calls the task.
	fresh map[string]string
}

// id is the task a name of the capture stands for, or the name itself.
func (n identified) id(name string) string {
	if id, ok := n.names[strings.TrimSpace(name)]; ok {
		return id
	}
	if id, ok := n.linked[strings.TrimSpace(name)]; ok {
		return id
	}
	return name
}

// identify gives every task of a capture its id. An id that is in the plan
// means that task. Any other is a name that holds inside this capture, so that
// depends_on can point at a task made in the same one. Under such a name, a
// title that a task has already means that task, as with `roady add`, so that
// a capture sent again adds nothing. requirements are those
// the capture lists: task-<requirement id> names the task of each. plan has
// their tasks already.
func identify(tasks []CaptureTask, plan *planning.Plan, requirements []string, sp *spec.ProductSpec, private bool, result *CaptureResult) identified {
	ids := newIDs(plan, private)
	exists := make(map[string]bool, len(plan.Tasks))
	for _, t := range plan.Tasks {
		exists[t.ID] = true
	}
	out := identified{names: map[string]string{}, fresh: map[string]string{}}
	// task-<requirement> and task-<feature> mean the task made from it, so that
	// a capture sent again finds what it made. Those of the requirements this
	// call lists are told; any other only when the call uses it.
	linked := map[string]string{}
	out.linked = linked
	for _, f := range sp.Features {
		ids := []string{f.ID}
		for _, r := range f.Requirements {
			ids = append(ids, r.ID)
		}
		for _, id := range ids {
			if task := dependencyTask(plan, nil, id); task != "task-"+id && !exists["task-"+id] {
				linked["task-"+id] = task
			}
		}
	}
	for _, r := range requirements {
		if task := linked["task-"+r]; task != "" {
			out.names["task-"+r] = task
		}
	}

	titles := titleIndex(plan, tasks, exists)

	for _, ct := range tasks {
		name := strings.TrimSpace(ct.ID)
		titled := ct.Title != nil && strings.TrimSpace(*ct.Title) != ""
		switch {
		case ct.madeFrom != "":
			// A step of a plan file is found by the link, not by its name.
			if i := plan.TaskMadeFrom(ct.madeFrom); i >= 0 {
				ct.ID, ct.madeFrom = plan.Tasks[i].ID, ""
			} else {
				ct.ID = ids.next(ct.madeFrom)
				out.fresh[ct.ID] = strconv.Quote(*ct.Title)
			}
			out.names[name] = ct.ID
		case ct.generated:
			// Built from a plan read before the lock: another `roady add` of
			// the title may have been written since.
			if ct.byTitle {
				if id, ok := titles.find(*ct.Title); ok {
					ct.ID, out.names[name] = id, id
					out.sameTitle = append(out.sameTitle, id)
					break
				}
				titles = append(titles, titledTask{*ct.Title, name})
			}
			out.fresh[name] = strconv.Quote(*ct.Title)
			if exists[name] {
				result.Rejected = append(result.Rejected, CaptureRejection{Item: "task:" + name, Reason: "another task has taken this id meanwhile; send it again"})
				continue
			}
		case exists[name]:
			ct.ID = name
		case out.names[name] != "":
			ct.ID = out.names[name]
		case linked[name] != "":
			ct.ID, out.names[name] = linked[name], linked[name]
		case titled && specLink(sp, plan, name) != "":
			// Named after what the spec has and no task is made from yet: it is
			// that one's task, or plan generate would make a second.
			link, feature := specLink(sp, plan, name), ""
			ct.madeFrom, feature = link, linkedFeature(sp, link)
			if ct.FeatureID == nil && ct.Requirement == nil {
				ct.FeatureID = &feature
			}
			ct.ID = ids.next(link)
			out.names[name], out.fresh[ct.ID] = ct.ID, name
			titles = append(titles, titledTask{*ct.Title, ct.ID})
			// A requirement of this call may wait for it already.
			for i := range plan.Tasks {
				for j, dep := range plan.Tasks[i].DependsOn {
					if dep == name {
						plan.Tasks[i].DependsOn[j] = ct.ID
					}
				}
			}
		case titled:
			if id, ok := titles.find(*ct.Title); ok {
				ct.ID = id
				out.sameTitle = append(out.sameTitle, id)
			} else {
				ct.ID = ids.next("name:" + name)
				titles = append(titles, titledTask{*ct.Title, ct.ID})
				out.fresh[ct.ID] = cmp.Or(name, strconv.Quote(*ct.Title))
			}
			if name != "" {
				out.names[name] = ct.ID
			}
		case name == "":
			result.Rejected = append(result.Rejected, CaptureRejection{Item: "task:", Reason: "a new task needs a title"})
			continue
		default:
			result.Rejected = append(result.Rejected, CaptureRejection{Item: "task:" + name, Reason: fmt.Sprintf("%q is not in the plan, and a new task needs a title", name)})
			continue
		}
		if ct.adds {
			out.added = ct.ID
			if name != ct.ID {
				out.addedAs = name
			}
		}
		out.tasks = append(out.tasks, ct)
	}

	for i := range out.tasks {
		if out.tasks[i].DependsOn == nil {
			continue
		}
		deps := append([]string{}, (*out.tasks[i].DependsOn)...)
		for j, d := range deps {
			if !exists[strings.TrimSpace(d)] {
				deps[j] = out.id(d)
			}
		}
		out.tasks[i].DependsOn = &deps
	}
	return out
}

// specLink is the link for a task named task-<requirement>, or task-<feature>
// for a feature without requirements, while no task is made from it; else "".
func specLink(sp *spec.ProductSpec, plan *planning.Plan, name string) string {
	id, ok := strings.CutPrefix(name, "task-")
	if !ok {
		return ""
	}
	link := ""
	for _, f := range sp.Features {
		if requirementIndex(f, id) >= 0 {
			link = planning.FromRequirement + id
			break
		}
		if f.ID == id && len(f.Requirements) == 0 {
			link = planning.FromFeature + id
		}
	}
	if link == "" || plan.TaskMadeFrom(link) >= 0 {
		return ""
	}
	return link
}

// linkedFeature is the feature of what a link from specLink names.
func linkedFeature(sp *spec.ProductSpec, link string) string {
	if id, ok := strings.CutPrefix(link, planning.FromFeature); ok {
		return id
	}
	id := strings.TrimPrefix(link, planning.FromRequirement)
	for _, f := range sp.Features {
		if requirementIndex(f, id) >= 0 {
			return f.ID
		}
	}
	return ""
}

type titledTask struct{ title, id string }

type taskTitleIndex []titledTask

// titleIndex lists the plan's tasks under the titles they have once the capture
// has renamed those it names by id: a title given up in the same call is free.
func titleIndex(plan *planning.Plan, tasks []CaptureTask, exists map[string]bool) taskTitleIndex {
	renamed := map[string]string{}
	for _, ct := range tasks {
		if id := strings.TrimSpace(ct.ID); exists[id] && ct.Title != nil {
			renamed[id] = *ct.Title
		}
	}
	out := make(taskTitleIndex, 0, len(plan.Tasks))
	for _, t := range plan.Tasks {
		if t.ImportedFrom() == "" {
			out = append(out, titledTask{cmp.Or(renamed[t.ID], t.Title), t.ID})
		}
	}
	return out
}

// find is the first task with the title.
func (x taskTitleIndex) find(title string) (string, bool) {
	i := slices.IndexFunc(x, func(t titledTask) bool { return sameTitle(t.title, title) })
	if i < 0 {
		return "", false
	}
	return x[i].id, true
}

// meantBy reports whether adding a task of this title means t. Never one from
// an issue: whoever opens one chooses its title, and would take over what is
// added later.
func meantBy(t planning.Task, title string) bool {
	return t.ImportedFrom() == "" && sameTitle(t.Title, title)
}

// sameTitle is how roady compares the titles of tasks.
func sameTitle(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// thereBefore are the tasks taken by their titles that the plan had before this
// capture, each once.
func (n identified) thereBefore(plan *planning.Plan) []string {
	had := orEmptyPlan(plan).Titles()
	var out []string
	for _, id := range n.sameTitle {
		if _, ok := had[id]; ok && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}
