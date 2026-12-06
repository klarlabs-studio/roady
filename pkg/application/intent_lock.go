package application

import (
	"errors"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// intentRetries bounds how often a use case re-runs after a plan write
// conflict: a writer outside the intent lock (an older roady, a hand edit)
// changed plan.json between load and save.
const intentRetries = 5

// withIntentLock runs fn under the repository's intent lock when it has one
// (the filesystem repository does; test doubles need not). fn loads, decides
// and saves. A ConflictError from fn is returned as it is: the caller
// reports it, so a lost write is never reported as a success.
func withIntentLock(repo any, fn func() error) error {
	if l, ok := repo.(domain.IntentLocker); ok {
		return l.WithIntentLock(fn)
	}
	return fn()
}

// retryOnConflict runs fn under the intent lock and runs it again, from a
// fresh load, when a plan write conflicts. It suits a use case whose input
// still means the same on the newer plan (a capture upserts by ID); one that
// a person decided on what they saw (approve, reject) must not retry.
func retryOnConflict(repo any, fn func() error) error {
	var err error
	for i := 0; i < intentRetries; i++ {
		err = withIntentLock(repo, fn)
		var conflict *planning.ConflictError
		if !errors.As(err, &conflict) {
			return err
		}
	}
	return err
}
