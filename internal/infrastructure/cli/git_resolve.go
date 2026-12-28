package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/spf13/cobra"
)

var (
	gitResolvePrefer string
	gitResolveDryRun bool
	gitResolveJSON   bool
)

var gitResolveCmd = &cobra.Command{
	Use:   "resolve",
	Args:  cobra.NoArgs,
	Short: "Merge roady's files after a git merge stopped on them",
	Long: `Merge plan.json, tasks.json, state.json and events.jsonl after a git merge,
rebase or cherry-pick stopped on them, and stage them.

Git compares lines, so two branches that each add a task conflict. This merges
by task and field instead: both tasks stay, and so do changes to different
fields of one task. When both sides worked on one task, its state is what the
audit log of both sides says. The plan stays approved only when both sides were
approved, or the other side did not change it.

What both sides changed differently is listed, and nothing is written until you
settle it with --prefer. In a rebase git swaps the sides: "theirs" is your own
commit.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		side, err := planning.ParseMergeSide(gitResolvePrefer)
		if err != nil {
			return err
		}
		services, err := loadServicesForCurrentDir()
		if err != nil {
			return err
		}
		res, err := services.Git.Resolve(application.ResolveOptions{Prefer: side, DryRun: gitResolveDryRun, Actor: resolveCurrentOwner(gitConfigUserName)})
		if err != nil {
			return MapError(err)
		}
		if gitResolveJSON {
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			if err := enc.Encode(res); err != nil {
				return err
			}
		} else {
			printResolved(cmd.OutOrStdout(), res)
		}
		if len(res.Conflicts) > 0 && side == "" && !gitResolveDryRun {
			return fmt.Errorf("%d conflict(s) need a decision; nothing was written", len(res.Conflicts))
		}
		return nil
	},
}

func printResolved(w io.Writer, res *application.ResolveResult) {
	say := func(format string, args ...any) { _, _ = fmt.Fprintf(w, format+"\n", args...) }
	switch {
	case len(res.Resolved) == 0:
		say("No merge stopped on roady's files.")
	case res.Applied:
		say("Merged and staged: %s", strings.Join(res.Resolved, ", "))
	default:
		say("To merge: %s", strings.Join(res.Resolved, ", "))
	}
	for _, c := range res.Conflicts {
		say("  %s, %s: ours %q, theirs %q", c.Item, c.Field, c.Ours, c.Theirs)
	}
	if len(res.Conflicts) > 0 && !res.Applied {
		say("Both sides changed these. Take one side for all of them: roady git resolve --prefer ours|theirs")
	}
	if len(res.FromLog) > 0 {
		say("Both sides worked on %s: their state follows the audit log.", strings.Join(res.FromLog, ", "))
	}
	if len(res.Reopened) > 0 {
		say("Open again, because their check changed: %s", strings.Join(res.Reopened, ", "))
	}
	if res.PlanApproval != "" && !planning.ApprovalStatus(res.PlanApproval).IsApproved() {
		say("The merged plan is %s: a person approves it with `roady plan approve`.", res.PlanApproval)
	}
	if len(res.Others) > 0 {
		say("Not merged, look at these yourself: %s", strings.Join(res.Others, ", "))
	}
}

func init() {
	gitResolveCmd.Flags().StringVar(&gitResolvePrefer, "prefer", "", "Side to take where both changed the same thing: ours or theirs")
	gitResolveCmd.Flags().BoolVar(&gitResolveDryRun, "dry-run", false, "Only say what would happen")
	gitResolveCmd.Flags().BoolVar(&gitResolveJSON, "json", false, "Output as JSON")
	gitCmd.AddCommand(gitResolveCmd)
}
