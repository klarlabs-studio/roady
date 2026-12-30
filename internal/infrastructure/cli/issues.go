package cli

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/felixgeelhaar/roady/internal/infrastructure/github"
	"github.com/felixgeelhaar/roady/internal/infrastructure/wiring"
	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/spf13/cobra"
)

var issuesApply, issuesPrivate, issuesJSON bool

// issueTracker is replaced by tests.
var issueTracker application.IssueTracker = github.Tracker{}

var issuesCmd = &cobra.Command{
	Use:   "issues",
	Short: "The issues that imported tasks came from",
}

var issuesCloseCmd = &cobra.Command{
	Use:   "close",
	Args:  cobra.NoArgs,
	Short: "Show which issues of finished tasks can be closed, and close them with --apply",
	Long: `Show which issues of finished tasks can be closed on GitHub, and why. Nothing is
written there without --apply, which shows the list and asks.

An issue can be closed when its task is verified, or when a person accepted it
(roady task accept). The list says who that was and when, if roady knows. That
the task is done, or that a commit names it, is not enough. The issue also stays open
when somebody commented on it or opened it again since the task was finished,
and when the task is canceled: these are listed for you to look at.

roady does not notice when work is taken back after that, so read the list before
you say yes.

roady closes an issue only in the repository the task was imported from. The
comment it leaves names the task's id and nothing else; that of a private task
not even that. Private tasks are left out without --private.

It works through gh when that is installed, otherwise with GH_TOKEN or
GITHUB_TOKEN from the environment, and stores no token.`,
	RunE: runIssuesClose,
}

func runIssuesClose(cmd *cobra.Command, _ []string) error {
	if issuesApply && !stdinIsTTY() {
		return errors.New("--apply asks a person, and there is no terminal to ask on. Run it without --apply to see the list")
	}
	ws, err := planStoreForTask("")
	if err != nil {
		return err
	}
	closers := []*application.IssueCloser{application.NewIssueCloser(ws.Repo, issueTracker, false)}
	private, err := ws.Private()
	if err != nil {
		return err
	}
	if private != nil && issuesPrivate {
		closers = append(closers, application.NewIssueCloser(private.Repo, issueTracker, true))
	}
	var lists []*application.IssueClosings
	total, unread := 0, 0
	for _, c := range closers {
		list, err := c.List(cmd.Context())
		if err != nil {
			return MapError(fmt.Errorf("read the finished tasks: %w", err))
		}
		lists = append(lists, list)
		total += len(list.Close)
		unread += list.Unread
	}
	// With --json the answer goes to stdout and the question to stderr.
	show := cmd.OutOrStdout()
	if issuesJSON {
		show = cmd.ErrOrStderr()
	}
	asked, applied := issuesApply && total > 0, false
	var failed error
	if asked {
		printClosings(show, lists, false)
		if applied, err = askYes(cmd.InOrStdin(), show, fmt.Sprintf("Close %d issue(s) on GitHub? [y/N] ", total)); err != nil {
			return err
		}
	}
	switch {
	case applied:
		for i, c := range closers {
			failed = errors.Join(failed, c.Apply(cmd.Context(), lists[i]))
		}
		if failed != nil {
			failed = fmt.Errorf("not every issue was closed as planned: %w", failed)
		}
	case asked:
		_, _ = fmt.Fprintln(show, "Nothing was closed.")
	}
	if applied || !asked || issuesJSON { // a person who said no has just seen the list
		failed = errors.Join(failed, finishClosings(cmd, lists, applied))
	}
	if private != nil && !issuesPrivate {
		leftOutPrivateIssues(cmd.ErrOrStderr(), private)
	}
	if unread > 0 {
		failed = errors.Join(failed, fmt.Errorf("%d issue(s) could not be read", unread))
	}
	return failed
}

func finishClosings(cmd *cobra.Command, lists []*application.IssueClosings, applied bool) error {
	if !issuesJSON {
		printClosings(cmd.OutOrStdout(), lists, applied)
		return nil
	}
	all := application.IssueClosings{Close: []application.IssueClosing{}, Keep: []application.IssueClosing{}}
	for _, l := range lists {
		all.Close, all.Keep = append(all.Close, l.Close...), append(all.Keep, l.Keep...)
		all.Unfinished, all.Gone, all.Unread = all.Unfinished+l.Unfinished, all.Gone+l.Gone, all.Unread+l.Unread
	}
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetIndent("", "  ")
	return enc.Encode(all)
}

func leftOutPrivateIssues(w io.Writer, private *wiring.PlanStore) {
	links, err := importedLinks(private)
	if err == nil && len(links) > 0 {
		_, _ = fmt.Fprintf(w, "%d issue(s) of private tasks left out; --private includes them\n", len(links))
	}
}

func askYes(in io.Reader, out io.Writer, question string) (bool, error) {
	_, _ = fmt.Fprint(out, question)
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes", nil
}

// oneLine keeps what a file or an answer says to its own place in the list a
// person says yes to.
func oneLine(s string) string {
	return strings.Join(strings.Fields(application.PlainText(s)), " ")
}

func printClosings(w io.Writer, lists []*application.IssueClosings, applied bool) {
	say := func(format string, args ...any) { _, _ = fmt.Fprintf(w, format+"\n", args...) }
	part := func(title string, pick func(*application.IssueClosings) []application.IssueClosing) int {
		n := 0
		for _, l := range lists {
			for _, i := range pick(l) {
				if n == 0 {
					say("%s", title)
				}
				n++
				mark := ""
				if i.Private {
					mark = " (private)"
				}
				say("  %s  %s%s: %s", oneLine(i.Link), planning.Ref(oneLine(i.TaskID), planning.TaskTitle{Text: oneLine(i.Title), ImportedFrom: i.Link}), mark, oneLine(i.Why))
			}
		}
		return n
	}
	closed := func(want bool) func(*application.IssueClosings) []application.IssueClosing {
		return func(l *application.IssueClosings) (out []application.IssueClosing) {
			for _, i := range l.Close {
				if i.Closed == want {
					out = append(out, i)
				}
			}
			return out
		}
	}
	n := 0
	if applied {
		n += part("Closed:", closed(true))
		n += part("Not closed:", closed(false))
	} else {
		n += part("Can be closed:", closed(false))
	}
	can := n
	n += part("Stay open, look at these yourself:", func(l *application.IssueClosings) []application.IssueClosing { return l.Keep })
	unfinished, gone := 0, 0
	for _, l := range lists {
		unfinished, gone = unfinished+l.Unfinished, gone+l.Gone
	}
	if n == 0 {
		say("No issue of a finished task is open.")
	}
	if unfinished+gone > 0 {
		say("%d with an unfinished task, %d closed before.", unfinished, gone)
	}
	if can > 0 && !applied && !issuesApply {
		say("Nothing was closed. To close them: roady issues close --apply")
	}
}

func init() {
	f := issuesCloseCmd.Flags()
	f.BoolVar(&issuesApply, "apply", false, "Close them after showing the list and asking")
	f.BoolVar(&issuesPrivate, "private", false, "Also the issues of private tasks")
	f.BoolVar(&issuesJSON, "json", false, "Output JSON")
	issuesCmd.AddCommand(issuesCloseCmd)
	RootCmd.AddCommand(issuesCmd)
}
