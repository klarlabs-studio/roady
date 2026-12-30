package planning

import "testing"

func TestTitlesBesideIDs(t *testing.T) {
	titles := map[string]string{"task-7c1e09ab": "Fix the login", "task-0a0a0a0a": "Write docs", "done": "Done"}
	for _, tt := range []struct{ name, got, want string }{
		{"ref", Ref("task-7c1e09ab", "Fix the login"), `task-7c1e09ab "Fix the login"`},
		{"ref without a title", Ref("task-1", ""), "task-1"},
		{"annotate", Annotate("task-7c1e09ab waits; task-7c1e09ab is done", titles), `task-7c1e09ab "Fix the login" waits; task-7c1e09ab is done`},
		{"annotate with the title there", Annotate("Task 'Fix the login' (task-7c1e09ab)", titles), "Task 'Fix the login' (task-7c1e09ab)"},
		{"legend", Legend("run `roady task start task-0a0a0a0a` after task-7c1e09ab", titles),
			"\n  task-0a0a0a0a is \"Write docs\"\n  task-7c1e09ab is \"Fix the login\""},
		{"legend of nothing", Legend("done", titles), ""},
		{"commit subject", CommitSubject("Fix the login", "task-7c1e09ab"), "Fix the login [roady:task-7c1e09ab]"},
		{"a mark in a title", CommitSubject("Say [roady:task-0a0a0a0a] \"now\"", "task-1"), "Say 'now' [roady:task-1]"},
	} {
		if tt.got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, tt.got, tt.want)
		}
	}
}
