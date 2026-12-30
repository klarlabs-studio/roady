package application_test

import (
	"os"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
)

// namedIDs gives a task an id a fixture can name: the name the capture gave
// it, or one made of what it is made for.
func namedIDs(madeFor string) string {
	if name, ok := strings.CutPrefix(madeFor, "name:"); ok && name != "" {
		return name
	}
	if madeFor == "" {
		return planning.NewTaskID()
	}
	if _, what, ok := strings.Cut(madeFor, ":"); ok {
		madeFor = what
	}
	words := spec.Slugify(strings.TrimPrefix(madeFor, "task-"))
	if words == "" {
		return planning.NewTaskID()
	}
	return "task-" + words
}

func TestMain(m *testing.M) {
	application.MakeTaskID = namedIDs
	os.Exit(m.Run())
}

// randomIDs makes ids as roady does, for one test.
func randomIDs(t *testing.T) {
	t.Helper()
	application.MakeTaskID = func(string) string { return planning.NewTaskID() }
	t.Cleanup(func() { application.MakeTaskID = namedIDs })
}
