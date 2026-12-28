package project

import (
	"slices"
	"sort"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// SelectByDue optionally filters a task listing and orders it by deadline.
func SelectByDue(tasks []TaskSummary, filter string, sortDue bool, loc *time.Location) ([]TaskSummary, error) {
	if err := planning.ValidateDueFilter(filter); err != nil {
		return nil, err
	}
	if filter != "" {
		tasks = slices.DeleteFunc(slices.Clone(tasks), func(task TaskSummary) bool {
			return task.DueStatus != filter
		})
	}
	tasks = slices.Clone(tasks)
	slices.SortStableFunc(tasks, func(a, b TaskSummary) int {
		return planning.CompareWork(a.View(), a.Priority, b.View(), b.Priority)
	})
	if sortDue {
		SortByDue(tasks, loc)
	}
	return tasks, nil
}

// SortByDue stably orders tasks by deadline, leaving undated tasks last.
func SortByDue(tasks []TaskSummary, loc *time.Location) {
	sort.SliceStable(tasks, func(i, j int) bool {
		a, aOK := tasks[i].DueDate.Deadline(loc)
		b, bOK := tasks[j].DueDate.Deadline(loc)
		return aOK && (!bOK || a.Before(b))
	})
}
