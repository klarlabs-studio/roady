package cli

import (
	"github.com/felixgeelhaar/roady/internal/infrastructure/wiring"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// taskTitles are the titles of the tasks in the store, none when it cannot be
// read: what a title is beside never fails for the want of it.
func taskTitles(store *wiring.PlanStore) map[string]planning.TaskTitle {
	plan, err := store.Repo.LoadPlan()
	if err != nil {
		return nil
	}
	return plan.Titles()
}

// taskRef is the id with the task's title beside it.
func taskRef(store *wiring.PlanStore, id string) string {
	return planning.Ref(id, taskTitles(store)[id])
}

// taskRefFor finds the plan that has the task.
func taskRefFor(id string) string {
	store, err := planStoreForTask(id)
	if err != nil {
		return id
	}
	return taskRef(store, id)
}

// errorLegend says what the tasks an error names are called. The message and
// the commands in it stay as they are.
func errorLegend(message string) string {
	root, err := getProjectRoot()
	if err != nil {
		return ""
	}
	store, err := planStoreFor(root)
	if err != nil {
		return ""
	}
	return planning.Legend(message, taskTitles(store))
}
