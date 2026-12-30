package planning

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// Two branches that both change the plan conflict in git, which compares
// lines. Here two versions are merged by what they mean: task by task and
// field by field, against the version both came from.

// MergeSide names one of two versions, in git's words.
type MergeSide string

const (
	MergeOurs   MergeSide = "ours"
	MergeTheirs MergeSide = "theirs"
)

// ParseMergeSide reads a side; empty is none.
func ParseMergeSide(s string) (MergeSide, error) {
	switch side := MergeSide(strings.ToLower(strings.TrimSpace(s))); side {
	case "", MergeOurs, MergeTheirs:
		return side, nil
	}
	return "", fmt.Errorf("prefer %q: use ours or theirs", s)
}

// MergeConflict is something both sides changed, differently.
type MergeConflict struct {
	Item   string `json:"item"`
	Field  string `json:"field"`
	Ours   string `json:"ours"`
	Theirs string `json:"theirs"`
}

// merger collects conflicts; prefer settles them, ours when it is empty.
type merger struct {
	prefer    MergeSide
	conflicts []MergeConflict
}

func (m *merger) conflict(item, field string, ours, theirs any) (takeTheirs bool) {
	m.conflicts = append(m.conflicts, MergeConflict{Item: item, Field: field, Ours: mergeText(ours), Theirs: mergeText(theirs)})
	return m.prefer == MergeTheirs
}

func mergeText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return "(none)"
	}
	return string(b)
}

func sameValue(a, b any) bool {
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(ja, jb)
}

// mergeValue takes the side that changed.
func mergeValue[T any](m *merger, item, field string, base, ours, theirs T) T {
	switch {
	case sameValue(ours, theirs), sameValue(theirs, base):
		return ours
	case sameValue(ours, base):
		return theirs
	case m.conflict(item, field, ours, theirs):
		return theirs
	}
	return ours
}

// mergeSet applies what each side added and removed.
func mergeSet(base, ours, theirs []string) []string {
	out := slices.DeleteFunc(slices.Clone(ours), func(s string) bool {
		return slices.Contains(base, s) && !slices.Contains(theirs, s)
	})
	for _, s := range theirs {
		if !slices.Contains(base, s) && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// mergeList merges items with a name: ours in their order, then what only
// theirs added.
func mergeList[T any](m *merger, kind string, name func(T) string, base, ours, theirs []T, merge func(item string, base, ours, theirs T) T) []T {
	index := func(items []T) map[string]T {
		out := map[string]T{}
		for _, it := range items {
			out[name(it)] = it
		}
		return out
	}
	inBase, inOurs, inTheirs := index(base), index(ours), index(theirs)
	// kept reports whether an item only one side still has stays.
	kept := func(item T, side MergeSide) bool {
		id := name(item)
		was, known := inBase[id]
		if !known {
			return true
		}
		if sameValue(was, item) {
			return false
		}
		if side == MergeOurs {
			return !m.conflict(kind+id, "removed", "changed", "removed")
		}
		return m.conflict(kind+id, "removed", "removed", "changed")
	}
	var out []T
	for _, o := range ours {
		t, both := inTheirs[name(o)]
		if both {
			out = append(out, merge(kind+name(o), inBase[name(o)], o, t))
		} else if kept(o, MergeOurs) {
			out = append(out, o)
		}
	}
	for _, t := range theirs {
		if _, both := inOurs[name(t)]; !both && kept(t, MergeTheirs) {
			out = append(out, t)
		}
	}
	return out
}

// MergePlans merges two versions of a plan, with the labels and decisions on
// its tasks. base is the version both came from, nil when there is none. The
// result settles conflicts for prefer, or for ours; it is only good to keep
// when there are none or a side was preferred.
func MergePlans(base, ours, theirs *Plan, prefer MergeSide) (*Plan, []MergeConflict) {
	m := &merger{prefer: prefer}
	if base == nil {
		base = &Plan{}
	}
	out := *ours
	out.ID = mergeValue(m, "plan", "id", base.ID, ours.ID, theirs.ID)
	out.SpecID = mergeValue(m, "plan", "spec_id", base.SpecID, ours.SpecID, theirs.SpecID)
	out.ApprovalStatus = mergeApproval(base, ours, theirs)
	out.Version = max(ours.Version, theirs.Version) + 1
	out.UpdatedAt = later(ours.UpdatedAt, theirs.UpdatedAt)
	out.LabelSet = m.labelSets(base.LabelSet, ours.LabelSet, theirs.LabelSet)
	groups := (&Plan{LabelSet: out.LabelSet}).labelSet()
	out.Tasks = mergeList(m, "", func(t Task) string { return t.ID }, base.Tasks, ours.Tasks, theirs.Tasks,
		func(item string, b, o, t Task) Task { return m.tasks(item, groups, b, o, t) })
	if out.Tasks == nil {
		out.Tasks = []Task{}
	}
	// One side may have put labels into a group that a new task of the other
	// has both of.
	for i, t := range out.Tasks {
		if labels := m.labels(t.ID, groups, t.Labels, t.Labels, t.Labels); len(labels) != len(t.Labels) {
			out.Tasks[i].Labels = labels
		}
	}
	return &out, m.conflicts
}

// CheckSides refuses what a merge by id cannot tell apart: one id twice in a
// plan, and two issues with one id, as issues of two repositories with the same
// number have. Everything that names the id would mean either of them.
func CheckSides(ours, theirs *Plan) error {
	for _, p := range []*Plan{ours, theirs} {
		seen := map[string]bool{}
		for _, t := range p.Tasks {
			if seen[t.ID] {
				return fmt.Errorf("%s is in the plan of one side twice: give one of the two another id by hand, then `git add` the file", t.ID)
			}
			seen[t.ID] = true
		}
	}
	links := map[string]string{}
	for _, t := range ours.Tasks {
		links[t.ID] = t.ImportedFrom()
	}
	for _, t := range theirs.Tasks {
		if a, b := links[t.ID], t.ImportedFrom(); a != "" && b != "" && a != b {
			return fmt.Errorf("%s is two issues, %s and %s: give one of them another id in roady's files by hand, then `git add` them", t.ID, a, b)
		}
	}
	return nil
}

// CheckMerged reports what two versions that are fine, or a person who settles
// them by hand, can make together: one id twice, a task that waits for one the
// other side removed, tasks that wait for each other, and a label in a group
// the other side removed.
func (p *Plan) CheckMerged() error {
	has := map[string]bool{}
	for _, t := range p.Tasks {
		if has[t.ID] {
			return fmt.Errorf("%s is in the plan twice", t.ID)
		}
		has[t.ID] = true
	}
	for _, t := range p.Tasks {
		for _, raw := range t.DependsOn {
			dep := strings.TrimSpace(raw)
			if !has[dep] {
				return fmt.Errorf("%s depends on %s, which is not in the plan", t.ID, dep)
			}
		}
	}
	set := p.labelSet()
	for _, l := range set.Labels {
		if l.Group != "" && set.group(l.Group) < 0 {
			return fmt.Errorf("the label %q is in the group %q, which is not defined", l.Name, l.Group)
		}
	}
	return p.ValidateDAG()
}

// mergeApproval approves only what a person has seen: both sides are
// approved, or one is and the other brings no change to the work.
func mergeApproval(base, ours, theirs *Plan) ApprovalStatus {
	switch {
	case ours.ApprovalStatus == theirs.ApprovalStatus:
		return ours.ApprovalStatus
	case unchanged(theirs, base):
		return ours.ApprovalStatus
	case unchanged(ours, base):
		return theirs.ApprovalStatus
	}
	return ApprovalPending
}

func unchanged(p, base *Plan) bool {
	return p.ID == base.ID && p.SpecID == base.SpecID && p.ApprovalStatus == base.ApprovalStatus && sameValue(p.Tasks, base.Tasks)
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func (m *merger) labelSets(base, ours, theirs *LabelSet) *LabelSet {
	if ours == nil && theirs == nil {
		return nil
	}
	set := func(s *LabelSet) *LabelSet {
		if s == nil {
			return DefaultLabelSet() // what the side has until it defines its own
		}
		return s
	}
	base, ours, theirs = set(base), set(ours), set(theirs)
	return &LabelSet{
		Groups: mergeList(m, "label group ", func(g LabelGroup) string { return g.Name }, base.Groups, ours.Groups, theirs.Groups,
			func(item string, b, o, t LabelGroup) LabelGroup {
				o.Description = mergeValue(m, item, "description", b.Description, o.Description, t.Description)
				return o
			}),
		Labels: mergeList(m, "label ", func(l Label) string { return l.Name }, base.Labels, ours.Labels, theirs.Labels,
			func(item string, b, o, t Label) Label {
				o.Description = mergeValue(m, item, "description", b.Description, o.Description, t.Description)
				o.Group = mergeValue(m, item, "group", b.Group, o.Group, t.Group)
				return o
			}),
	}
}

func (m *merger) tasks(item string, groups *LabelSet, base, ours, theirs Task) Task {
	out := ours
	out.Title = mergeValue(m, item, "title", base.Title, ours.Title, theirs.Title)
	out.Description = mergeValue(m, item, "description", base.Description, ours.Description, theirs.Description)
	out.Priority = mergeValue(m, item, "priority", base.Priority, ours.Priority, theirs.Priority)
	out.Estimate = mergeValue(m, item, "estimate", base.Estimate, ours.Estimate, theirs.Estimate)
	out.DueDate = mergeValue(m, item, "due_date", base.DueDate, ours.DueDate, theirs.DueDate)
	out.FeatureID = mergeValue(m, item, "feature_id", base.FeatureID, ours.FeatureID, theirs.FeatureID)
	out.Goal = mergeValue(m, item, "goal", base.Goal, ours.Goal, theirs.Goal)
	out.MadeFrom = mergeValue(m, item, "made_from", base.MadeFrom, ours.MadeFrom, theirs.MadeFrom)
	out.Origin = mergeValue(m, item, "origin", base.Origin, ours.Origin, theirs.Origin)
	out.Source = mergeValue(m, item, "source", base.Source, ours.Source, theirs.Source)
	out.Check = mergeValue(m, item, "check", base.Check, ours.Check, theirs.Check)
	out.DependsOn = mergeSet(base.DependsOn, ours.DependsOn, theirs.DependsOn)
	out.Labels = m.labels(item, groups, base.Labels, ours.Labels, theirs.Labels)
	out.Triage = m.decisions(item, base.Triage, ours.Triage, theirs.Triage)
	return out
}

// labels keeps one label of a group, as every other change of labels does.
func (m *merger) labels(item string, groups *LabelSet, base, ours, theirs []string) []string {
	out := mergeSet(base, ours, theirs)
	for i := 0; i < len(out); i++ {
		group := groups.groupOf(out[i])
		j := slices.IndexFunc(out[i+1:], func(l string) bool { return group != "" && groups.groupOf(l) == group })
		if j < 0 {
			continue
		}
		// mergeSet lists ours first.
		drop := i + 1 + j
		if m.conflict(item, "label of "+group, out[i], out[drop]) {
			drop = i
		}
		out = slices.Delete(out, drop, drop+1)
		i--
	}
	if len(out) == 0 {
		return nil
	}
	SortLabels(out)
	return out
}

// decisions takes the earlier of two that say the same: accepted by two people,
// canceled for one reason, or waiting with the same needs.
func (m *merger) decisions(item string, base, ours, theirs *Triage) *Triage {
	if ours != nil && theirs != nil && ours.Status == theirs.Status && ours.Planned == theirs.Planned &&
		!sameValue(ours, base) && !sameValue(theirs, base) && sameDecision(*ours, *theirs) {
		if theirs.Since.Before(ours.Since) {
			return theirs
		}
		return ours
	}
	return mergeValue(m, item, "triage", base, ours, theirs)
}

func sameDecision(a, b Triage) bool {
	switch a.Status {
	case TriageWaiting:
		a.Since = b.Since
		return sameValue(a, b)
	case TriageCanceled:
		return a.Reason == b.Reason
	}
	return true
}

// FinishedWithAnotherCheck lists the tasks that are done in the merged state
// with a check the merged plan no longer has: one side finished the task, the
// other changed what done means. The recorded run of the check says which one
// it passed; without a record it is the one of the side that finished it.
func FinishedWithAnotherCheck(merged *Plan, state *ExecutionState, ours, theirs MergedSide) []MergeConflict {
	var out []MergeConflict
	for _, t := range merged.Tasks {
		if !state.GetTaskStatus(t.ID).IsComplete() {
			continue
		}
		passed, known := state.TaskStates[t.ID].passed(t.Check)
		if !known {
			passed = ours.check(t.ID) == theirs.check(t.ID) || ours.finished(t) || theirs.finished(t)
		}
		if passed {
			continue
		}
		out = append(out, MergeConflict{Item: t.ID, Field: "check of finished work", Ours: ours.check(t.ID), Theirs: theirs.check(t.ID)})
	}
	return out
}

// passed reports whether the check that passed last was this one. known is false
// when the record does not say: a task may be finished without a passed check.
func (r TaskResult) passed(c *Check) (passed, known bool) {
	last, ok := r.LastCheck()
	if !ok || !last.Passed || last.Command == "" || c.IsZero() {
		return false, false
	}
	return last.Kind == c.Kind() && (last.Command == c.Run || last.Command == c.Manual), true
}

// MergedSide is what one side of a merge says about the work. State is nil when
// it is not known what this side finished; then nothing counts for it.
type MergedSide struct {
	Plan  *Plan
	State *ExecutionState
}

func (s MergedSide) task(id string) (Task, bool) {
	i := slices.IndexFunc(s.Plan.Tasks, func(t Task) bool { return t.ID == id })
	if i < 0 {
		return Task{}, false
	}
	return s.Plan.Tasks[i], true
}

// finished reports whether this side finished the task with the check it has.
func (s MergedSide) finished(merged Task) bool {
	if s.State == nil || !s.State.GetTaskStatus(merged.ID).IsComplete() {
		return false
	}
	t, _ := s.task(merged.ID)
	return sameValue(t.Check, merged.Check)
}

func (s MergedSide) check(id string) string {
	t, _ := s.task(id)
	return mergeText(t.Check)
}

// MergeStates merges two versions of the execution state. What happened to
// one task is one story, so a task both sides worked on is a conflict. The
// markers of undecided tasks only repeat the plan, with a time of their own:
// they do not count here, and the caller sets them from the merged plan.
func MergeStates(base, ours, theirs *ExecutionState, prefer MergeSide) (*ExecutionState, []MergeConflict) {
	m := &merger{prefer: prefer}
	if base == nil {
		base = NewExecutionState("")
	}
	type entry struct {
		ID     string
		Result TaskResult
	}
	list := func(s *ExecutionState) []entry {
		var out []entry
		for _, id := range slices.Sorted(maps.Keys(s.TaskStates)) {
			r := s.TaskStates[id]
			if r.marked() {
				r.Status, r.Block = StatusPending, nil
			}
			out = append(out, entry{id, r})
		}
		return out
	}
	out := *ours
	out.ProjectID = mergeValue(m, "state", "project_id", base.ProjectID, ours.ProjectID, theirs.ProjectID)
	out.Version = max(ours.Version, theirs.Version) + 1
	out.UpdatedAt = later(ours.UpdatedAt, theirs.UpdatedAt)
	out.TaskStates = map[string]TaskResult{}
	for _, e := range mergeList(m, "", func(e entry) string { return e.ID }, list(base), list(ours), list(theirs), func(item string, b, o, t entry) entry {
		switch {
		case sameValue(o, t), sameValue(t, b):
			return o
		case sameValue(o, b):
			return t
		}
		ourText, theirText := string(o.Result.Status), string(t.Result.Status)
		if ourText == theirText {
			ourText, theirText = ourText+" by "+cmp.Or(o.Result.Owner, "nobody"), theirText+" by "+cmp.Or(t.Result.Owner, "nobody")
		}
		if ourText == theirText { // then the difference is in the details
			ourText, theirText = mergeText(o.Result), mergeText(t.Result)
		}
		if m.conflict(item, "state", ourText, theirText) {
			return t
		}
		return o
	}) {
		out.TaskStates[e.ID] = e.Result
	}
	return &out, m.conflicts
}
