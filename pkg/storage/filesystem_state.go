package storage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// SaveState writes the execution state if nobody else wrote it since it was
// loaded. The version check and the write happen under a lock, so of two
// processes saving from the same version exactly one succeeds and the other
// gets a ConflictError to reload and retry. In a git repository the state is
// the shared file every worktree reads; the checkout's state.json is
// rewritten after it as a mirror for commits, with the states of the tasks in
// this checkout's plan.
func (r *FilesystemRepository) SaveState(s *planning.ExecutionState) error {
	return r.saveState(s, false)
}

// RestoreState writes a state rebuilt from the audit log. Unlike SaveState it
// may replace a state file that is missing while the log has history: that
// is the one write that brings the history back instead of hiding it.
func (r *FilesystemRepository) RestoreState(s *planning.ExecutionState) error {
	return r.saveState(s, true)
}

func (r *FilesystemRepository) saveState(s *planning.ExecutionState, restore bool) error {
	local, err := r.ResolvePath(StateFile)
	if err != nil {
		return err
	}
	path, shared := r.StateLocation()
	if err := ordinary(local); err != nil {
		return err // the copy in the checkout is written last, and quietly
	}
	if shared {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return fmt.Errorf("create shared state dir: %w", err)
		}
	}
	var data []byte
	err = withFileLock(path, func() error {
		// A shared file that does not exist yet was seeded from the checkout
		// (LoadState), so the checkout's version is the one to match.
		current := path
		if _, statErr := os.Stat(path); shared && os.IsNotExist(statErr) {
			current = local
		}
		if _, statErr := os.Stat(current); os.IsNotExist(statErr) && !restore {
			// Writing now would make an empty state the truth and hide
			// every recorded status, check and claim (G10).
			if missing := r.stateMissing(); missing != nil {
				return missing
			}
		}
		if existing, err := readOwn(current); err == nil {
			var disk planning.ExecutionState
			if jsonErr := json.Unmarshal(existing, &disk); jsonErr == nil && disk.Version != s.Version {
				return &planning.ConflictError{Expected: s.Version, Actual: disk.Version}
			}
		} else if !os.IsNotExist(err) {
			return fmt.Errorf("failed to read state file: %w", err)
		}
		s.Version++
		var mErr error
		data, mErr = json.MarshalIndent(s, "", "  ")
		if mErr != nil {
			s.Version--
			return fmt.Errorf("failed to marshal state: %w", mErr)
		}
		if err := r.write(path, data); err != nil {
			s.Version--
			return err
		}
		return nil
	})
	if err != nil || !shared {
		return err
	}
	// The mirror is for review; the shared file already holds the truth, so
	// a failure here must not fail the save.
	_ = r.copyState()
	return nil
}

// LoadState reads the execution state: the shared file when there is one,
// otherwise the checkout's state.json (which also seeds the shared file on
// the first save).
func (r *FilesystemRepository) LoadState() (*planning.ExecutionState, error) {
	return r.loadState(r.stateMissing)
}

// LoadStateWithWorkCount checks for lost state using the number of task
// events the caller already counted for the tasks it is reading.
func (r *FilesystemRepository) LoadStateWithWorkCount(taskEvents int) (*planning.ExecutionState, error) {
	return r.loadState(func() error { return r.missingStateError(taskEvents) })
}

func (r *FilesystemRepository) loadState(missingState func() error) (*planning.ExecutionState, error) {
	local, err := r.ResolvePath(StateFile)
	if err != nil {
		return nil, err
	}
	path, shared := r.StateLocation()
	data, err := readOwn(path)
	if shared && os.IsNotExist(err) {
		data, err = readOwn(local)
	}
	if err != nil {
		if os.IsNotExist(err) {
			// No state is normal for a project with no task history. With
			// history it means the file was lost: say so rather than show
			// every task as pending. The empty state is still returned for
			// callers that only read on.
			empty := planning.NewExecutionState("unknown")
			if missing := missingState(); missing != nil {
				return empty, missing
			}
			return empty, nil
		}
		return nil, fmt.Errorf("failed to read state file: %w", err)
	}

	var s planning.ExecutionState
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("failed to unmarshal state (after a merge that stopped, run `roady git resolve`): %w", err)
	}

	return &s, nil
}

// stateMissing reports a StateMissingError when the audit log records task
// work for this project. It is only consulted when no state file exists.
func (r *FilesystemRepository) stateMissing() error {
	events, err := r.LoadEvents()
	if err != nil {
		return err // it may tell of work, so an empty state would hide that
	}
	n := 0
	for _, e := range events {
		if id, _ := e.Metadata["task_id"].(string); id != "" && strings.HasPrefix(e.Action, "task.") {
			n++
		}
	}
	return r.missingStateError(n)
}

func (r *FilesystemRepository) missingStateError(taskEvents int) error {
	if taskEvents == 0 {
		return nil
	}
	return &planning.StateMissingError{TaskEvents: taskEvents}
}
