package planning

import (
	"strings"
	"testing"
	"time"
)

var triageDay = time.Date(2026, 12, 27, 18, 0, 0, 0, time.UTC)

func triageTask(id string, tr *Triage, labels ...string) Task {
	return Task{ID: id, Title: id, Priority: PriorityHigh, Triage: tr, Labels: labels}
}

func inTriage(needs ...string) *Triage {
	return &Triage{Status: TriageWaiting, Since: triageDay, Needs: needs}
}

// Where a task is shown follows from the decision about it and the work on it
// (docs/adr/0004-tasks-and-labels.md).
func TestBoardStatus(t *testing.T) {
	marker := TaskResult{Status: StatusBlocked, Block: &Block{Detail: markInTriage, By: markedBy}}
	byPerson := TaskResult{Status: StatusBlocked, Block: &Block{Detail: "needs access", By: "ana"}}
	for name, tc := range map[string]struct {
		triage  *Triage
		work    TaskResult
		want    BoardStatus
		blocked bool
		ready   bool
	}{
		"old task":                       {nil, TaskResult{}, BoardTodo, false, true},
		"old task, pending":              {nil, TaskResult{Status: StatusPending}, BoardTodo, false, true},
		"old task, blocked":              {nil, byPerson, BoardTodo, true, false},
		"in triage":                      {inTriage(), marker, BoardTriage, false, false},
		"in triage, blocked by a person": {inTriage(), byPerson, BoardTriage, false, false},
		"backlog":                        {&Triage{Status: TriageBacklog}, TaskResult{}, BoardBacklog, false, false},
		"accepted":                       {&Triage{Status: TriageAccepted}, TaskResult{}, BoardTodo, false, true},
		"accepted here, marked by another branch": {&Triage{Status: TriageAccepted}, marker, BoardTodo, false, true},
		"canceled":                        {&Triage{Status: TriageCanceled}, marker, BoardCanceled, false, false},
		"in progress, whatever the entry": {inTriage(), TaskResult{Status: StatusInProgress}, BoardInProgress, false, false},
		"done":                            {&Triage{Status: TriageAccepted}, TaskResult{Status: StatusDone}, BoardDone, false, false},
		"verified":                        {nil, TaskResult{Status: StatusVerified}, BoardDone, false, false},
	} {
		plan := &Plan{Tasks: []Task{triageTask("t", tc.triage)}}
		state := NewExecutionState("p")
		if tc.work.Status != "" {
			state.TaskStates["t"] = tc.work
		}
		got := NewBoard(plan, state).View(plan.Tasks[0])
		if got.Status != tc.want || got.Blocked != tc.blocked || got.Ready != tc.ready {
			t.Errorf("%s: got %+v, want %s blocked=%v ready=%v", name, got, tc.want, tc.blocked, tc.ready)
		}
	}
}

func TestBoardDependencies(t *testing.T) {
	waiting := triageTask("waits", nil)
	waiting.DependsOn = []string{"dep"}
	for name, tc := range map[string]struct {
		dep     Task
		work    TaskStatus
		blocked bool
	}{
		"open":     {triageTask("dep", nil), StatusPending, true},
		"triage":   {triageTask("dep", inTriage()), StatusPending, true},
		"done":     {triageTask("dep", nil), StatusDone, false},
		"canceled": {triageTask("dep", &Triage{Status: TriageCanceled}), StatusPending, false},
	} {
		plan := &Plan{Tasks: []Task{waiting, tc.dep}}
		state := NewExecutionState("p")
		state.SetTaskStatus("dep", tc.work)
		got := NewBoard(plan, state).View(plan.Tasks[0])
		if got.Blocked != tc.blocked || got.Ready == tc.blocked || (len(got.BlockedBy) > 0) != tc.blocked {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestAccept(t *testing.T) {
	for name, tc := range map[string]struct {
		task    Task
		backlog bool
		want    BoardStatus
		err     string
	}{
		"complete":           {triageTask("t", inTriage(), "Bug"), false, BoardTodo, ""},
		"into the backlog":   {triageTask("t", inTriage(), "bug"), true, BoardBacklog, ""},
		"no type":            {triageTask("t", inTriage()), false, "", "Type"},
		"no priority":        {triageTask("t", inTriage(NeedsPriority), "Bug"), false, "", "priority"},
		"neither":            {triageTask("t", inTriage(NeedsPriority)), false, "", "priority and a label of the group Type"},
		"canceled":           {triageTask("t", &Triage{Status: TriageCanceled}, "Bug"), false, "", "reopen"},
		"already accepted":   {triageTask("t", &Triage{Status: TriageAccepted}), false, BoardTodo, ""},
		"already in backlog": {triageTask("t", &Triage{Status: TriageBacklog}), false, BoardBacklog, ""},
		"never went through": {triageTask("t", nil), false, BoardTodo, ""},
	} {
		plan := &Plan{Tasks: []Task{tc.task}}
		err := plan.Accept(&plan.Tasks[0], "ana", triageDay, tc.backlog)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%s: want an error with %q, got %v", name, tc.err, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := NewBoard(plan, nil).View(plan.Tasks[0]).Status; got != tc.want {
			t.Errorf("%s: got %s, want %s", name, got, tc.want)
		}
	}
	plan := &Plan{Tasks: []Task{triageTask("t", inTriage(), "Bug")}}
	if err := plan.Accept(&plan.Tasks[0], "ana", triageDay, false); err != nil {
		t.Fatal(err)
	}
	if tr := plan.Tasks[0].Triage; tr.AcceptedBy != "ana" || tr.AcceptedAt == nil || !tr.AcceptedAt.Equal(triageDay) {
		t.Errorf("who accepted and when is not recorded: %+v", tr)
	}
}

func TestCancelAndReopen(t *testing.T) {
	task := triageTask("t", inTriage(NeedsPriority))
	if err := task.Cancel("ana", triageDay, " ", StatusPending); err == nil {
		t.Error("declined without a reason")
	}
	for _, work := range []TaskStatus{StatusInProgress, StatusDone, StatusVerified} {
		if err := task.Cancel("ana", triageDay, "no", work); err == nil {
			t.Errorf("canceled a task that is %s", work)
		}
	}
	if err := task.Cancel("ana", triageDay, "not ours", StatusPending); err != nil {
		t.Fatal(err)
	}
	if task.Triage.Status != TriageCanceled || task.Triage.Reason != "not ours" || task.Triage.CanceledBy != "ana" {
		t.Errorf("%+v", task.Triage)
	}
	if err := task.Cancel("ana", triageDay, "again", StatusPending); err == nil {
		t.Error("canceled twice")
	}
	if err := task.ReopenCanceled(triageDay); err != nil {
		t.Fatal(err)
	}
	if tr := task.Triage; tr.Status != TriageWaiting || tr.Reason != "" || len(tr.Needs) != 1 {
		t.Errorf("reopened: %+v", tr)
	}
	if err := task.ReopenCanceled(triageDay); err == nil {
		t.Error("reopened a task that is not canceled")
	}
}

func TestSnooze(t *testing.T) {
	task := triageTask("t", inTriage())
	if err := task.Snooze("2026-12-27", triageDay); err == nil {
		t.Error("snoozed until today")
	}
	if err := task.Snooze("soon", triageDay); err == nil {
		t.Error("snoozed until no date")
	}
	if err := task.Snooze("2027-01-15", triageDay); err != nil {
		t.Fatal(err)
	}
	if !task.Snoozed(triageDay) || task.Snoozed(time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)) {
		t.Error("hidden until the day, not through it")
	}
	accepted := triageTask("t", &Triage{Status: TriageAccepted})
	if err := accepted.Snooze("2027-01-15", triageDay); err == nil {
		t.Error("snoozed a task outside triage")
	}
}

func TestMoveBetweenBacklogAndTodo(t *testing.T) {
	at := func(t Task) BoardStatus { return NewBoard(nil, nil).Status(t) }
	// A task from the spec that nobody triaged keeps needing the approval of
	// its plan after a round trip through the backlog.
	fromSpec := Task{ID: "t", FeatureID: "f"}
	if !fromSpec.NeedsPlanApproval() {
		t.Fatal("a spec task needs the plan's approval")
	}
	for _, to := range []BoardStatus{BoardBacklog, BoardTodo} {
		if err := fromSpec.MoveTo(to, triageDay, at(fromSpec)); err != nil {
			t.Fatal(err)
		}
		if !fromSpec.NeedsPlanApproval() {
			t.Errorf("moving to %s took the plan's approval away", to)
		}
	}
	if fromSpec.Triage != nil {
		t.Errorf("back in Todo: %+v", fromSpec.Triage)
	}

	accepted := Task{ID: "t", FeatureID: "f", Triage: &Triage{Status: TriageAccepted, AcceptedBy: "ana"}}
	for _, to := range []BoardStatus{BoardBacklog, BoardTodo} {
		if err := accepted.MoveTo(to, triageDay, at(accepted)); err != nil {
			t.Fatal(err)
		}
		if accepted.NeedsPlanApproval() || accepted.Triage.AcceptedBy != "ana" {
			t.Errorf("%s: %+v", to, accepted.Triage)
		}
	}
	waiting := triageTask("t", inTriage())
	if err := waiting.MoveTo(BoardTodo, triageDay, at(waiting)); err == nil {
		t.Error("left triage without a decision")
	}
	if err := accepted.MoveTo(BoardDone, triageDay, BoardTodo); err == nil {
		t.Error("set to done by an edit")
	}
	if err := accepted.MoveTo(BoardBacklog, triageDay, BoardInProgress); err == nil {
		t.Error("moved a task in progress to the backlog")
	}
	if (Task{ID: "plain"}).NeedsPlanApproval() {
		t.Error("a plain task needs no approval")
	}
}

// An older roady reads only state.json. A task it must not start is blocked
// there; this one looks through the marker.
func TestMarkForOlderRoady(t *testing.T) {
	plan := &Plan{Tasks: []Task{
		triageTask("new", inTriage()), triageTask("gone", &Triage{Status: TriageCanceled}),
		triageTask("ok", &Triage{Status: TriageAccepted}), triageTask("old", nil),
		triageTask("asked", inTriage()), triageTask("running", inTriage()),
	}}
	state := NewExecutionState("p")
	state.TaskStates["ok"] = TaskResult{Status: StatusBlocked, Block: &Block{Detail: markInTriage, By: markedBy}}
	state.TaskStates["asked"] = TaskResult{Status: StatusBlocked, Block: &Block{Kind: BlockSpecConflict, Detail: "?", By: "ana"}}
	state.SetTaskStatus("running", StatusInProgress)

	if !state.MarkUndecided(plan) {
		t.Fatal("nothing changed")
	}
	for id, want := range map[string]TaskStatus{"new": StatusBlocked, "gone": StatusBlocked, "ok": StatusPending, "asked": StatusBlocked, "running": StatusInProgress} {
		if got := state.TaskStates[id].Status; got != want {
			t.Errorf("%s: %s in the file, want %s", id, got, want)
		}
	}
	if state.TaskStates["asked"].Block.By != "ana" {
		t.Error("a person's block was overwritten")
	}
	if _, there := state.TaskStates["old"]; there {
		t.Error("an old task was touched")
	}
	if got := state.GetTaskStatus("new"); got != StatusPending {
		t.Errorf("the marker reads as %s", got)
	}
	if state.MarkUndecided(plan) {
		t.Error("marking twice changes something")
	}
}

func TestStatusFilter(t *testing.T) {
	todo, blocked := TaskView{Status: BoardTodo, Ready: true}, TaskView{Status: BoardTodo, Blocked: true}
	done, verified, accepted := TaskView{Status: BoardDone}, TaskView{Status: BoardDone, Verified: true}, TaskView{Status: BoardDone, Accepted: true}
	canceled, triage := TaskView{Status: BoardCanceled}, TaskView{Status: BoardTriage}
	for list, want := range map[string][]TaskView{
		"":                 {todo, blocked, done, verified, accepted, canceled, triage},
		"todo":             {todo, blocked},
		"pending":          {todo, blocked},
		"blocked":          {blocked},
		"ready":            {todo},
		"open":             {todo, blocked, triage},
		"done":             {done, verified, accepted},
		"unverified":       {done},
		"verified":         {verified},
		"accepted":         {accepted},
		"Triage, canceled": {canceled, triage},
	} {
		f, err := ParseStatusFilter(list)
		if err != nil {
			t.Errorf("%q: %v", list, err)
			continue
		}
		for _, v := range []TaskView{todo, blocked, done, verified, accepted, canceled, triage} {
			in := false
			for _, w := range want {
				in = in || (v.Status == w.Status && v.Blocked == w.Blocked && v.Verified == w.Verified && v.Accepted == w.Accepted)
			}
			if f.Match(v) != in {
				t.Errorf("%q: match %+v is %v", list, v, !in)
			}
		}
	}
	if f, _ := ParseStatusFilter("pending"); f.Match(TaskView{Status: BoardTodo, Blocked: true, Held: true}) {
		t.Error("pending never listed what someone had blocked")
	}
	if _, err := ParseStatusFilter("todo,dome"); err == nil || !strings.Contains(err.Error(), "dome") {
		t.Errorf("misspelt: %v", err)
	}
}

// Only someone's acceptance takes a requirement's task out of the approval.
func TestAcceptedByNobodyNeedsTheApproval(t *testing.T) {
	for _, status := range []TriageStatus{TriageAccepted, TriageBacklog} {
		if !(Task{FeatureID: "f", Triage: &Triage{Status: status}}).NeedsPlanApproval() {
			t.Errorf("%s by nobody", status)
		}
		if !(Task{FeatureID: "f", Triage: &Triage{Status: status, AcceptedBy: "  "}}).NeedsPlanApproval() {
			t.Errorf("%s by a name of spaces", status)
		}
		if (Task{FeatureID: "f", Triage: &Triage{Status: status, AcceptedBy: "ana"}}).NeedsPlanApproval() {
			t.Errorf("%s by ana", status)
		}
	}
}

func TestCloneSharesNothing(t *testing.T) {
	at := triageDay
	a := &Triage{Status: TriageAccepted, AcceptedBy: "ana", AcceptedAt: &at}
	*a.Clone().AcceptedAt = triageDay.AddDate(1, 0, 0)
	if !a.AcceptedAt.Equal(triageDay) {
		t.Error("the clone changed the original")
	}
}

func TestReconcileKeepsDecisions(t *testing.T) {
	old := &Plan{Tasks: []Task{
		{ID: "plain", Title: "Plain", Triage: &Triage{Status: TriageWaiting, Needs: []string{NeedsPriority}}},
		{ID: "taken", Title: "Taken over", Triage: &Triage{Status: TriageAccepted, AcceptedBy: "ana"}},
		{ID: "declined", Title: "Declined", FeatureID: "f", Triage: &Triage{Status: TriageCanceled, Planned: true, CanceledBy: "ana"}},
	}}
	next, err := NewPlanReconciler().Reconcile(old, []Task{{ID: "taken", Title: "T", FeatureID: "f"}, {ID: "declined", Title: "D", FeatureID: "f"}, {ID: "new", Title: "N", FeatureID: "f"}}, ReconcileOptions{})
	if err != nil {
		t.Fatal(err)
	}
	board := NewBoard(next, nil)
	for id, want := range map[string]BoardStatus{"plain": BoardTriage, "taken": BoardTodo, "declined": BoardCanceled, "new": BoardTodo} {
		if got := board.StatusOf(id); got != want {
			t.Errorf("%s is in %s, want %s", id, got, want)
		}
	}
	for i := range next.Tasks {
		if task := &next.Tasks[i]; task.FeatureID != "" && task.ID != "declined" && !task.NeedsPlanApproval() {
			t.Errorf("%s belongs to the spec and needs no approval", task.ID)
		}
		next.Tasks[i].PriorityGiven()
	}
	if len(old.Tasks[0].Triage.Needs) != 1 {
		t.Error("changed the plan it came from")
	}
	// Taking the feature away would leave a task nothing decides about.
	for _, id := range []string{"declined", "another"} {
		if _, err := NewPlanReconciler().Reconcile(old, []Task{{ID: id, Title: "X"}}, ReconcileOptions{}); err == nil {
			t.Errorf("%s: proposed without a feature", id)
		}
	}
}

// A finished task that was pruned from the plan stays finished. What waited
// for it would be blocked for good otherwise.
func TestAPrunedTaskStaysFinished(t *testing.T) {
	state := NewExecutionState("p")
	state.SetTaskStatus("pruned", StatusDone)
	plan := &Plan{Tasks: []Task{{ID: "next", DependsOn: []string{"pruned"}}, {ID: "never", DependsOn: []string{"unknown"}}}}
	board := NewBoard(plan, state)
	if !board.View(plan.Tasks[0]).Ready || board.View(plan.Tasks[1]).Ready {
		t.Errorf("%+v %+v", board.View(plan.Tasks[0]), board.View(plan.Tasks[1]))
	}
}

// A name roady could not read back would make the whole plan unreadable.
func TestDecisionsRefuseANameTheFileCannotHold(t *testing.T) {
	plan := &Plan{}
	task := triageTask("t", inTriage(), "Bug")
	if err := plan.Accept(&task, "ana\nben", triageDay, false); err == nil || !strings.Contains(err.Error(), "accepted by") {
		t.Error("accepted by a name with a line break")
	}
	if err := task.Cancel("ana\x1b[2J", triageDay, "no", StatusPending); err == nil {
		t.Error("canceled by a name with a control character")
	}
	if task.Triage.Status != TriageWaiting {
		t.Errorf("%+v", task.Triage)
	}
}

func TestMarkersInAnEmptyState(t *testing.T) {
	state := &ExecutionState{}
	if !state.MarkUndecided(&Plan{Tasks: []Task{triageTask("t", inTriage())}}) || state.TaskStates["t"].Status != StatusBlocked {
		t.Errorf("%+v", state)
	}
}

// What a person or agent called "roady" typed is a block, not a marker.
func TestATypedBlockIsNoMarker(t *testing.T) {
	for _, detail := range []string{"in triage", "canceled"} {
		state := NewExecutionState("p")
		state.TaskStates["t"] = TaskResult{Status: StatusBlocked, Block: &Block{Detail: detail, By: "roady"}}
		if state.MarkUndecided(&Plan{Tasks: []Task{{ID: "t"}}}) || state.GetTaskStatus("t") != StatusBlocked {
			t.Errorf("%q was taken for a marker", detail)
		}
	}
}

func TestABoardStatusIsNoTitle(t *testing.T) {
	for _, status := range BoardStatuses() {
		if !IsStatusTitle(string(status)) || !IsStatusTitle(strings.ToUpper(status.Label())) {
			t.Errorf("%s names no work", status)
		}
	}
}
