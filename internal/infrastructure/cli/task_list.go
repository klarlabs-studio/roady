package cli

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/project"
	"github.com/spf13/cobra"
)

var (
	taskListStatus  string
	taskListLimit   int
	taskListDue     string
	taskListSortDue bool
	taskListLabels  []string
	taskListNoLabel []string
	taskListPublic  bool
	taskListPrivate bool
)

// taskListCmd is the command agents reach for first. Before it existed,
// `roady task list` printed the task help and the agent guessed again.
var taskListCmd = &cobra.Command{
	Use:   "list",
	Short: "List tasks: all, or by --status (open, ready, triage, backlog, todo, in_progress, blocked, done, canceled, unassigned)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		services, err := loadServicesForCurrentDir()
		if err != nil {
			return err
		}
		plan, err := services.Plan.GetPlan()
		if err != nil {
			return MapError(fmt.Errorf("load plan: %w", err))
		}
		filter, err := plan.LabelFilter(taskListLabels, taskListNoLabel)
		if err != nil {
			return err
		}
		ctx := cmd.Context()
		status := strings.ReplaceAll(strings.ToLower(taskListStatus), "-", "_")
		if status == "" {
			status = "all"
		}
		var private []project.TaskSummary
		if !taskListPublic {
			if private, err = privateTasks(ctx, services.Workspace, cmd.ErrOrStderr(), taskListPrivate); err != nil {
				return err
			}
		}
		tasks, err := services.Plan.GetTaskSummaries(ctx)
		onlyPrivate := len(private) > 0 && (!taskQueryJSON || taskListPrivate) && errors.Is(err, project.ErrNoPlan)
		if err != nil && !onlyPrivate {
			return MapError(fmt.Errorf("list tasks: %w", err))
		}
		tasks = append(tasks, private...)
		if tasks, err = project.SelectTasks(tasks, status, ""); err != nil {
			return err
		}
		tasks, err = project.SelectByDue(tasks, taskListDue, taskListSortDue, time.Local)
		if err != nil {
			return err
		}
		tasks = project.SelectByLabels(tasks, filter)
		if taskQueryJSON && !taskListPrivate {
			tasks = leaveOutPrivate(tasks, cmd.ErrOrStderr())
		}
		total := len(tasks)
		if taskListLimit > 0 && total > taskListLimit {
			tasks = tasks[:taskListLimit]
		}
		title := fmt.Sprintf("Tasks (%s)", status)
		if taskQueryJSON {
			return outputTaskSummaries(title, tasks, true)
		}
		out := cmd.OutOrStdout()
		_, _ = fmt.Fprintf(out, "%s: %d\n", title, total)
		for _, t := range tasks {
			title := t.Title
			if t.Private {
				title += " (private)"
			}
			if labels := planning.FormatLabels(t.Labels); labels != "" {
				title += " " + labels
			}
			if label := t.DueDate.Label(t.DueStatus); label != "" {
				title += " — " + label
			}
			_, _ = fmt.Fprintf(out, "  %-15s %-32s %s\n", "["+t.View().Word()+"]", t.ID, title)
		}
		if total == 0 {
			_, _ = fmt.Fprintln(out, "  (none)")
		}
		if len(tasks) < total {
			_, _ = fmt.Fprintf(out, "  … %d more (--limit 0 for all)\n", total-len(tasks))
		}
		return nil
	},
}

func init() {
	taskListCmd.Flags().StringVar(&taskListStatus, "status", "all", "all, open (neither done nor canceled), ready, triage, backlog, todo, in_progress, blocked, done, verified, accepted, unverified, canceled or unassigned; several with commas")
	taskListCmd.Flags().IntVar(&taskListLimit, "limit", 50, "Show at most this many (0 for all)")
	taskListCmd.Flags().BoolVar(&taskQueryJSON, "json", false, "Output as a JSON array; private tasks only with --private, else stderr says how many are left out")
	taskListCmd.Flags().StringVar(&taskListDue, "due", "", "Filter unfinished tasks by deadline: upcoming or overdue")
	taskListCmd.Flags().BoolVar(&taskListSortDue, "sort-due", false, "Sort by earliest deadline, with undated tasks last")
	taskListCmd.Flags().StringSliceVar(&taskListLabels, "label", nil, "Only tasks with all of these labels")
	taskListCmd.Flags().StringSliceVar(&taskListNoLabel, "no-label", nil, "Only tasks with none of these labels")
	taskListCmd.Flags().BoolVar(&taskListPublic, "public", false, "Leave out private tasks")
	taskListCmd.Flags().BoolVar(&taskListPrivate, "private", false, "With --json: include private tasks (the text always has them)")
	taskListCmd.MarkFlagsMutuallyExclusive("public", "private")
	taskCmd.AddCommand(taskListCmd)
}
