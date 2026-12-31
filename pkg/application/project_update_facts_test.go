package application

import (
	"slices"
	"testing"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// Adoption puts the tasks of a separate plan into a project without an entry
// for each; its own entry says when they came.
func TestAdoptedTasksJoinedWhenTheirPlanWasAdopted(t *testing.T) {
	at := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	events := []domain.Event{{Action: "plan.adopted", Timestamp: at, Metadata: map[string]any{
		"adoption": map[string]any{"tasks": map[string]any{"old-id": "task-adopted"}},
	}}}
	tasks := []planning.Task{{ID: "task-adopted"}}
	for name, c := range map[string]struct {
		since time.Time
		want  []string
	}{
		"after the last update":  {at.Add(-time.Hour), []string{"task-adopted"}},
		"before the last update": {at.Add(time.Hour), []string{}},
	} {
		got, unknown := joinedSince(events, tasks, "project-00000001", c.since, at.Add(2*time.Hour))
		if unknown != 0 || !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, %d unknown; want %v", name, got, unknown, c.want)
		}
	}
}
