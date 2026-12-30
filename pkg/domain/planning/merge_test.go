package planning

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func mergePlan(tasks ...Task) *Plan {
	return &Plan{ID: "p", SpecID: "s", ApprovalStatus: ApprovalApproved, Version: 3, Tasks: tasks}
}

// mergeBoth merges and looks whether the result holds.
func mergeBoth(base, ours, theirs *Plan, prefer MergeSide) (*Plan, []MergeConflict, error) {
	out, conflicts := MergePlans(base, ours, theirs, prefer)
	return out, conflicts, out.CheckMerged()
}

func ids(p *Plan) string {
	var out []string
	for _, t := range p.Tasks {
		out = append(out, t.ID)
	}
	return strings.Join(out, ",")
}

func TestMergePlans(t *testing.T) {
	a := Task{ID: "a", Title: "A", Priority: PriorityLow, DependsOn: []string{}}
	b := Task{ID: "b", Title: "B", Priority: PriorityLow, DependsOn: []string{}}
	with := func(t Task, change func(*Task)) Task { change(&t); return t }

	for name, tc := range map[string]struct {
		base, ours, theirs *Plan
		want               string
		check              func(*Plan) bool
		conflicts          []string
	}{
		"both add":                             {mergePlan(a), mergePlan(a, Task{ID: "x"}), mergePlan(a, Task{ID: "y"}), "a,x,y", nil, nil},
		"both add the same":                    {mergePlan(a), mergePlan(a, b), mergePlan(a, b), "a,b", nil, nil},
		"no common version, as after a squash": {nil, mergePlan(a, b), mergePlan(a), "a,b", nil, nil},
		"different fields of one task": {mergePlan(a),
			mergePlan(with(a, func(t *Task) { t.Title = "A2" })), mergePlan(with(a, func(t *Task) { t.Priority = PriorityHigh })), "a",
			func(p *Plan) bool { return p.Tasks[0].Title == "A2" && p.Tasks[0].Priority == PriorityHigh }, nil},
		"the same field": {mergePlan(a),
			mergePlan(with(a, func(t *Task) { t.Title = "A2" })), mergePlan(with(a, func(t *Task) { t.Title = "A3" })), "a", nil, []string{"a title"}},
		"dependencies from both": {mergePlan(a, b, Task{ID: "c", DependsOn: []string{"a"}}),
			mergePlan(a, b, Task{ID: "c", DependsOn: []string{"a", "b"}}), mergePlan(a, b, Task{ID: "c", DependsOn: []string{}}), "a,b,c",
			func(p *Plan) bool { return slices.Equal(p.Tasks[2].DependsOn, []string{"b"}) }, nil},
		"removed there, untouched here": {mergePlan(a, b), mergePlan(a, b), mergePlan(a), "a", nil, nil},
		"removed there, changed here":   {mergePlan(a, b), mergePlan(a, with(b, func(t *Task) { t.Title = "B2" })), mergePlan(a), "a,b", nil, []string{"b removed"}},
	} {
		got, conflicts, err := mergeBoth(tc.base, tc.ours, tc.theirs, "")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var named []string
		for _, c := range conflicts {
			named = append(named, c.Item+" "+c.Field)
		}
		if ids(got) != tc.want || !slices.Equal(named, tc.conflicts) || (tc.check != nil && !tc.check(got)) {
			t.Errorf("%s: got %s %+v, conflicts %v", name, ids(got), got.Tasks, named)
		}
		if got.Version <= tc.ours.Version {
			t.Errorf("%s: version %d would let a stale writer through", name, got.Version)
		}
	}
}

func TestMergePrefers(t *testing.T) {
	at := func(title string) *Plan { return mergePlan(Task{ID: "a", Title: title}) }
	for side, want := range map[MergeSide]string{MergeOurs: "here", MergeTheirs: "there"} {
		got, conflicts, err := mergeBoth(at("before"), at("here"), at("there"), side)
		if err != nil || len(conflicts) != 1 || got.Tasks[0].Title != want {
			t.Errorf("%s: %+v %v %v", side, got, conflicts, err)
		}
	}
	gone, _, err := mergeBoth(at("before"), at("here"), mergePlan(), MergeTheirs)
	if err != nil || len(gone.Tasks) != 0 {
		t.Errorf("their removal was not taken: %+v %v", gone, err)
	}
}

// Merging never approves what nobody approved.
func TestMergeApproval(t *testing.T) {
	a, b := Task{ID: "a", FeatureID: "f"}, Task{ID: "b", FeatureID: "f"}
	plan := func(s ApprovalStatus, tasks ...Task) *Plan { p := mergePlan(tasks...); p.ApprovalStatus = s; return p }
	for name, tc := range map[string]struct {
		base, ours, theirs *Plan
		want               ApprovalStatus
	}{
		"both approved":                  {plan(ApprovalApproved, a), plan(ApprovalApproved, a, b), plan(ApprovalApproved, a), ApprovalApproved},
		"approved here, unchanged there": {plan(ApprovalPending, a), plan(ApprovalApproved, a), plan(ApprovalPending, a), ApprovalApproved},
		"approved here, more work there": {plan(ApprovalPending, a), plan(ApprovalApproved, a), plan(ApprovalPending, a, b), ApprovalPending},
		"reopened there":                 {plan(ApprovalApproved, a), plan(ApprovalApproved, a), plan(ApprovalPending, a, b), ApprovalPending},
		"rejected there":                 {plan(ApprovalPending, a), plan(ApprovalApproved, a, b), plan(ApprovalRejected, a), ApprovalPending},
	} {
		got, _, err := mergeBoth(tc.base, tc.ours, tc.theirs, "")
		if err != nil || got.ApprovalStatus != tc.want {
			t.Errorf("%s: %s, want %s (%v)", name, got.ApprovalStatus, tc.want, err)
		}
	}
}

func TestMergeRefusesABrokenPlan(t *testing.T) {
	a, b := Task{ID: "a"}, Task{ID: "b"}
	if _, _, err := mergeBoth(mergePlan(a, b), mergePlan(Task{ID: "a", DependsOn: []string{"b"}}, b), mergePlan(a, Task{ID: "b", DependsOn: []string{"a"}}), ""); err == nil {
		t.Error("each waits for the other")
	}
	if _, _, err := mergeBoth(mergePlan(a, b), mergePlan(Task{ID: "a", DependsOn: []string{"b"}}, b), mergePlan(a), ""); err == nil || !strings.Contains(err.Error(), "b") {
		t.Errorf("a waits for a task the other side removed: %v", err)
	}
}

func TestMergeLabelsAndDecisions(t *testing.T) {
	early, late := triageDay, triageDay.Add(time.Hour)
	accepted := func(at time.Time, by string) *Triage {
		return &Triage{Status: TriageAccepted, Since: at, AcceptedBy: by, AcceptedAt: &at}
	}
	canceled := &Triage{Status: TriageCanceled, Since: late, CanceledBy: "ben", Reason: "no"}
	task := func(tr *Triage, labels ...string) *Plan { return mergePlan(Task{ID: "a", Labels: labels, Triage: tr}) }

	got, conflicts, err := mergeBoth(task(nil, "Bug", "old"), task(nil, "Bug", "ui"), task(nil, "Feature", "old", "api"), "")
	if err != nil || len(conflicts) != 0 || !slices.Equal(got.Tasks[0].Labels, []string{"api", "Feature", "ui"}) {
		t.Errorf("labels of both sides: %v %v %v", got.Tasks[0].Labels, conflicts, err)
	}
	got, conflicts, _ = mergeBoth(task(nil, "Bug"), task(nil, "Feature"), task(nil, "Security"), MergeTheirs)
	if len(conflicts) != 1 || !slices.Equal(got.Tasks[0].Labels, []string{"Security"}) {
		t.Errorf("one of a group: %v %v", got.Tasks[0].Labels, conflicts)
	}
	got, conflicts, _ = mergeBoth(task(inTriage()), task(accepted(late, "ana")), task(accepted(early, "ben")), "")
	if len(conflicts) != 0 || got.Tasks[0].Triage.AcceptedBy != "ben" {
		t.Errorf("accepted twice, the first counts: %+v %v", got.Tasks[0].Triage, conflicts)
	}
	_, conflicts, _ = mergeBoth(task(inTriage()), task(accepted(late, "ana")), task(canceled), "")
	if len(conflicts) != 1 || conflicts[0].Field != "triage" {
		t.Errorf("accepted here, declined there: %v", conflicts)
	}

	set := func(labels ...Label) *Plan { return &Plan{LabelSet: &LabelSet{Labels: labels}} }
	got, conflicts, _ = mergeBoth(set(), set(Label{Name: "ui"}), set(Label{Name: "api"}), "")
	if len(conflicts) != 0 || len(got.LabelSet.Labels) != 2 {
		t.Errorf("label definitions: %+v %v", got.LabelSet, conflicts)
	}
}

func TestMergeStates(t *testing.T) {
	state := func(version int, tasks map[string]TaskStatus) *ExecutionState {
		s := NewExecutionState("p")
		s.Version = version
		for id, st := range tasks {
			s.TaskStates[id] = TaskResult{Status: st}
		}
		return s
	}
	base := state(1, map[string]TaskStatus{"a": StatusPending, "b": StatusPending})
	got, conflicts := MergeStates(base, state(4, map[string]TaskStatus{"a": StatusDone, "b": StatusPending}),
		state(7, map[string]TaskStatus{"a": StatusPending, "b": StatusInProgress, "c": StatusDone}), "")
	if len(conflicts) != 0 || got.Version <= 7 || got.TaskStates["a"].Status != StatusDone ||
		got.TaskStates["b"].Status != StatusInProgress || got.TaskStates["c"].Status != StatusDone {
		t.Errorf("%+v %v", got, conflicts)
	}
	_, conflicts = MergeStates(base, state(4, map[string]TaskStatus{"a": StatusDone, "b": StatusPending}), state(4, map[string]TaskStatus{"a": StatusBlocked, "b": StatusPending}), "")
	if len(conflicts) != 1 || conflicts[0].Item != "a" {
		t.Errorf("done here, blocked there: %v", conflicts)
	}
}

// Two branches that add the same task at different moments agree: the day it
// came in is the earlier one. An import of the same issues does that.
func TestMergeTheSameTaskAddedTwice(t *testing.T) {
	early, late := time.Date(2026, 12, 28, 1, 0, 0, 0, time.UTC), time.Date(2026, 12, 28, 2, 0, 0, 0, time.UTC)
	plan := func(at time.Time, snoozed DueDate) *Plan {
		return &Plan{ID: "p", Tasks: []Task{{ID: "task-gh-1", Title: "T", Triage: &Triage{Status: TriageWaiting, Since: at, Needs: []string{NeedsPriority}, SnoozedUntil: snoozed}}}}
	}
	for _, sides := range [][2]*Plan{{plan(early, ""), plan(late, "")}, {plan(late, ""), plan(early, "")}} {
		got, conflicts, err := mergeBoth(&Plan{ID: "p"}, sides[0], sides[1], "")
		if err != nil || len(conflicts) > 0 || !got.Tasks[0].Triage.Since.Equal(early) {
			t.Errorf("%v %v %+v", err, conflicts, got.Tasks[0].Triage)
		}
	}
	if _, conflicts, _ := mergeBoth(&Plan{ID: "p"}, plan(early, "2027-01-01"), plan(late, "2027-02-01"), ""); len(conflicts) != 1 {
		t.Errorf("two days to snooze until: %v", conflicts)
	}
}

// Every field of a task is merged: one added later must not get lost here.
func TestMergeTakesEveryField(t *testing.T) {
	theirs := Task{ID: "a", Title: "T", Description: "D", Priority: PriorityHigh, Estimate: "1d", DueDate: "2027-01-01", DependsOn: []string{"other:x"},
		FeatureID: "f", Goal: "g", MadeFrom: "requirement:r", Origin: OriginIssue, Source: TaskSource{Doc: "https://example.com/1"}, Check: &Check{Run: "true"}, Labels: []string{"Bug"},
		Triage: &Triage{Status: TriageAccepted, AcceptedBy: "ana"}}
	v := reflect.ValueOf(theirs)
	for i := range v.NumField() {
		if v.Field(i).IsZero() {
			t.Fatalf("fill in %s, and merge it in merger.tasks", v.Type().Field(i).Name)
		}
	}
	base := &Plan{ID: "p", Tasks: []Task{{ID: "a"}}}
	got, conflicts := MergePlans(base, base, &Plan{ID: "p", Tasks: []Task{theirs}}, "")
	if len(conflicts) > 0 || !sameValue(got.Tasks[0], theirs) {
		t.Errorf("%v\n%+v", conflicts, got.Tasks[0])
	}
}

func TestMergeApprovalLooksAtTheWholePlan(t *testing.T) {
	base := &Plan{ID: "p", SpecID: "s", ApprovalStatus: ApprovalPending}
	approved, moved := *base, *base
	approved.ApprovalStatus = ApprovalApproved
	moved.SpecID = "another"
	for _, sides := range [][2]*Plan{{&approved, &moved}, {&moved, &approved}} {
		got, _, err := mergeBoth(base, sides[0], sides[1], "")
		if err != nil || got.ApprovalStatus != ApprovalPending {
			t.Errorf("approved for a spec nobody approved it for: %+v %v", got, err)
		}
	}
}

func TestMergeKeepsTwoReasonsApart(t *testing.T) {
	plan := func(reason string, at time.Time) *Plan {
		return mergePlan(Task{ID: "a", Triage: &Triage{Status: TriageCanceled, Since: at, CanceledBy: "ana", Reason: reason}})
	}
	base := mergePlan(Task{ID: "a", Triage: inTriage()})
	if _, conflicts, _ := mergeBoth(base, plan("out of scope", triageDay), plan("done elsewhere", triageDay.Add(time.Hour)), ""); len(conflicts) != 1 {
		t.Errorf("%v", conflicts)
	}
	if got, conflicts, _ := mergeBoth(base, plan("no", triageDay.Add(time.Hour)), plan("no", triageDay), ""); len(conflicts) != 0 || !got.Tasks[0].Triage.Since.Equal(triageDay) {
		t.Errorf("%v %+v", conflicts, got.Tasks[0].Triage)
	}
}

// Each side is fine, and together a label has no group.
func TestMergeRefusesALabelWithoutItsGroup(t *testing.T) {
	theme := LabelGroup{Name: "Theme"}
	plan := func(groups []LabelGroup, labels ...Label) *Plan {
		return &Plan{LabelSet: &LabelSet{Groups: groups, Labels: labels}}
	}
	if _, _, err := mergeBoth(plan([]LabelGroup{theme}), plan(nil), plan([]LabelGroup{theme}, Label{Name: "ui", Group: "Theme"}), ""); err == nil || !strings.Contains(err.Error(), "Theme") {
		t.Error(err)
	}
}

// What proves a task is the check it passed, whoever finished it and wherever.
func TestFinishedWithAnotherCheck(t *testing.T) {
	plan := func(run string) *Plan { return mergePlan(Task{ID: "a", Check: &Check{Run: run}}) }
	state := func(status TaskStatus, checks ...CheckResult) *ExecutionState {
		s := NewExecutionState("p")
		s.TaskStates["a"] = TaskResult{Status: status, Checks: checks}
		return s
	}
	ran := func(command string, passed bool) CheckResult {
		return CheckResult{Kind: CheckKindRun, Command: command, Passed: passed}
	}
	for name, tc := range map[string]struct {
		merged, ours, theirs string
		state                *ExecutionState
		stale                bool
	}{
		"passed the check that counts":       {"new", "new", "old", state(StatusVerified, ran("new", true)), false},
		"passed the old one elsewhere":       {"new", "new", "old", state(StatusVerified, ran("old", true)), true},
		"settled by hand to another check":   {"new", "new", "new", state(StatusVerified, ran("old", true)), true},
		"finished with ours, which failed":   {"new", "new", "old", state(StatusDone, ran("new", false)), false},
		"finished with the other and failed": {"old", "new", "old", state(StatusDone, ran("new", false)), true},
		"nobody changed it, and it failed":   {"new", "new", "new", state(StatusDone, ran("new", false)), false},
		"confirmed by a person, not run":     {"new", "new", "old", state(StatusVerified, CheckResult{Kind: CheckKindManual, Command: "new", Passed: true}), true},
		"a record without a command":         {"old", "new", "old", state(StatusVerified, ran("", true)), true},
		"no record, finished with ours":      {"new", "new", "old", state(StatusDone), false},
		"no record, finished with the other": {"old", "new", "old", state(StatusDone), true},
		"not finished":                       {"new", "new", "old", state(StatusInProgress, ran("old", true)), false},
	} {
		ours, theirs := MergedSide{Plan: plan(tc.ours), State: tc.state}, MergedSide{Plan: plan(tc.theirs)}
		if got := FinishedWithAnotherCheck(plan(tc.merged), tc.state, ours, theirs); (len(got) > 0) != tc.stale {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestMergeTwoIssuesWithOneNumber(t *testing.T) {
	issue := func(repo, title string) Task {
		return Task{ID: "task-gh-12", Title: title, Origin: OriginIssue, Source: TaskSource{Doc: "https://github.com/" + repo + "/issues/12"}}
	}
	ours, theirs := mergePlan(issue("x/one", "One")), mergePlan(issue("x/two", "Two"))
	if err := CheckSides(ours, theirs); err == nil || !strings.Contains(err.Error(), "x/two/issues/12") {
		t.Errorf("%v", err)
	}
	if err := CheckSides(ours, mergePlan(issue("x/one", "Another title"))); err != nil {
		t.Errorf("the same issue: %v", err)
	}
	twice := mergePlan(Task{ID: "a"}, Task{ID: "a"})
	if twice.CheckMerged() == nil {
		t.Error("settled by hand")
	}
	if CheckSides(twice, mergePlan(Task{ID: "a"})) == nil || CheckSides(mergePlan(Task{ID: "a"}), twice) == nil {
		t.Error("one of the two would be gone")
	}
}

// Whoever has to choose needs to see what the difference is.
func TestAStateConflictShowsTheDifference(t *testing.T) {
	state := func(r TaskResult) *ExecutionState {
		s := NewExecutionState("p")
		s.TaskStates["a"] = r
		return s
	}
	for name, tc := range map[string]struct {
		ours, theirs TaskResult
		shows        string
	}{
		"status":  {TaskResult{Status: StatusInProgress, Owner: "ana"}, TaskResult{Status: StatusDone, Owner: "ben"}, "in_progress|done"},
		"owner":   {TaskResult{Status: StatusInProgress, Owner: "ana"}, TaskResult{Status: StatusInProgress}, "in_progress by ana|in_progress by nobody"},
		"details": {TaskResult{Status: StatusDone, Evidence: []string{"x"}}, TaskResult{Status: StatusDone, Evidence: []string{"y"}}, ""},
	} {
		_, conflicts := MergeStates(nil, state(tc.ours), state(tc.theirs), "")
		if len(conflicts) != 1 || conflicts[0].Ours == conflicts[0].Theirs || (tc.shows != "" && conflicts[0].Ours+"|"+conflicts[0].Theirs != tc.shows) {
			t.Errorf("%s: %v", name, conflicts)
		}
	}
}

// Ours has a new task with two labels, theirs puts both into one group.
func TestMergeKeepsOneLabelOfAGroupOnANewTask(t *testing.T) {
	plan := func(group string, tasks ...Task) *Plan {
		p := mergePlan(tasks...)
		p.LabelSet = &LabelSet{Groups: []LabelGroup{{Name: "Area"}}, Labels: []Label{{Name: "api", Group: group}, {Name: "ui", Group: group}}}
		return p
	}
	base, ours, theirs := plan(""), plan("", Task{ID: "a", Labels: []string{"api", "ui"}}), plan("Area")
	if _, conflicts, _ := mergeBoth(base, ours, theirs, ""); len(conflicts) != 1 || conflicts[0].Item != "a" || conflicts[0].Field != "label of Area" {
		t.Errorf("%v", conflicts)
	}
	for side, want := range map[MergeSide]string{MergeOurs: "api", MergeTheirs: "ui"} {
		if got, _, err := mergeBoth(base, ours, theirs, side); err != nil || strings.Join(got.Tasks[0].Labels, ",") != want {
			t.Errorf("%s: %v %v", side, err, got.Tasks)
		}
	}
	if len(ours.Tasks[0].Labels) != 2 {
		t.Error("the side itself was changed")
	}
}
