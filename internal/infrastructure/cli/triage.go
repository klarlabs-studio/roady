package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/felixgeelhaar/roady/internal/infrastructure/wiring"
	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/spf13/cobra"
)

var (
	triageJSON, triageSnoozed, triageBacklog bool
	triagePriority, triageReason             string
	triageUntil                              string
	triageLabels                             []string
)

var triageCmd = &cobra.Command{
	Use:   "triage",
	Short: "Decide about new tasks: accept, decline or snooze",
	Long: `List the tasks waiting for a decision, oldest first, and decide about them.

A new task starts in triage. Nobody works on it, and roady next does not offer
it, until someone accepts it. Accepting needs a priority and a label of the
group Type; who accepted is recorded. Tasks that come with a new feature or
requirement wait for the plan's approval instead.

  roady triage
  roady triage accept task-crash --priority high --label bug
  roady triage accept task-idea -p low --label feature --backlog
  roady triage decline task-idea --reason "Out of scope"
  roady triage snooze task-idea --until 2027-01-15`,
	Args: cobra.NoArgs,
	RunE: runTriageList,
}

var triageListCmd = &cobra.Command{
	Use:   "list",
	Short: "List the tasks waiting for a decision, oldest first",
	Args:  cobra.NoArgs,
	RunE:  runTriageList,
}

func runTriageList(cmd *cobra.Command, _ []string) error {
	services, err := loadServicesForCurrentDir()
	if err != nil {
		return err
	}
	inbox, err := services.Task.Inbox(triageSnoozed)
	if err != nil {
		return MapError(err)
	}
	err = readPrivate(services.Workspace, cmd.ErrOrStderr(), func(private *wiring.Workspace) error {
		theirs, err := taskServiceFor(private).Inbox(triageSnoozed)
		if err != nil {
			return err
		}
		if triageJSON && !viewPrivate {
			inbox.PrivateLeftOut = len(theirs.Tasks)
			return nil
		}
		inbox = inbox.WithPrivate(theirs)
		return nil
	})
	if err != nil {
		return err
	}
	if triageJSON {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		return enc.Encode(inbox)
	}
	printInbox(cmd.OutOrStdout(), inbox)
	return nil
}

func printInbox(w io.Writer, inbox application.Inbox) {
	_, _ = fmt.Fprintf(w, "Triage: %d waiting for a decision\n", len(inbox.Tasks))
	for _, t := range inbox.Tasks {
		title := t.Title
		if t.Private {
			title += " (private)"
		}
		if labels := planning.FormatLabels(t.Labels); labels != "" {
			title += " " + labels
		}
		_, _ = fmt.Fprintf(w, "  %s  %-32s %s\n", t.Since.Local().Format("2006-01-02"), t.ID, title)
		var notes []string
		if t.Priority != "" {
			notes = append(notes, "priority "+t.Priority)
		}
		if len(t.Needs) > 0 {
			notes = append(notes, "needs "+strings.Join(t.Needs, " and "))
		}
		if t.SnoozedUntil != "" {
			notes = append(notes, "snoozed until "+string(t.SnoozedUntil))
		}
		if len(notes) > 0 {
			_, _ = fmt.Fprintf(w, "              %s\n", strings.Join(notes, "; "))
		}
	}
	if inbox.Snoozed > 0 {
		_, _ = fmt.Fprintf(w, "  (%d snoozed; --snoozed shows them)\n", inbox.Snoozed)
	}
}

// triageAction is a command that decides about one task.
func triageAction(use, short, done string, build func(*planning.Plan, string) (application.CaptureDoc, error)) *cobra.Command {
	return &cobra.Command{
		Use:   use + " <task-id>",
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, plan, err := loadEditPlanFor(args[0])
			if err != nil {
				return err
			}
			doc, err := build(plan, args[0])
			if err != nil {
				return err
			}
			return applyEdit(cmd, ws, doc, false, done+" "+args[0])
		},
	}
}

func init() {
	accept := triageAction("accept", "Accept a task: to Todo, or to the backlog with --backlog", "Accepted",
		func(p *planning.Plan, id string) (application.CaptureDoc, error) {
			return application.AcceptTaskDoc(p, id, application.AcceptTask{Priority: triagePriority, Labels: triageLabels, Backlog: triageBacklog})
		})
	accept.Flags().StringVarP(&triagePriority, "priority", "p", "", "low, medium or high")
	accept.Flags().StringSliceVar(&triageLabels, "label", nil, "Labels to add, e.g. bug")
	accept.Flags().BoolVar(&triageBacklog, "backlog", false, "To the backlog instead of Todo")

	decline := triageAction("decline", "Cancel a task, saying why", "Declined",
		func(p *planning.Plan, id string) (application.CaptureDoc, error) {
			return application.DeclineTaskDoc(p, id, triageReason)
		})
	decline.Flags().StringVar(&triageReason, "reason", "", "Why (required)")

	snooze := triageAction("snooze", "Hide a task from the list until a day, or until it changes", "Snoozed",
		func(p *planning.Plan, id string) (application.CaptureDoc, error) {
			return application.SnoozeTaskDoc(p, id, triageUntil)
		})
	snooze.Flags().StringVar(&triageUntil, "until", "", "YYYY-MM-DD (required)")

	for _, c := range []*cobra.Command{accept, decline, snooze} {
		c.Flags().BoolVar(&editDryRun, "dry-run", false, "Report what would change without writing")
		c.Flags().BoolVar(&editJSON, "json", false, "Print the result as JSON")
		triageCmd.AddCommand(c)
	}
	for _, c := range []*cobra.Command{triageCmd, triageListCmd} {
		c.Flags().BoolVar(&triageJSON, "json", false, "Print the list as JSON")
		c.Flags().BoolVar(&triageSnoozed, "snoozed", false, "Include snoozed tasks")
	}
	addPrivateFlags(triageCmd, triageListCmd)
	triageCmd.AddCommand(triageListCmd)
	RootCmd.AddCommand(triageCmd)
}
