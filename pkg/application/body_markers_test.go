package application_test

import (
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// A mark on a line of its own in the body claims the work, like one in the
// subject.
func TestSyncReadsAMarkOnItsOwnLine(t *testing.T) {
	for name, message := range map[string][]string{
		"ordinary commit":              {"fix: something", "Why.\n\n[roady:t1] [roady:t2]\n\nFixes #12"},
		"revert words in running text": {"docs: say what git writes [roady:t1] [roady:t2]", "Git writes \"This reverts commit <sha>.\" into it."},
		"a fenced revert notice":       {"docs: reverts [roady:t1] [roady:t2]", "```\nThis reverts commit 1111111.\n```"},
		"reapplied":                    {`Reapply "feat: both"`, "This reverts commit 1111111.\n\n[roady:t1]\n[roady:t2]"},
		"beside a trailer":             {"fix: something", "[roady:t1]\n[roady:t2]\nFixes #12"},
		"squashed pull request": {"Add both (#7)",
			"* feat: one\n\nWhy.\n\n[roady:t1]\n\n* feat: two\n\n[roady:t2]\n\n---------\n\nCo-authored-by: a <a@b>"},
		"squash by git": {"Squashed commit of the following:",
			"commit 1111111111111111111111111111111111111111\nAuthor: a\nDate:   b\n\n    feat: two\n\n    [roady:t2]\n\ncommit 2222222222222222222222222222222222222222\nAuthor: a\nDate:   b\n\n    feat: one\n\n    [roady:t1]"},
	} {
		t.Run(name, func(t *testing.T) {
			git := branchWithTwoTasks(t)
			git("commit", "-q", "--allow-empty", "-m", message[0], "-m", message[1])
			repo, svc := threeTaskService(t)
			results, err := svc.SyncMarkers(1)
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{"t1", "t2"} {
				if got := repo.State.GetTaskStatus(id); got != planning.StatusDone {
					t.Errorf("%s is %s\n%s", id, got, strings.Join(results, "\n"))
				}
			}
		})
	}
}

// A mark that is found but does not count is reported with the commit and the
// reason, so nobody takes the commit to have none.
func TestSyncSaysWhyAMarkDoesNotCount(t *testing.T) {
	for name, tc := range map[string]struct{ subject, body, reason string }{
		"running text":                    {"docs: marks", "Write [roady:t1] in the subject.", "quoted in running text"},
		"a list":                          {"docs: marks", "Left over:\n- [roady:t1]", "quoted in running text"},
		"a quote":                         {"docs: marks", "> [roady:t1]", "quoted in running text"},
		"indented":                        {"docs: marks", "Example:\n\n    [roady:t1]", "in a code block"},
		"one-line fence":                  {"docs: marks", "```x```\n\nsee [roady:t1]", "quoted in running text"},
		"a fence inside a fence":          {"docs: marks", "````\n```\n[roady:t1]\n```\n````", "in a code block"},
		"a fence with a language":         {"docs: marks", "```\n```sh\n[roady:t1]\n```", "in a code block"},
		"a bullet in a fence of a squash": {"Docs (#7)", "* one\n\n```\n\n* two\n\n[roady:t1]\n```\n\n* three", "in a code block"},
		"double backticks":                {"docs: ``[roady:t1]``", "", "in a code block"},
		"a backtick inside a code span":   {"docs: ``a ` [roady:t1]``", "", "in a code block"},
		"fenced":                          {"docs: marks", "```\n[roady:t1]\n\n```", "in a code block"},
		"backticks":                       {"docs: say where `[roady:t1]` goes", "", "in a code block"},
		"revert":                          {`Revert "feat: one [roady:t1]"`, "This reverts commit 1111111.\n\n[roady:t1]", "in a revert"},
		"revert: prefix":                  {"revert: one", "[roady:t1]", "in a revert"},
		"reworded revert":                 {"take one back", "This reverts commit 1111111.\n\n[roady:t1]", "in a revert"},
		"revert squashed":                 {"Tidy (#7)", "* Revert \"one [roady:t1]\"\n\n[roady:t1]\n\n* two", "in a revert"},
	} {
		t.Run(name, func(t *testing.T) {
			git := branchWithTwoTasks(t)
			git("commit", "-q", "--allow-empty", "-m", tc.subject, "-m", tc.body)
			repo, svc := threeTaskService(t)
			results, err := svc.SyncMarkers(1)
			if err != nil {
				t.Fatal(err)
			}
			if got := repo.State.GetTaskStatus("t1"); got != planning.StatusPending {
				t.Errorf("t1 is %s", got)
			}
			out := strings.Join(results, "\n")
			if len(results) != 1 || !strings.Contains(out, "Task t1: the mark in commit ") || !strings.Contains(out, tc.reason) {
				t.Errorf("want one line naming the commit and %q:\n%s", tc.reason, out)
			}
		})
	}
}

// Taking a code span out must not join a mark from what was around it.
func TestSubjectMarksDoNotJoinAcrossCode(t *testing.T) {
	git := branchWithTwoTasks(t)
	git("commit", "-q", "--allow-empty", "-m", "docs: [roady:`x`t1]")
	repo, svc := threeTaskService(t)
	_, err := svc.SyncMarkers(1)
	must(t, err)
	if got := repo.State.GetTaskStatus("t1"); got != planning.StatusPending {
		t.Errorf("t1 is %s", got)
	}
}
