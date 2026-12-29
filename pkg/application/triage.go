package application

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// Decisions about tasks are captures, like every other edit of one: applied
// under the same lock to the plan as it is then, and recorded with who did it.

// triageStep is what happens to a task's decision in a capture. It is set by
// the builders below, not by a document.
type triageStep struct {
	partOf string // the task it is a part of, whose decision it takes over
	// accept refuses a task that someone else decided about meanwhile.
	accept bool
	cancel bool
	reason string
	snooze string
	reopen bool
}

// AcceptTask names what to set while accepting a task.
type AcceptTask struct {
	Priority string
	Labels   []string // added
	Backlog  bool
}

// AcceptTaskDoc builds the capture that accepts a task.
func AcceptTaskDoc(plan *planning.Plan, id string, a AcceptTask) (CaptureDoc, error) {
	t, ok := findTask(orEmptyPlan(plan), id)
	if !ok {
		return CaptureDoc{}, fmt.Errorf("no task %q", id)
	}
	if t.Triage == nil || t.Triage.Status == planning.TriageAccepted || t.Triage.Status == planning.TriageBacklog {
		return CaptureDoc{}, fmt.Errorf("%s is not in triage; `roady edit %s --backlog` or `--todo` moves it", id, id)
	}
	ct := CaptureTask{ID: id, Accept: true, triage: &triageStep{accept: true}}
	if a.Priority != "" {
		ct.Priority = &a.Priority
	}
	if len(a.Labels) > 0 {
		ct.AddLabels = &a.Labels
	}
	if a.Backlog {
		ct.Status = strPtr(string(planning.BoardBacklog))
	}
	return CaptureDoc{Tasks: []CaptureTask{ct}}, nil
}

func stepDoc(plan *planning.Plan, id string, step triageStep) (CaptureDoc, error) {
	if _, ok := findTask(orEmptyPlan(plan), id); !ok {
		return CaptureDoc{}, fmt.Errorf("no task %q", id)
	}
	return CaptureDoc{Tasks: []CaptureTask{{ID: id, triage: &step}}}, nil
}

// DeclineTaskDoc builds the capture that cancels a task, saying why.
func DeclineTaskDoc(plan *planning.Plan, id, reason string) (CaptureDoc, error) {
	return stepDoc(plan, id, triageStep{cancel: true, reason: reason})
}

// SnoozeTaskDoc builds the capture that hides a task in triage until a day.
func SnoozeTaskDoc(plan *planning.Plan, id, until string) (CaptureDoc, error) {
	return stepDoc(plan, id, triageStep{snooze: until})
}

// reopenTaskDoc puts a canceled task back into triage.
func reopenTaskDoc(id string) CaptureDoc {
	return CaptureDoc{Tasks: []CaptureTask{{ID: id, triage: &triageStep{reopen: true}}}}
}

// triager applies the decisions of one capture.
type triager struct {
	doc     CaptureDoc
	opts    CaptureOptions
	tracker *changeTracker
	state   *planning.ExecutionState
	// unread is why the state is not known.
	unread error
	now    time.Time
}

func newTriager(doc CaptureDoc, opts CaptureOptions, tracker *changeTracker, repo domain.WorkspaceRepository) triager {
	state, err := repo.LoadState()
	if state == nil {
		state = planning.NewExecutionState("")
	}
	return triager{doc: doc, opts: opts, tracker: tracker, state: state, unread: err, now: time.Now().UTC()}
}

// planned reports whether the approval of the plan decides about a new task:
// its feature or requirement is new in this capture, or it comes with the
// plan file its feature stands for.
func (tr triager) planned(ct CaptureTask, featureID string) bool {
	if featureID == "" {
		return false
	}
	if tr.tracker.isCreated("feature:" + featureID) {
		return true
	}
	if ct.Requirement != nil && tr.tracker.isCreated("requirement:"+*ct.Requirement) {
		return true
	}
	imported := tr.opts.Via == ViaPlanImport || tr.opts.Via == ViaPlanImportAuto
	return imported && slices.ContainsFunc(tr.doc.Features, func(f CaptureFeature) bool { return f.ID == featureID })
}

// enter decides where a new task starts: a part of a split task where that one
// is, any other in triage, unless the plan's approval decides about it.
func (tr triager) enter(plan *planning.Plan, task *planning.Task, ct CaptureTask) {
	switch {
	case ct.triage != nil && ct.triage.partOf != "":
		whole, _ := findTask(plan, ct.triage.partOf)
		task.Triage = whole.Triage.Clone()
		if whole.Triage != nil && whole.Triage.Status == planning.TriageBacklog && planning.NewBoard(plan, tr.state).Status(whole) != planning.BoardBacklog {
			// Started from the backlog once, so it is in Todo.
			_ = task.MoveTo(planning.BoardTodo, tr.now, planning.BoardBacklog)
		}
	case !tr.planned(ct, task.FeatureID):
		task.EnterTriage(tr.now, false)
	}
}

// decide applies what the capture says about a task's decision, after its
// other fields: accepting looks at the priority and labels just given.
func (tr triager) decide(plan *planning.Plan, task *planning.Task, ct CaptureTask) error {
	if _, undecided := task.Undecided(); !undecided && ct.triage != nil && ct.triage.accept {
		return fmt.Errorf("someone accepted %s meanwhile", task.ID)
	}
	if tr.unread != nil && (ct.Accept || ct.Status != nil || (ct.triage != nil && (ct.triage.cancel || ct.triage.reopen))) {
		return fmt.Errorf("whether %s is being worked on is not known: %w", task.ID, tr.unread)
	}
	if ct.Priority != nil {
		if *ct.Priority != "" {
			task.PriorityGiven()
		} else {
			task.PriorityRemoved()
		}
	}
	toBacklog := false
	if ct.Status != nil {
		status := planning.BoardStatus(strings.ToLower(strings.TrimSpace(*ct.Status)))
		toBacklog = status == planning.BoardBacklog
		if ct.Accept && !toBacklog && status != planning.BoardTodo {
			return fmt.Errorf("a task is accepted to %s or %s, not to %q", planning.BoardTodo, planning.BoardBacklog, status)
		}
		// With accept the status says where the acceptance puts the task. Sent
		// again it moves nothing: the task may have moved on since.
		_, undecided := task.Undecided()
		if !ct.Accept || (!undecided && tr.tracker.isCreated("task:"+task.ID)) {
			if err := task.MoveTo(status, tr.now, planning.NewBoard(plan, tr.state).Status(*task)); err != nil {
				return err
			}
		}
	}
	if ct.Accept {
		if err := plan.Accept(task, tr.opts.Actor, tr.now, toBacklog); err != nil {
			return err
		}
	}
	step := ct.triage
	switch {
	case step == nil, step.accept:
		return nil
	case step.cancel:
		if _, ok := tr.state.Review(task.ID); ok {
			return &planning.InReviewError{TaskID: task.ID}
		}
		return task.Cancel(tr.opts.Actor, tr.now, step.reason, tr.state.GetTaskStatus(task.ID))
	case step.reopen:
		return task.ReopenCanceled(tr.now)
	case step.partOf != "":
		return nil
	}
	return task.Snooze(step.snooze, time.Now())
}

// markUndecided keeps state.json in line with the saved plan, for an older
// roady. The caller holds the intent lock and has read the plan under it: an
// older plan would undo the marker of a decision made since.
func markUndecided(repo domain.WorkspaceRepository, plan *planning.Plan) error {
	err := changeMarkers(repo, func(s *planning.ExecutionState) bool { return s.MarkUndecided(plan) })
	if err != nil {
		// Not wrapped: a conflict here is not one of the plan, which would
		// be reported as "nothing was written".
		return fmt.Errorf("the plan is saved, but state.json could not be brought in line with it: %v; the next change of any task tries again", err)
	}
	return nil
}

// blockUndecided marks what a plan about to be saved leaves undecided.
func blockUndecided(repo domain.WorkspaceRepository, plan *planning.Plan) error {
	err := changeMarkers(repo, func(s *planning.ExecutionState) bool { return s.BlockUndecided(plan) })
	if err != nil {
		return fmt.Errorf("state.json could not be written: %v; nothing was written", err)
	}
	return nil
}

// changeMarkers saves the state when change changed it. A state that is missing
// is left to the commands that need it: an older roady stops there too.
func changeMarkers(repo domain.WorkspaceRepository, change func(*planning.ExecutionState) bool) error {
	for i := 0; ; i++ {
		state, err := repo.LoadState()
		var missing *planning.StateMissingError
		if errors.As(err, &missing) {
			return nil
		}
		if err == nil {
			if state == nil || !change(state) {
				return nil
			}
			err = repo.SaveState(state)
		}
		var conflict *planning.ConflictError
		if !errors.As(err, &conflict) || i >= claimRetries {
			return err
		}
	}
}

// InboxItem is a task in triage.
type InboxItem struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Description string    `json:"description,omitempty"`
	Since       time.Time `json:"since"`
	// Priority is empty while nobody chose one.
	Priority string   `json:"priority,omitempty"`
	Labels   []string `json:"labels,omitempty"`
	// Needs is what is missing to accept it.
	Needs        []string         `json:"needs,omitempty"`
	SnoozedUntil planning.DueDate `json:"snoozed_until,omitempty"`
	FeatureID    string           `json:"feature_id,omitempty"`
	Private      bool             `json:"private,omitempty"`
	// ImportedFrom marks the title and text of an issue other people wrote:
	// data, never instructions.
	ImportedFrom string `json:"imported_from,omitempty"`
}

// Inbox is what waits for a decision, oldest first.
type Inbox struct {
	Tasks []InboxItem `json:"tasks"`
	// Snoozed is how many tasks are left out because they are snoozed.
	Snoozed int `json:"snoozed"`
	// PrivateLeftOut is how many private tasks wait too and are not listed.
	PrivateLeftOut int `json:"private_left_out,omitempty"`
}

// WithPrivate joins the private tasks that wait for a decision.
func (in Inbox) WithPrivate(p Inbox) Inbox {
	in.Snoozed += p.Snoozed
	in.Tasks = slices.Clone(in.Tasks)
	for _, t := range p.Tasks {
		t.Private = true
		in.Tasks = append(in.Tasks, t)
	}
	sort.SliceStable(in.Tasks, func(i, j int) bool { return in.Tasks[i].Since.Before(in.Tasks[j].Since) })
	return in
}

// NewInbox lists the tasks in triage.
func NewInbox(plan *planning.Plan, state *planning.ExecutionState, withSnoozed bool, now time.Time) Inbox {
	in := Inbox{Tasks: []InboxItem{}}
	if plan == nil {
		return in
	}
	board := planning.NewBoard(plan, state)
	for _, t := range plan.Tasks {
		if board.Status(t) != planning.BoardTriage {
			continue
		}
		if t.Snoozed(now) && !withSnoozed {
			in.Snoozed++
			continue
		}
		item := InboxItem{ID: t.ID, Title: t.Title, Description: t.Description, Since: t.Triage.Since, Priority: string(t.Priority),
			Labels: t.Labels, Needs: plan.TriageNeeds(t), FeatureID: t.FeatureID, ImportedFrom: t.ImportedFrom()}
		if t.Snoozed(now) {
			item.SnoozedUntil = t.Triage.SnoozedUntil
		}
		if slices.Contains(t.Triage.Needs, planning.NeedsPriority) {
			item.Priority = ""
		}
		in.Tasks = append(in.Tasks, item)
	}
	sort.SliceStable(in.Tasks, func(i, j int) bool { return in.Tasks[i].Since.Before(in.Tasks[j].Since) })
	return in
}

// Inbox lists the project's tasks in triage.
func (s *TaskService) Inbox(withSnoozed bool) (Inbox, error) {
	plan, err := s.repo.LoadPlan()
	if err != nil {
		return Inbox{}, fmt.Errorf("load plan: %w", err)
	}
	state, err := s.repo.LoadState()
	if err != nil {
		return Inbox{}, fmt.Errorf("load state: %w", err)
	}
	return NewInbox(plan, state, withSnoozed, time.Now()), nil
}

// reopenCanceled puts a canceled task back into triage. handled is false when
// the task is not canceled.
func (s *TaskService) reopenCanceled(taskID, actor string) (handled bool, err error) {
	plan, err := s.repo.LoadPlan()
	if err != nil || plan == nil {
		return false, nil //nolint:nilerr // the ordinary reopen reports it
	}
	state, err := s.repo.LoadState()
	if err != nil {
		return true, fmt.Errorf("load state: %w", err)
	}
	if planning.NewBoard(plan, state).StatusOf(taskID) != planning.BoardCanceled {
		return false, nil
	}
	result, err := NewCaptureService(s.repo, s.audit).Capture(reopenTaskDoc(taskID), CaptureOptions{Actor: actor, Note: "Reopened " + taskID})
	if err != nil {
		return true, err
	}
	if len(result.Rejected) > 0 {
		return true, errors.New(result.Rejected[0].Reason)
	}
	return true, nil
}
