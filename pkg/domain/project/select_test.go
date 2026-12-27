package project

import (
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

func TestSelectTasks(t *testing.T) {
	tasks := []TaskSummary{
		{ID: "mine", Status: planning.BoardInProgress, Owner: "ana"},
		{ID: "free", Status: planning.BoardDone, Owner: " "},
		{ID: "todo", Status: planning.BoardTodo, Owner: "ana"},
	}
	for list, want := range map[string]string{
		"":                 "mine free todo",
		"all":              "mine free todo",
		"todo,all":         "mine free todo",
		"unassigned":       "free",
		"todo, Unassigned": "free todo",
		"in-progress":      "mine",
	} {
		got, err := SelectTasks(tasks, list, "")
		var ids []string
		for _, task := range got {
			ids = append(ids, task.ID)
		}
		if err != nil || strings.Join(ids, " ") != want {
			t.Errorf("%q: %v %v, want %s", list, ids, err, want)
		}
	}
	for _, list := range []string{"todo,nobody", "all,nobody", "nobody,all"} {
		if _, err := SelectTasks(tasks, list, ""); err == nil || !strings.Contains(err.Error(), "unassigned") {
			t.Errorf("%q: %v", list, err)
		}
	}
	for list, want := range map[string]int{"todo": 1, "all": 2, "": 2, "todo,Unassigned": 2, "unassigned": 1, "done": 0} {
		got, err := SelectTasks(append(tasks, TaskSummary{ID: "ben", Status: planning.BoardTodo, Owner: "ben"}), list, " ANA ")
		if err != nil || len(got) != want {
			t.Errorf("%q of ana: %v %v, want %d", list, got, err, want)
		}
	}
}

func TestTheViewOfASummaryNamesWhatBlocks(t *testing.T) {
	if v := (TaskSummary{IsBlocked: true, BlockedBy: []string{"a"}}).View(); len(v.BlockedBy) != 1 {
		t.Errorf("%+v", v)
	}
}

// Taken as "no filter", a list of nothing would show everything.
func TestAFilterThatNamesNothingIsRefused(t *testing.T) {
	for _, list := range []string{",", " ", " , ,"} {
		if got, err := SelectTasks([]TaskSummary{{ID: "a", Status: planning.BoardDone}}, list, ""); err == nil {
			t.Errorf("tasks %q: %v", list, got)
		}
		if _, err := planning.ParseStatusFilter(list); err == nil {
			t.Errorf("status %q", list)
		}
		if _, err := planning.ParseTaskPriorities(list); err == nil {
			t.Errorf("priority %q", list)
		}
	}
}
