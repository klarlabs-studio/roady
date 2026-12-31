package application

import (
	"slices"
	"testing"
)

// A task id can hold dots, and be the start of another one.
func TestLimitTasksFollowsIDsWithDots(t *testing.T) {
	f := Figures{
		Tasks:   []FigureTask{{ID: "a.b"}, {ID: "a"}, {ID: "c.d"}},
		Unknown: []FigureUnknown{{Field: "tasks.a.b.created"}, {Field: "tasks.a.created"}, {Field: "tasks.c.d.created"}, {Field: "pace"}},
	}
	f.LimitTasks(1, nil)
	want := []FigureUnknown{{Field: "tasks.a.b.created"}, {Field: "pace"}}
	if f.TasksLeftOut != 2 || !slices.Equal(f.Unknown, want) {
		t.Errorf("left out %d, unknown = %+v", f.TasksLeftOut, f.Unknown)
	}
}
