package planning

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Every new task starts in triage, and someone decides about it before anyone
// works on it. The decision belongs to the task and is stored with the plan;
// the work on it stays in the execution state
// (docs/adr/0004-tasks-and-labels.md).

// TriageStatus is what was decided about a task.
type TriageStatus string

const (
	TriageWaiting  TriageStatus = "triage"
	TriageBacklog  TriageStatus = "backlog"
	TriageAccepted TriageStatus = "accepted"
	TriageCanceled TriageStatus = "canceled"
)

// NeedsPriority in Triage.Needs says nobody chose a priority: an empty one
// reads back as medium, so the plan itself cannot tell.
const NeedsPriority = "priority"

// TypeGroup is the label group a task must have a label of to be accepted.
const TypeGroup = "Type"

// Triage is the decision about a task. A task without one never went through
// triage: it is older than triage, or its plan is approved as a whole.
type Triage struct {
	Status TriageStatus `json:"status" yaml:"status"`
	// Since is when the task got this status.
	Since time.Time `json:"since" yaml:"since"`
	Needs []string  `json:"needs,omitempty" yaml:"needs,omitempty"`
	// SnoozedUntil keeps a task in triage out of the inbox until that day.
	SnoozedUntil DueDate    `json:"snoozed_until,omitempty" yaml:"snoozed_until,omitempty"`
	AcceptedBy   string     `json:"accepted_by,omitempty" yaml:"accepted_by,omitempty"`
	AcceptedAt   *time.Time `json:"accepted_at,omitempty" yaml:"accepted_at,omitempty"`
	CanceledBy   string     `json:"canceled_by,omitempty" yaml:"canceled_by,omitempty"`
	Reason       string     `json:"reason,omitempty" yaml:"reason,omitempty"`
	// Planned marks a task the plan's approval decides about, which was moved
	// or canceled all the same. No step of triage takes the approval away.
	Planned bool `json:"planned,omitempty" yaml:"planned,omitempty"`
}

// Clone copies the decision, for a task that takes it over from another.
func (tr *Triage) Clone() *Triage {
	if tr == nil {
		return nil
	}
	c := *tr
	c.Needs = slices.Clone(tr.Needs)
	if c.AcceptedAt != nil {
		at := *c.AcceptedAt
		c.AcceptedAt = &at
	}
	return &c
}

// Check reports an entry this roady cannot read, as a file edited by hand may
// hold. Read as "no decision", it would let the task start.
func (tr *Triage) Check() error {
	if tr == nil {
		return nil
	}
	switch tr.Status {
	case TriageWaiting, TriageBacklog, TriageAccepted, TriageCanceled:
	default:
		return fmt.Errorf("unknown triage status %q", tr.Status)
	}
	return CheckLabelText(append([]string{tr.AcceptedBy, tr.CanceledBy, string(tr.SnoozedUntil)}, tr.Needs...)...)
}

// EnterTriage puts a new task into triage.
func (t *Task) EnterTriage(at time.Time, priorityGiven bool) {
	t.Triage = &Triage{Status: TriageWaiting, Since: at}
	if !priorityGiven {
		t.Triage.Needs = []string{NeedsPriority}
	}
}

// PriorityGiven records that someone chose the task's priority.
func (t *Task) PriorityGiven() {
	if t.Triage != nil {
		t.Triage = t.Triage.Clone()
		t.Triage.Needs = slices.DeleteFunc(slices.Clone(t.Triage.Needs), func(n string) bool { return n == NeedsPriority })
		if len(t.Triage.Needs) == 0 {
			t.Triage.Needs = nil
		}
	}
}

// ChosenPriority is the priority somebody gave the task, "" where nobody did.
// A task without one is loaded as medium, which orders it but says nothing.
func (t Task) ChosenPriority() TaskPriority {
	if t.Triage != nil && slices.Contains(t.Triage.Needs, NeedsPriority) {
		return ""
	}
	return t.Priority
}

// Undecided reports whether nobody accepted the task, or someone canceled it,
// whatever became of the work on it, and as what it is shown.
func (t Task) Undecided() (BoardStatus, bool) {
	switch t.triageStatus() {
	case TriageWaiting:
		return BoardTriage, true
	case TriageCanceled:
		return BoardCanceled, true
	}
	return "", false
}

// PlanDecides makes the task the work of a requirement: whatever was decided
// about it alone, it needs the approval of the plan from now on.
func (t *Task) PlanDecides() {
	switch {
	case t.FeatureID == "" || t.Triage == nil || t.Triage.Planned:
	case t.Triage.Status == TriageCanceled:
		t.Triage = t.Triage.Clone()
		t.Triage.Planned = true
	default:
		t.Triage = nil
	}
}

// PriorityRemoved records that the task has no chosen priority again.
func (t *Task) PriorityRemoved() {
	if t.Triage != nil && !slices.Contains(t.Triage.Needs, NeedsPriority) {
		t.Triage = t.Triage.Clone()
		t.Triage.Needs = append(t.Triage.Needs, NeedsPriority)
	}
}

func (t Task) triageStatus() TriageStatus {
	if t.Triage == nil {
		return TriageAccepted
	}
	return t.Triage.Status
}

// NeedsPlanApproval reports whether the task starts only once the plan is
// approved: work from the spec that nobody accepted on its own.
func (t Task) NeedsPlanApproval() bool {
	if t.FeatureID == "" {
		return false
	}
	switch tr := t.Triage; {
	case tr == nil || tr.Planned:
		return true
	case tr.Status == TriageAccepted || tr.Status == TriageBacklog:
		return strings.TrimSpace(tr.AcceptedBy) == "" // nobody did, so the plan still decides
	}
	return false
}

// TriageNeeds names what a task lacks to be accepted.
func (p *Plan) TriageNeeds(t Task) []string {
	var needs []string
	if t.Triage != nil && slices.Contains(t.Triage.Needs, NeedsPriority) {
		needs = append(needs, "a priority")
	}
	set := p.labelSet()
	if !slices.ContainsFunc(t.Labels, func(l string) bool { return strings.EqualFold(set.groupOf(l), TypeGroup) }) {
		needs = append(needs, "a label of the group "+TypeGroup)
	}
	return needs
}

// Accept takes a task out of triage, to Todo or the backlog. A task that is
// past triage stays where it is, so sending the same capture again changes
// nothing.
func (p *Plan) Accept(t *Task, by string, at time.Time, backlog bool) error {
	switch t.triageStatus() {
	case TriageCanceled:
		return fmt.Errorf("%s is canceled; `roady task reopen %s` reopens it", t.ID, t.ID)
	case TriageAccepted, TriageBacklog:
		return nil
	}
	if needs := p.TriageNeeds(*t); len(needs) > 0 {
		return fmt.Errorf("%s cannot be accepted: it needs %s", t.ID, strings.Join(needs, " and "))
	}
	next := &Triage{Status: TriageAccepted, Since: at, AcceptedBy: by, AcceptedAt: &at}
	if backlog {
		next.Status = TriageBacklog
	}
	if err := next.Check(); err != nil {
		return fmt.Errorf("%s cannot be accepted by %q: %w", t.ID, by, err)
	}
	t.Triage = next
	return nil
}

// Cancel declines a task, or gives it up. work is its status in the execution
// state.
func (t *Task) Cancel(by string, at time.Time, reason string, work TaskStatus) error {
	reason = strings.TrimSpace(reason)
	switch {
	case t.triageStatus() == TriageCanceled:
		return fmt.Errorf("%s is already canceled", t.ID)
	case work == StatusInProgress:
		return fmt.Errorf("%s is in progress; stop it first (`roady task stop %s`)", t.ID, t.ID)
	case work.IsComplete():
		return fmt.Errorf("%s is done and cannot be canceled", t.ID)
	case reason == "":
		return fmt.Errorf("say why %s is declined", t.ID)
	}
	next := &Triage{Status: TriageCanceled, Since: at, CanceledBy: by, Reason: reason, Planned: t.NeedsPlanApproval()}
	if t.Triage != nil {
		next.Needs = t.Triage.Needs
	}
	if err := next.Check(); err != nil {
		return fmt.Errorf("%s cannot be canceled by %q: %w", t.ID, by, err)
	}
	t.Triage = next
	return nil
}

// ReopenCanceled puts a canceled task back into triage. One the approval of
// its plan decides about is in Todo, and needs that approval.
func (t *Task) ReopenCanceled(at time.Time) error {
	if t.triageStatus() != TriageCanceled {
		return fmt.Errorf("%s is not canceled", t.ID)
	}
	if t.Triage.Planned {
		t.Triage = nil
		return nil
	}
	t.Triage = &Triage{Status: TriageWaiting, Since: at, Needs: t.Triage.Needs}
	return nil
}

// Snooze keeps a task in triage out of the inbox until a day.
func (t *Task) Snooze(until string, now time.Time) error {
	if t.triageStatus() != TriageWaiting {
		return fmt.Errorf("%s is not in triage", t.ID)
	}
	day, err := ParseDueDate(until)
	if err != nil || day == "" {
		return fmt.Errorf("snooze %s until when? Give a day as YYYY-MM-DD, or an RFC3339 timestamp", t.ID)
	}
	if !now.Before(day.start(now.Location())) {
		return fmt.Errorf("cannot snooze %s until %s: that is not in the future", t.ID, day)
	}
	next := t.Triage.Clone()
	next.SnoozedUntil = day
	t.Triage = next
	return nil
}

// Snoozed reports whether the task is out of the inbox at now.
func (t Task) Snoozed(now time.Time) bool {
	return t.Triage != nil && t.Triage.SnoozedUntil != "" && now.Before(t.Triage.SnoozedUntil.start(now.Location()))
}

// WakeUp ends a snooze: the task changed, so it is worth another look.
func (t *Task) WakeUp() {
	if t.Triage != nil && t.Triage.SnoozedUntil != "" {
		t.Triage = t.Triage.Clone()
		t.Triage.SnoozedUntil = ""
	}
}

// start is when a calendar day begins, or the given moment.
func (d DueDate) start(loc *time.Location) time.Time {
	if day, err := time.ParseInLocation(time.DateOnly, string(d), loc); err == nil {
		return day
	}
	at, _ := d.Deadline(loc)
	return at
}

// MoveTo moves an accepted task from where it is to the backlog or Todo. The
// other statuses follow from a decision or from the work.
func (t *Task) MoveTo(to BoardStatus, at time.Time, from BoardStatus) error {
	if to != BoardBacklog && to != BoardTodo {
		return fmt.Errorf("a task is moved to %s or %s; `roady triage` decides about it, and start and complete move the work", BoardBacklog, BoardTodo)
	}
	switch from {
	case BoardTriage:
		return fmt.Errorf("%s is in triage; accept it first (`roady triage accept %s`)", t.ID, t.ID)
	case BoardCanceled:
		return fmt.Errorf("%s is canceled; `roady task reopen %s` reopens it", t.ID, t.ID)
	case BoardInProgress, BoardInReview, BoardDone:
		return fmt.Errorf("%s is %s already", t.ID, from.Label())
	case to:
		return nil
	}
	next := t.Triage.Clone()
	if next == nil {
		next = &Triage{Planned: t.NeedsPlanApproval()}
	}
	next.Since, next.Status = at, TriageBacklog
	if to == BoardTodo {
		next.Status = TriageAccepted
		if next.AcceptedBy == "" {
			next = nil // never triaged itself: as it was before the backlog
		}
	}
	t.Triage = next
	return nil
}

// Marker texts in state.json. An older roady knows nothing of triage, and an
// unknown status there would break it for every task, so a task it must not
// start is blocked with one of these.
const (
	markInTriage = "in triage: nobody accepted this task yet (set by roady)"
	markCanceled = "canceled in triage (set by roady)"
	markedBy     = "roady"
)

func (r TaskResult) marked() bool {
	return r.Status == StatusBlocked && r.Block != nil && r.Block.By == markedBy && r.Block.Kind == "" &&
		(r.Block.Detail == markInTriage || r.Block.Detail == markCanceled)
}

// MarkUndecided brings the markers for an older roady in line with the plan's
// decisions, and reports whether anything changed. GetTaskStatus reads a
// marked task as pending.
func (s *ExecutionState) MarkUndecided(p *Plan) bool { return s.mark(p, true) }

// BlockUndecided only adds what MarkUndecided would, for a plan about to be
// saved: the markers of tasks it accepts stay until it is.
func (s *ExecutionState) BlockUndecided(p *Plan) bool { return s.mark(p, false) }

func (s *ExecutionState) mark(p *Plan, clear bool) bool {
	if p == nil {
		return false
	}
	if s.TaskStates == nil {
		s.TaskStates = map[string]TaskResult{}
	}
	changed := false
	for _, t := range p.Tasks {
		want := ""
		switch t.triageStatus() {
		case TriageWaiting:
			want = markInTriage
		case TriageCanceled:
			want = markCanceled
		}
		r := s.TaskStates[t.ID]
		switch {
		case r.Status == StatusInProgress || r.Status.IsComplete():
			continue
		case want == "":
			if clear && r.marked() {
				s.SetTaskStatus(t.ID, StatusPending)
				changed = true
			}
			continue
		case r.marked() && r.Block.Detail == want:
			continue
		case r.Status == StatusBlocked && !r.marked():
			continue // a person's block keeps its reason and does the same
		}
		s.SetTaskStatus(t.ID, StatusBlocked)
		r = s.TaskStates[t.ID]
		r.Block = &Block{Detail: want, By: markedBy, At: time.Now()}
		s.TaskStates[t.ID] = r
		changed = true
	}
	return changed
}
