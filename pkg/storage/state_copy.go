package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// The state.json in a checkout is a copy of the shared state that is committed
// with the branch. It has the states of the tasks in the checkout's plan and no
// others: the rest belong to other worktrees and branches, and their ids have
// no place in this branch's commits. The shared state keeps them all.

// copyState writes the copy. Saving the state does that and goes on when it
// fails; a merge does not, because this copy will be committed.
func (r *FilesystemRepository) copyState() error {
	shared, _ := r.StateLocation()
	return withFileLock(shared, func() error {
		data, err := readOwn(shared)
		if err != nil {
			return err
		}
		tasks, err := r.planTasks()
		if err != nil {
			return err
		}
		var s planning.ExecutionState
		if err := json.Unmarshal(data, &s); err != nil {
			return fmt.Errorf("read the shared state: %w", err)
		}
		if dropOthers(&s, tasks) > 0 {
			if data, err = json.MarshalIndent(&s, "", "  "); err != nil {
				return fmt.Errorf("failed to marshal state: %w", err)
			}
		}
		path, err := r.ResolvePath(StateFile)
		if err != nil {
			return err
		}
		leftovers := 0
		if old, err := r.readCopy(); err == nil {
			leftovers = dropOthers(old, tasks)
		}
		if err := r.write(path, data); err != nil {
			return err
		}
		r.sayLeftovers(leftovers)
		return nil
	})
}

// followPlan brings the copy in line with a plan just written: it takes out
// the tasks the plan does not have and adds the state of those it has now.
// before are the tasks of the plan it replaced. What the copy says of a task
// stays as it is, so that editing a plan does not undo what a pull brought.
// Like saveState's copy, it is no reason to fail the write.
func (r *FilesystemRepository) followPlan(before map[string]bool) {
	shared, isShared := r.StateLocation()
	if !isShared {
		return
	}
	if _, err := os.Stat(shared); err != nil {
		return // the copy is what the shared state will be made of
	}
	_ = withFileLock(shared, func() error {
		data, err := readOwn(shared)
		if err != nil {
			return err
		}
		var all planning.ExecutionState
		if err := json.Unmarshal(data, &all); err != nil {
			return err
		}
		copied, err := r.readCopy()
		if err != nil {
			return err
		}
		tasks, err := r.planTasks()
		if err != nil {
			return err
		}
		// A task this write removes is no leftover, and nothing to tell of.
		known := maps.Clone(tasks)
		maps.Copy(known, before)
		old := *copied
		old.TaskStates = maps.Clone(copied.TaskStates)
		leftovers := dropOthers(&old, known)
		changed := dropOthers(copied, tasks) > 0
		for id := range tasks {
			result, there := all.TaskStates[id]
			if _, has := copied.TaskStates[id]; there && !has {
				if copied.TaskStates == nil {
					copied.TaskStates = map[string]planning.TaskResult{}
				}
				copied.TaskStates[id] = result
				copied.Version, copied.UpdatedAt, changed = all.Version, all.UpdatedAt, true
			}
		}
		if !changed {
			return nil
		}
		out, err := json.MarshalIndent(copied, "", "  ")
		if err != nil {
			return err
		}
		path, err := r.ResolvePath(StateFile)
		if err != nil {
			return err
		}
		if err := r.write(path, out); err != nil {
			return err
		}
		r.sayLeftovers(leftovers)
		return nil
	})
}

func (r *FilesystemRepository) readCopy() (*planning.ExecutionState, error) {
	data, err := r.readProjectFile(StateFile)
	if err != nil {
		return nil, err
	}
	var s planning.ExecutionState
	return &s, json.Unmarshal(data, &s)
}

// planTasks are the ids of the tasks in this checkout's plan; none without one.
func (r *FilesystemRepository) planTasks() (map[string]bool, error) {
	data, err := r.readProjectFile(PlanFile)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	return taskIDs(data)
}

func taskIDs(plan []byte) (map[string]bool, error) {
	var p struct {
		Tasks []struct {
			ID string `json:"id"`
		} `json:"tasks"`
	}
	if err := json.Unmarshal(plan, &p); err != nil {
		return nil, fmt.Errorf("%s: %w", PlanFile, err)
	}
	ids := make(map[string]bool, len(p.Tasks))
	for _, t := range p.Tasks {
		ids[t.ID] = true
	}
	return ids, nil
}

// dropOthers removes the states of tasks not in tasks and counts them.
func dropOthers(s *planning.ExecutionState, tasks map[string]bool) int {
	n := len(s.TaskStates)
	maps.DeleteFunc(s.TaskStates, func(id string, _ planning.TaskResult) bool { return !tasks[id] })
	return n - len(s.TaskStates)
}

// sayLeftovers tells that a committed copy lost states it should not have had.
// The next write finds none, so it is said once.
func (r *FilesystemRepository) sayLeftovers(n int) {
	if n == 0 {
		return
	}
	message := fmt.Sprintf("note: took the state of %d task(s) not in this plan out of %s/%s. The state the worktrees share keeps it.",
		n, RoadyDir, StateFile)
	if r.Notify != nil {
		r.Notify(message)
		return
	}
	fmt.Fprintln(os.Stderr, message)
}
