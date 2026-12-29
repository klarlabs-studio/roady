package planning

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// BlockReview marks finished work that waits to be read: the board shows the
// task as in review. It is stored as a block, which an older roady knows: it
// does not offer the task, starts and completes nothing, and keeps who and
// what. Only submitting a task sets it (ParseBlockKind refuses the word).
//
// By is who finished the work, Detail the commit or pull request to read.
const BlockReview BlockKind = "review"

// Review returns the record of a task in review.
func (s *ExecutionState) Review(taskID string) (Block, bool) {
	r, ok := s.TaskStates[taskID]
	if !ok || r.Status != StatusBlocked || r.Block == nil || r.Block.Kind != BlockReview {
		return Block{}, false
	}
	return *r.Block, true
}

// InReviewError refuses a move that does not apply to a task in review.
type InReviewError struct{ TaskID string }

func (e *InReviewError) Error() string {
	return fmt.Sprintf("%s is in review: `roady task complete %s` takes it as done, `roady task return %s --reason \"...\"` hands it back",
		e.TaskID, e.TaskID, e.TaskID)
}

// A return is noted in the task's evidence: state.json is what every worktree
// shares, and every release keeps evidence through every move of a task.
const returnPrefix = "Returned from review at "

// A reopening is noted the same way, so that the mark of the work that was
// reopened does not complete the task again.
const reopenPrefix = "Reopened at "

// IsReturnNote reports whether text reads as the note of a return.
func IsReturnNote(text string) bool {
	return strings.HasPrefix(strings.TrimSpace(text), returnPrefix)
}

// IsSentBackNote reports whether text reads as the note of a return or of a
// reopening. Nobody else writes such a note.
func IsSentBackNote(text string) bool {
	return IsReturnNote(text) || strings.HasPrefix(strings.TrimSpace(text), reopenPrefix)
}

// Reopen puts a finished task back to pending and notes when.
func (s *ExecutionState) Reopen(taskID string, at time.Time) {
	s.SetTaskStatus(taskID, StatusPending)
	s.AddEvidence(taskID, reopenPrefix+at.UTC().Format(time.RFC3339Nano))
}

// LinkedBeforeReopen reports whether evidence was recorded before a
// reopening: it belongs to the work that was reopened.
func (r TaskResult) LinkedBeforeReopen(evidence string) bool {
	at := slices.Index(r.Evidence, evidence)
	return at >= 0 && slices.ContainsFunc(r.Evidence[at+1:], func(e string) bool { return strings.HasPrefix(e, reopenPrefix) })
}

// LastReopen is when the task was last reopened.
func (r TaskResult) LastReopen() (at time.Time, ok bool) {
	for _, e := range r.Evidence {
		if stamp, is := strings.CutPrefix(e, reopenPrefix); is {
			if t, err := time.Parse(time.RFC3339Nano, stamp); err == nil && t.After(at) {
				at, ok = t, true
			}
		}
	}
	return at, ok
}

// ReturnNote is the evidence of a return.
func ReturnNote(at time.Time, by, reason string) string {
	return fmt.Sprintf("%s%s by %s: %s", returnPrefix, at.UTC().Format(time.RFC3339Nano), by, strings.Join(strings.Fields(reason), " "))
}

// LastReturn is when the task was last returned from review, by whom and why.
func (r TaskResult) LastReturn() (at time.Time, by, reason string, ok bool) {
	for _, e := range r.Evidence {
		rest, is := strings.CutPrefix(e, returnPrefix)
		if !is {
			continue
		}
		stamp, rest, _ := strings.Cut(rest, " by ")
		if t, err := time.Parse(time.RFC3339Nano, stamp); err == nil && t.After(at) {
			at, ok = t, true
			by, reason, _ = strings.Cut(rest, ": ") // a name may hold a colon
		}
	}
	return at, by, reason, ok
}
