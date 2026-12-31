package application

import (
	"os"
	"slices"
	"testing"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// meanwhile runs once, just before the update is written: what another process
// does between roady reading the log and appending to it.
type meanwhile struct {
	domain.AuditLogger
	do func()
}

func (m *meanwhile) Log(action, actor string, meta map[string]any) error {
	if action == updateAction && m.do != nil {
		do := m.do
		m.do = nil
		do()
	}
	return m.AuditLogger.Log(action, actor, meta)
}

func updateFixture(t *testing.T) (*storage.FilesystemRepository, *AuditService, string, func()) {
	t.Helper()
	repo := storage.NewFilesystemRepository(t.TempDir())
	if err := repo.Initialize(); err != nil {
		t.Fatal(err)
	}
	plan := &planning.Plan{ID: "plan-1", Tasks: []planning.Task{{ID: "task-one", Title: "One"}}}
	if err := repo.SavePlan(plan); err != nil {
		t.Fatal(err)
	}
	audit := NewAuditService(repo)
	name, status := "Release", "planned"
	project, err := NewProjectService(repo, audit, "ana").ChangeProject("", true, ProjectEdit{Name: &name, Status: &status})
	if err != nil {
		t.Fatal(err)
	}
	c, err := repo.LoadProjects()
	if err != nil {
		t.Fatal(err)
	}
	c.Tasks["task-one"] = planning.Assignment{Project: project}
	if err := repo.SaveProjects(c); err != nil {
		t.Fatal(err)
	}
	if err := audit.Log("project.task_assigned", "ana", map[string]any{
		"task_id": "task-one", "before": map[string]any{}, "after": map[string]any{"project": project},
	}); err != nil {
		t.Fatal(err)
	}
	finish := func() {
		state, err := repo.LoadState()
		if err != nil {
			t.Fatal(err)
		}
		state.TaskStates["task-one"] = planning.TaskResult{Status: planning.StatusDone}
		if err := repo.SaveState(state); err != nil {
			t.Fatal(err)
		}
		if err := audit.Log("task.transition", "bo", map[string]any{"task_id": "task-one", "event": "complete"}); err != nil {
			t.Fatal(err)
		}
	}
	return repo, audit, project, finish
}

func TestATaskFinishedWhileAnUpdateIsWrittenIsInTheNext(t *testing.T) {
	repo, audit, project, finish := updateFixture(t)
	first, err := NewProjectService(repo, &meanwhile{audit, finish}, "ana").PostUpdate(project, "on-track", "a")
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewProjectService(repo, audit, "ana").PostUpdate(project, "on-track", "b")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(first.Facts.Done) + len(second.Facts.Done); n != 1 || !slices.Contains(second.Facts.Done, "task-one") {
		t.Errorf("first %v, second %v", first.Facts.Done, second.Facts.Done)
	}
}

// Entries written before updates carried "until" go by their own time.
func TestAnUpdateWithoutUntilIsFollowedFromItsTime(t *testing.T) {
	repo, audit, project, finish := updateFixture(t)
	finish()
	time.Sleep(time.Millisecond)
	if err := audit.Log(updateAction, "ana", map[string]any{"project_id": project, "health": "on_track", "text": "old"}); err != nil {
		t.Fatal(err)
	}
	next, err := NewProjectService(repo, audit, "ana").PostUpdate(project, "on-track", "b")
	if err != nil {
		t.Fatal(err)
	}
	if next.Facts.Since == nil || len(next.Facts.Done) != 0 {
		t.Errorf("facts = %+v", next.Facts)
	}
}

// An entry gets its time when it is its turn to be written. One stamped before
// somebody read the log, and appended after, would be in neither reading.
func TestLogEntriesAreStampedUnderTheLogsLock(t *testing.T) {
	repo, audit, _, _ := updateFixture(t)
	store, err := storage.NewFileEventStore(repo.ProjectBase())
	if err != nil {
		t.Fatal(err)
	}
	for name, log := range map[string]func() error{
		"audit":         func() error { return audit.Log("test.entry", "ana", nil) },
		"event sourced": func() error { return NewEventSourcedAuditService(store).Log("test.entry", "ana", nil) },
	} {
		done := make(chan error, 1)
		var released time.Time
		if err := repo.WithLogLock(func() error {
			before, err := os.ReadFile(repo.ProjectBase() + "/events.jsonl")
			if err != nil {
				return err
			}
			go func() { done <- log() }()
			time.Sleep(100 * time.Millisecond)
			after, err := os.ReadFile(repo.ProjectBase() + "/events.jsonl")
			if err == nil && len(after) != len(before) {
				t.Errorf("%s: written while the log was locked", name)
			}
			released = time.Now()
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		events, err := repo.LoadEvents()
		if err != nil {
			t.Fatal(err)
		}
		if at := events[len(events)-1].Timestamp; at.Before(released.Round(0)) {
			t.Errorf("%s: stamped %v, before the lock was free at %v", name, at, released)
		}
	}
}

// Completing a task writes two entries. An update between them counts it, and
// the next one must not count it again; finished a second time, it is news.
func TestAFinishedTaskIsReportedOnce(t *testing.T) {
	repo, audit, project, finish := updateFixture(t)
	svc := NewProjectService(repo, audit, "ana")
	post := func() []string {
		t.Helper()
		time.Sleep(time.Millisecond)
		u, err := svc.PostUpdate(project, "on-track", "x")
		if err != nil {
			t.Fatal(err)
		}
		return u.Facts.Done
	}
	log := func(action, event string) {
		t.Helper()
		time.Sleep(time.Millisecond)
		if err := audit.Log(action, "bo", map[string]any{"task_id": "task-one", "event": event}); err != nil {
			t.Fatal(err)
		}
	}
	finish()
	first := post()
	log("task.completed", "")
	second := post()
	log("task.transition", "reopen")
	time.Sleep(time.Millisecond)
	log("task.transition", "complete")
	third := post()
	if len(first) != 1 || len(second) != 0 || len(third) != 1 {
		t.Errorf("done = %v, %v, %v; want once, not again, again", first, second, third)
	}
}

// A completion is saved in the state before its entry reaches the log. An
// update in between must not give up on the others it knows of; the next one
// has the task.
func TestATaskSavedAsDoneButNotYetLogged(t *testing.T) {
	repo, audit, project, _ := updateFixture(t)
	svc := NewProjectService(repo, audit, "ana")
	save := func(completed time.Time) {
		t.Helper()
		state, err := repo.LoadState()
		if err != nil {
			t.Fatal(err)
		}
		state.TaskStates["task-one"] = planning.TaskResult{Status: planning.StatusDone, CompletedAt: &completed}
		if err := repo.SaveState(state); err != nil {
			t.Fatal(err)
		}
	}
	post := func(svc *ProjectService) *UpdateFacts {
		t.Helper()
		time.Sleep(time.Millisecond)
		u, err := svc.PostUpdate(project, "on-track", "x")
		if err != nil {
			t.Fatal(err)
		}
		return u.Facts
	}
	save(time.Now())
	first := post(svc)
	if first.Done == nil || len(first.Done) != 0 {
		t.Errorf("in flight: %v %v", first.Done, first.Unknown)
	}
	if err := audit.Log("task.transition", "bo", map[string]any{"task_id": "task-one", "event": "complete"}); err != nil {
		t.Fatal(err)
	}
	if second := post(svc); !slices.Equal(second.Done, []string{"task-one"}) {
		t.Errorf("next: %v %v", second.Done, second.Unknown)
	}
}

// Done with no entry in this log, as in another worktree: unknown for the
// update whose time it falls in, and not for every one after.
func TestACompletionThisLogNeverGets(t *testing.T) {
	repo, audit, project, _ := updateFixture(t)
	svc := NewProjectService(repo, audit, "ana")
	state, err := repo.LoadState()
	if err != nil {
		t.Fatal(err)
	}
	completed := time.Now()
	state.TaskStates["task-one"] = planning.TaskResult{Status: planning.StatusDone, CompletedAt: &completed}
	if err := repo.SaveState(state); err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return time.Now().Add(time.Hour) }
	first, err := svc.PostUpdate(project, "on-track", "x")
	if err != nil {
		t.Fatal(err)
	}
	if first.Facts.Done != nil || len(first.Facts.Unknown) == 0 {
		t.Errorf("first: %v %v", first.Facts.Done, first.Facts.Unknown)
	}
	svc.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	second, err := svc.PostUpdate(project, "on-track", "y")
	if err != nil {
		t.Fatal(err)
	}
	if second.Facts.Done == nil {
		t.Errorf("second: %v", second.Facts.Unknown)
	}
}

// A completion passed over as still on its way, which then never arrives, is
// named as unknown by the next update, and by that one only.
func TestACompletionThatNeverArrivesIsNotDropped(t *testing.T) {
	repo, audit, project, _ := updateFixture(t)
	state, err := repo.LoadState()
	if err != nil {
		t.Fatal(err)
	}
	completed := time.Now()
	state.TaskStates["task-one"] = planning.TaskResult{Status: planning.StatusDone, CompletedAt: &completed}
	if err := repo.SaveState(state); err != nil {
		t.Fatal(err)
	}
	svc := NewProjectService(repo, audit, "ana")
	post := func(later time.Duration) *UpdateFacts {
		t.Helper()
		svc.now = func() time.Time { return completed.Add(later) }
		u, err := svc.PostUpdate(project, "on-track", "x")
		if err != nil {
			t.Fatal(err)
		}
		return u.Facts
	}
	if first := post(time.Second); first.Done == nil {
		t.Errorf("still on its way: %v", first.Unknown)
	}
	if second := post(2 * time.Minute); second.Done != nil {
		t.Errorf("never arrived: done = %v, want unknown", second.Done)
	}
	if third := post(4 * time.Minute); third.Done == nil {
		t.Errorf("said already: %v", third.Unknown)
	}
}
