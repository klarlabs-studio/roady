package planning

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode"
)

// Labels sort tasks by whatever a project cares about. They are defined once
// per project, alone or in a group of which a task has at most one, and are
// no part of what a plan is approved for (docs/adr/0004-tasks-and-labels.md).

// LabelGroup holds labels that exclude each other on a task. A group cannot
// itself be set on a task.
type LabelGroup struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// Label is one label a project defines. Group is empty for one that stands
// alone.
type Label struct {
	Name        string `json:"name"`
	Group       string `json:"group,omitempty"`
	Description string `json:"description,omitempty"`
}

// LabelSet is what a project defines. Names are unique across groups and
// labels, and match in any case.
type LabelSet struct {
	Groups []LabelGroup `json:"groups"`
	Labels []Label      `json:"labels"`
}

// DefaultLabelSet is what a project has until it defines its own.
func DefaultLabelSet() *LabelSet {
	return &LabelSet{
		Groups: []LabelGroup{{Name: "Type", Description: "What kind of work it is"}},
		Labels: []Label{
			{Name: "Bug", Group: "Type", Description: "Something does not work as it should"},
			{Name: "Feature", Group: "Type", Description: "Something new"},
			{Name: "Improvement", Group: "Type", Description: "Something that exists gets better"},
			{Name: "Maintenance", Group: "Type", Description: "Upkeep: dependencies, docs, tooling"},
			{Name: "Security", Group: "Type", Description: "Protects the project or its users"},
		},
	}
}

// Clone copies the set, so a plan derived from another can change its own.
func (s *LabelSet) Clone() *LabelSet {
	if s == nil {
		return nil
	}
	return &LabelSet{Groups: slices.Clone(s.Groups), Labels: slices.Clone(s.Labels)}
}

// Check reports a name or description that cannot be printed safely, as a
// file edited by hand may hold.
func (s *LabelSet) Check() error {
	for _, g := range s.Groups {
		if err := CheckLabelText(g.Name, g.Description); err != nil {
			return err
		}
	}
	for _, l := range s.Labels {
		if err := CheckLabelText(l.Name, l.Group, l.Description); err != nil {
			return err
		}
	}
	return nil
}

// CheckLabelText refuses control characters, line breaks included: labels are
// printed to terminals and into an agent's brief.
func CheckLabelText(texts ...string) error {
	for _, t := range texts {
		if strings.ContainsFunc(t, unicode.IsControl) {
			return fmt.Errorf("label text %q contains a control character", t)
		}
	}
	return nil
}

func (s *LabelSet) group(name string) int {
	return slices.IndexFunc(s.Groups, func(g LabelGroup) bool { return strings.EqualFold(g.Name, name) })
}

func (s *LabelSet) label(name string) int {
	return slices.IndexFunc(s.Labels, func(l Label) bool { return strings.EqualFold(l.Name, name) })
}

// groupOf is the group of a label, "" when it has none or is not defined.
func (s *LabelSet) groupOf(name string) string {
	i := s.label(name)
	if i < 0 {
		return ""
	}
	if g := s.group(s.Labels[i].Group); g >= 0 {
		return s.Groups[g].Name
	}
	return s.Labels[i].Group
}

func (s *LabelSet) labelsIn(group string) []string {
	var out []string
	for _, l := range s.Labels {
		if group != "" && strings.EqualFold(l.Group, group) {
			out = append(out, l.Name)
		}
	}
	return out
}

// free reports an error when a group or label already has the name.
func (s *LabelSet) free(name string) error {
	if i := s.group(name); i >= 0 {
		return fmt.Errorf("a label group %q already exists", s.Groups[i].Name)
	}
	if i := s.label(name); i >= 0 {
		return fmt.Errorf("a label %q already exists", s.Labels[i].Name)
	}
	return nil
}

func (s *LabelSet) resolveGroup(name string) (string, error) {
	name, err := cleanLabelName(name)
	if err != nil || name == "" {
		return "", err
	}
	if i := s.group(name); i >= 0 {
		return s.Groups[i].Name, nil
	}
	var names []string
	for _, g := range s.Groups {
		names = append(names, g.Name)
	}
	return "", fmt.Errorf("no label group %q%s", name, didYouMean(name, names))
}

// cleanLabelName collapses spaces and line breaks, and refuses other control
// characters. Descriptions are cleaned the same way.
func cleanLabelName(raw string) (string, error) {
	name := strings.Join(strings.Fields(raw), " ")
	return name, CheckLabelText(name)
}

// FormatLabels renders labels for a line of text, "" when there are none.
func FormatLabels(labels []string) string {
	if len(labels) == 0 {
		return ""
	}
	return "{" + strings.Join(labels, ", ") + "}"
}

// labelSet is the project's definitions, or the starting ones. The result is
// for reading; editLabelSet is for changing it.
func (p *Plan) labelSet() *LabelSet {
	if p.LabelSet != nil {
		return p.LabelSet
	}
	return DefaultLabelSet()
}

func (p *Plan) editLabelSet() *LabelSet {
	p.LabelSet = p.labelSet()
	return p.LabelSet
}

// findLabel returns the spelling to use for a label: the defined one, or that
// of a label in carried, which tasks can have although nothing defines it (a
// merge can leave that behind).
func (p *Plan) findLabel(name string, carried []string) (string, bool) {
	set := p.labelSet()
	if i := set.label(name); i >= 0 {
		return set.Labels[i].Name, true
	}
	if i := indexFold(carried, name); i >= 0 {
		return carried[i], true
	}
	return "", false
}

// carriedLabels are all labels on the plan's tasks.
func (p *Plan) carriedLabels() []string {
	var out []string
	for _, t := range p.Tasks {
		out = append(out, t.Labels...)
	}
	return out
}

// DefinedLabels keeps the labels the project defines, in their defined
// spelling. New tasks take over these from another task, not leftovers.
func (p *Plan) DefinedLabels(labels []string) []string {
	var out []string
	for _, l := range labels {
		if known, ok := p.findLabel(l, nil); ok {
			out = append(out, known)
		}
	}
	return out
}

// resolveLabels turns names as a caller wrote them into the project's
// labels, each once. One that is neither defined nor carried is an error
// unless create defines it.
func (p *Plan) resolveLabels(names, carried []string, create bool) ([]string, error) {
	var out []string
	for _, raw := range names {
		name, err := cleanLabelName(raw)
		if err != nil {
			return nil, err
		}
		if name == "" {
			continue
		}
		known, ok := p.findLabel(name, carried)
		if ok && create && p.labelSet().label(known) < 0 {
			// Carried but not defined, and the caller asks to define it.
			name, ok = known, false
		}
		if !ok {
			set := p.labelSet()
			if i := set.group(name); i >= 0 {
				g := set.Groups[i].Name
				return nil, fmt.Errorf("%q is a label group, not a label; use one of its labels: %s", g, strings.Join(set.labelsIn(g), ", "))
			}
			if !create {
				var defined []string
				for _, l := range set.Labels {
					defined = append(defined, l.Name)
				}
				return nil, fmt.Errorf("no label %q%s; `roady label list` shows them, `roady label add` defines one (MCP: roady_label)", name, didYouMean(name, defined))
			}
			set = p.editLabelSet()
			set.Labels = append(set.Labels, Label{Name: name})
			known = name
		}
		if !slices.Contains(out, known) {
			out = append(out, known)
		}
	}
	return out, nil
}

// LabelChange says how a task's labels change. Set, when given, replaces the
// current ones before Add and Drop apply. Create defines labels the project
// does not have yet.
type LabelChange struct {
	Set       *[]string
	Add, Drop []string
	Create    bool
}

// ApplyLabels returns a task's labels after a change. A label replaces the
// one the task had of the same group; naming two of one group is an error.
func (p *Plan) ApplyLabels(current []string, c LabelChange) ([]string, error) {
	carried := make([]string, len(current))
	for i, l := range current {
		carried[i] = l
		if known, ok := p.findLabel(l, nil); ok {
			carried[i] = known
		}
	}
	current = carried
	add := c.Add
	if c.Set != nil {
		current = nil
		add = append(append([]string{}, (*c.Set)...), c.Add...)
	}
	given, err := p.resolveLabels(add, carried, c.Create)
	if err != nil {
		return nil, err
	}
	drop, err := p.resolveLabels(c.Drop, carried, false)
	if err != nil {
		return nil, err
	}
	set := p.labelSet()
	taken := map[string]string{} // group -> the label given for it
	for _, l := range given {
		g := set.groupOf(l)
		if g == "" {
			continue
		}
		if other, dup := taken[g]; dup {
			return nil, fmt.Errorf("%q and %q are both in the group %q; a task has one of them", other, l, g)
		}
		taken[g] = l
	}
	var out []string
	for _, l := range current {
		if _, replaced := taken[set.groupOf(l)]; !replaced && !slices.Contains(given, l) {
			out = append(out, l)
		}
	}
	out = slices.DeleteFunc(append(out, given...), func(l string) bool { return slices.Contains(drop, l) })
	if len(out) == 0 {
		return nil, nil
	}
	SortLabels(out)
	return out, nil
}

// SortLabels orders labels by name in any case, so a file or a listing does
// not depend on the order they were set in.
func SortLabels(labels []string) {
	sort.Slice(labels, func(i, j int) bool {
		a, b := strings.ToLower(labels[i]), strings.ToLower(labels[j])
		if a != b {
			return a < b
		}
		return labels[i] < labels[j]
	})
}

// DefineGroup adds a label group.
func (p *Plan) DefineGroup(g LabelGroup) error {
	name, err := cleanLabelName(g.Name)
	if err != nil {
		return err
	}
	if name == "" {
		return fmt.Errorf("a label group needs a name")
	}
	if err := p.labelSet().free(name); err != nil {
		return err
	}
	if g.Description, err = cleanLabelName(g.Description); err != nil {
		return err
	}
	g.Name = name
	set := p.editLabelSet()
	set.Groups = append(set.Groups, g)
	return nil
}

// DefineLabel adds a label, to a group that exists or standing alone.
func (p *Plan) DefineLabel(l Label) error {
	name, err := cleanLabelName(l.Name)
	if err != nil {
		return err
	}
	if name == "" {
		return fmt.Errorf("a label needs a name")
	}
	if err := p.labelSet().free(name); err != nil {
		return err
	}
	if l.Group, err = p.labelSet().resolveGroup(l.Group); err != nil {
		return err
	}
	if l.Description, err = cleanLabelName(l.Description); err != nil {
		return err
	}
	l.Name = name
	set := p.editLabelSet()
	set.Labels = append(set.Labels, l)
	return p.oneOfEachGroup(name)
}

// LabelEdit names what to change about a label or group; nil leaves it.
type LabelEdit struct {
	Name        *string
	Group       *string // labels only; "" makes it stand alone
	Description *string
}

// EditLabel changes a label or a label group. A new name reaches every task
// and label that uses it.
func (p *Plan) EditLabel(name string, e LabelEdit) error {
	name, err := cleanLabelName(name)
	if err != nil {
		return err
	}
	if e.Description != nil {
		desc, err := cleanLabelName(*e.Description)
		if err != nil {
			return err
		}
		e.Description = &desc
	}
	set := p.editLabelSet()
	li, gi := set.label(name), set.group(name)
	if li < 0 && gi < 0 {
		return p.noSuchLabel(name)
	}
	if e.Name != nil {
		next, err := cleanLabelName(*e.Name)
		if err != nil {
			return err
		}
		if next == "" {
			return fmt.Errorf("a label needs a name")
		}
		if !strings.EqualFold(next, name) {
			if err := set.free(next); err != nil {
				return err
			}
			if indexFold(p.carriedLabels(), next) >= 0 {
				return fmt.Errorf("tasks already carry %q, which the project does not define; define it with `roady label add` or take it off them first", next)
			}
		}
		if gi >= 0 && isTypeGroup(set.Groups[gi].Name) && !isTypeGroup(next) {
			return errTypeGroupFixed
		}
		if gi >= 0 {
			p.renameGroup(gi, next)
		} else {
			p.renameLabel(li, next)
		}
	}
	if gi >= 0 {
		if e.Group != nil {
			return fmt.Errorf("%q is a label group; groups have one level", set.Groups[gi].Name)
		}
		setIfGiven(&set.Groups[gi].Description, e.Description)
		return nil
	}
	setIfGiven(&set.Labels[li].Description, e.Description)
	if e.Group == nil {
		return nil
	}
	if set.Labels[li].Group, err = set.resolveGroup(*e.Group); err != nil {
		return err
	}
	return p.oneOfEachGroup(set.Labels[li].Name)
}

func setIfGiven(dst, v *string) {
	if v != nil {
		*dst = *v
	}
}

func (p *Plan) renameGroup(i int, to string) {
	from := p.LabelSet.Groups[i].Name
	p.LabelSet.Groups[i].Name = to
	for j := range p.LabelSet.Labels {
		if strings.EqualFold(p.LabelSet.Labels[j].Group, from) {
			p.LabelSet.Labels[j].Group = to
		}
	}
}

func (p *Plan) renameLabel(i int, to string) {
	from := p.LabelSet.Labels[i].Name
	p.LabelSet.Labels[i].Name = to
	for j := range p.Tasks {
		t := &p.Tasks[j]
		if k := indexFold(t.Labels, from); k >= 0 {
			t.Labels = slices.Clone(t.Labels)
			t.Labels[k] = to
			SortLabels(t.Labels)
		}
	}
}

// UniqueLabels drops labels that repeat an earlier one in any case.
func UniqueLabels(labels []string) []string {
	var out []string
	for _, l := range labels {
		if indexFold(out, l) < 0 {
			out = append(out, l)
		}
	}
	return out
}

func indexFold(labels []string, name string) int {
	return slices.IndexFunc(labels, func(l string) bool { return strings.EqualFold(l, name) })
}

// oneOfEachGroup refuses a definition that leaves a task carrying the label
// beside another one of its group.
func (p *Plan) oneOfEachGroup(label string) error {
	set := p.labelSet()
	group := set.groupOf(label)
	if group == "" {
		return nil
	}
	for _, t := range p.Tasks {
		if indexFold(t.Labels, label) < 0 {
			continue
		}
		for _, l := range t.Labels {
			if !strings.EqualFold(l, label) && set.groupOf(l) == group {
				return fmt.Errorf("task %s has %q and %q, and a task has one label of the group %q; drop one first", t.ID, label, l, group)
			}
		}
	}
	return nil
}

// RemoveLabel removes a label no task carries, or a group without labels.
func (p *Plan) RemoveLabel(name string) error {
	name, err := cleanLabelName(name)
	if err != nil {
		return err
	}
	set := p.editLabelSet()
	if gi := set.group(name); gi >= 0 {
		if isTypeGroup(name) {
			return errTypeGroupFixed
		}
		if in := set.labelsIn(name); len(in) > 0 {
			return fmt.Errorf("the group %q still has labels: %s", set.Groups[gi].Name, strings.Join(in, ", "))
		}
		set.Groups = slices.Delete(set.Groups, gi, gi+1)
		return nil
	}
	li := set.label(name)
	if li < 0 {
		return p.noSuchLabel(name)
	}
	used := 0
	for _, t := range p.Tasks {
		if indexFold(t.Labels, name) >= 0 {
			used++
		}
	}
	if used > 0 {
		return fmt.Errorf("%d task(s) still have the label %q; take it off them first (`roady task list --label %q`)", used, set.Labels[li].Name, set.Labels[li].Name)
	}
	set.Labels = slices.Delete(set.Labels, li, li+1)
	return nil
}

// errTypeGroupFixed: accepting a task asks for a label of this group.
var errTypeGroupFixed = fmt.Errorf("the group %s stays: a task needs one of its labels to be accepted; the labels in it can change", TypeGroup)

func isTypeGroup(name string) bool { return strings.EqualFold(name, TypeGroup) }

func (p *Plan) noSuchLabel(name string) error {
	var names []string
	for _, l := range p.labelSet().Labels {
		names = append(names, l.Name)
	}
	for _, g := range p.labelSet().Groups {
		names = append(names, g.Name)
	}
	return fmt.Errorf("no label or group %q%s", name, didYouMean(name, names))
}

// LabelFilter selects tasks that have all of one set of labels and none of
// another. The zero value matches every task.
type LabelFilter struct {
	all, none []string
}

// LabelFilter builds a filter from labels as a caller wrote them. An unknown
// label is an error: a misspelt one would look like "no such tasks".
func (p *Plan) LabelFilter(all, none []string) (LabelFilter, error) {
	if p == nil {
		p = &Plan{}
	}
	var f LabelFilter
	var err error
	if f.all, err = p.resolveLabels(all, p.carriedLabels(), false); err != nil {
		return LabelFilter{}, err
	}
	if f.none, err = p.resolveLabels(none, p.carriedLabels(), false); err != nil {
		return LabelFilter{}, err
	}
	return f, nil
}

// Active reports whether the filter restricts anything.
func (f LabelFilter) Active() bool { return len(f.all)+len(f.none) > 0 }

// Match reports whether a task with these labels is selected.
func (f LabelFilter) Match(labels []string) bool {
	for _, l := range f.all {
		if indexFold(labels, l) < 0 {
			return false
		}
	}
	for _, l := range f.none {
		if indexFold(labels, l) >= 0 {
			return false
		}
	}
	return true
}

// LabelCount is a label with how many tasks carry it, and how many of them
// are still open (neither done nor canceled).
type LabelCount struct {
	Label       string `json:"label"`
	Group       string `json:"group,omitempty"`
	Description string `json:"description,omitempty"`
	Open        int    `json:"open"`
	Done        int    `json:"done"`
	Total       int    `json:"total"`
	// Undefined marks a label tasks carry that the project does not define,
	// which a merge can leave behind.
	Undefined bool `json:"undefined,omitempty"`
}

// CountLabels counts the plan's tasks per label: the defined ones in their
// order, used or not, then any that are only on tasks.
func CountLabels(plan *Plan, state *ExecutionState) []LabelCount {
	if plan == nil {
		return nil
	}
	var out []LabelCount
	for _, l := range plan.labelSet().Labels {
		out = append(out, LabelCount{Label: l.Name, Group: l.Group, Description: l.Description})
	}
	defined := len(out)
	board := NewBoard(plan, state)
	for _, t := range plan.Tasks {
		status := board.Status(t)
		for _, l := range t.Labels {
			i := slices.IndexFunc(out, func(c LabelCount) bool { return strings.EqualFold(c.Label, l) })
			if i < 0 {
				i = len(out)
				out = append(out, LabelCount{Label: l, Undefined: true})
			}
			out[i].Total++
			switch {
			case status == BoardDone:
				out[i].Done++
			case !status.Closed():
				out[i].Open++
			}
		}
	}
	rest := out[defined:]
	sort.Slice(rest, func(i, j int) bool { return rest[i].Label < rest[j].Label })
	return out
}

// LabelsInUse keeps the counts of labels that tasks carry.
func LabelsInUse(counts []LabelCount) []LabelCount {
	return slices.DeleteFunc(slices.Clone(counts), func(c LabelCount) bool { return c.Total == 0 })
}

// LabelGroups lists the project's label groups.
func LabelGroups(plan *Plan) []LabelGroup {
	if plan == nil {
		plan = &Plan{}
	}
	return slices.Clone(plan.labelSet().Groups)
}
