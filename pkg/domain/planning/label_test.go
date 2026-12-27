package planning_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

func labelPlan() *planning.Plan {
	return &planning.Plan{ID: "p", Tasks: []planning.Task{
		{ID: "a", Title: "A", Labels: []string{"Bug", "P1"}},
		{ID: "b", Title: "B", Labels: []string{"Bug"}},
		{ID: "c", Title: "C", Labels: []string{"left over"}},
	}, LabelSet: &planning.LabelSet{
		Groups: []planning.LabelGroup{{Name: "Type"}, {Name: "Theme"}},
		Labels: []planning.Label{{Name: "Bug", Group: "Type"}, {Name: "Feature", Group: "Type"}, {Name: "P1"}, {Name: "Search", Group: "Theme"}},
	}}
}

func TestApplyLabels(t *testing.T) {
	list := func(s ...string) *[]string { return &s }
	tests := []struct {
		name    string
		current []string
		change  planning.LabelChange
		want    []string
		err     string
	}{
		{"add finds the defined spelling", nil, planning.LabelChange{Add: []string{" bUg "}}, []string{"Bug"}, ""},
		{"same group replaces", []string{"Bug", "P1"}, planning.LabelChange{Add: []string{"feature"}}, []string{"Feature", "P1"}, ""},
		{"another group stays", []string{"Bug"}, planning.LabelChange{Add: []string{"search"}}, []string{"Bug", "Search"}, ""},
		{"set replaces all", []string{"Bug", "P1"}, planning.LabelChange{Set: list("search")}, []string{"Search"}, ""},
		{"set to nothing clears", []string{"Bug"}, planning.LabelChange{Set: list()}, nil, ""},
		{"drop", []string{"Bug", "P1"}, planning.LabelChange{Drop: []string{"p1"}}, []string{"Bug"}, ""},
		{"twice is once", nil, planning.LabelChange{Add: []string{"bug", "BUG"}}, []string{"Bug"}, ""},
		{"blank is nothing", nil, planning.LabelChange{Set: list("", " ")}, nil, ""},
		{"two of one group", nil, planning.LabelChange{Add: []string{"bug", "feature"}}, nil, "Type"},
		{"unknown names the nearest", nil, planning.LabelChange{Add: []string{"bgu"}}, nil, `"Bug"`},
		{"unknown to drop", []string{"Bug"}, planning.LabelChange{Drop: []string{"bgu"}}, nil, `"Bug"`},
		{"a group is not a label", nil, planning.LabelChange{Add: []string{"type"}}, nil, "Bug, Feature"},
		{"in use but undefined still works", []string{"left over"}, planning.LabelChange{Add: []string{"p1"}}, []string{"left over", "P1"}, ""},
		{"another task's leftover is not a definition", nil, planning.LabelChange{Add: []string{"left over"}}, nil, "no label"},
		{"drop matches a hand-written spelling", []string{"bug", "p1"}, planning.LabelChange{Drop: []string{"bug"}}, []string{"P1"}, ""},
		{"add matches a hand-written spelling", []string{"p1"}, planning.LabelChange{Add: []string{"P1"}}, []string{"P1"}, ""},
		{"control characters", nil, planning.LabelChange{Add: []string{"a\x1b[31m"}, Create: true}, nil, "control character"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := labelPlan().ApplyLabels(tt.current, tt.change)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("err = %v, want it to mention %s", err, tt.err)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %q (%v), want %q", got, err, tt.want)
			}
		})
	}
}

func TestApplyLabelsCreatesOnlyWhenAsked(t *testing.T) {
	p := &planning.Plan{}
	got, err := p.ApplyLabels(nil, planning.LabelChange{Add: []string{"Needs  info", "bug"}, Create: true})
	if err != nil || !reflect.DeepEqual(got, []string{"Bug", "Needs info"}) {
		t.Fatalf("got %q (%v)", got, err)
	}
	if p.LabelSet == nil || len(p.LabelSet.Labels) != len(planning.DefaultLabelSet().Labels)+1 {
		t.Fatalf("the starting labels were not kept beside the new one: %+v", p.LabelSet)
	}
	if _, err := p.ApplyLabels(nil, planning.LabelChange{Add: []string{"TYPE"}, Create: true}); err == nil {
		t.Fatal("a label with a group's name was created")
	}
}

func TestCreateDefinesALabelTheTaskAlreadyCarries(t *testing.T) {
	p := labelPlan()
	got, err := p.ApplyLabels([]string{"left over"}, planning.LabelChange{Add: []string{"Left Over"}, Create: true})
	if err != nil || !reflect.DeepEqual(got, []string{"left over"}) {
		t.Fatalf("got %q (%v)", got, err)
	}
	if defined := p.DefinedLabels([]string{"left over"}); len(defined) != 1 {
		t.Fatal("the label was not defined")
	}
}

func TestLabelFilter(t *testing.T) {
	tests := []struct {
		name      string
		all, none []string
		want      string
	}{
		{"no filter", nil, nil, "a b c"},
		{"has all", []string{"bug", "p1"}, nil, "a"},
		{"has none of", nil, []string{"P1"}, "b c"},
		{"both", []string{"bug"}, []string{"p1"}, "b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := labelPlan()
			f, err := p.LabelFilter(tt.all, tt.none)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, task := range p.Tasks {
				if f.Match(task.Labels) {
					got = append(got, task.ID)
				}
			}
			if strings.Join(got, " ") != tt.want {
				t.Fatalf("got %v, want %s", got, tt.want)
			}
		})
	}
	if _, err := labelPlan().LabelFilter([]string{"bgu"}, nil); err == nil || !strings.Contains(err.Error(), "Bug") {
		t.Fatalf("a misspelt filter was accepted: %v", err)
	}
}

func TestCountLabels(t *testing.T) {
	state := planning.NewExecutionState("p")
	state.TaskStates["b"] = planning.TaskResult{Status: planning.StatusVerified}
	got := map[string]planning.LabelCount{}
	for _, c := range planning.CountLabels(labelPlan(), state) {
		got[c.Label] = c
	}
	if c := got["Bug"]; c.Open != 1 || c.Done != 1 || c.Total != 2 || c.Group != "Type" {
		t.Errorf("Bug: %+v", c)
	}
	if c, ok := got["Feature"]; !ok || c.Total != 0 {
		t.Errorf("a defined label without tasks: %+v %v", c, ok)
	}
	if c := got["left over"]; !c.Undefined || c.Open != 1 {
		t.Errorf("an undefined label: %+v", c)
	}
	if got := planning.CountLabels(nil, nil); len(got) != 0 {
		t.Errorf("no plan: %+v", got)
	}
}

func TestLabelsMatchTheSameWayEverywhere(t *testing.T) {
	p := &planning.Plan{
		Tasks: []planning.Task{{ID: "a", Labels: []string{"ΛΌΓΟΣ"}}},
		LabelSet: &planning.LabelSet{
			Groups: []planning.LabelGroup{{Name: "Type"}},
			Labels: []planning.Label{{Name: "λόγος"}, {Name: "Bug", Group: "Type"}, {Name: "Feature", Group: "type"}},
		},
	}
	if counts := planning.CountLabels(p, nil); len(counts) != 3 || counts[0].Total != 1 {
		t.Errorf("counts: %+v", counts)
	}
	if got, err := p.ApplyLabels([]string{"Bug"}, planning.LabelChange{Add: []string{"Feature"}}); err != nil || len(got) != 1 {
		t.Errorf("two of one group whose spelling differs: %q (%v)", got, err)
	}
}

func TestDefineEditRemoveLabels(t *testing.T) {
	p := labelPlan()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	refused := func(err error, want string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("err = %v, want %q", err, want)
		}
	}
	str := func(s string) *string { return &s }

	must(p.DefineGroup(planning.LabelGroup{Name: "Milestone"}))
	must(p.DefineLabel(planning.Label{Name: "v1", Group: "milestone", Description: "First release"}))
	refused(p.DefineLabel(planning.Label{Name: "BUG"}), "exists")
	refused(p.DefineLabel(planning.Label{Name: "theme"}), "exists")
	refused(p.DefineGroup(planning.LabelGroup{Name: "p1"}), "exists")
	refused(p.DefineLabel(planning.Label{Name: "x", Group: "Themes"}), "Theme")
	refused(p.DefineLabel(planning.Label{Name: " "}), "name")

	refused(p.EditLabel("bug", planning.LabelEdit{Name: str("Left Over")}), "already carry")
	refused(p.EditLabel("bug", planning.LabelEdit{Description: str("a\x1b[2J")}), "control character")
	must(p.EditLabel("bug", planning.LabelEdit{Name: str("Defect")}))
	if got := p.Tasks[0].Labels; !reflect.DeepEqual(got, []string{"Defect", "P1"}) {
		t.Fatalf("a rename did not reach the tasks: %q", got)
	}
	refused(p.EditLabel("Type", planning.LabelEdit{Name: str("Kind")}), "stays")
	must(p.EditLabel("Milestone", planning.LabelEdit{Name: str("Release")}))
	if got, err := p.ApplyLabels([]string{"Defect"}, planning.LabelChange{Add: []string{"v1"}}); err != nil || !reflect.DeepEqual(got, []string{"Defect", "v1"}) {
		t.Fatalf("a renamed group lost its labels: %q (%v)", got, err)
	}
	refused(p.EditLabel("P1", planning.LabelEdit{Group: str("Type")}), "a")
	refused(p.EditLabel("P1", planning.LabelEdit{Name: str("feature")}), "exists")
	must(p.EditLabel("Search", planning.LabelEdit{Group: str("")}))

	refused(p.RemoveLabel("P1"), "1 task")
	refused(p.RemoveLabel("Type"), "stays")
	refused(p.RemoveLabel("Release"), "v1")
	must(p.RemoveLabel("Theme"))
	must(p.RemoveLabel("search"))
	refused(p.RemoveLabel("search"), "no label")
}

func TestReconcileKeepsLabels(t *testing.T) {
	existing := labelPlan()
	proposed := []planning.Task{
		{ID: "a", Title: "A again", FeatureID: "f"},
		{ID: "b", Title: "B again", FeatureID: "f", Labels: []string{"feature"}},
		{ID: "c", Title: "C again", FeatureID: "f", Labels: []string{"left over"}},
	}
	next, err := planning.NewPlanReconciler().Reconcile(existing, proposed, planning.ReconcileOptions{SpecID: "s"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{"a": {"Bug", "P1"}, "b": {"Feature"}, "c": {"left over"}}
	for _, task := range next.Tasks {
		if !reflect.DeepEqual(task.Labels, want[task.ID]) {
			t.Errorf("%s: labels %q, want %q", task.ID, task.Labels, want[task.ID])
		}
	}
	if !reflect.DeepEqual(next.LabelSet, existing.LabelSet) {
		t.Errorf("definitions: %+v", next.LabelSet)
	}
	if err := next.DefineLabel(planning.Label{Name: "Only in the new plan"}); err != nil {
		t.Fatal(err)
	}
	next.LabelSet.Labels[0].Name = "Changed"
	if existing.LabelSet.Labels[0].Name != "Bug" {
		t.Error("the plans share their definitions")
	}
}

func TestTheGroupTypeIsFixed(t *testing.T) {
	plan := &planning.Plan{}
	name := "Kind"
	if err := plan.EditLabel("type", planning.LabelEdit{Name: &name}); err == nil {
		t.Error("renamed the group accept depends on")
	}
	plan.LabelSet = &planning.LabelSet{Groups: []planning.LabelGroup{{Name: "Type"}}}
	if err := plan.RemoveLabel("Type"); err == nil {
		t.Error("removed it")
	}
	desc := "What it is"
	if err := plan.EditLabel("Type", planning.LabelEdit{Description: &desc}); err != nil {
		t.Errorf("its description can change: %v", err)
	}
}
