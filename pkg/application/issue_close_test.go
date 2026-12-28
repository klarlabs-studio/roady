package application

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// tracker stands in for GitHub.
type tracker struct {
	issues map[string]IssueNow
	unread map[string]error
	fails  map[string]error
	closed map[string]string // link to comment
	since  map[string]time.Time
	looked int
}

func (f *tracker) Look(_ context.Context, link string, since time.Time) (IssueNow, error) {
	f.looked++
	f.since[link] = since
	if now, ok := f.issues[link]; ok {
		return now, f.unread[link]
	}
	return IssueNow{Open: true}, f.unread[link]
}

func (f *tracker) Close(_ context.Context, link, comment string) (bool, error) {
	if err := f.fails[link]; err != nil {
		return false, err
	}
	f.closed[link] = comment
	return true, nil
}

const issue7 = "https://github.com/acme/app/issues/7"

var finishedAt = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func closerFor(t *testing.T, tasks []planning.Task, results map[string]planning.TaskResult) (*IssueCloser, *tracker) {
	t.Helper()
	repo := storage.NewFilesystemRepository(t.TempDir())
	if err := repo.Initialize(); err != nil {
		t.Fatal(err)
	}
	state := planning.NewExecutionState("p")
	for id, r := range results {
		state.TaskStates[id] = r
	}
	if err := errors.Join(repo.SavePlan(&planning.Plan{ID: "p", Tasks: tasks}), repo.SaveState(state)); err != nil {
		t.Fatal(err)
	}
	f := &tracker{issues: map[string]IssueNow{}, unread: map[string]error{}, fails: map[string]error{}, closed: map[string]string{}, since: map[string]time.Time{}}
	return NewIssueCloser(repo, f, false), f
}

func fromIssue(id, link string) planning.Task {
	return planning.Task{ID: id, Title: "Secret plans", Origin: planning.OriginIssue, Source: planning.TaskSource{Doc: link}}
}

func TestWhichIssuesCanBeClosed(t *testing.T) {
	done := planning.TaskResult{Status: planning.StatusDone, CompletedAt: &finishedAt}
	verified := planning.TaskResult{Status: planning.StatusVerified, CompletedAt: &finishedAt}
	accepted := planning.TaskResult{Status: planning.StatusDone, CompletedAt: &finishedAt, Accepted: &planning.Acceptance{By: "ana@example.com", Reason: "seen", At: finishedAt}}
	acceptedLate := accepted
	acceptedLate.CompletedAt = nil
	for name, tc := range map[string]struct {
		result   planning.TaskResult
		now      IssueNow
		canceled bool
		closes   bool
		why      string // "" when the issue is not mentioned at all
		comment  string
	}{
		"verified": {verified, IssueNow{Open: true}, false, true, "verified", "Done in roady, task a."},
		"accepted": {accepted, IssueNow{Open: true}, false, true, "accepted by ana@example.com on 2026-12-0", "Done in roady, task a."},
		"accepted, nobody knows when it was finished": {acceptedLate, IssueNow{Open: true}, false, true, "accepted by", "Done in roady, task a."},
		"only done":       {done, IssueNow{Open: true}, false, false, "neither verified nor accepted", ""},
		"canceled":        {planning.TaskResult{}, IssueNow{Open: true}, true, false, "canceled", ""},
		"not finished":    {planning.TaskResult{Status: planning.StatusInProgress}, IssueNow{Open: true}, false, false, "", ""},
		"commented since": {verified, IssueNow{Open: true, Stays: "somebody commented"}, false, false, "somebody commented", ""},
		"closed already":  {verified, IssueNow{}, false, false, "", ""},
		"verified, nobody knows when it was finished": {planning.TaskResult{Status: planning.StatusVerified}, IssueNow{Open: true}, false, false, "does not know when", ""},
	} {
		t.Run(name, func(t *testing.T) {
			task := fromIssue("a", issue7)
			if tc.canceled {
				task.Triage = &planning.Triage{Status: planning.TriageCanceled, Since: finishedAt, Reason: "no"}
			}
			c, f := closerFor(t, []planning.Task{task, {ID: "b", Title: "No issue"}}, map[string]planning.TaskResult{"a": tc.result})
			f.issues[issue7] = tc.now
			list, err := c.List(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if len(f.closed) > 0 {
				t.Fatal("the list closed something")
			}
			all := append(append([]IssueClosing{}, list.Close...), list.Keep...)
			if (len(list.Close) == 1) != tc.closes || (len(all) == 1) != (tc.why != "") || (len(all) == 1 && !strings.Contains(all[0].Why, tc.why)) {
				t.Fatalf("%+v", list)
			}
			if err := c.Apply(t.Context(), list); err != nil {
				t.Fatal(err)
			}
			if comment, closed := f.closed[issue7]; closed != tc.closes || comment != tc.comment {
				t.Errorf("closed %v with %q", closed, comment)
			}
			if tc.closes && !f.since[issue7].Equal(finishedAt) {
				t.Errorf("asked what happened since %s", f.since[issue7])
			}
		})
	}
}

// The comment is public: it has no private id, and nothing that means more to
// GitHub than an id.
func TestTheCommentNamesOnlyAPlainPublicTask(t *testing.T) {
	for id, want := range map[string]string{"task-gh-7": "Done in roady, task task-gh-7.", "@everyone": "Done in roady."} {
		for _, private := range []bool{false, true} {
			c, f := closerFor(t, []planning.Task{fromIssue(id, issue7)}, map[string]planning.TaskResult{id: {Status: planning.StatusVerified, CompletedAt: &finishedAt}})
			c.private = private
			list, err := c.List(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if private {
				want = "Done in roady."
			}
			if err := c.Apply(t.Context(), list); err != nil || f.closed[issue7] != want {
				t.Errorf("%s, private %v: %v %q", id, private, err, f.closed)
			}
		}
	}
}

// Asking takes time: somebody answers one issue meanwhile and closes another,
// and GitHub refuses a third.
func TestClosingLooksAgainAndGoesOn(t *testing.T) {
	link := func(n string) string { return "https://github.com/acme/app/issues/" + n }
	var tasks []planning.Task
	results := map[string]planning.TaskResult{}
	for _, n := range []string{"1", "2", "3", "4"} {
		tasks = append(tasks, fromIssue("t"+n, link(n)))
		results["t"+n] = planning.TaskResult{Status: planning.StatusVerified, CompletedAt: &finishedAt}
	}
	c, f := closerFor(t, tasks, results)
	list, err := c.List(t.Context())
	if err != nil || len(list.Close) != 4 {
		t.Fatalf("%v %+v", err, list)
	}
	f.issues[link("1")] = IssueNow{Open: true, Stays: "somebody commented"}
	f.issues[link("2")] = IssueNow{}
	f.fails[link("3")] = errors.New("no rights")
	err = c.Apply(t.Context(), list)
	if err == nil || !strings.Contains(err.Error(), "no rights") {
		t.Errorf("%v", err)
	}
	if len(f.closed) != 1 || f.closed[link("4")] == "" || len(list.Keep) != 1 || list.Gone != 1 || len(list.Close) != 2 || list.Close[0].Closed || !list.Close[1].Closed {
		t.Errorf("%v %+v", f.closed, list)
	}
	// The next run has nothing left to do but what failed.
	f.issues[link("4")] = IssueNow{}
	if list, err = c.List(t.Context()); err != nil || len(list.Close) != 1 || list.Gone != 2 {
		t.Errorf("%v %+v", err, list)
	}
}

func TestAnIssueNobodyCanReadStaysOpen(t *testing.T) {
	c, f := closerFor(t, []planning.Task{fromIssue("a", issue7)}, map[string]planning.TaskResult{"a": {Status: planning.StatusVerified, CompletedAt: &finishedAt}})
	f.unread[issue7] = errors.New("404")
	list, err := c.List(t.Context())
	if err != nil || len(list.Close) != 0 || list.Unread != 1 || len(list.Keep) != 1 {
		t.Errorf("%v %+v", err, list)
	}
	// What was not decided by List is not closed.
	if err := c.Apply(t.Context(), &IssueClosings{Close: []IssueClosing{{Link: issue7}}}); err == nil || len(f.closed) != 0 {
		t.Errorf("%v %v", err, f.closed)
	}
}

func TestTheListSaysWhoVerified(t *testing.T) {
	event := func(id, event, actor, agent string, at time.Time) domain.Event {
		return domain.Event{Action: "task.transition", Actor: actor, Timestamp: at, Metadata: map[string]any{"task_id": id, "event": event, "agent": agent}}
	}
	last := verifications([]domain.Event{
		event("a", "verify", "ana", "", finishedAt), event("a", "verify", "ben", "claude-code", finishedAt.Add(time.Hour)),
		event("a", "complete", "cem", "", finishedAt.Add(2*time.Hour)), event("b", "verify", "dana", "", finishedAt),
	})["a"]
	c := NewIssueCloser(nil, nil, false)
	var i IssueClosing
	if !c.mayClose(&i, planning.TaskView{Verified: true}, planning.TaskResult{CompletedAt: &finishedAt}, last) ||
		i.Why != "verified by ben (claude-code) on "+finishedAt.Add(time.Hour).Local().Format("2006-01-02 15:04") {
		t.Errorf("%q", i.Why)
	}
	// Not in the log: then it says only what is known.
	if !c.mayClose(&i, planning.TaskView{Verified: true}, planning.TaskResult{CompletedAt: &finishedAt}, domain.Event{}) || i.Why != "verified" {
		t.Errorf("%q", i.Why)
	}
}
