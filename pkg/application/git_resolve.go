package application

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// ResolveOptions say how to settle a stopped git merge.
type ResolveOptions struct {
	// Prefer settles what both sides changed differently; empty leaves it to
	// the caller.
	Prefer planning.MergeSide
	DryRun bool
	Actor  string
}

// ResolveResult says what became of the project's files in a stopped merge.
type ResolveResult struct {
	// Resolved files are written and staged; with DryRun, or when Applied is
	// false, they would be.
	Resolved []string `json:"resolved"`
	Applied  bool     `json:"applied"`
	// Conflicts are what both sides changed differently. Nothing is written
	// while one is open.
	Conflicts []planning.MergeConflict `json:"conflicts,omitempty"`
	// Reopened are tasks one side had finished with a check that lost.
	Reopened []string `json:"reopened,omitempty"`
	// Others are unmerged files a person has to look at.
	Others       []string `json:"others,omitempty"`
	PlanApproval string   `json:"plan_approval,omitempty"`
}

// mergeRepo is a repository in git whose files a merge can stop on.
type mergeRepo interface {
	ReadUnmerged() (*storage.Unmerged, error)
	WriteMergedPlan(*planning.Plan) error
	LoadProjects() (*planning.ProjectCatalog, error)
	WriteMergedProjects(*planning.ProjectCatalog) error
	Snapshot() (undo func(ownState bool) error, err error)
	WriteMergedLog([]byte) error
	StageMerged(names []string) error
	Unstaged(name string) (bool, error)
}

// Resolve merges the project's files after a git merge stopped on them: by
// task and field, not by line. Everything is worked out before the first file
// is written.
func (s *GitService) Resolve(opts ResolveOptions) (*ResolveResult, error) {
	repo, ok := s.repo.(mergeRepo)
	if !ok {
		return nil, errors.New("this project is not stored in files")
	}
	side, err := planning.ParseMergeSide(string(opts.Prefer))
	if err != nil {
		return nil, err
	}
	opts.Prefer = side
	var result *ResolveResult
	err = withIntentLock(s.repo, func() error {
		m := merge{repo: repo, files: s.repo, prefer: opts.Prefer}
		if err := m.read(); err != nil {
			return err
		}
		result = &m.result
		if len(m.un.Files) == 0 || opts.DryRun || (len(m.result.Conflicts) > 0 && opts.Prefer == "") {
			return nil
		}
		if err := m.write(s.taskSvc.audit, opts.Actor); err != nil {
			return err
		}
		m.result.Applied = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// merge is one run of Resolve.
type merge struct {
	repo   mergeRepo
	files  domain.Repository
	prefer planning.MergeSide
	un     *storage.Unmerged
	// plan and state are the merged ones, or the project's when git does not
	// say from what they came. What git merged by itself is merged again: it
	// compares lines, and knows neither approvals nor the shared state. They
	// are written when they are not what is there.
	plan                  *planning.Plan
	state                 *planning.ExecutionState
	writePlan, writeState bool
	projects              *planning.ProjectCatalog
	// before is the state the merge started from.
	before *planning.ExecutionState
	result ResolveResult
}

func (m *merge) stoppedOn(names ...string) bool {
	return slices.ContainsFunc(names, func(n string) bool { return slices.Contains(m.un.Files, n) })
}

// read works out the merged plan and state, and what is in dispute.
func (m *merge) read() (err error) {
	if m.un, err = m.repo.ReadUnmerged(); err != nil {
		return err
	}
	slices.Sort(m.un.Files)
	slices.Sort(m.un.Others)
	m.result = ResolveResult{Resolved: m.un.Files, Others: m.un.Others}
	if len(m.un.Files) == 0 {
		return nil
	}
	var conflicts []planning.MergeConflict
	m.writePlan, m.writeState = m.stoppedOn(storage.PlanFile, storage.TasksFile), m.stoppedOn(storage.StateFile)
	if !m.writePlan {
		if m.plan, err = m.files.LoadPlan(); err != nil {
			return err
		}
	}
	if m.un.Plan != nil {
		if err := planning.CheckSides(m.un.Plan.Ours, m.un.Plan.Theirs); err != nil {
			return err
		}
		there := m.plan
		m.plan, conflicts = planning.MergePlans(m.un.Plan.Base, m.un.Plan.Ours, m.un.Plan.Theirs, m.prefer)
		m.writePlan = m.writePlan || !samePlan(there, m.plan)
	}
	// With a conflict open this is not the plan it will be.
	if m.plan != nil && (len(conflicts) == 0 || m.prefer != "") {
		if err := m.plan.CheckMerged(); err != nil {
			return fmt.Errorf("the merged plan would not hold: %w; settle it on one of the branches and merge again", err)
		}
	}
	m.result.Conflicts = append(m.result.Conflicts, conflicts...)
	if m.plan != nil {
		m.result.PlanApproval = string(m.plan.ApprovalStatus)
	}
	if m.un.State == nil {
		var missing *planning.StateMissingError
		if m.state, err = m.files.LoadState(); errors.As(err, &missing) {
			m.state = nil // for `roady state rebuild` to bring back
		} else if err != nil {
			return err
		}
		if m.state != nil {
			before := *m.state
			before.TaskStates = maps.Clone(m.state.TaskStates)
			m.before = &before
		}
	} else {
		m.mergeStates()
	}
	m.finishedWork()
	if err := m.mergeProjects(); err != nil {
		return err
	}
	// The decisions that came with the plan need their markers.
	if m.state != nil && m.state.MarkUndecided(m.plan) {
		m.writeState = true
	}
	m.result.Resolved = m.toWrite()
	return nil
}

func (m *merge) mergeProjects() error {
	sides := m.un.Projects
	if sides == nil {
		return nil
	}
	c, conflicts := planning.MergeProjects(sides.Base, sides.Ours, sides.Theirs, m.prefer)
	m.result.Conflicts = append(m.result.Conflicts, conflicts...)
	if len(m.result.Conflicts) > 0 && m.prefer == "" {
		return nil
	}
	if err := c.Check(); err != nil {
		return fmt.Errorf("the merged %s would not hold: %w; settle it on one of the branches and merge again", storage.ProjectsFile, err)
	}
	if !m.stoppedOn(storage.ProjectsFile) {
		there, err := m.repo.LoadProjects()
		if err == nil && sameJSON(there, c) {
			return nil
		}
	}
	m.projects = c
	return nil
}

// toWrite names the files git stopped on and those that change with them.
func (m *merge) toWrite() []string {
	names := slices.Clone(m.un.Files)
	if m.writePlan {
		names = append(names, storage.PlanFile)
		if storage.HasTaskExtras(m.plan) {
			names = append(names, storage.TasksFile)
		}
	}
	if m.writeState && m.state != nil {
		names = append(names, storage.StateFile)
	}
	if m.projects != nil {
		names = append(names, storage.ProjectsFile)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// samePlan compares what a merge can change, and not when it was written.
func samePlan(a, b *planning.Plan) bool {
	return a != nil && a.ID == b.ID && a.SpecID == b.SpecID && a.ApprovalStatus == b.ApprovalStatus &&
		sameJSON(a.Tasks, b.Tasks) && sameJSON(a.LabelSet, b.LabelSet)
}

// mergeStates merges the state. A task both sides worked on is a conflict: the
// log can be behind either of them, so it does not settle one.
func (m *merge) mergeStates() {
	sides := *m.un.State
	if m.un.SharedState {
		base, theirs := m.plan, m.plan
		if m.un.Plan != nil {
			base, theirs = m.un.Plan.Base, m.un.Plan.Theirs
		}
		sides.Base, sides.Theirs = ofItsPlan(sides.Base, base), ofItsPlan(sides.Theirs, theirs)
	}
	state, conflicts := planning.MergeStates(sides.Base, sides.Ours, sides.Theirs, m.prefer)
	if m.un.SharedState {
		keepOtherTasks(state, sides.Ours, m.plan)
	}
	// SaveState compares with the file it replaces, which is ours.
	state.Version = sides.Ours.Version
	m.state, m.before = state, sides.Ours
	m.result.Conflicts = append(m.result.Conflicts, conflicts...)
	// Also when only their side differs: git may have put that into the checkout.
	for _, side := range []*planning.ExecutionState{sides.Ours, sides.Theirs} {
		m.writeState = m.writeState || state.ProjectID != side.ProjectID || !sameJSON(state.TaskStates, side.TaskStates)
	}
}

// ofItsPlan is a side's state without the tasks its plan does not have. A
// state file says nothing about those: it has them or not by the release that
// wrote it.
func ofItsPlan(s *planning.ExecutionState, p *planning.Plan) *planning.ExecutionState {
	if s == nil || p == nil {
		return s
	}
	out := *s
	out.TaskStates = maps.Clone(s.TaskStates)
	maps.DeleteFunc(out.TaskStates, func(id string, _ planning.TaskResult) bool { return taskIndex(p, id) < 0 })
	return &out
}

// keepOtherTasks keeps in the shared state what belongs to no task of the
// merged plan: another worktree or branch may have it.
func keepOtherTasks(merged, shared *planning.ExecutionState, p *planning.Plan) {
	for id, r := range shared.TaskStates {
		if _, kept := merged.TaskStates[id]; !kept && (p == nil || taskIndex(p, id) < 0) {
			merged.TaskStates[id] = r
		}
	}
}

// finishedWork keeps "done" honest: a task one side finished is not done with a
// check the other side changed. With a side preferred its check counts, and a
// task that did not pass it is open again.
func (m *merge) finishedWork() {
	if m.plan == nil || m.state == nil {
		return
	}
	// Whoever settled the plan by hand has settled the checks, but not what passed.
	ours, theirs := planning.MergedSide{Plan: m.plan}, planning.MergedSide{Plan: m.plan}
	if m.un.Plan != nil {
		ours.Plan, theirs.Plan = m.un.Plan.Ours, m.un.Plan.Theirs
	}
	if m.un.State != nil {
		ours.State, theirs.State = m.un.State.Ours, m.un.State.Theirs
	}
	conflicts := planning.FinishedWithAnotherCheck(m.plan, m.state, ours, theirs)
	m.result.Conflicts = append(m.result.Conflicts, conflicts...)
	if len(conflicts) == 0 || m.prefer == "" {
		return
	}
	side := ours
	if m.prefer == planning.MergeTheirs {
		side = theirs
	}
	m.writePlan = true
	for _, c := range conflicts {
		i, from := taskIndex(m.plan, c.Item), taskIndex(side.Plan, c.Item)
		if from >= 0 {
			m.plan.Tasks[i].Check = side.Plan.Tasks[from].Check
		}
	}
	for _, c := range planning.FinishedWithAnotherCheck(m.plan, m.state, ours, theirs) {
		m.state.Reopen(c.Item, time.Now())
		m.result.Reopened = append(m.result.Reopened, c.Item)
		m.writeState = true
	}
}

// write saves the result and stages it. When a step fails the files are put
// back with their conflicts, so the merge can run again. The state goes first:
// it is the one write that can lose against another process.
func (m *merge) write(audit domain.AuditLogger, actor string) error {
	undo, err := m.repo.Snapshot()
	if err != nil {
		return err
	}
	// The log gets a line in any case. One with changes of its own is left for
	// whoever made them.
	stopped := m.stoppedOn(storage.EventsFile)
	changed, err := m.repo.Unstaged(storage.EventsFile)
	if err != nil {
		return err
	}
	version := 0
	if m.state != nil {
		version = m.state.Version
	}
	if err := m.writeFiles(); err != nil {
		var stateErr error
		saved := m.state != nil && m.state.Version != version
		if saved {
			// The worktrees share it, so it must not keep a merge that did not
			// happen. Another process that has changed it since goes first.
			m.before.Version = m.state.Version
			stateErr = m.files.SaveState(m.before)
		}
		return errors.Join(fmt.Errorf("the merge is not finished, run it again: %w", err), stateErr, undo(saved && stateErr == nil))
	}
	// Only now: the log must not tell of a merge that did not happen.
	err = m.record(audit, actor)
	if err == nil && (stopped || !changed) {
		err = m.repo.StageMerged([]string{storage.EventsFile})
	}
	if err != nil {
		return fmt.Errorf("the files are merged and staged, but the audit log is not complete: %w", err)
	}
	return nil
}

func (m *merge) writeFiles() error {
	var written []string
	if m.state != nil && m.writeState {
		if err := m.files.SaveState(m.state); err != nil {
			return fmt.Errorf("save state: %w", err)
		}
		written = append(written, storage.StateFile)
	}
	if m.stoppedOn(storage.EventsFile) {
		if err := m.repo.WriteMergedLog(m.un.Log); err != nil {
			return fmt.Errorf("write %s: %w", storage.EventsFile, err)
		}
		written = append(written, storage.EventsFile)
	}
	if m.writePlan {
		if err := m.repo.WriteMergedPlan(m.plan); err != nil {
			return fmt.Errorf("write the plan: %w", err)
		}
		written = append(written, storage.PlanFile, storage.TasksFile)
	}
	if m.projects != nil {
		if err := m.repo.WriteMergedProjects(m.projects); err != nil {
			return fmt.Errorf("write %s: %w", storage.ProjectsFile, err)
		}
		written = append(written, storage.ProjectsFile)
	}
	if len(written) == 0 {
		return nil
	}
	return m.repo.StageMerged(written)
}

func (m *merge) record(audit domain.AuditLogger, actor string) error {
	for _, id := range m.result.Reopened {
		// As an event of the task, so that a rebuild of the state knows it too.
		if err := audit.Log("task.transition", actor, map[string]any{
			"task_id": id, "event": "reopen", "status": string(planning.StatusPending), "reason": "its check changed in a merge",
		}); err != nil {
			return err
		}
	}
	return audit.Log("git.merge_resolved", actor, map[string]any{
		"files": m.result.Resolved, "prefer": string(m.prefer), "conflicts": len(m.result.Conflicts), "reopened": m.result.Reopened,
	})
}
