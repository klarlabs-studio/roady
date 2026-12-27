package application

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/project"
)

// TaskBrief is the smallest useful statement of what an agent should be doing
// now: the active task, why it exists, what done means, and what it unblocks.
//
// It is meant to be pushed into an agent's context — at session start, after
// compaction, every few steps — rather than fetched on demand. Agents rarely
// call a recall tool on their own (in one 2026 harness study most runs never
// did), while re-showing the plan measurably improved plan adherence. So the
// brief is small enough to inject unconditionally.
type TaskBrief struct {
	Mode       string     `json:"mode"` // active | suggested | none
	Owner      string     `json:"owner,omitempty"`
	Task       *BriefTask `json:"task,omitempty"`
	AlsoActive []BriefRef `json:"also_active,omitempty"`
	Next       *BriefRef  `json:"next,omitempty"`
	Ready      int        `json:"ready"`
	Blocked    int        `json:"blocked"`
	// Triage is how many tasks wait for a decision.
	Triage     int                   `json:"triage"`
	PlanStatus string                `json:"plan_status,omitempty"`
	Remaining  int                   `json:"remaining"`
	Rules      []string              `json:"rules,omitempty"`
	LastCheck  *planning.CheckResult `json:"last_check,omitempty"`
	// Claim is the owner's lease on the active task, when there is one.
	Claim *planning.Lease `json:"claim,omitempty"`
	// NeedsDecision lists tasks agents reported they cannot do as specified.
	NeedsDecision []NeedsDecision `json:"needs_decision,omitempty"`
	// Decisions are the standing decisions that apply to the task.
	Decisions []BriefDecision `json:"decisions,omitempty"`
	// WaitsForPlan: the suggested task starts only once a person approves the
	// plan.
	WaitsForPlan bool `json:"waits_for_plan,omitempty"`
	// PlanHolds is how many open tasks start only once the plan is approved.
	PlanHolds int `json:"plan_holds,omitempty"`
	// Coordination says how far claims reach when it is not every checkout
	// (docs/coordination.md); empty otherwise.
	Coordination string `json:"coordination,omitempty"`
}

// BriefTask is the task the brief is about.
type BriefTask struct {
	ID        string           `json:"id"`
	Title     string           `json:"title"`
	Status    string           `json:"status"`
	Priority  string           `json:"priority,omitempty"`
	DueDate   planning.DueDate `json:"due_date,omitempty"`
	DueStatus string           `json:"due_status,omitempty"`
	Why       string           `json:"why,omitempty"`
	Source    string           `json:"source,omitempty"`
	Check     *planning.Check  `json:"check,omitempty"`
	DependsOn []BriefRef       `json:"depends_on,omitempty"`
	Unblocks  []string         `json:"unblocks,omitempty"`
	Labels    []string         `json:"labels,omitempty"`
}

// BriefRef names another task in the brief.
type BriefRef struct {
	ID        string           `json:"id"`
	Title     string           `json:"title,omitempty"`
	Status    string           `json:"status,omitempty"`
	DueDate   planning.DueDate `json:"due_date,omitempty"`
	DueStatus string           `json:"due_status,omitempty"`
}

// briefWhyLimit bounds the description so a brief stays within a small token
// budget however long the requirement text is.
const briefWhyLimit = 400

// Brief builds the brief for owner: their in-progress task if they have one,
// otherwise the ready task they should start next.
func (s *TaskService) Brief(ctx context.Context, owner string) (*TaskBrief, error) {
	return s.BriefWithDueOrder(ctx, owner, false)
}

// BriefWithDueOrder can put the earliest deadlines first among ready tasks.
func (s *TaskService) BriefWithDueOrder(ctx context.Context, owner string, sortDue bool) (*TaskBrief, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	plan, err := s.repo.LoadPlan()
	if err != nil {
		// Not "nothing to do": the plan is there and cannot be read.
		return nil, fmt.Errorf("load plan: %w", err)
	}
	if plan == nil {
		return &TaskBrief{Mode: "none", Owner: owner}, nil
	}
	// The brief is the claim heartbeat: it releases claims that ran out and
	// renews the ones the owner holds.
	_, _ = s.ReleaseExpiredClaims(owner)
	s.renewHeld(owner)
	state, _ := s.repo.LoadState()
	summaries, err := s.coordinator.GetTaskSummaries(ctx)
	if err != nil {
		return nil, err
	}

	brief := &TaskBrief{Owner: owner, PlanStatus: string(plan.ApprovalStatus)}
	var mine, ready []project.TaskSummary
	for _, sum := range summaries {
		switch {
		case sum.Status == planning.BoardInProgress && sameOwner(sum.Owner, owner):
			mine = append(mine, sum)
		case sum.IsUnlocked:
			ready = append(ready, sum)
		}
		if sum.IsBlocked {
			brief.Blocked++
		}
		if !sum.Status.Closed() {
			brief.Remaining++
			if sum.NeedsPlanApproval && sum.Status != planning.BoardInProgress && !plan.ApprovalStatus.IsApproved() {
				brief.PlanHolds++
			}
		}
	}
	brief.Ready = len(ready)
	brief.Triage = len(NewInbox(plan, state, false, time.Now()).Tasks)
	sortByPriority(mine)
	sortByPriority(ready)
	if sortDue {
		project.SortByDue(ready, time.Local)
	}
	if !plan.ApprovalStatus.IsApproved() {
		// What can start now goes before what waits for the approval.
		sort.SliceStable(ready, func(i, j int) bool { return !ready[i].NeedsPlanApproval && ready[j].NeedsPlanApproval })
	}

	var focus *project.TaskSummary
	switch {
	case len(mine) > 0:
		brief.Mode = "active"
		focus = &mine[0]
		for _, other := range mine[1:] {
			brief.AlsoActive = append(brief.AlsoActive, BriefRef{ID: other.ID, Title: other.Title})
		}
		if len(ready) > 0 {
			brief.Next = &BriefRef{ID: ready[0].ID, Title: ready[0].Title, DueDate: ready[0].DueDate, DueStatus: ready[0].DueStatus}
		}
	case len(ready) > 0:
		brief.Mode = "suggested"
		focus = &ready[0]
		if len(ready) > 1 {
			brief.Next = &BriefRef{ID: ready[1].ID, Title: ready[1].Title, DueDate: ready[1].DueDate, DueStatus: ready[1].DueStatus}
		}
	default:
		brief.Mode = "none"
	}

	if focus != nil {
		task, _ := findTask(plan, focus.ID)
		bt := &BriefTask{
			ID:        focus.ID,
			Title:     focus.Title,
			Status:    string(focus.Status),
			Priority:  string(focus.Priority),
			DueDate:   focus.DueDate,
			DueStatus: focus.DueStatus,
			Why:       truncateRunes(strings.TrimSpace(task.Description), briefWhyLimit),
			Check:     task.Check,
			Labels:    focus.Labels,
		}
		if !task.Source.IsZero() {
			bt.Source = fmt.Sprintf("%s:%d", task.Source.Doc, task.Source.Line)
		}
		status := map[string]string{}
		titles := map[string]string{}
		for _, sum := range summaries {
			status[sum.ID] = sum.View().Word()
			titles[sum.ID] = sum.Title
		}
		for _, dep := range task.DependsOn {
			bt.DependsOn = append(bt.DependsOn, BriefRef{ID: dep, Status: status[dep]})
		}
		for _, other := range plan.Tasks {
			for _, dep := range other.DependsOn {
				if dep == focus.ID {
					bt.Unblocks = append(bt.Unblocks, other.ID)
				}
			}
		}
		brief.Task = bt
		brief.Coordination = s.CoordinationNote()
		brief.WaitsForPlan = brief.Mode == "suggested" && focus.NeedsPlanApproval && !plan.ApprovalStatus.IsApproved()
		if sp, err := s.repo.LoadSpec(); err == nil {
			brief.Decisions = decisionsForTask(sp, task)
		}
		if state != nil {
			if last, ok := state.TaskStates[focus.ID].LastCheck(); ok {
				brief.LastCheck = &last
			}
			if brief.Mode == "active" {
				brief.Claim = state.TaskStates[focus.ID].Lease
			}
		}
		brief.Rules = []string{
			fmt.Sprintf("commit with [roady:%s] in the message, then `roady git sync`", focus.ID),
		}
		if task.Check != nil {
			brief.Rules = append(brief.Rules, fmt.Sprintf("prove it with `roady task check %s` before claiming done", focus.ID))
		}
		// The honest exit: without one, an agent facing impossible work
		// tends to bend the check instead of saying so.
		brief.Rules = append(brief.Rules, fmt.Sprintf("if it cannot be done as specified, say so: `roady task block %s --reason spec-conflict|cannot-complete -e \"why\"`, never weaken a check to pass", focus.ID))
	}
	brief.Rules = append(brief.Rules, "record new plans or tasks with `roady capture`, not in markdown files")
	brief.NeedsDecision = NeedsDecisions(state)
	return brief, nil
}

// Render formats the brief for injection into an agent's context.
func (b *TaskBrief) Render() string {
	out := b.render()
	if n := len(b.NeedsDecision); n > 0 {
		out += fmt.Sprintf("- %d task(s) wait on a person's decision (spec-conflict / cannot-complete); see `roady status`\n", n)
	}
	if b.Triage > 0 {
		out += fmt.Sprintf("- %d task(s) in triage wait for a decision; see `roady triage`\n", b.Triage)
	}
	return out
}

func (b *TaskBrief) render() string {
	var w strings.Builder
	switch b.Mode {
	case "none":
		w.WriteString("Roady: no task in progress and none ready.")
		if b.Remaining > 0 {
			fmt.Fprintf(&w, " %d task(s) remain, %d blocked; see `roady status`.", b.Remaining, b.Blocked)
		}
		if b.PlanHolds > 0 {
			fmt.Fprintf(&w, " The plan is %s: it must be approved before work on %d of them starts.", b.PlanStatus, b.PlanHolds)
		}
		w.WriteString("\n")
		for _, r := range b.Rules {
			fmt.Fprintf(&w, "- %s\n", r)
		}
		return w.String()
	case "active":
		w.WriteString("Roady — current task\n")
	default:
		if b.WaitsForPlan {
			fmt.Fprintf(&w, "Roady — no task in progress; this is next once a person approves the plan, which is %s (`roady plan approve`)\n", b.PlanStatus)
			break
		}
		w.WriteString("Roady — no task in progress; start this next (`roady task start " + b.Task.ID + "`)\n")
	}
	t := b.Task
	fmt.Fprintf(&w, "%s [%s", t.ID, t.Status)
	if t.Priority != "" {
		fmt.Fprintf(&w, ", %s", t.Priority)
	}
	fmt.Fprintf(&w, "] %s", t.Title)
	if labels := planning.FormatLabels(t.Labels); labels != "" {
		w.WriteString(" " + labels)
	}
	w.WriteString("\n")
	if label := t.DueDate.Label(t.DueStatus); label != "" {
		fmt.Fprintf(&w, "%s\n", label)
	}
	if t.Why != "" {
		fmt.Fprintf(&w, "Why: %s\n", t.Why)
	}
	if t.Source != "" {
		fmt.Fprintf(&w, "Source: %s\n", t.Source)
	}
	switch {
	case t.Check != nil && t.Check.Run != "":
		fmt.Fprintf(&w, "Done when: `%s` passes", t.Check.Run)
	case t.Check != nil:
		fmt.Fprintf(&w, "Done when: a person confirms — %s", t.Check.Manual)
	default:
		w.WriteString("Done when: no acceptance check defined")
	}
	if b.LastCheck != nil {
		verdict := "failed"
		if b.LastCheck.Passed {
			verdict = "passed"
		}
		at := b.LastCheck.Commit
		if len(at) > 8 {
			at = at[:8]
		}
		fmt.Fprintf(&w, " (last run %s at %s)", verdict, at)
	}
	w.WriteString("\n")
	if b.Claim != nil {
		fmt.Fprintf(&w, "Claim: yours until %s; roady next renews it\n", b.Claim.ExpiresAt.Local().Format("15:04"))
	}
	if b.Coordination != "" {
		fmt.Fprintf(&w, "Note: %s\n", b.Coordination)
	}
	for _, d := range b.Decisions {
		fmt.Fprintf(&w, "Decided: %s — %s (%s)\n", d.Title, d.Choice, d.ID)
	}
	if len(t.DependsOn) > 0 {
		parts := make([]string, 0, len(t.DependsOn))
		for _, d := range t.DependsOn {
			parts = append(parts, fmt.Sprintf("%s (%s)", d.ID, d.Status))
		}
		fmt.Fprintf(&w, "Depends on: %s\n", strings.Join(parts, ", "))
	}
	if len(t.Unblocks) > 0 {
		fmt.Fprintf(&w, "Unblocks: %s\n", strings.Join(t.Unblocks, ", "))
	}
	if len(b.AlsoActive) > 0 {
		ids := make([]string, 0, len(b.AlsoActive))
		for _, a := range b.AlsoActive {
			ids = append(ids, a.ID)
		}
		fmt.Fprintf(&w, "Also in progress for you: %s\n", strings.Join(ids, ", "))
	}
	if b.Next != nil {
		fmt.Fprintf(&w, "Then: %s — %s", b.Next.ID, b.Next.Title)
		if label := b.Next.DueDate.Label(b.Next.DueStatus); label != "" {
			fmt.Fprintf(&w, " — %s", label)
		}
		w.WriteByte('\n')
	}
	for _, r := range b.Rules {
		fmt.Fprintf(&w, "- %s\n", r)
	}
	return w.String()
}

func sameOwner(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

var priorityRank = map[planning.TaskPriority]int{"high": 0, "medium": 1, "": 2, "low": 3}

// sortByPriority orders by priority, keeping plan order within a priority.
func sortByPriority(tasks []project.TaskSummary) {
	sort.SliceStable(tasks, func(i, j int) bool {
		return priorityRank[tasks[i].Priority] < priorityRank[tasks[j].Priority]
	})
}

func truncateRunes(s string, n int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n-1]) + "…"
}
