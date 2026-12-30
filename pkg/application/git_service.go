package application

import (
	"fmt"
	"slices"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/drift"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

type GitService struct {
	repo    domain.Repository
	root    string
	taskSvc *TaskService
}

// NewGitService needs the folder of the project: its commits are the ones that
// count, wherever roady was started. "" is the current folder.
func NewGitService(repo domain.Repository, root string, taskSvc *TaskService) *GitService {
	return &GitService{repo: repo, root: root, taskSvc: taskSvc}
}

// SyncMarkers scans the last n commits for [roady:task-id] markers and
// completes the tasks whose marked work is merged.
func (s *GitService) SyncMarkers(n int) ([]string, error) {
	// Validate input bounds to prevent abuse
	if n < 1 {
		n = 1
	}
	if n > 1000 {
		n = 1000 // Cap at reasonable maximum
	}

	out, err := runGitIn(s.root, append(drift.CommitLogArgs(), "-n", fmt.Sprintf("%d", n))...)
	if err != nil {
		return nil, fmt.Errorf("failed to read git log: %w", err)
	}

	results := []string{}
	commits := drift.ParseCommitLog(out)
	gate := s.mergeGate(commits)
	// Oldest first, so a task is completed before the ones that wait for it.
	for _, commit := range slices.Backward(commits) {
		// A commit may name several tasks; each is completed.
		for _, id := range markedTasks(commit) {
			results = append(results, s.syncMark(id, commit.Hash, gate))
		}
		results = append(results, ignoredMarks(commit)...)
	}
	if plan, err := s.repo.LoadPlan(); err == nil {
		titles := plan.Titles()
		for i := range results {
			results[i] = planning.Annotate(results[i], titles)
		}
	}
	return results, nil
}

// syncMark applies one mark of a commit to its task, and says what happened.
func (s *GitService) syncMark(taskID, hash string, gate mergeGate) string {
	if s.inReview(taskID) {
		return s.syncReviewed(taskID, hash, gate)
	}
	// A finished task only gets the commit as evidence. It must not reach
	// syncTask, which would complete it if it were reopened meanwhile.
	if s.finished(taskID) {
		return s.syncFinished(taskID, hash)
	}
	if why := s.sentBack(taskID, hash); why != "" {
		return fmt.Sprintf("Task %s: not completed: %s", taskID, why)
	}
	if s.unknown(taskID) {
		return fmt.Sprintf("Task %s: skip (not in the plan)", taskID)
	}
	if why := gate.holds(taskID, "it changed while sync ran"); why != "" {
		return s.syncHeld(taskID, hash, why)
	}
	return s.syncTask(taskID, hash)
}

// markedTasks returns the tasks a commit's marks name, in order. A repeat is
// kept, as the second one can start what the first could not.
func markedTasks(commit drift.Commit) []string {
	var ids []string
	for _, mark := range commit.Marks() {
		if mark.Ignored == "" {
			ids = append(ids, mark.Task)
		}
	}
	return ids
}

// ignoredMarks says, once per task, why a mark the commit holds does not count.
// A task the commit also marks properly needs no word.
func ignoredMarks(commit drift.Commit) []string {
	said := map[string]bool{}
	for _, id := range markedTasks(commit) {
		said[id] = true
	}
	var lines []string
	for _, mark := range commit.Marks() {
		if said[mark.Task] {
			continue
		}
		said[mark.Task] = true
		lines = append(lines, fmt.Sprintf("Task %s: the mark in commit %s does not count: %s", mark.Task, commit.Hash[:8], mark.Ignored))
	}
	return lines
}

// syncTask applies one marker: it links the commit to a finished task, or
// starts (when never started) and completes an open one, and says which.
func (s *GitService) syncTask(taskID, hash string) string {
	// A task completed before its commit existed still needs the commit as
	// evidence: skipping it left completed work with no linked commit, which
	// verify_requires_evidence then refused.
	if s.finished(taskID) {
		return s.syncFinished(taskID, hash)
	}

	// A commit naming a task nobody started is still the work: start it first
	// rather than skip it. Dependencies, approval and claims guard the start as
	// they would any other.
	started := false
	if st := s.statusOf(taskID); st == string(planning.StatusPending) {
		if err := s.taskSvc.TransitionTask(taskID, "start", "git-automation", ""); err != nil {
			return fmt.Sprintf("Task %s: skip (never started, and cannot start: %v)", taskID, err)
		}
		started = true
	}
	err := s.taskSvc.TransitionTask(taskID, "complete", "git-automation", "Commit: "+hash)
	switch {
	case err != nil:
		return fmt.Sprintf("Task %s: skip (%v)", taskID, err)
	case started:
		return fmt.Sprintf("Task %s: started and completed via %s (it was never started)", taskID, hash[:8])
	default:
		return fmt.Sprintf("Task %s: completed via %s", taskID, hash[:8])
	}
}

// syncFinished links the commit to a finished task and never moves it.
func (s *GitService) syncFinished(taskID, hash string) string {
	linked, done := s.linkCommitToFinishedTask(taskID, hash)
	switch {
	case !done:
		return fmt.Sprintf("Task %s: %s could not be linked; run `roady git sync` again", taskID, hash[:8])
	case linked:
		return fmt.Sprintf("Task %s: linked %s as evidence (already %s)", taskID, hash[:8], s.statusOf(taskID))
	}
	return fmt.Sprintf("Task %s: %s already linked", taskID, hash[:8])
}

// linkCommitToFinishedTask records hash as evidence on a task that is already
// done or verified. done reports whether the task was finished (so the caller
// should not try to complete it); linked reports whether evidence was added,
// false when this commit was already recorded.
func (s *GitService) linkCommitToFinishedTask(taskID, hash string) (linked, done bool) {
	state, err := s.repo.LoadState()
	if err != nil || state == nil {
		return false, false
	}
	result, ok := state.TaskStates[taskID]
	if !ok || (result.Status != planning.StatusDone && result.Status != planning.StatusVerified) {
		return false, false
	}
	evidence := "Commit: " + hash
	for _, e := range result.Evidence {
		if e == evidence {
			return false, true
		}
	}
	state.AddEvidence(taskID, evidence)
	if err := s.repo.SaveState(state); err != nil {
		return false, false
	}
	if s.taskSvc != nil && s.taskSvc.audit != nil {
		_ = s.taskSvc.audit.Log("task.evidence", "git-automation", map[string]any{
			"task_id":  taskID,
			"evidence": evidence,
		})
	}
	return true, true
}

func (s *GitService) statusOf(taskID string) string {
	state, err := s.repo.LoadState()
	if err != nil || state == nil {
		return "finished"
	}
	return string(state.GetTaskStatus(taskID))
}
