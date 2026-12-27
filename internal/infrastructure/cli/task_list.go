package cli

import (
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
)

// taskListCmd is the command agents reach for first. Before it existed,
// `roady task list` printed the task help and the agent guessed again.
var taskListCmd = &cobra.Command{
	Use:   "list",
	Short: "List tasks: all, or by --status (open, ready, pending, in_progress, blocked, done, verified, unassigned)",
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
		status := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(taskListStatus)), "-", "_")
		var tasks []project.TaskSummary
		switch status {
		case "", "all":
			status = "all"
			tasks, err = services.Plan.GetTaskSummaries(ctx)
		case "open":
			tasks, err = services.Plan.GetTaskSummaries(ctx)
			tasks = project.SelectOpen(tasks)
		case "ready":
			tasks, err = services.Plan.GetReadyTasks(ctx)
		case "unassigned":
			tasks, err = services.Plan.GetTasksByOwner(ctx, "")
		case string(planning.StatusPending), string(planning.StatusInProgress), string(planning.StatusBlocked),
			string(planning.StatusDone), string(planning.StatusVerified), "accepted":
			var all []project.TaskSummary
			all, err = services.Plan.GetTaskSummaries(ctx)
			for _, t := range all {
				if listStatus(t) == status {
					tasks = append(tasks, t)
				}
			}
		default:
			return fmt.Errorf("unknown --status %q: use all, open, ready, pending, in_progress, blocked, done, accepted, verified or unassigned", taskListStatus)
		}
		if err != nil {
			return MapError(fmt.Errorf("list tasks: %w", err))
		}
		tasks, err = project.SelectByDue(tasks, taskListDue, taskListSortDue, time.Local)
		if err != nil {
			return err
		}
		tasks = project.SelectByLabels(tasks, filter)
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
			if labels := planning.FormatLabels(t.Labels); labels != "" {
				title += " " + labels
			}
			if label := t.DueDate.Label(t.DueStatus); label != "" {
				title += " — " + label
			}
			_, _ = fmt.Fprintf(out, "  %-12s %-32s %s\n", "["+listStatus(t)+"]", t.ID, title)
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
	taskListCmd.Flags().StringVar(&taskListStatus, "status", "all", "all, open (not done yet), ready, pending, in_progress, blocked, done (awaiting verification), accepted, verified or unassigned")
	taskListCmd.Flags().IntVar(&taskListLimit, "limit", 50, "Show at most this many (0 for all)")
	taskListCmd.Flags().BoolVar(&taskQueryJSON, "json", false, "Output in JSON format")
	taskListCmd.Flags().StringVar(&taskListDue, "due", "", "Filter unfinished tasks by deadline: upcoming or overdue")
	taskListCmd.Flags().BoolVar(&taskListSortDue, "sort-due", false, "Sort by earliest deadline, with undated tasks last")
	taskListCmd.Flags().StringSliceVar(&taskListLabels, "label", nil, "Only tasks with all of these labels")
	taskListCmd.Flags().StringSliceVar(&taskListNoLabel, "no-label", nil, "Only tasks with none of these labels")
	taskCmd.AddCommand(taskListCmd)
}

// listStatus is the status task list shows and filters on. An accepted task
// is done, but not awaiting verification the way done is: status counts them
// apart, and so does the list.
func listStatus(t project.TaskSummary) string {
	if t.Accepted {
		return "accepted"
	}
	return string(t.Status)
}
