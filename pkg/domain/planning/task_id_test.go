package planning

import (
	"regexp"
	"testing"
)

func TestNewTaskID(t *testing.T) {
	format := regexp.MustCompile(`^task-[0-9a-f]{8}$`)
	if id := NewTaskID(); !format.MatchString(id) {
		t.Fatalf("NewTaskID() = %q", id)
	}
}

func TestTaskMadeFrom(t *testing.T) {
	canceled := &Triage{Status: TriageCanceled}
	tests := []struct {
		name  string
		tasks []Task
		key   string
		want  string
	}{
		{"recorded link", []Task{{ID: "task-r1", MadeFrom: "feature:x"}, {ID: "task-0a0a0a0a", MadeFrom: "requirement:r1"}}, "requirement:r1", "task-0a0a0a0a"},
		{"task from before links", []Task{{ID: "task-r1"}}, "requirement:r1", "task-r1"},
		{"the link goes before the old id", []Task{{ID: "task-r1"}, {ID: "task-0a0a0a0a", MadeFrom: "requirement:r1"}}, "requirement:r1", "task-0a0a0a0a"},
		{"one that is not canceled goes first", []Task{{ID: "task-1", MadeFrom: "requirement:r1", Triage: canceled}, {ID: "task-2", MadeFrom: "requirement:r1"}}, "requirement:r1", "task-2"},
		{"a canceled one still matches", []Task{{ID: "task-1", MadeFrom: "requirement:r1", Triage: canceled}}, "requirement:r1", "task-1"},
		{"old step of a plan file", []Task{{ID: "task-my-plan-do-it-2"}}, "step:my-plan/do-it-2", "task-my-plan-do-it-2"},
		{"linked to something else", []Task{{ID: "task-r1", MadeFrom: "feature:r1"}}, "requirement:r1", ""},
		{"a title is no link", []Task{{ID: "task-9", Title: "r1"}}, "requirement:r1", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := &Plan{Tasks: tt.tasks}
			got := ""
			if i := p.TaskMadeFrom(tt.key); i >= 0 {
				got = p.Tasks[i].ID
			}
			if got != tt.want {
				t.Fatalf("TaskMadeFrom(%q) = %q, want %q", tt.key, got, tt.want)
			}
		})
	}
}

func TestTaskRequirementID(t *testing.T) {
	for _, tt := range []struct {
		task Task
		want string
	}{
		{Task{ID: "task-0a0a0a0a", MadeFrom: "requirement:r1"}, "r1"},
		{Task{ID: "task-r1"}, "r1"},
		{Task{ID: "task-r1", MadeFrom: "feature:r1"}, ""},
		{Task{ID: "r1"}, ""},
	} {
		if got := tt.task.RequirementID(); got != tt.want {
			t.Errorf("%+v: RequirementID() = %q, want %q", tt.task, got, tt.want)
		}
	}
}
