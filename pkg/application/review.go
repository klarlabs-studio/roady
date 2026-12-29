package application

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/project"
)

// Submit puts the actor's finished work up for review. ref is the commit or
// pull request to read, if any.
func (s *TaskService) Submit(taskID, actor, ref string) error {
	ref = strings.TrimSpace(ref)
	if err := refusePrivateText(s.repo, actor, ref, s.claimOverride); err != nil {
		return err
	}
	holder := s.claimHolder(taskID)
	finisher, err := s.coordinator.SubmitTask(context.Background(), taskID, ref, s.finisher(actor))
	if err != nil {
		return s.mapCoordinatorError(err, "submit")
	}
	return s.audit.Log("task.transition", actor, s.withOverride(map[string]interface{}{
		"task_id":     taskID,
		"event":       "submit",
		"status":      string(planning.StatusBlocked),
		"kind":        string(planning.BlockReview),
		"reason":      ref,
		"evidence":    ref,
		"finished_by": finisher,
	}, actor, holder))
}

// Return hands a task in review back to who finished it, or with unclaimed to
// Todo for anybody.
func (s *TaskService) Return(taskID, actor, reason string, unclaimed bool) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return errors.New("say why the task is returned: whoever finished it has to know what is missing")
	}
	if err := refusePrivateText(s.repo, actor, reason); err != nil {
		return err
	}
	state, err := s.repo.LoadState()
	if err != nil {
		return err
	}
	review, inReview := state.Review(taskID)
	opt := project.ReturnOptions{Unclaimed: unclaimed, TTL: s.leaseTTL()}
	if inReview && !unclaimed {
		// Taking it back counts against the finisher's limit, as a start does.
		if s.policy != nil {
			if err := s.policy.ValidateTransitionForOwner(taskID, "start", review.By); err != nil {
				return fmt.Errorf("%s cannot take %s back: %w. Return it --unclaimed instead", review.By, taskID, err)
			}
		}
		// An unnamed agent's claim is told apart by session, and the one that
		// did the work is not known any more: bind none.
		if strings.EqualFold(review.By, actor) && !planning.IsAnonymousHolder(actor) {
			opt.Session = s.claimSession(actor)
		}
	}
	finisher, err := s.coordinator.ReturnTask(context.Background(), taskID, opt)
	if err != nil {
		return s.mapCoordinatorError(err, "return")
	}
	status := planning.StatusInProgress
	if unclaimed {
		status = planning.StatusPending
	}
	return s.audit.Log("task.transition", actor, map[string]interface{}{
		"task_id":     taskID,
		"event":       "return",
		"status":      string(status),
		"reason":      reason,
		"unclaimed":   unclaimed,
		"finished_by": finisher,
	})
}

// returnedBecause is why a task was last returned from review, "" when it was
// not, or has been submitted again since.
func (s *TaskService) returnedBecause(taskID string) string {
	events, err := s.repo.LoadEvents()
	if err != nil {
		return ""
	}
	why := ""
	for _, e := range events {
		if e.Action != "task.transition" || metaString(e.Metadata, "task_id") != taskID {
			continue
		}
		switch metaString(e.Metadata, "event") {
		case "return":
			why = fmt.Sprintf("%s (%s)", metaString(e.Metadata, "reason"), e.Actor)
		case "submit", "complete":
			why = ""
		}
	}
	return why
}
