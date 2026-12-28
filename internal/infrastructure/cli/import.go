package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/felixgeelhaar/roady/internal/infrastructure/github"
	"github.com/felixgeelhaar/roady/internal/infrastructure/wiring"
	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/spf13/cobra"
)

var (
	importPrivate, importUpdate, importCreateLabels, importDryRun, importJSON bool
	importPublish                                                             bool
	importOnly                                                                []int
)

// Replaced by tests.
var (
	openIssues   = github.OpenIssues
	visibilityOf = github.VisibilityOf
)

var importCmd = &cobra.Command{
	Use:   "import",
	Short: "Take over work from another tracker",
}

var importGitHubCmd = &cobra.Command{
	Use:   "github [OWNER/REPO]",
	Short: "Add the open issues of a GitHub repository as tasks",
	Long: `Add the open issues of a GitHub repository as tasks. Without OWNER/REPO it is
the repository of the remote origin.

  roady import github --dry-run
  roady import github
  roady import github acme/app --issue 12 --issue 15 --private

A task gets the issue's title, text, labels and link. P1, P2 and P3 become the
priority high, medium and low; bug, enhancement and documentation become the
types Bug, Feature and Maintenance. Labels the project does not have are left
out and named, or defined with --create-labels. An issue with a priority and a
type counts as accepted, also when an issue template set them; every other one
waits in triage.

Running it again adds what is new and leaves every task that is there alone.
--update takes over the title and text where the issue differs.

Anybody can write an issue. Its text never becomes an acceptance check, a
dependency or anything else that roady runs, and agents get it as a quotation.

Issues of a private repository are not for everybody who can read this one.
roady asks GitHub first, and takes them only into the repository they are from,
or with --private. When GitHub does not say, it counts as private.

roady reads through gh when it is installed, otherwise with GH_TOKEN or
GITHUB_TOKEN from the environment. It stores no token and changes nothing on
GitHub.`,
	Args: cobra.MaximumNArgs(1),
	RunE: runImportGitHub,
}

func runImportGitHub(cmd *cobra.Command, args []string) error {
	ws, err := workspaceForTask("")
	if err != nil {
		return err
	}
	if _, err := ws.Repo.LoadSpec(); err != nil {
		return MapError(err)
	}
	if importPrivate && importCreateLabels {
		return errProjectLabels
	}
	repo, err := repoToImport(ws, args)
	if err != nil {
		return err
	}
	source, err := maySource(repo, visibilityOf(cmd.Context(), repo), isOrigin(ws, repo))
	if err != nil {
		return err
	}
	if importDryRun || !source.usual {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), source.line)
	}
	issues, err := openIssues(cmd.Context(), repo)
	if err != nil {
		return err
	}
	if issues, err = onlyIssues(issues, importOnly); err != nil {
		return err
	}
	target, other, err := importPlaces(ws)
	if err != nil {
		return err
	}
	elsewhere, err := importedLinks(other)
	if err != nil {
		return err
	}
	actor := resolveCurrentOwner(gitConfigUserName)
	if actor == "" {
		actor = "unknown-human"
	}
	got, err := application.NewCaptureService(target.Repo, target.Audit).ImportIssues(issues, application.IssueImportOptions{
		Actor: actor, DryRun: importDryRun, Update: importUpdate, CreateLabels: importCreateLabels,
		Elsewhere: elsewhere, Note: "Imported issues of " + repo,
	})
	if err != nil {
		return MapError(fmt.Errorf("import issues: %w", err))
	}
	if importJSON {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		err = enc.Encode(got)
	} else {
		printImport(cmd.OutOrStdout(), repo, len(issues), got)
	}
	if err == nil && len(got.Result.Rejected) > 0 {
		os.Exit(1)
	}
	return err
}

// importPlaces is where the tasks go and where the project's others are, nil
// when it has none there.
func importPlaces(ws *wiring.Workspace) (target, other *wiring.Workspace, err error) {
	if !importPrivate {
		private, err := ws.Private()
		return ws, private, err
	}
	private, err := privateForAdding(ws, importDryRun)
	return private, ws, err
}

func importedLinks(ws *wiring.Workspace) (map[string]bool, error) {
	links := map[string]bool{}
	if ws == nil {
		return links, nil
	}
	plan, err := ws.Repo.LoadPlan()
	if err != nil || plan == nil {
		return links, err
	}
	for _, t := range plan.Tasks {
		if t.Source.Doc != "" {
			links[t.Source.Doc] = true
		}
	}
	return links, nil
}

func repoToImport(ws *wiring.Workspace, args []string) (string, error) {
	if len(args) == 1 {
		return args[0], github.CheckRepo(args[0])
	}
	if repo := originRepo(ws); repo != "" {
		return repo, nil
	}
	return "", errors.New("the remote origin is not on github.com: name the repository as OWNER/REPO")
}

// originRepo is the project's own repository on GitHub, or "".
func originRepo(ws *wiring.Workspace) string {
	cmd := exec.Command("git", "remote", "get-url", "origin")
	cmd.Dir = ws.Repo.Root()
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return github.RepoOfRemote(string(out))
}

// isOrigin reports whether the project lies in a repository on GitHub: origin
// reads from there and pushes to there, and nowhere else.
func isOrigin(ws *wiring.Workspace, repo string) bool {
	for _, args := range [][]string{{"--all"}, {"--push", "--all"}} {
		cmd := exec.Command("git", append(append([]string{"remote", "get-url"}, args...), "origin")...) // #nosec G204 -- fixed options
		cmd.Dir = ws.Repo.Root()
		out, err := cmd.Output()
		if err != nil {
			return false
		}
		for line := range strings.Lines(string(out)) {
			if !strings.EqualFold(github.RepoOfRemote(line), repo) {
				return false
			}
		}
	}
	return true
}

// sourceDecision says why issues of a repository may be taken over. usual is
// set when there is nothing to tell outside a dry run.
type sourceDecision struct {
	line  string
	usual bool
}

// maySource decides whether issues may go into this project: those of a
// repository that is not public only stay among the same readers.
func maySource(repo string, seen github.Visibility, isOrigin bool) (sourceDecision, error) {
	is := repo + " is " + string(seen)
	if seen == github.Unknown {
		is = "GitHub does not say whether " + repo + " is public"
	}
	switch {
	case seen == github.Public:
		return sourceDecision{is + ": its issues may go anywhere.", true}, nil
	case importPrivate:
		return sourceDecision{is + ": its issues stay outside the repository, as --private says.", true}, nil
	case isOrigin:
		return sourceDecision{is + ": its issues go into .roady, which lies in the same repository.", false}, nil
	case importPublish:
		return sourceDecision{is + ": whoever can read this repository will be able to read its issues, as --publish-private-issues says.", false}, nil
	}
	return sourceDecision{}, fmt.Errorf("%s, and this project is another repository or pushes to one: whoever can read this one could read those issues. "+
		"Use --private to keep them outside, or --publish-private-issues if everybody may read them", is)
}

// onlyIssues picks issues by number. One that is not open is an error, so a
// slip does not pass as done.
func onlyIssues(issues []application.Issue, numbers []int) ([]application.Issue, error) {
	if len(numbers) == 0 {
		return issues, nil
	}
	var out []application.Issue
	for _, n := range numbers {
		i := slices.IndexFunc(issues, func(i application.Issue) bool { return i.Number == n })
		if i < 0 {
			return nil, fmt.Errorf("there is no open issue #%d", n)
		}
		out = append(out, issues[i])
	}
	return out, nil
}

func printImport(w io.Writer, repo string, open int, got *application.IssueImport) {
	line := func(format string, args ...any) { _, _ = fmt.Fprintf(w, format+"\n", args...) }
	line("Issues of %s: %d", repo, open)
	if len(got.Result.Rejected) > 0 {
		printCaptureResult(w, got.Result)
		return
	}
	line("  %d added: %d accepted, %d in triage (`roady triage`)", len(got.Added), got.Accepted, len(got.Added)-got.Accepted)
	if len(got.Updated) > 0 {
		line("  %d updated: %s", len(got.Updated), issueNumbers(got.Updated))
	}
	if got.Present > 0 {
		line("  %d there already, left as they are", got.Present)
	}
	if len(got.Differs) > 0 {
		line("    of these, other title or text than the task: %s (--update takes them over)", issueNumbers(got.Differs))
	}
	if got.Elsewhere > 0 {
		where := "private"
		if importPrivate {
			where = "public"
		}
		line("  %d left out: %s tasks already", got.Elsewhere, where)
	}
	for _, s := range got.Skipped {
		line("  #%d left out: %s", s.Number, s.Reason)
	}
	if len(got.LabelsLeftOut) > 0 {
		var labels []string
		for l, n := range got.LabelsLeftOut {
			labels = append(labels, fmt.Sprintf("%s (%d)", strconv.Quote(l), n))
		}
		sort.Strings(labels)
		line("  Labels left out: %s", strings.Join(labels, ", "))
	}
	if importDryRun {
		line("Dry run: nothing was written.")
	}
}

func issueNumbers(numbers []int) string {
	out := make([]string, 0, len(numbers))
	for _, n := range numbers {
		out = append(out, "#"+strconv.Itoa(n))
	}
	return strings.Join(out, ", ")
}

func init() {
	f := importGitHubCmd.Flags()
	f.BoolVar(&importPrivate, "private", false, "Keep the tasks outside the repository, where git never sees them")
	f.BoolVar(&importPublish, "publish-private-issues", false, "Take over issues of another repository that is not public: whoever can read this one can then read them")
	f.IntSliceVar(&importOnly, "issue", nil, "Only the issue with this number (repeatable)")
	f.BoolVar(&importUpdate, "update", false, "Take over title and text of issues that differ from their task")
	f.BoolVar(&importCreateLabels, "create-labels", false, "Define labels the project does not have instead of leaving them out")
	f.BoolVar(&importDryRun, "dry-run", false, "Report what would change without writing")
	f.BoolVar(&importJSON, "json", false, "Print the result as JSON")
	importGitHubCmd.MarkFlagsMutuallyExclusive("private", "publish-private-issues")
	importCmd.AddCommand(importGitHubCmd)
	RootCmd.AddCommand(importCmd)
}
