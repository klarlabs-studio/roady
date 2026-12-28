package application

import (
	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// isPrivate reports whether repo holds a project's private tasks. What is
// written there does not reach git, so it may name them.
func isPrivate(repo domain.WorkspaceRepository) bool {
	p, ok := repo.(interface{ IsPrivate() bool })
	return ok && p.IsPrivate()
}

// refusePrivateText is planning.RefusePrivateText for a repository git sees.
func refusePrivateText(repo domain.WorkspaceRepository, texts ...string) error {
	if isPrivate(repo) {
		return nil
	}
	return planning.RefusePrivateText(texts...)
}
