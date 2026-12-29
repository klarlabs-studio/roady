package planning

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
)

// BoardStatus is where a task is, as people and agents see it. It follows
// from the decision about the task and the work on it; neither file stores it.
type BoardStatus string

const (
	BoardTriage     BoardStatus = "triage"
	BoardBacklog    BoardStatus = "backlog"
	BoardTodo       BoardStatus = "todo"
	BoardInProgress BoardStatus = "in_progress"
	BoardInReview   BoardStatus = "in_review" // finished, waits to be read
	BoardDone       BoardStatus = "done"
	BoardCanceled   BoardStatus = "canceled"
)

// BoardStatuses lists them in the order a task goes through them.
func BoardStatuses() []BoardStatus {
	return []BoardStatus{BoardTriage, BoardBacklog, BoardTodo, BoardInProgress, BoardInReview, BoardDone, BoardCanceled}
}

// Closed reports whether nothing is left to do.
func (s BoardStatus) Closed() bool { return s == BoardDone || s == BoardCanceled }

// Label is the status as text for people.
func (s BoardStatus) Label() string { return strings.ReplaceAll(string(s), "_", " ") }

// TaskView is a task's status with what qualifies it.
type TaskView struct {
	Status BoardStatus
	// Blocked: a task it depends on is open, or someone gave a reason.
	Blocked bool
	// BlockedBy are the open dependencies.
	BlockedBy []string
	// Held: someone gave a reason, whatever it waits for.
	Held bool
	// Ready: in Todo, and nothing blocks it. Whether it also waits for the
	// plan's approval says Task.NeedsPlanApproval.
	Ready bool
	// Verified and Accepted qualify Done: its check passed, or a person took
	// it as done without.
	Verified, Accepted bool
}

// Word names the view in one word for a listing.
func (v TaskView) Word() string {
	switch {
	case v.Verified:
		return "verified"
	case v.Accepted:
		return "accepted"
	case v.Blocked:
		return v.Status.Label() + ", blocked"
	}
	return v.Status.Label()
}

// Board answers where the tasks of a plan are.
type Board struct {
	tasks map[string]Task
	state *ExecutionState
	// External says whether a task in another project is finished. Without it
	// such a dependency counts as open.
	External func(project, taskID string) bool
}

// NewBoard reads a plan with its state; either may be nil.
func NewBoard(plan *Plan, state *ExecutionState) *Board {
	b := &Board{tasks: map[string]Task{}, state: state}
	if b.state == nil {
		b.state = NewExecutionState("")
	}
	if plan != nil {
		for _, t := range plan.Tasks {
			b.tasks[t.ID] = t
		}
	}
	return b
}

// Status is where a task is.
func (b *Board) Status(t Task) BoardStatus {
	if _, ok := b.state.Review(t.ID); ok {
		return BoardInReview
	}
	work := b.state.GetTaskStatus(t.ID)
	switch {
	case work == StatusInProgress:
		return BoardInProgress
	case work.IsComplete():
		return BoardDone
	}
	switch t.triageStatus() {
	case TriageWaiting:
		return BoardTriage
	case TriageBacklog:
		if at := b.state.TaskStates[t.ID].StartedAt; at != nil && at.After(t.Triage.Since) {
			return BoardTodo // started from the backlog, and stopped or reopened since
		}
		return BoardBacklog
	case TriageCanceled:
		return BoardCanceled
	}
	return BoardTodo
}

// StatusOf is Status by id. For a task the plan no longer has, the work on it
// counts: finished work stays finished. Without any it is Todo.
func (b *Board) StatusOf(id string) BoardStatus {
	t, ok := b.tasks[id]
	if !ok {
		t = Task{ID: id}
	}
	return b.Status(t)
}

// View is a task's status with what qualifies it.
func (b *Board) View(t Task) TaskView {
	v := TaskView{Status: b.Status(t)}
	switch v.Status {
	case BoardDone:
		r := b.state.TaskStates[t.ID]
		v.Verified, v.Accepted = r.Status == StatusVerified, r.IsAccepted()
	case BoardBacklog, BoardTodo, BoardInProgress:
		v.BlockedBy = b.OpenDependencies(t)
		v.Held = b.state.GetTaskStatus(t.ID) == StatusBlocked
		v.Blocked = len(v.BlockedBy) > 0 || v.Held
		v.Ready = v.Status == BoardTodo && !v.Blocked
	}
	return v
}

// OpenDependencies are the tasks t still waits for. A canceled task blocks
// nothing.
func (b *Board) OpenDependencies(t Task) []string {
	var open []string
	for _, dep := range t.LocalDependencies() {
		if !b.StatusOf(dep).Closed() {
			open = append(open, dep)
		}
	}
	for _, ref := range t.ExternalDependencies() {
		// Unconfirmed is open: calling the task ready would hand an agent work
		// whose prerequisite may not exist.
		if b.External == nil || !b.External(ref.Project, ref.TaskID) {
			open = append(open, fmt.Sprintf("@%s:%s", ref.Project, ref.TaskID))
		}
	}
	return open
}

// DueStatus classifies a task's deadline; closed tasks have none.
func (b *Board) DueStatus(t Task, now time.Time) string {
	if b.Status(t).Closed() {
		return ""
	}
	return t.DueDate.Status(now, StatusPending)
}

// BoardCounts is how many tasks are where. Blocked, Verified and Accepted are
// also part of their status.
type BoardCounts struct {
	Total                       int
	By                          map[BoardStatus]int
	Blocked, Verified, Accepted int
}

// Count counts the plan's tasks.
func (b *Board) Count() BoardCounts {
	c := BoardCounts{Total: len(b.tasks), By: map[BoardStatus]int{}}
	for _, t := range b.tasks {
		v := b.View(t)
		c.By[v.Status]++
		if v.Blocked {
			c.Blocked++
		}
		if v.Verified {
			c.Verified++
		}
		if v.Accepted {
			c.Accepted++
		}
	}
	return c
}

// Unverified is how many done tasks nobody verified or accepted.
func (c BoardCounts) Unverified() int { return c.By[BoardDone] - c.Verified - c.Accepted }

// Progress is the share of the tasks that count which are done, in percent.
func (c BoardCounts) Progress() float64 {
	if n := c.Total - c.By[BoardCanceled]; n > 0 {
		return float64(c.By[BoardDone]) / float64(n) * 100
	}
	return 0
}

// Map is the counts for JSON output.
func (c BoardCounts) Map() map[string]int {
	out := map[string]int{"blocked": c.Blocked, "verified": c.Verified, "accepted": c.Accepted, "awaiting_verification": c.Unverified()}
	for _, s := range BoardStatuses() {
		out[string(s)] = c.By[s]
	}
	return out
}

// StatusFilter selects tasks by status. The zero value matches every task.
type StatusFilter struct {
	words []string
}

var filterWords = []struct {
	word  string
	match func(TaskView) bool
}{
	{"triage", func(v TaskView) bool { return v.Status == BoardTriage }},
	{"backlog", func(v TaskView) bool { return v.Status == BoardBacklog }},
	{"todo", func(v TaskView) bool { return v.Status == BoardTodo }},
	{"in_progress", func(v TaskView) bool { return v.Status == BoardInProgress }},
	{"in_review", func(v TaskView) bool { return v.Status == BoardInReview }},
	{"done", func(v TaskView) bool { return v.Status == BoardDone }},
	{"canceled", func(v TaskView) bool { return v.Status == BoardCanceled }},
	{"open", func(v TaskView) bool { return !v.Status.Closed() }},
	{"ready", func(v TaskView) bool { return v.Ready }},
	{"blocked", func(v TaskView) bool { return v.Blocked }},
	{"unverified", func(v TaskView) bool { return v.Status == BoardDone && !v.Verified && !v.Accepted }},
	{"verified", func(v TaskView) bool { return v.Verified }},
	{"accepted", func(v TaskView) bool { return v.Accepted }},
	// The word for Todo before there was triage, when a task held back had a
	// status of its own.
	{"pending", func(v TaskView) bool { return v.Status == BoardTodo && !v.Held }},
}

// ParseStatusFilter reads a comma-separated list of statuses. An unknown word
// is an error: dropped, it would widen the filter without a word.
func ParseStatusFilter(list string) (StatusFilter, error) {
	var f StatusFilter
	var known []string
	for _, w := range filterWords {
		if w.word != "pending" {
			known = append(known, w.word)
		}
	}
	for word := range strings.SplitSeq(list, ",") {
		word = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(word)), "-", "_")
		if word == "" {
			continue
		}
		if filterWord(word) == nil {
			return StatusFilter{}, fmt.Errorf("unknown status %q: use %s", word, strings.Join(known, ", "))
		}
		f.words = append(f.words, word)
	}
	if list != "" && len(f.words) == 0 {
		return StatusFilter{}, fmt.Errorf("the status filter %q names nothing: use %s", list, strings.Join(known, ", "))
	}
	return f, nil
}

func filterWord(word string) func(TaskView) bool {
	for _, w := range filterWords {
		if w.word == word {
			return w.match
		}
	}
	return nil
}

// Active reports whether the filter restricts anything.
func (f StatusFilter) Active() bool { return len(f.words) > 0 }

// Match reports whether a task is selected: one of the words fits.
func (f StatusFilter) Match(v TaskView) bool {
	for _, w := range f.words {
		if filterWord(w)(v) {
			return true
		}
	}
	return len(f.words) == 0
}

// SortTasks puts tasks in the order people work through them: by status, then
// the important ones first. A list that is cut keeps its beginning, so this
// comes before the cut.
func (b *Board) SortTasks(tasks []Task) []Task {
	sorted := slices.Clone(tasks)
	slices.SortStableFunc(sorted, func(x, y Task) int {
		return CompareWork(b.View(x), x.Priority, b.View(y), y.Priority)
	})
	return sorted
}

// CompareWork compares two tasks for SortTasks.
func CompareWork(a TaskView, aPriority TaskPriority, b TaskView, bPriority TaskPriority) int {
	rank := func(v TaskView) int {
		r := 3 * slices.Index(BoardStatuses(), v.Status)
		if v.Blocked {
			r++
		}
		if v.Verified {
			r += 2
		}
		return r
	}
	return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(aPriority.Rank(), bPriority.Rank()))
}
