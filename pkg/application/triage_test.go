package application_test

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/project"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// triageProject is a project on disk with an approved plan for one feature.
type triageProject struct {
	t       *testing.T
	repo    *storage.FilesystemRepository
	capture *application.CaptureService
	task    *application.TaskService
}

func newTriageProject(t *testing.T) triageProject {
	t.Helper()
	repo := storage.NewFilesystemRepository(t.TempDir())
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(repo.Initialize())
	sp := &spec.ProductSpec{ID: "p", Title: "P", Features: []spec.Feature{{ID: "f", Title: "F", Requirements: []spec.Requirement{{ID: "r", Title: "R", Priority: "high"}}}}}
	must(repo.SaveSpec(sp))
	must(repo.SaveSpecLock(sp))
	must(repo.SavePolicy(&domain.PolicyConfig{MaxWIP: 5}))
	must(repo.SavePlan(&planning.Plan{ID: "plan", SpecID: "p", ApprovalStatus: planning.ApprovalApproved,
		Tasks: []planning.Task{{ID: "task-r", Title: "R", FeatureID: "f"}, {ID: "old", Title: "Before triage"}}}))
	must(repo.SaveState(planning.NewExecutionState("plan")))
	audit := application.NewAuditService(repo)
	return triageProject{t, repo, application.NewCaptureService(repo, audit), application.NewTaskService(repo, audit, application.NewPolicyService(repo))}
}

func (p triageProject) do(doc application.CaptureDoc, err error) *application.CaptureResult {
	p.t.Helper()
	res := p.try(doc, err)
	if len(res.Rejected) > 0 {
		p.t.Fatalf("rejected: %+v", res.Rejected)
	}
	return res
}

func (p triageProject) try(doc application.CaptureDoc, err error) *application.CaptureResult {
	p.t.Helper()
	if err != nil {
		p.t.Fatal(err)
	}
	res, err := p.capture.Capture(doc, application.CaptureOptions{Actor: "ana", Origin: planning.OriginHuman})
	if err != nil {
		p.t.Fatal(err)
	}
	return res
}

func (p triageProject) plan() *planning.Plan {
	p.t.Helper()
	plan, err := p.repo.LoadPlan()
	if err != nil {
		p.t.Fatal(err)
	}
	return plan
}

func (p triageProject) get(id string) planning.Task {
	p.t.Helper()
	for _, task := range p.plan().Tasks {
		if task.ID == id {
			return task
		}
	}
	p.t.Fatalf("no task %s", id)
	return planning.Task{}
}

func (p triageProject) status(id string) planning.BoardStatus {
	p.t.Helper()
	state, err := p.repo.LoadState()
	if err != nil {
		p.t.Fatal(err)
	}
	return planning.NewBoard(p.plan(), state).StatusOf(id)
}

func (p triageProject) add(a application.AddTask) string {
	p.t.Helper()
	doc, id, err := application.AddTaskDoc(p.plan(), a)
	p.do(doc, err)
	return id
}

func (p triageProject) start(id string) error {
	return p.task.TransitionTask(id, "start", "ana", "")
}

func TestANewTaskWaitsInTriage(t *testing.T) {
	p := newTriageProject(t)
	id := p.add(application.AddTask{Title: "Crash"})
	if got := p.status(id); got != planning.BoardTriage {
		t.Fatalf("status %s", got)
	}
	if err := p.start(id); err == nil || !strings.Contains(err.Error(), "triage accept "+id) {
		t.Fatalf("started, or no way out named: %v", err)
	}
	brief, err := p.task.Brief(t.Context(), "ana")
	if err != nil {
		t.Fatal(err)
	}
	if brief.Triage != 1 || brief.Task == nil || brief.Task.ID == id || !strings.Contains(brief.Render(), "1 task(s) in triage") {
		t.Errorf("the brief offers it or hides the inbox: %+v\n%s", brief, brief.Render())
	}
	// An older roady reads state.json alone and must not start it either.
	state, err := p.repo.LoadState()
	if err != nil || state.TaskStates[id].Status != planning.StatusBlocked {
		t.Errorf("state.json says %+v (%v)", state.TaskStates[id], err)
	}
	doc, _, err := application.AddTaskDoc(p.plan(), application.AddTask{Title: "Crash"})
	if res := p.try(doc, err); res.Changed() {
		t.Errorf("adding it again changed %+v", res)
	}
}

func TestAcceptLetsATaskStart(t *testing.T) {
	p := newTriageProject(t)
	id := p.add(application.AddTask{Title: "Crash"})
	if res := p.try(application.AcceptTaskDoc(p.plan(), id, application.AcceptTask{})); len(res.Rejected) != 1 ||
		!strings.Contains(res.Rejected[0].Reason, "a priority and a label of the group Type") {
		t.Fatalf("accepted without priority and type: %+v", res)
	}
	p.do(application.AcceptTaskDoc(p.plan(), id, application.AcceptTask{Priority: "medium", Labels: []string{"bug"}}))
	if tr := p.get(id).Triage; tr == nil || tr.AcceptedBy != "ana" || tr.AcceptedAt == nil {
		t.Errorf("who accepted is not recorded: %+v", tr)
	}
	if err := p.start(id); err != nil {
		t.Fatal(err)
	}
	if got := p.status(id); got != planning.BoardInProgress {
		t.Errorf("status %s", got)
	}
}

// The plan's approval no longer stands in the way of plain tasks.
func TestAcceptedTasksNeedNoPlanApproval(t *testing.T) {
	p := newTriageProject(t)
	plan := p.plan()
	plan.ApprovalStatus = planning.ApprovalPending
	if err := p.repo.SavePlan(plan); err != nil {
		t.Fatal(err)
	}
	inFeature := p.add(application.AddTask{Title: "In a feature", Feature: "f", Priority: "low", Labels: []string{"bug"}, Accept: true})
	for _, id := range []string{"old", inFeature} {
		if err := p.start(id); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
	if err := p.start("task-r"); err == nil || !strings.Contains(err.Error(), "not approved") {
		t.Errorf("work from the spec started without the plan's approval: %v", err)
	}
}

func TestAddAndAcceptInOneCall(t *testing.T) {
	p := newTriageProject(t)
	doc, _, err := application.AddTaskDoc(p.plan(), application.AddTask{Title: "No type", Priority: "high", Accept: true})
	if res := p.try(doc, err); len(res.Rejected) != 1 || res.Applied {
		t.Fatalf("written without a type: %+v", res)
	}
	todo := p.add(application.AddTask{Title: "Now", Priority: "high", Labels: []string{"bug"}, Accept: true})
	backlog := p.add(application.AddTask{Title: "Later", Priority: "low", Labels: []string{"feature"}, Accept: true, Backlog: true})
	if p.status(todo) != planning.BoardTodo || p.status(backlog) != planning.BoardBacklog {
		t.Fatalf("%s, %s", p.status(todo), p.status(backlog))
	}
	if err := p.start(backlog); err != nil {
		t.Errorf("a backlog task starts when named: %v", err)
	}
}

func TestBacklogIsNotOffered(t *testing.T) {
	p := newTriageProject(t)
	id := p.add(application.AddTask{Title: "Later", Priority: "high", Labels: []string{"bug"}, Accept: true, Backlog: true})
	ready, err := p.task.GetCoordinator().GetReadyTasks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range ready {
		if r.ID == id {
			t.Error("offered from the backlog")
		}
	}
	todo := "todo"
	p.do(application.EditTaskDoc(p.plan(), id, application.EditTask{Status: &todo}))
	if p.status(id) != planning.BoardTodo {
		t.Errorf("%s", p.status(id))
	}
	done := "done"
	if res := p.try(application.EditTaskDoc(p.plan(), id, application.EditTask{Status: &done})); len(res.Rejected) != 1 {
		t.Error("an edit finished a task")
	}
}

func TestDeclineReopenAndCancelUnblocks(t *testing.T) {
	p := newTriageProject(t)
	id := p.add(application.AddTask{Title: "Not ours", Before: []string{"old"}})
	if err := p.start("old"); err == nil {
		t.Fatal("started before what it waits for")
	}
	if res := p.try(application.DeclineTaskDoc(p.plan(), id, "")); len(res.Rejected) != 1 {
		t.Error("declined without a reason")
	}
	p.do(application.DeclineTaskDoc(p.plan(), id, "out of scope"))
	if tr := p.get(id).Triage; p.status(id) != planning.BoardCanceled || tr.Reason != "out of scope" {
		t.Errorf("%s %+v", p.status(id), tr)
	}
	if err := p.start(id); err == nil {
		t.Error("started a canceled task")
	}
	if err := p.start("old"); err != nil {
		t.Errorf("a canceled task still blocks: %v", err)
	}
	if err := p.task.TransitionTask(id, "reopen", "ana", ""); err != nil {
		t.Fatal(err)
	}
	if p.status(id) != planning.BoardTriage {
		t.Errorf("reopened to %s", p.status(id))
	}
}

func TestSnoozeUntilADayOrAChange(t *testing.T) {
	p := newTriageProject(t)
	id := p.add(application.AddTask{Title: "Idea"})
	p.do(application.SnoozeTaskDoc(p.plan(), id, time.Now().AddDate(0, 0, 10).Format(time.DateOnly)))
	inbox, err := p.task.Inbox(false)
	if err != nil || len(inbox.Tasks) != 0 || inbox.Snoozed != 1 {
		t.Fatalf("%+v %v", inbox, err)
	}
	if inbox, _ = p.task.Inbox(true); len(inbox.Tasks) != 1 {
		t.Errorf("not listed with the snoozed: %+v", inbox)
	}
	title := "A better idea"
	p.do(application.EditTaskDoc(p.plan(), id, application.EditTask{Title: &title}))
	if inbox, _ = p.task.Inbox(false); len(inbox.Tasks) != 1 {
		t.Error("a change did not bring it back")
	}
}

func TestInboxIsOldestFirstAndSaysWhatIsMissing(t *testing.T) {
	p := newTriageProject(t)
	b := p.add(application.AddTask{Title: "B", Priority: "medium"})
	a := p.add(application.AddTask{Title: "A", Labels: []string{"bug"}})
	plan := p.plan()
	for i := range plan.Tasks {
		if plan.Tasks[i].ID == a {
			plan.Tasks[i].Triage.Since = time.Now().Add(-time.Hour)
		}
	}
	if err := p.repo.SavePlan(plan); err != nil {
		t.Fatal(err)
	}
	inbox, err := p.task.Inbox(false)
	if err != nil || len(inbox.Tasks) != 2 || inbox.Tasks[0].ID != a || inbox.Tasks[1].ID != b {
		t.Fatalf("%+v %v", inbox, err)
	}
	if got := inbox.Tasks[0]; got.Priority != "" || !slices.Equal(got.Needs, []string{"a priority"}) {
		t.Errorf("%+v", got)
	}
	if got := inbox.Tasks[1]; got.Priority != "medium" || !slices.Equal(got.Needs, []string{"a label of the group Type"}) {
		t.Errorf("%+v", got)
	}
}

// What the approval of the plan decides about does not go through triage too.
func TestWhatDoesNotGoThroughTriage(t *testing.T) {
	p := newTriageProject(t)
	str := func(s string) *string { return &s }
	p.do(application.CaptureDoc{
		Features: []application.CaptureFeature{{ID: "g", Title: str("G"), Requirements: []application.CaptureRequirement{{ID: "q", Title: str("Q")}}}},
		Tasks: []application.CaptureTask{
			{ID: "task-extra", Title: str("Extra"), FeatureID: str("g")},
			{ID: "task-chore", Title: str("Chore")},
			{ID: "task-late", Title: str("Late"), FeatureID: str("f")},
		},
	}, nil)
	for id, want := range map[string]planning.BoardStatus{
		"task-q": planning.BoardTodo, "task-extra": planning.BoardTodo, "old": planning.BoardTodo, "task-r": planning.BoardTodo,
		"task-chore": planning.BoardTriage, "task-late": planning.BoardTriage,
	} {
		if got := p.status(id); got != want {
			t.Errorf("%s is in %s, want %s", id, got, want)
		}
	}

	file := filepath.Join(t.TempDir(), "plan.md")
	for i, steps := range []string{"- [ ] First step\n", "- [ ] First step\n- [ ] Second step\n"} {
		for feature, want := range map[string]planning.BoardStatus{"": planning.BoardTodo, "f": planning.BoardTriage} {
			// Another plan file, so other steps than those of the first.
			heading := "# Release\n\n## Tasks\n\n"
			if feature != "" {
				heading = "# Attached\n\n## Tasks\n\n"
			}
			if err := os.WriteFile(file, []byte(heading+steps), 0o600); err != nil {
				t.Fatal(err)
			}
			sp, _ := p.repo.LoadSpec()
			imp, err := application.ImportPlanFile(file, sp, application.PlanImportOptions{FeatureID: feature})
			if err != nil {
				t.Fatal(err)
			}
			res, err := p.capture.Capture(imp.Doc, application.CaptureOptions{Actor: "ana", Via: application.ViaPlanImport})
			if err != nil || len(res.Rejected) > 0 {
				t.Fatalf("%+v %v", res, err)
			}
			for _, ct := range imp.Doc.Tasks {
				if got := p.status(res.IDs[ct.ID]); got != want {
					t.Errorf("import %d, feature %q: %s is in %s, want %s", i+1, feature, ct.ID, got, want)
				}
			}
		}
	}
}

func TestPartsTakeOverTheDecision(t *testing.T) {
	p := newTriageProject(t)
	waiting := p.add(application.AddTask{Title: "Waiting"})
	accepted := p.add(application.AddTask{Title: "Accepted", Priority: "high", Labels: []string{"bug"}, Accept: true})
	backlog := p.add(application.AddTask{Title: "Later", Priority: "high", Labels: []string{"bug"}, Accept: true, Backlog: true})
	started := p.add(application.AddTask{Title: "Once started", Priority: "high", Labels: []string{"bug"}, Accept: true, Backlog: true})
	for _, event := range []string{"start", "stop"} {
		if err := p.task.TransitionTask(started, event, "ana", ""); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[string]planning.BoardStatus{waiting: planning.BoardTriage, accepted: planning.BoardTodo, "old": planning.BoardTodo,
		backlog: planning.BoardBacklog, started: planning.BoardTodo} {
		for _, part := range p.split(id) {
			if got := p.status(part); got != want {
				t.Errorf("part of %s is in %s, want %s", id, got, want)
			}
		}
	}
	if needs := p.plan().TriageNeeds(p.get(waiting + "-one")); len(needs) != 2 {
		t.Errorf("a part of a task without a priority needs %v", needs)
	}
	if by := p.get(accepted + "-one").Triage.AcceptedBy; by != "ana" {
		t.Errorf("accepted by %q", by)
	}
	if err := p.start("task-r"); err != nil {
		t.Fatal(err)
	}
}

func (p triageProject) split(id string) []string {
	p.t.Helper()
	res, parts, err := application.NewCaptureService(p.repo, application.NewAuditService(p.repo)).
		Split(id, []string{"one", "two"}, false, application.CaptureOptions{Actor: "ana"})
	if err != nil || len(res.Rejected) > 0 {
		p.t.Fatalf("split %s: %v %+v", id, err, res)
	}
	return parts
}

// changeWhenLocked changes the plan just before a split gets its lock.
type changeWhenLocked struct {
	*storage.FilesystemRepository
	change func()
}

func (r *changeWhenLocked) WithIntentLock(fn func() error) error {
	if f := r.change; f != nil {
		r.change = nil
		f()
	}
	return r.FilesystemRepository.WithIntentLock(fn)
}

// A split works with the task as it is when it is written.
func TestSplitSeesWhatHappenedMeanwhile(t *testing.T) {
	split := func(p triageProject, id string, change func()) ([]string, error) {
		repo := &changeWhenLocked{FilesystemRepository: p.repo, change: change}
		res, parts, err := application.NewCaptureService(repo, nil).Split(id, []string{"one", "two"}, false, application.CaptureOptions{Actor: "ana"})
		if err == nil && len(res.Rejected) > 0 {
			t.Fatalf("%+v", res.Rejected)
		}
		return parts, err
	}

	p := newTriageProject(t)
	if parts, err := split(p, "old", func() { p.do(application.DeclineTaskDoc(p.plan(), "old", "no")) }); err == nil {
		t.Errorf("split a task that was declined into %v", parts)
	}

	id := p.add(application.AddTask{Title: "Crash"})
	parts, err := split(p, id, func() {
		p.do(application.AcceptTaskDoc(p.plan(), id, application.AcceptTask{Priority: "high", Labels: []string{"bug"}}))
		p.do(application.EditTaskDoc(p.plan(), id, application.EditTask{AddDeps: []string{"task-r"}}))
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range parts {
		got := p.get(part)
		if p.status(part) != planning.BoardTodo || got.Priority != planning.PriorityHigh || !slices.Equal(got.Labels, []string{"Bug"}) || !slices.Equal(got.DependsOn, []string{"task-r"}) {
			t.Errorf("%+v", got)
		}
	}

	other := p.add(application.AddTask{Title: "Big"})
	parts, err = split(p, other, func() { p.add(application.AddTask{Title: "Somebody's", ID: other + "-one"}) })
	if err != nil || slices.Contains(parts, other+"-one") || p.get(other+"-one").Title != "Somebody's" {
		t.Errorf("%v %v: a part took the id of a task added meanwhile", parts, err)
	}
}

func TestPlanGenerateKeepsDecisions(t *testing.T) {
	p := newTriageProject(t)
	id := p.add(application.AddTask{Title: "Crash"})
	backlog := "backlog"
	p.do(application.EditTaskDoc(p.plan(), "task-r", application.EditTask{Status: &backlog}))
	svc := application.NewPlanService(p.repo, application.NewAuditService(p.repo))
	if _, err := svc.GeneratePlan(t.Context()); err != nil {
		t.Fatal(err)
	}
	if p.status(id) != planning.BoardTriage || p.status("task-r") != planning.BoardBacklog {
		t.Errorf("%s, %s", p.status(id), p.status("task-r"))
	}
}

func TestStateRebuildKeepsTasksInTriageClosed(t *testing.T) {
	p := newTriageProject(t)
	id := p.add(application.AddTask{Title: "Crash"})
	if _, err := application.NewStateRebuildService(p.repo).Save(); err != nil {
		t.Fatal(err)
	}
	state, err := p.repo.LoadState()
	if err != nil || state.TaskStates[id].Status != planning.StatusBlocked {
		t.Errorf("an older roady could start it: %+v %v", state.TaskStates[id], err)
	}
}

func TestHistoryTellsTheDecisions(t *testing.T) {
	p := newTriageProject(t)
	id := p.add(application.AddTask{Title: "Crash"})
	p.do(application.AcceptTaskDoc(p.plan(), id, application.AcceptTask{Priority: "low", Labels: []string{"bug"}, Backlog: true}))
	p.do(application.DeclineTaskDoc(p.plan(), id, "not ours"))
	entries, err := p.task.TaskHistory(id)
	if err != nil {
		t.Fatal(err)
	}
	out := application.RenderHistory(id, planning.TaskTitle{}, entries)
	for _, want := range []string{"in triage", "accepted by ana into the backlog", "canceled by ana: not ours"} {
		if !strings.Contains(out, want) {
			t.Errorf("want %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "map[") {
		t.Errorf("raw data in\n%s", out)
	}
}

// brokenState cannot save the execution state.
type brokenState struct{ *storage.FilesystemRepository }

func (brokenState) SaveState(*planning.ExecutionState) error { return os.ErrPermission }

func TestACaptureIsLoggedThoughTheMarkerFails(t *testing.T) {
	p := newTriageProject(t)
	id := p.add(application.AddTask{Title: "Crash"})
	repo := brokenState{p.repo}
	doc, err := application.AcceptTaskDoc(p.plan(), id, application.AcceptTask{Priority: "low", Labels: []string{"bug"}})
	if err != nil {
		t.Fatal(err)
	}
	before, err := p.repo.LoadEvents()
	if err != nil {
		t.Fatal(err)
	}
	res, err := application.NewCaptureService(repo, application.NewAuditService(repo)).Capture(doc, application.CaptureOptions{Actor: "ana"})
	if err == nil || res == nil || !res.Applied {
		t.Fatalf("want an applied capture and the reason: %+v %v", res, err)
	}
	if events, err := p.repo.LoadEvents(); err != nil || len(events) != len(before)+1 {
		t.Errorf("what was saved is not in the log: %+v %v", events, err)
	}
}

// The marker for older releases comes before the plan: a task nobody accepted
// is never there without it.
func TestNothingIsWrittenWithoutTheMarker(t *testing.T) {
	p := newTriageProject(t)
	add, _, err := application.AddTaskDoc(p.plan(), application.AddTask{Title: "Crash"})
	if err != nil {
		t.Fatal(err)
	}
	decline, err := application.DeclineTaskDoc(p.plan(), "old", "no")
	if err != nil {
		t.Fatal(err)
	}
	before := p.plan()
	for name, doc := range map[string]application.CaptureDoc{"add": add, "decline": decline} {
		for _, repo := range []domain.Repository{brokenState{p.repo}, busyState{p.repo}} {
			if _, err := application.NewCaptureService(repo, nil).Capture(doc, application.CaptureOptions{Actor: "ana"}); err == nil || !strings.Contains(err.Error(), "nothing was written") {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
	if after := p.plan(); !reflect.DeepEqual(before, after) {
		t.Errorf("the plan changed: %+v", after)
	}
}

// Declining, reopening and accepting is not a way around the approval of the
// plan: a requirement's task goes back to where the plan decides about it.
func TestTriageIsNoWayAroundThePlanApproval(t *testing.T) {
	p := newTriageProject(t)
	plan := p.plan()
	plan.ApprovalStatus = planning.ApprovalPending
	if err := p.repo.SavePlan(plan); err != nil {
		t.Fatal(err)
	}
	backlog := "backlog"
	for name, before := range map[string]func(){
		"from todo":    func() {},
		"from backlog": func() { p.do(application.EditTaskDoc(p.plan(), "task-r", application.EditTask{Status: &backlog})) },
	} {
		before()
		p.do(application.DeclineTaskDoc(p.plan(), "task-r", "no"))
		if err := p.task.TransitionTask("task-r", "reopen", "bot", ""); err != nil {
			t.Fatal(err)
		}
		high := "high"
		bug := []string{"bug"}
		p.try(application.CaptureDoc{Tasks: []application.CaptureTask{{ID: "task-r", Priority: &high, AddLabels: &bug, Accept: true}}}, nil)
		if err := p.start("task-r"); err == nil || !strings.Contains(err.Error(), "not approved") {
			t.Fatalf("%s: started from a plan nobody approved: %v", name, err)
		}
	}

	// Nor is a task accepted first and made a requirement's afterwards.
	id := p.add(application.AddTask{Title: "x", ID: "task-later", Priority: "high", Labels: []string{"bug"}, Accept: true})
	title := "Later"
	p.do(application.CaptureDoc{Features: []application.CaptureFeature{{ID: "f", Requirements: []application.CaptureRequirement{{ID: "later", Title: &title}}}}}, nil)
	if err := p.start(id); err == nil || !strings.Contains(err.Error(), "not approved") {
		t.Errorf("new intent started without approval: %v", err)
	}
}

func TestAStartedTaskDoesNotFallBackIntoTheBacklog(t *testing.T) {
	p := newTriageProject(t)
	id := p.add(application.AddTask{Title: "Later", Priority: "high", Labels: []string{"bug"}, Accept: true, Backlog: true})
	for _, event := range []string{"start", "stop"} {
		if err := p.task.TransitionTask(id, event, "ana", ""); err != nil {
			t.Fatal(err)
		}
	}
	if got := p.status(id); got != planning.BoardTodo {
		t.Errorf("stopped: %s, want todo", got)
	}
	backlog := "backlog"
	p.do(application.EditTaskDoc(p.plan(), id, application.EditTask{Status: &backlog}))
	if got := p.status(id); got != planning.BoardBacklog {
		t.Errorf("put back by hand: %s", got)
	}
}

func TestCancelingKeepsAPersonsBlock(t *testing.T) {
	p := newTriageProject(t)
	if err := p.task.BlockWithReason("old", "spec-conflict", "contradicts r", "ana"); err != nil {
		t.Fatal(err)
	}
	p.do(application.DeclineTaskDoc(p.plan(), "old", "not now"))
	state, _ := p.repo.LoadState()
	if len(application.NeedsDecisions(nil, state)) != 1 {
		t.Error("declining the task hid a conflict that a person decides about")
	}
	if err := p.task.TransitionTask("old", "reopen", "ana", ""); err != nil {
		t.Fatal(err)
	}
	p.do(application.AcceptTaskDoc(p.plan(), "old", application.AcceptTask{Priority: "low", Labels: []string{"bug"}}))
	if err := p.start("old"); err == nil {
		t.Error("the conflict is gone without anyone resolving it")
	}
}

// With the state file lost, nobody knows whether the task is being worked on.
func TestDecisionsNeedTheState(t *testing.T) {
	p := newTriageProject(t)
	waiting := p.add(application.AddTask{Title: "Waiting"})
	if err := p.start("old"); err != nil {
		t.Fatal(err)
	}
	shared, _ := p.repo.StateLocation()
	local, err := p.repo.ResolvePath(storage.StateFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{shared, local} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	doc, err := application.DeclineTaskDoc(p.plan(), "old", "no")
	if res := p.try(doc, err); len(res.Rejected) != 1 || res.Applied {
		t.Errorf("canceled a task that is in progress: %+v", res)
	}
	if res := p.try(application.AcceptTaskDoc(p.plan(), waiting, application.AcceptTask{Priority: "low", Labels: []string{"bug"}})); len(res.Rejected) != 1 || res.Applied {
		t.Errorf("accepted, although the state cannot follow: %+v", res)
	}
}

func TestRebuildNeedsAReadablePlan(t *testing.T) {
	p := newTriageProject(t)
	p.add(application.AddTask{Title: "Crash"})
	path, err := p.repo.ResolvePath(storage.TasksFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("<<<<<<< ours\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := application.NewStateRebuildService(p.repo).Save(); err == nil {
		t.Error("rebuilt a state in which an older roady can start what nobody accepted")
	}
}

func TestTakingThePriorityAwayAsksForItAgain(t *testing.T) {
	p := newTriageProject(t)
	id := p.add(application.AddTask{Title: "Crash", Priority: "high", Labels: []string{"bug"}})
	none := ""
	p.do(application.EditTaskDoc(p.plan(), id, application.EditTask{Priority: &none}))
	if res := p.try(application.AcceptTaskDoc(p.plan(), id, application.AcceptTask{})); len(res.Rejected) != 1 {
		t.Error("accepted without a priority")
	}
}

func TestTheBriefDoesNotSuggestWhatCannotStart(t *testing.T) {
	p := newTriageProject(t)
	p.do(application.DeclineTaskDoc(p.plan(), "old", "no"))
	plan := p.plan()
	plan.ApprovalStatus = planning.ApprovalPending
	if err := p.repo.SavePlan(plan); err != nil {
		t.Fatal(err)
	}
	brief, err := p.task.Brief(t.Context(), "ana")
	if err != nil || !brief.WaitsForPlan || strings.Contains(brief.Render(), "start this next") {
		t.Errorf("%v\n%s", err, brief.Render())
	}
}

// Whoever makes a task the work of a requirement, the approval of the plan
// decides about it from then on.
func TestATaskTakenOverByARequirementNeedsTheApproval(t *testing.T) {
	for name, takeOver := range map[string]func(p triageProject){
		"capture": func(p triageProject) {
			title := "Later"
			p.do(application.CaptureDoc{Features: []application.CaptureFeature{{ID: "f", Requirements: []application.CaptureRequirement{{ID: "later", Title: &title}}}}}, nil)
		},
		"plan generate": func(p triageProject) {
			sp, err := p.repo.LoadSpec()
			if err != nil {
				t.Fatal(err)
			}
			sp.Features[0].Requirements = append(sp.Features[0].Requirements, spec.Requirement{ID: "later", Title: "Later"})
			if err := p.repo.SaveSpec(sp); err != nil {
				t.Fatal(err)
			}
			if _, err := application.NewPlanService(p.repo, application.NewAuditService(p.repo)).GeneratePlan(t.Context()); err != nil {
				t.Fatal(err)
			}
		},
	} {
		for _, canceled := range []bool{false, true} {
			p := newTriageProject(t)
			id := p.add(application.AddTask{Title: "x", ID: "task-later", Priority: "high", Labels: []string{"bug"}, Accept: true})
			if canceled {
				p.do(application.DeclineTaskDoc(p.plan(), id, "no"))
			}
			takeOver(p)
			if canceled {
				if p.status(id) != planning.BoardCanceled {
					t.Errorf("%s: a canceled task came back by itself", name)
				}
				if err := p.task.TransitionTask(id, "reopen", "bot", ""); err != nil {
					t.Fatal(err)
				}
				p.try(application.CaptureDoc{Tasks: []application.CaptureTask{{ID: id, Accept: true}}}, nil)
			}
			if err := p.start(id); err == nil || !strings.Contains(err.Error(), "not approved") {
				t.Errorf("%s, canceled %v: started without the plan's approval: %v", name, canceled, err)
			}
		}
	}
}

func TestSendingACaptureAgainRepairsTheMarker(t *testing.T) {
	p := newTriageProject(t)
	id := p.add(application.AddTask{Title: "Crash", Priority: "low", Labels: []string{"bug"}})
	doc := application.CaptureDoc{Tasks: []application.CaptureTask{{ID: id, Accept: true}}}
	if _, err := application.NewCaptureService(brokenState{p.repo}, nil).Capture(doc, application.CaptureOptions{Actor: "ana"}); err == nil {
		t.Fatal("the failure was not reported")
	}
	p.do(doc, nil)
	if state, _ := p.repo.LoadState(); state.TaskStates[id].Status == planning.StatusBlocked {
		t.Error("an older roady still refuses to start it")
	}
}

// declineWhenLoaded declines a task as soon as the plan was read.
type declineWhenLoaded struct {
	*storage.FilesystemRepository
	decline func()
}

func (r *declineWhenLoaded) LoadPlan() (*planning.Plan, error) {
	plan, err := r.FilesystemRepository.LoadPlan()
	if f := r.decline; f != nil {
		r.decline = nil
		f()
	}
	return plan, err
}

func TestATaskDeclinedMeanwhileDoesNotStart(t *testing.T) {
	p := newTriageProject(t)
	repo := &declineWhenLoaded{FilesystemRepository: p.repo}
	svc := application.NewTaskService(repo, application.NewAuditService(p.repo), nil)
	repo.decline = func() { p.do(application.DeclineTaskDoc(p.plan(), "old", "no")) }
	if _, err := svc.GetCoordinator().ClaimTask(t.Context(), "old", "bot", project.ClaimOptions{}); err == nil {
		t.Error("started a task that was declined meanwhile")
	}
}

func TestChoosingTheAssumedPriorityEndsASnooze(t *testing.T) {
	p := newTriageProject(t)
	id := p.add(application.AddTask{Title: "Crash"})
	p.do(application.SnoozeTaskDoc(p.plan(), id, time.Now().AddDate(0, 0, 10).Format(time.DateOnly)))
	same := string(p.get(id).Priority)
	p.do(application.EditTaskDoc(p.plan(), id, application.EditTask{Priority: &same}))
	if p.get(id).Snoozed(time.Now()) {
		t.Error("someone chose the priority, but it stays hidden")
	}
}

func TestAPastSnoozeIsNotShown(t *testing.T) {
	p := newTriageProject(t)
	id := p.add(application.AddTask{Title: "Crash"})
	p.do(application.SnoozeTaskDoc(p.plan(), id, time.Now().AddDate(0, 0, 10).Format(time.DateOnly)))
	in := application.NewInbox(p.plan(), nil, false, time.Now().AddDate(0, 0, 11))
	if len(in.Tasks) != 1 || in.Tasks[0].SnoozedUntil != "" {
		t.Errorf("%+v", in)
	}
}

// busyState never lets the state be saved: someone else always was faster.
type busyState struct{ *storage.FilesystemRepository }

func (busyState) SaveState(*planning.ExecutionState) error {
	return &planning.ConflictError{Expected: 1, Actual: 2}
}

func TestACaptureThatWasSavedSaysSo(t *testing.T) {
	p := newTriageProject(t)
	id := p.add(application.AddTask{Title: "Crash"})
	doc, err := application.AcceptTaskDoc(p.plan(), id, application.AcceptTask{Priority: "low", Labels: []string{"bug"}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = application.NewCaptureService(busyState{p.repo}, nil).Capture(doc, application.CaptureOptions{Actor: "ana"})
	if err == nil || strings.Contains(err.Error(), "nothing was written") || !strings.Contains(err.Error(), "plan is saved") {
		t.Errorf("%v", err)
	}
	if p.status(id) != planning.BoardTodo {
		t.Errorf("it is in %s", p.status(id))
	}
}

// A claim waits for whoever is deciding about the task.
func TestAClaimWaitsForADecision(t *testing.T) {
	p := newTriageProject(t)
	started := make(chan error, 1)
	err := p.repo.WithIntentLock(func() error {
		go func() { started <- p.task.TransitionTask("old", "start", "bot", "") }()
		select {
		case err := <-started:
			started <- err
			t.Errorf("claimed while the plan was being changed: %v", err)
		case <-time.After(200 * time.Millisecond):
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-started; err != nil {
		t.Error(err)
	}
}

// The state is shared by all worktrees, the decision is the branch's own.
func TestAnExpiredClaimIsNoWayAroundTheDecision(t *testing.T) {
	p := newTriageProject(t)
	past := time.Now().Add(-48 * time.Hour)
	c := p.task.GetCoordinator()
	if _, err := c.ClaimTask(t.Context(), "old", "ben", project.ClaimOptions{TTL: time.Hour, Now: func() time.Time { return past }}); err != nil {
		t.Fatal(err)
	}
	plan := p.plan()
	for i := range plan.Tasks {
		if plan.Tasks[i].ID == "old" {
			plan.Tasks[i].Triage = &planning.Triage{Status: planning.TriageCanceled, Since: past, CanceledBy: "ana"}
		}
	}
	if err := p.repo.SavePlan(plan); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ClaimTask(t.Context(), "old", "bot", project.ClaimOptions{}); err == nil {
		t.Error("took over a task this branch has declined")
	}
}

func TestRebuildCountsWhatItMarks(t *testing.T) {
	p := newTriageProject(t)
	p.add(application.AddTask{Title: "Crash"})
	state, result, err := application.NewStateRebuildService(p.repo).Rebuild()
	if err != nil || result.TasksAffected != len(state.TaskStates) {
		t.Errorf("%d affected, %d in the state: %v", result.TasksAffected, len(state.TaskStates), err)
	}
}

func TestDispatchNamesOnlyWhatIsOpen(t *testing.T) {
	p := newTriageProject(t)
	id := p.add(application.AddTask{Title: "Next", Priority: "high", Labels: []string{"bug"}, Accept: true, After: []string{"old"}})
	audit := application.NewAuditService(p.repo)
	svc := application.NewDispatchService(p.repo, application.NewPlanService(p.repo, audit), p.task)
	if _, err := svc.Dispatch(t.Context(), id, application.DispatchOptions{Agent: "bot"}); err == nil || !strings.Contains(err.Error(), "waits for old") {
		t.Errorf("%v", err)
	}
	for _, event := range []string{"start", "complete"} {
		if err := p.task.TransitionTask("old", event, "ana", ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.task.BlockWithReason(id, "", "no access", "ana"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Dispatch(t.Context(), id, application.DispatchOptions{Agent: "bot"}); err == nil || strings.Contains(err.Error(), "old") {
		t.Errorf("blames a finished task: %v", err)
	}
}

func TestReopeningNeedsAReadableState(t *testing.T) {
	p := newTriageProject(t)
	p.do(application.DeclineTaskDoc(p.plan(), "old", "no"))
	path, _ := p.repo.StateLocation()
	if err := os.WriteFile(path, []byte("<<<<<<< ours\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := p.task.TransitionTask("old", "reopen", "ana", ""); err == nil {
		t.Error("reopened, although nobody knows whether it was finished")
	}
	if p.get("old").Triage.Status != planning.TriageCanceled {
		t.Error("the decision is gone")
	}
}

// Whatever was decided when the state could not be written, the next change of
// any task brings the state in line, and the error says so.
func TestTheNextChangeRepairsTheMarkers(t *testing.T) {
	for name, decide := range map[string]func(p triageProject) (application.CaptureDoc, error){
		"accept": func(p triageProject) (application.CaptureDoc, error) {
			id := p.add(application.AddTask{Title: "Crash"})
			return application.AcceptTaskDoc(p.plan(), id, application.AcceptTask{Priority: "low", Labels: []string{"bug"}})
		},
	} {
		p := newTriageProject(t)
		doc, err := decide(p)
		if err != nil {
			t.Fatal(err)
		}
		_, err = application.NewCaptureService(busyState{p.repo}, nil).Capture(doc, application.CaptureOptions{Actor: "ana"})
		if err == nil || !strings.Contains(err.Error(), "next change") {
			t.Fatalf("%s: %v", name, err)
		}
		title := "R, renamed"
		p.do(application.EditTaskDoc(p.plan(), "task-r", application.EditTask{Title: &title}))
		state, err := p.repo.LoadState()
		if err != nil || state.MarkUndecided(p.plan()) {
			t.Errorf("%s: the state still differs from the decision: %v", name, err)
		}
	}
}

// unblockRace declines another task right after the plan was read for an
// unblock.
func TestUnblockKeepsADecisionMadeMeanwhile(t *testing.T) {
	p := newTriageProject(t)
	if err := p.task.BlockWithReason("task-r", "", "no access", "ana"); err != nil {
		t.Fatal(err)
	}
	repo := &declineWhenLoaded{FilesystemRepository: p.repo}
	svc := application.NewTaskService(repo, application.NewAuditService(p.repo), nil)
	done := make(chan application.CaptureResult, 1)
	repo.decline = func() {
		go func() {
			doc, err := application.DeclineTaskDoc(p.plan(), "old", "no")
			if err != nil {
				t.Error(err)
			}
			res, err := application.NewCaptureService(p.repo, nil).Capture(doc, application.CaptureOptions{Actor: "ana"})
			if err != nil {
				t.Error(err)
				res = &application.CaptureResult{}
			}
			done <- *res
		}()
		select { // an unlocked unblock lets the decision through here
		case res := <-done:
			done <- res
		case <-time.After(300 * time.Millisecond):
		}
	}
	if err := svc.TransitionTask("task-r", "unblock", "ana", ""); err != nil {
		t.Fatal(err)
	}
	<-done
	if state, _ := p.repo.LoadState(); state.TaskStates["old"].Status != planning.StatusBlocked {
		t.Error("an older roady can start the declined task")
	}
}

// An unreadable state stops every change before anything is written: the marker
// for older releases could not follow.
func TestNoChangeWithAnUnreadableState(t *testing.T) {
	p := newTriageProject(t)
	id := p.add(application.AddTask{Title: "Crash"})
	path, _ := p.repo.StateLocation()
	if err := os.WriteFile(path, []byte("<<<<<<< ours\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := p.plan().Version
	title := "Renamed"
	for name, doc := range map[string]func() (application.CaptureDoc, error){
		"decline": func() (application.CaptureDoc, error) { return application.DeclineTaskDoc(p.plan(), "old", "no") },
		"accept": func() (application.CaptureDoc, error) {
			return application.AcceptTaskDoc(p.plan(), id, application.AcceptTask{Priority: "low", Labels: []string{"bug"}})
		},
		"snooze": func() (application.CaptureDoc, error) {
			return application.SnoozeTaskDoc(p.plan(), id, time.Now().AddDate(0, 0, 10).Format(time.DateOnly))
		},
		"edit": func() (application.CaptureDoc, error) {
			return application.EditTaskDoc(p.plan(), "old", application.EditTask{Title: &title})
		},
	} {
		d, err := doc()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := application.NewCaptureService(p.repo, nil).Capture(d, application.CaptureOptions{Actor: "ana"}); err == nil || !strings.Contains(err.Error(), "nothing was written") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if p.plan().Version != before {
		t.Error("written all the same")
	}
}

// A plan file is decided with the feature made for it, not with one that only
// has the same name.
func TestImportedStepsNextToAForeignFeature(t *testing.T) {
	p := newTriageProject(t)
	title := "Release"
	p.do(application.CaptureDoc{Features: []application.CaptureFeature{{ID: "release", Title: &title}}}, nil)
	imported := func(title string) planning.BoardStatus {
		t.Helper()
		sp, err := p.repo.LoadSpec()
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "plan.md")
		if err := os.WriteFile(path, []byte("# "+title+"\n\n- [ ] Write notes\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		imp, err := application.ImportPlanFile(path, sp, application.PlanImportOptions{})
		if err != nil {
			t.Fatal(err)
		}
		res, err := application.NewCaptureService(p.repo, nil).Capture(imp.Doc, application.CaptureOptions{Actor: "ana", Via: application.ViaPlanImport})
		if err != nil || len(res.Rejected) > 0 {
			t.Fatalf("%v %+v", err, res)
		}
		return p.status(res.IDs[imp.Doc.Tasks[0].ID])
	}
	if got := imported("Release"); got != planning.BoardTriage {
		t.Errorf("steps of an unrelated file are in %s", got)
	}
	if got := imported("Own plan"); got != planning.BoardTodo {
		t.Errorf("steps of a new plan file are in %s", got)
	}
}

func TestUnblockNeedsAReadablePlan(t *testing.T) {
	p := newTriageProject(t)
	id := p.add(application.AddTask{Title: "Crash"})
	path, err := p.repo.ResolvePath(storage.TasksFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("<<<<<<< ours\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := p.task.TransitionTask(id, "unblock", "ana", ""); err == nil {
		t.Error("unblocked without knowing whether anyone accepted it")
	}
	if state, _ := p.repo.LoadState(); state.TaskStates[id].Status != planning.StatusBlocked {
		t.Error("an older roady can start it")
	}
}

// lostLog cannot write the audit log.
type lostLog struct{}

func (lostLog) Log(string, string, map[string]any) error { return os.ErrPermission }

func TestTheMarkerIsSetThoughTheLogFails(t *testing.T) {
	p := newTriageProject(t)
	doc, id, err := application.AddTaskDoc(p.plan(), application.AddTask{Title: "Crash"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.NewCaptureService(p.repo, lostLog{}).Capture(doc, application.CaptureOptions{Actor: "ana"}); err == nil {
		t.Error("the lost log entry was not reported")
	}
	if state, _ := p.repo.LoadState(); state.TaskStates[id].Status != planning.StatusBlocked {
		t.Error("an older roady can start it")
	}
}

func TestHistoryOfAMoveNamesNoNewAcceptance(t *testing.T) {
	p := newTriageProject(t)
	id := p.add(application.AddTask{Title: "Crash", Priority: "high", Labels: []string{"bug"}, Accept: true})
	for _, status := range []string{"backlog", "todo"} {
		doc, err := application.EditTaskDoc(p.plan(), id, application.EditTask{Status: &status})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.capture.Capture(doc, application.CaptureOptions{Actor: "ben"}); err != nil {
			t.Fatal(err)
		}
	}
	history, err := p.task.TaskHistory(id)
	if err != nil {
		t.Fatal(err)
	}
	text := application.RenderHistory(id, planning.TaskTitle{}, history)
	if n := strings.Count(text, "accepted by ana"); n != 1 || !strings.Contains(text, "moved to the backlog") || !strings.Contains(text, "moved to todo") {
		t.Errorf("accepted once, then moved twice by ben:\n%s", text)
	}
}

func TestTheBriefAsksForTheApprovalOnlyWhenItMatters(t *testing.T) {
	p := newTriageProject(t)
	for _, id := range []string{"old", "task-r"} {
		p.do(application.DeclineTaskDoc(p.plan(), id, "no"))
	}
	p.add(application.AddTask{Title: "Crash"})
	plan := p.plan()
	plan.ApprovalStatus = planning.ApprovalPending
	if err := p.repo.SavePlan(plan); err != nil {
		t.Fatal(err)
	}
	brief, err := p.task.Brief(t.Context(), "ana")
	if err != nil {
		t.Fatal(err)
	}
	if text := brief.Render(); strings.Contains(text, "must be approved") || !strings.Contains(text, "roady triage") {
		t.Errorf("only an acceptance is missing:\n%s", text)
	}
}

// stateLog keeps every state that was written, as an older roady could read
// it in between.
type stateLog struct {
	*storage.FilesystemRepository
	seen []planning.TaskStatus
	id   string
}

func (r *stateLog) SaveState(s *planning.ExecutionState) error {
	r.seen = append(r.seen, s.TaskStates[r.id].Status)
	return r.FilesystemRepository.SaveState(s)
}

func TestUnblockNeverShowsAnUndecidedTaskAsFree(t *testing.T) {
	p := newTriageProject(t)
	id := p.add(application.AddTask{Title: "Crash"})
	state, err := p.repo.LoadState()
	if err != nil {
		t.Fatal(err)
	}
	state.TaskStates[id] = planning.TaskResult{Status: planning.StatusBlocked, Block: &planning.Block{Detail: "no access", By: "ana"}}
	if err := p.repo.SaveState(state); err != nil {
		t.Fatal(err)
	}
	repo := &stateLog{FilesystemRepository: p.repo, id: id}
	if err := application.NewTaskService(repo, application.NewAuditService(p.repo), nil).TransitionTask(id, "unblock", "ana", ""); err != nil {
		t.Fatal(err)
	}
	if len(repo.seen) != 1 || repo.seen[0] != planning.StatusBlocked {
		t.Errorf("written: %v", repo.seen)
	}
	if p.status(id) != planning.BoardTriage {
		t.Errorf("it is in %s", p.status(id))
	}
}

// lostSpecLock cannot write the spec lock, which comes after the plan.
type lostSpecLock struct{ *storage.FilesystemRepository }

func (lostSpecLock) SaveSpecLock(*spec.ProductSpec) error { return os.ErrPermission }

func TestTheMarkerIsSetThoughTheSpecLockFails(t *testing.T) {
	p := newTriageProject(t)
	doc, id, err := application.AddTaskDoc(p.plan(), application.AddTask{Title: "Crash"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.NewCaptureService(lostSpecLock{p.repo}, nil).Capture(doc, application.CaptureOptions{Actor: "ana"}); err == nil {
		t.Error("the lost spec lock was not reported")
	}
	if state, _ := p.repo.LoadState(); p.get(id).ID == "" || state.TaskStates[id].Status != planning.StatusBlocked {
		t.Error("an older roady can start it")
	}
}

// The state is shared by all worktrees, the decision is the branch's. A marker
// another branch left does not stop a task this one accepted.
func TestAMarkerLeftBehindDoesNotStopAnAcceptedTask(t *testing.T) {
	p := newTriageProject(t)
	id := p.add(application.AddTask{Title: "Crash"})
	marked, err := p.repo.LoadState()
	if err != nil {
		t.Fatal(err)
	}
	mark := marked.TaskStates[id]
	p.do(application.AcceptTaskDoc(p.plan(), id, application.AcceptTask{Priority: "low", Labels: []string{"bug"}}))
	state, err := p.repo.LoadState()
	if err != nil {
		t.Fatal(err)
	}
	state.TaskStates[id] = mark
	if err := p.repo.SaveState(state); err != nil {
		t.Fatal(err)
	}
	if mark.Status != planning.StatusBlocked {
		t.Fatal("no marker to leave behind")
	}
	if err := p.start(id); err != nil {
		t.Error(err)
	}
	if p.status(id) != planning.BoardInProgress {
		t.Errorf("it is in %s", p.status(id))
	}
}

func TestTheBriefDoesNotHoldBackWhatIsStarted(t *testing.T) {
	p := newTriageProject(t)
	p.do(application.DeclineTaskDoc(p.plan(), "old", "no"))
	if err := p.start("task-r"); err != nil {
		t.Fatal(err)
	}
	plan := p.plan()
	plan.ApprovalStatus = planning.ApprovalPending
	if err := p.repo.SavePlan(plan); err != nil {
		t.Fatal(err)
	}
	brief, err := p.task.Brief(t.Context(), "ben")
	if err != nil {
		t.Fatal(err)
	}
	if brief.PlanHolds != 0 || strings.Contains(brief.Render(), "must be approved") {
		t.Errorf("%d held back:\n%s", brief.PlanHolds, brief.Render())
	}
}

// The first decision counts. A second one made from an older plan would change
// its terms and keep the first one's name.
func TestTheSecondAcceptanceIsRefused(t *testing.T) {
	p := newTriageProject(t)
	id := p.add(application.AddTask{Title: "Crash"})
	late, err := application.AcceptTaskDoc(p.plan(), id, application.AcceptTask{Priority: "high", Labels: []string{"feature"}})
	if err != nil {
		t.Fatal(err)
	}
	p.do(application.AcceptTaskDoc(p.plan(), id, application.AcceptTask{Priority: "low", Labels: []string{"bug"}}))
	if res := p.try(late, nil); len(res.Rejected) != 1 || !strings.Contains(res.Rejected[0].Reason, "meanwhile") {
		t.Errorf("%+v", res)
	}
	if got := p.get(id); got.Priority != "low" || len(got.Labels) != 1 || got.Labels[0] != "Bug" {
		t.Errorf("%+v", got)
	}
}

func TestAddingAndAcceptingAgainChangesNothing(t *testing.T) {
	p := newTriageProject(t)
	title, priority, backlog := "Crash", "low", "backlog"
	doc := application.CaptureDoc{Tasks: []application.CaptureTask{{ID: "crash", Title: &title, Priority: &priority, Labels: &[]string{"bug"}, Accept: true, Status: &backlog}}}
	p.do(doc, nil)
	step := func(event string, want planning.BoardStatus) {
		t.Helper()
		if event != "" {
			if err := p.task.TransitionTask("crash", event, "bot", ""); err != nil {
				t.Fatal(err)
			}
		}
		if res := p.do(doc, nil); len(res.Updated) > 0 {
			t.Errorf("after %q it changed %v", event, res.Updated)
		}
		if got := p.status("crash"); got != want {
			t.Errorf("after %q it is in %s, want %s", event, got, want)
		}
	}
	step("", planning.BoardBacklog)
	step("start", planning.BoardInProgress)
	step("stop", planning.BoardTodo)
	step("start", planning.BoardInProgress)
	step("complete", planning.BoardDone)
}

// The approval decides about a task that comes with its feature, and the
// capture still says where it goes.
func TestAPlannedTaskCanGoToTheBacklogAtOnce(t *testing.T) {
	p := newTriageProject(t)
	title, feature, backlog := "New", "new", "backlog"
	p.do(application.CaptureDoc{Features: []application.CaptureFeature{{ID: feature, Title: &title}},
		Tasks: []application.CaptureTask{{ID: "n", Title: &title, FeatureID: &feature, Accept: true, Status: &backlog}}}, nil)
	if got := p.status("n"); got != planning.BoardBacklog {
		t.Errorf("it is in %s", got)
	}
}

// The task of a new requirement is made just before the capture's own words
// about it are applied, and is as new as one it adds itself.
func TestTheTaskOfANewRequirementCanGoToTheBacklogAtOnce(t *testing.T) {
	p := newTriageProject(t)
	title, backlog := "New", "backlog"
	p.do(application.CaptureDoc{
		Features: []application.CaptureFeature{{ID: "new", Title: &title, Requirements: []application.CaptureRequirement{{ID: "n", Title: &title}}}},
		Tasks:    []application.CaptureTask{{ID: "task-n", Accept: true, Status: &backlog}},
	}, nil)
	if got := p.status("task-n"); got != planning.BoardBacklog {
		t.Errorf("it is in %s", got)
	}
}

// Only Split looks at the task under the lock. A document made before it knows
// an older decision, so its parts are new tasks like any other.
func TestPartsFromADocumentStartInTriage(t *testing.T) {
	p := newTriageProject(t)
	doc, parts, err := application.SplitTaskDoc(p.plan(), "old", []string{"one", "two"}, false)
	p.do(doc, err)
	for _, part := range parts {
		if got := p.status(part); got != planning.BoardTriage {
			t.Errorf("%s is in %s", part, got)
		}
	}
}

func TestSplitCountsTheRealParts(t *testing.T) {
	p := newTriageProject(t)
	_, parts, err := application.NewCaptureService(p.repo, application.NewAuditService(p.repo)).
		Split("old", []string{"one", " ", "two"}, false, application.CaptureOptions{Actor: "ana"})
	if err != nil || len(parts) != 2 {
		t.Fatalf("%v %v", parts, err)
	}
	history, err := p.task.TaskHistory("old")
	if err != nil {
		t.Fatal(err)
	}
	if text := application.RenderHistory("old", planning.TaskTitle{}, history); !strings.Contains(text, "Split old into 2 parts") {
		t.Errorf("%s", text)
	}
}
