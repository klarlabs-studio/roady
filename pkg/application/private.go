package application

import (
	"fmt"
	"strings"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// isPrivate reports whether repo holds a project's private tasks. What is
// written there does not reach git, so it may name them.
func isPrivate(repo domain.Repository) bool {
	p, ok := repo.(interface{ IsPrivate() bool })
	return ok && p.IsPrivate()
}

// refuseUnknownPrivateIDs stops a capture that names, as a task, an id of the
// private kind that the plan being written does not have. It is somebody's
// private task, whether that still exists or not, and the words that come with
// it are that task's.
func refuseUnknownPrivateIDs(tasks []CaptureTask, assignment *ProjectAssignmentEdit, plan *planning.Plan) error {
	var named []string
	made := map[string]bool{} // by roady, for this call: add and split parts
	for _, ct := range tasks {
		if ct.generated {
			made[ct.ID] = true
		} else {
			named = append(named, ct.ID)
		}
		if ct.DependsOn != nil {
			named = append(named, *ct.DependsOn...)
		}
	}
	if assignment != nil {
		named = append(named, assignment.Task)
	}
	for _, id := range named {
		id = strings.TrimSpace(id)
		if made[id] || planning.RefusePrivateText(id) == nil {
			continue
		}
		if _, ok := findTask(orEmptyPlan(plan), id); !ok {
			return fmt.Errorf("%q is the id of a private task, and this plan has no such task: nothing was written", id)
		}
	}
	return nil
}

// refusePrivateText is planning.RefusePrivateText for a repository git sees.
func refusePrivateText(repo domain.Repository, texts ...string) error {
	if isPrivate(repo) {
		return nil
	}
	return planning.RefusePrivateText(texts...)
}
