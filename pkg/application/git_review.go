package application

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain/drift"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// A mark completes a task only when the work is merged: its marked commit is
// reachable from the default branch. A commit on a branch still to be read
// links, and the task stays as it is.

// defaultBranchSetting is the git setting that names the default branch where
// origin/HEAD does not, or should not. It is no key of policy.yaml: an older
// roady that does not know a key there reads none of the policy.
const defaultBranchSetting = "roady.defaultBranch"

// mergeGate is what git sync knows about merging for one scan.
type mergeGate struct {
	// branch names the default branch; ref is its full name, so that no tag
	// or other ref of the same short name stands in for it.
	branch, ref string
	// err says why nothing counts as merged.
	err error
	// unmerged are the tasks that a commit outside the default branch marks.
	unmerged map[string]bool
}

func (s *GitService) review(taskID string) (planning.Block, bool) {
	state, err := s.repo.LoadState()
	if err != nil || state == nil {
		return planning.Block{}, false
	}
	return state.Review(taskID)
}

func (s *GitService) inReview(taskID string) bool {
	_, ok := s.review(taskID)
	return ok
}

// mergedBefore reports whether branch already had hash at the time at: whether
// the newest commit of its own line from before then reaches it. A squash, a
// merge or a rebase made later is newer than that; a fast-forward keeps the
// old dates and reads as merged before, so the task waits for `task complete`.
func (s *GitService) mergedBefore(hash, branch string, at time.Time) (bool, error) {
	out, err := runGitIn(s.root, "rev-list", "--first-parent", "-1", "--before="+at.Format(time.RFC3339), branch, "--")
	if err != nil {
		return false, fmt.Errorf("git could not read the history of %s: %w", branch, err)
	}
	if tip := strings.TrimSpace(out); tip != "" {
		return s.merged(hash, tip)
	}
	return false, nil
}

// unknown reports that the plan was read and has no such task. A plan that
// cannot be read says nothing, so the merge gate still applies.
func (s *GitService) unknown(taskID string) bool {
	plan, err := s.repo.LoadPlan()
	if err != nil || plan == nil {
		return false
	}
	_, ok := findTask(plan, taskID)
	return !ok
}

// finished reports whether there is nothing left to complete.
func (s *GitService) finished(taskID string) bool {
	state, err := s.repo.LoadState()
	return err == nil && state != nil && state.GetTaskStatus(taskID).IsComplete()
}

// mergeGate looks at the scanned commits, unless no mark could complete a task.
func (s *GitService) mergeGate(commits []drift.Commit) mergeGate {
	gate := mergeGate{unmerged: map[string]bool{}}
	waiting := false
	for _, c := range commits {
		for _, id := range markedTasks(c) {
			waiting = waiting || (!s.unknown(id) && !s.finished(id))
		}
	}
	if !waiting {
		return gate
	}
	if gate.branch, gate.ref, gate.err = s.defaultBranch(); gate.err != nil {
		return gate
	}
	for _, c := range commits {
		ids := markedTasks(c)
		if len(ids) == 0 {
			continue
		}
		merged, err := s.merged(c.Hash, gate.ref)
		if err != nil {
			gate.err = err
		}
		for _, id := range ids {
			gate.unmerged[id] = gate.unmerged[id] || (!merged && !s.stale(id, c.Hash))
		}
	}
	return gate
}

// holds says why no mark completes the task yet; "" when one may. stale is the
// answer where the gate was not looked at, as the task has changed since.
func (g mergeGate) holds(taskID, stale string) string {
	switch {
	case g.err != nil:
		return g.err.Error()
	case g.ref == "":
		return stale + "; run `roady git sync` again"
	case g.unmerged[taskID]:
		return "work with its mark is not merged into " + g.branch
	}
	return ""
}

// defaultBranch is the branch set for the repository, or what origin/HEAD
// points at, by name and by full ref. It is never guessed.
func (s *GitService) defaultBranch() (name, ref string, err error) {
	if out, cfgErr := runGitIn(s.root, "config", "--get", defaultBranchSetting); cfgErr == nil && strings.TrimSpace(out) != "" {
		name = strings.TrimSpace(out)
		ref, err = s.branchRef(name)
		if err != nil {
			return "", "", fmt.Errorf("the default branch %q, named by git config %s, %w", name, defaultBranchSetting, err)
		}
		return name, ref, nil
	}
	out, err := runGitIn(s.root, "symbolic-ref", "--quiet", "refs/remotes/origin/HEAD")
	if err != nil {
		return "", "", fmt.Errorf("the default branch is unknown: set origin/HEAD (`git remote set-head origin --auto`) or `git config %s <branch>`", defaultBranchSetting)
	}
	ref = strings.TrimSpace(out)
	name = strings.TrimPrefix(ref, "refs/remotes/")
	if _, err := resolveCommit(s.root, ref); err != nil {
		return "", "", fmt.Errorf("the default branch %q, named by origin/HEAD, is not here", name)
	}
	return name, ref, nil
}

// branchRef is the full name of the one branch, local or remote, that name
// means; a full name is taken as it is.
func (s *GitService) branchRef(name string) (string, error) {
	candidates := []string{"refs/heads/" + name, "refs/remotes/" + name}
	if strings.HasPrefix(name, "refs/heads/") || strings.HasPrefix(name, "refs/remotes/") {
		candidates = []string{name}
	}
	var found []string
	for _, ref := range candidates {
		if _, err := resolveCommit(s.root, ref); err == nil {
			found = append(found, ref)
		}
	}
	switch len(found) {
	case 0:
		return "", errors.New("is not here")
	case 1:
		return found[0], nil
	}
	return "", fmt.Errorf("names two branches: set %s", strings.Join(found, " or "))
}

// merged reports whether hash is reachable from branch.
func (s *GitService) merged(hash, branch string) (bool, error) {
	_, err := runGitIn(s.root, "merge-base", "--is-ancestor", hash, branch)
	var exit *exec.ExitError
	switch {
	case err == nil:
		return true, nil
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		return false, nil
	}
	return false, fmt.Errorf("git could not tell whether %s is merged into %s: %w", hash[:8], branch, err)
}

// sentBack says why hash must not complete the task: a reader returned it, or
// it was reopened, and the commit is no newer than that or was linked before
// the reopening. Where that cannot be told, it says so. "" when the commit may
// complete it.
func (s *GitService) sentBack(taskID, hash string) string {
	why, _ := s.age(taskID, hash)
	return why
}

// stale reports that hash is known to be of work that was returned or
// reopened. Not being able to tell is no such knowledge.
func (s *GitService) stale(taskID, hash string) bool {
	_, old := s.age(taskID, hash)
	return old
}

// age is why sentBack refuses hash, and whether the commit is known to be old.
func (s *GitService) age(taskID, hash string) (why string, old bool) {
	state, err := s.repo.LoadState()
	if err != nil {
		return "could not tell whether it was returned from review or reopened: " + err.Error(), false
	}
	if state == nil {
		return "", false
	}
	// A commit's date is what its author's clock said; the order of the
	// evidence is what roady saw.
	if state.TaskStates[taskID].LinkedBeforeReopen("Commit: " + hash) {
		return fmt.Sprintf("it was reopened after %s was linked", hash[:8]), true
	}
	since, how := sentBackAt(state.TaskStates[taskID])
	if how == "" {
		return "", false
	}
	out, err := runGitIn(s.root, "show", "-s", "--format=%cI", hash, "--")
	if err != nil {
		return fmt.Sprintf("could not read the date of %s: %v", hash[:8], err), false
	}
	at, err := time.Parse(time.RFC3339, strings.TrimSpace(out))
	if err != nil {
		return fmt.Sprintf("could not read the date of %s: %v", hash[:8], err), false
	}
	if at.After(since) {
		return "", false
	}
	return fmt.Sprintf("it was %s after %s was committed", how, hash[:8]), true
}

// sentBackAt is when the task last went back to be worked on again, and how;
// how is "" for a task that never did.
func sentBackAt(r planning.TaskResult) (at time.Time, how string) {
	if returned, _, _, ok := r.LastReturn(); ok {
		at, how = returned, "returned from review"
	}
	if reopened, ok := r.LastReopen(); ok && reopened.After(at) {
		at, how = reopened, "reopened"
	}
	return at, how
}

// syncReviewed applies a mark to a task in review and says in one line what
// happened.
func (s *GitService) syncReviewed(taskID, hash string, gate mergeGate) string {
	if err := s.recordEvidence(taskID, hash, "git-automation", "git-sync"); err != nil {
		return fmt.Sprintf("Task %s: in review; %s could not be linked: %v", taskID, hash[:8], err)
	}
	wait := func(why string) string {
		return fmt.Sprintf("Task %s: in review; linked %s, not completed: %s", taskID, hash[:8], why)
	}
	if why := gate.holds(taskID, "it was submitted while sync ran"); why != "" {
		return wait(why)
	}
	// An earlier part of the work, merged before, says nothing about what
	// was submitted.
	if why := s.sentBack(taskID, hash); why != "" {
		return wait(why)
	}
	review, ok := s.review(taskID)
	if !ok || review.At.IsZero() {
		return wait("its submission cannot be read")
	}
	if old, err := s.mergedBefore(hash, gate.ref, review.At); err != nil {
		return wait(err.Error())
	} else if old {
		return wait("it was merged before the task was submitted; `roady task complete` takes it as done")
	}
	if err := s.taskSvc.completingMerged(review.At).TransitionTask(taskID, "complete", "git-automation", ""); err != nil {
		return wait(err.Error())
	}
	return fmt.Sprintf("Task %s: completed via %s (merged into %s)", taskID, hash[:8], gate.branch)
}

// syncHeld links the commit to a task the gate holds back, and says why.
func (s *GitService) syncHeld(taskID, hash, why string) string {
	if err := s.recordEvidence(taskID, hash, "git-automation", "git-sync"); err != nil {
		return fmt.Sprintf("Task %s: not completed: %s; %s could not be linked: %v", taskID, why, hash[:8], err)
	}
	return fmt.Sprintf("Task %s: linked %s, not completed: %s", taskID, hash[:8], why)
}
