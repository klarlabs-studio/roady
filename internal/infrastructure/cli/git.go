package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

var gitCmd = &cobra.Command{
	Use:   "git",
	Short: "Git-based automation for Roady",
}

var gitSyncCmd = &cobra.Command{
	Use:   "sync",
	Args:  cobra.NoArgs,
	Short: "Scan recent git commits for task completion markers [roady:task-id]",
	Long: `Scan the last ten commits for [roady:task-id] marks and complete the tasks
they name whose work is merged: the commit is reachable from the default branch,
that of git config roady.defaultBranch, else of origin/HEAD. Otherwise the
commit is linked and the command says why the task stays open. A mark counts in the subject, or on a line of its own in the body,
also after a squash merge. One that is quoted (running text, code, a revert)
does not count, and the command says so.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		services, err := loadServicesForCurrentDir()
		if err != nil {
			return err
		}

		results, err := services.Git.SyncMarkers(10)
		if err != nil {
			return err
		}

		fmt.Printf("Scanning recent commits for Roady markers...\n")
		if len(results) == 0 {
			fmt.Println("No markers found.")
			return nil
		}

		for _, res := range results {
			fmt.Printf("- %s\n", res)
		}

		return nil
	},
}

func init() {
	gitCmd.AddCommand(gitSyncCmd)
	RootCmd.AddCommand(gitCmd)
}
