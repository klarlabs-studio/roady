package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

var (
	submitRef       string
	submitOverride  string
	returnReason    string
	returnUnclaimed bool
)

var taskSubmitCmd = &cobra.Command{
	Use:   "submit <task-id>",
	Short: "Put finished work up for review: your claim ends and it waits to be read",
	Long: `Say that your work on a task is finished and somebody has to read it. The
task is in review: not claimed, not done, and what depends on it waits.
` + "`roady task complete`" + ` takes it as done, ` + "`roady task return`" + ` hands it back, and
` + "`roady git sync`" + ` completes it once its marked commit is merged into the default
branch (docs/coordination.md).`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ws, err := planStoreForTask(args[0])
		if err != nil {
			return err
		}
		svc := taskServiceFor(ws)
		if submitOverride != "" {
			svc = svc.OverridingClaim(submitOverride)
		}
		if err := svc.Submit(args[0], currentActor(), submitRef); err != nil {
			return MapError(fmt.Errorf("failed to submit task: %w", err))
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "Task %s is in review.\n", taskRefFor(args[0]))
		return err
	},
}

var taskReturnCmd = &cobra.Command{
	Use:   "return <task-id>",
	Short: "Hand a task in review back, saying what is missing",
	Long: `Return a task from review. It is in progress again, claimed by whoever
finished it. When they hold other work or are gone, --unclaimed puts it back
into Todo for anybody.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ws, err := planStoreForTask(args[0])
		if err != nil {
			return err
		}
		if err := taskServiceFor(ws).Return(args[0], currentActor(), returnReason, returnUnclaimed); err != nil {
			return MapError(fmt.Errorf("failed to return task: %w", err))
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "Task %s returned from review.\n", taskRefFor(args[0]))
		return err
	},
}

func init() {
	taskSubmitCmd.Flags().StringVar(&submitRef, "ref", "", "The commit or pull request to read")
	taskSubmitCmd.Flags().StringVar(&submitOverride, "override", "", "Submit a task someone else holds the claim on (a person's decision), recording this reason")
	taskReturnCmd.Flags().StringVar(&returnReason, "reason", "", "What is missing (required)")
	taskReturnCmd.Flags().BoolVar(&returnUnclaimed, "unclaimed", false, "Put it back into Todo for anybody instead of claiming it for who finished it")
	taskCmd.AddCommand(taskSubmitCmd, taskReturnCmd)
}
