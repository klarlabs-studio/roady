package planning

import "fmt"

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
