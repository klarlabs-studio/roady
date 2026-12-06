package storage

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

func projectWithHistory(t *testing.T) *FilesystemRepository {
	t.Helper()
	repo := NewFilesystemRepository(t.TempDir())
	if err := repo.Initialize(); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveState(planning.NewExecutionState("p")); err != nil {
		t.Fatal(err)
	}
	ev := domain.Event{ID: "e1", Timestamp: time.Now(), Action: "task.transition", Actor: "a",
		Metadata: map[string]any{"task_id": "task-a", "status": "verified"}}
	if err := repo.RecordEvent(ev); err != nil {
		t.Fatal(err)
	}
	return repo
}

// A project whose log records task work but whose state file is gone must
// not read as "everything pending": the error says so and how to fix it.
func TestMissingStateWithHistoryIsReported(t *testing.T) {
	repo := projectWithHistory(t)
	path, _ := repo.ResolvePath(StateFile)
	_ = os.Remove(path)

	state, err := repo.LoadState()
	var missing *planning.StateMissingError
	if !errors.As(err, &missing) {
		t.Fatalf("want StateMissingError, got %v", err)
	}
	if state == nil {
		t.Fatal("callers that read on get an empty state, not nil")
	}
	if !strings.Contains(err.Error(), "roady state rebuild") {
		t.Errorf("the error names the fix: %v", err)
	}

	// A write would make the empty state the truth and hide the history.
	if err := repo.SaveState(state); !errors.As(err, &missing) {
		t.Fatalf("SaveState over a missing state with history: want StateMissingError, got %v", err)
	}
	// Restoring (what rebuild does) is the way back.
	if err := repo.RestoreState(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if _, err := repo.LoadState(); err != nil {
		t.Errorf("after restore: %v", err)
	}
}

// A new project has no history: no state file is the normal empty state.
func TestMissingStateWithoutHistoryIsEmpty(t *testing.T) {
	repo := NewFilesystemRepository(t.TempDir())
	if err := repo.Initialize(); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.LoadState(); err != nil {
		t.Fatalf("fresh project: %v", err)
	}
	if err := repo.SaveState(planning.NewExecutionState("p")); err != nil {
		t.Fatalf("first save: %v", err)
	}
}
