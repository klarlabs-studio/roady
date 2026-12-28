package cli

import (
	"strings"
	"testing"
)

// --limit leaves out the least important work, not what was added last.
func TestLimitKeepsTheImportant(t *testing.T) {
	privateProject(t)
	for _, p := range []string{"low", "high"} {
		run(t, "add", "Public "+p, "--priority", p, "--label", "bug", "--accept")
		newPrivate(t, "Hidden "+p, "--priority", p, "--label", "bug", "--accept")
	}
	for _, tc := range []struct {
		args          []string
		public, other bool // which tasks it lists
	}{
		{[]string{"status", "--limit", "1"}, true, true},
		{[]string{"status", "--limit", "1", "--json"}, true, false},
		{[]string{"status", "--limit", "1", "--json", "--private"}, true, true},
		{[]string{"task", "list", "--limit", "2"}, true, true},
		{[]string{"task", "list", "--limit", "1", "--json"}, true, false},
	} {
		out := run(t, tc.args...)
		if strings.Contains(out, "Public high") != tc.public || strings.Contains(out, "Hidden high") != tc.other || strings.Contains(out, " low") {
			t.Errorf("%v:\n%s", tc.args, out)
		}
	}
	if out := run(t, "status", "--limit", "1", "--priority", "low,high"); !strings.Contains(out, "(2 matching)") {
		t.Errorf("it counts what it shows, not what matches:\n%s", out)
	}
	if out := run(t, "task", "list", "--sort-due"); strings.Index(out, "Public high") > strings.Index(out, "Public low") {
		t.Errorf("without a date the priority decides:\n%s", out)
	}
}
