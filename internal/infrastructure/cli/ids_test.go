package cli

import (
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
)

// namedIDs gives a task an id a fixture can name, as in pkg/application.
func namedIDs(madeFor string) string {
	if name, ok := strings.CutPrefix(madeFor, "name:"); ok && name != "" {
		return name
	}
	if _, what, ok := strings.Cut(madeFor, ":"); ok {
		madeFor = what
	}
	if madeFor == "" {
		return planning.NewTaskID()
	}
	return "task-" + spec.Slugify(strings.TrimPrefix(madeFor, "task-"))
}

func init() { application.MakeTaskID = namedIDs }

// randomIDs makes ids as roady does, for one test.
func randomIDs(t *testing.T) {
	t.Helper()
	application.MakeTaskID = func(string) string { return planning.NewTaskID() }
	t.Cleanup(func() { application.MakeTaskID = namedIDs })
}
