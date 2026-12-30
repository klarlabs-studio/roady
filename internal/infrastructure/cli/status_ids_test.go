package cli

import (
	"regexp"
	"strings"
	"testing"
)

// Ids are random, so a list of tasks has to show them, in a column.
func TestTaskListsByTitleShowTheID(t *testing.T) {
	_, cleanup := withPlainTempDir(t)
	defer cleanup()
	t.Setenv("ROADY_USER", "ana")
	for _, args := range [][]string{{"init", "ids"}, {"add", "Short"}, {"add", "A considerably longer title"}} {
		if out, err := runRoady(t, "", args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	for _, args := range [][]string{{"status"}, {"plan", "generate"}} {
		resetStatusFlags()
		out, err := runRoady(t, "", args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		var at []int
		for _, title := range []string{"Short", "A considerably longer title"} {
			line := regexp.MustCompile(`(?m)^.*` + title + `.*$`).FindString(out)
			id := "task-" + strings.ReplaceAll(strings.ToLower(title), " ", "-")
			if !strings.Contains(line, id+" ") {
				t.Errorf("%v: no id beside %q: %q", args, title, line)
			}
			at = append(at, strings.Index(line, title))
		}
		if at[0] != at[1] {
			t.Errorf("%v: titles are not aligned: %v\n%s", args, at, out)
		}
	}
}
