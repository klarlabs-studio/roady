package cli

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/felixgeelhaar/roady/pkg/application"
)

type fakeTracker struct {
	closed []string
	unread string
}

func (f *fakeTracker) Look(_ context.Context, link string, _ time.Time) (application.IssueNow, error) {
	if link == f.unread {
		return application.IssueNow{}, errors.New("no answer")
	}
	return application.IssueNow{Open: true}, nil
}

func (f *fakeTracker) Close(_ context.Context, link, _ string) (bool, error) {
	f.closed = append(f.closed, link)
	return true, nil
}

func TestIssuesClose(t *testing.T) {
	const public, private = "https://github.com/acme/app/issues/1", "https://github.com/acme/app/issues/2"
	privateProject(t)
	withIssues(t, application.Issue{Number: 1, Title: "One", URL: public, Labels: []string{"P1", "bug"}}, application.Issue{Number: 2, Title: "Two", URL: private, Labels: []string{"P1", "bug"}})
	run(t, "import", "github", "acme/app", "--issue", "1")
	run(t, "import", "github", "acme/app", "--issue", "2", "--private")
	secret := privateIDPattern.FindString(run(t, "task", "list"))
	for _, id := range []string{"task-gh-1", secret} {
		run(t, "task", "start", id)
		run(t, "task", "complete", id)
		run(t, "task", "accept", id, "--reason", "seen")
	}
	f := &fakeTracker{}
	oldTracker, oldTTY := issueTracker, stdinIsTTY
	t.Cleanup(func() { issueTracker, stdinIsTTY = oldTracker, oldTTY })
	issueTracker, stdinIsTTY = f, func() bool { return true }

	if out := run(t, "issues", "close"); !strings.Contains(out, public+`  task-gh-1 "One" (title of an issue): accepted by tester on `) || strings.Contains(out, private) || strings.Contains(out, secret) || !strings.Contains(out, "Nothing was closed") {
		t.Errorf("the list:\n%s", out)
	}
	if out := run(t, "issues", "close", "--private"); !strings.Contains(out, private) {
		t.Errorf("with the private ones:\n%s", out)
	}
	answer := func(answer string, args ...string) (string, error) {
		t.Helper()
		defer resetFlags(RootCmd)
		resetFlags(RootCmd)
		return runRoady(t, answer, append([]string{"issues", "close", "--apply"}, args...)...)
	}
	for _, no := range []string{"", "\n", "n\n", "maybe\n"} {
		if out, err := answer(no); err != nil || !strings.Contains(out, "Close 1 issue(s) on GitHub?") || !strings.Contains(out, "Nothing was closed.") {
			t.Errorf("%q: %v\n%s", no, err, out)
		}
	}
	stdinIsTTY = func() bool { return false }
	if out, err := answer("y\n"); err == nil {
		t.Errorf("nobody was there to ask:\n%s", out)
	}
	stdinIsTTY = func() bool { return true }
	if len(f.closed) != 0 {
		t.Fatalf("closed without a yes: %v", f.closed)
	}
	out, err := answer("y\n", "--json", "--private")
	if err != nil || len(f.closed) != 2 {
		t.Fatalf("%v %v\n%s", err, f.closed, out)
	}
	var got application.IssueClosings
	_, answered, _ := strings.Cut(out, "{\n") // the question comes before it
	if err := json.Unmarshal([]byte("{\n"+answered), &got); err != nil || len(got.Close) != 2 || !got.Close[0].Closed {
		t.Errorf("%v\n%s", err, out)
	}
	// One is closed, and the run still says that it could not read the other.
	f.closed, f.unread = nil, private
	if out, err := answer("n\n", "--private", "--json"); err == nil || !strings.Contains(err.Error(), "1 issue(s) could not be read") || len(f.closed) != 0 || !strings.Contains(out, `"close": [`) {
		t.Errorf("said no: %v %v\n%s", err, f.closed, out)
	}
	out, err = answer("y\n", "--private")
	if err == nil || !strings.Contains(err.Error(), "1 issue(s) could not be read") || len(f.closed) != 1 || f.closed[0] != public {
		t.Errorf("%v %v\n%s", err, f.closed, out)
	}
}

func TestTheListOfIssuesKeepsToItsLines(t *testing.T) {
	var out strings.Builder
	bad := "x\x1b[2A\r\u009b2K\ny"
	printClosings(&out, []*application.IssueClosings{{Keep: []application.IssueClosing{{Link: bad, TaskID: bad, Why: bad}}}}, false)
	if got := out.String(); strings.ContainsAny(got, "\x1b\r\u009b") || strings.Count(got, "\n") != 2 {
		t.Errorf("%q", got)
	}
}
