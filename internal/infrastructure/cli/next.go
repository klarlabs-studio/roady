package cli

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/felixgeelhaar/roady/internal/infrastructure/wiring"
	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/spf13/cobra"
)

var nextJSON bool
var nextOwner string
var nextSortDue bool

var nextCmd = &cobra.Command{
	Use:   "next",
	Args:  cobra.NoArgs,
	Short: "Brief on the task you are on, or should start next",
	Long: `Print a compact brief of your current task — or, when none is in progress,
the ready task to start next: why it exists (with its doc:line), what done means
and the last check result, what it depends on and unblocks, and the working
rules.

It is small enough to inject into an agent's context unconditionally: at
session start, after compaction, or every few steps. Agents rarely ask for
their plan on their own; showing it to them is what keeps them on it.

It shows private tasks too, title and text. Use --public where the output goes
to somebody who should not see them.

"You" is ROADY_USER, in an agent session the agent, else git user.name or USER — the same identity as
'roady task mine'. Use --owner to brief someone else.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		root, err := getProjectRoot()
		if err != nil {
			return fmt.Errorf("resolve project path: %w", err)
		}
		ws, err := planStoreFor(root)
		if err != nil {
			return err
		}
		owner := nextOwner
		if owner == "" {
			owner = resolveCurrentOwner(gitConfigUserName)
		}
		show := allPrivate
		if nextJSON && !viewPrivate {
			show = countPrivate
		}
		brief, err := briefWithPrivate(cmd, ws, owner, nextSortDue, show)
		if err != nil {
			return MapError(err)
		}
		if nextJSON {
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(brief)
		}
		_, err = fmt.Fprint(cmd.OutOrStdout(), brief.Render())
		return err
	},
}

// What a brief says about private tasks.
type privateInBrief int

const (
	allPrivate     privateInBrief = iota
	countPrivate                  // only how many are open
	startedPrivate                // only what the owner is working on
)

// briefWithPrivate is the brief on the project's tasks and the private ones.
func briefWithPrivate(cmd *cobra.Command, ws *wiring.PlanStore, owner string, sortDue bool, show privateInBrief) (*application.TaskBrief, error) {
	brief, err := taskServiceFor(ws).BriefWithDueOrder(cmd.Context(), owner, sortDue)
	if err != nil {
		return nil, err
	}
	if show == countPrivate {
		_ = readPrivate(ws, io.Discard, func(private *wiring.PlanStore) error {
			taskServiceFor(private).Heartbeat(owner) // as every brief does
			return nil
		})
		tasks, err := privateTasks(cmd, ws)
		for _, t := range tasks {
			if !t.Status.Closed() {
				brief.PrivateLeftOut++
			}
		}
		return brief, err
	}
	err = readPrivate(ws, cmd.ErrOrStderr(), func(private *wiring.PlanStore) error {
		theirs, err := taskServiceFor(private).BriefWithDueOrder(cmd.Context(), owner, sortDue)
		if err != nil {
			return err
		}
		if show == startedPrivate {
			if theirs.Mode != "active" {
				return nil
			}
			theirs.Next = nil
		}
		brief = brief.WithPrivate(theirs, sortDue)
		return nil
	})
	return brief, err
}

func init() {
	addPrivateFlags(nextCmd)
	nextCmd.Flags().BoolVar(&nextJSON, "json", false, "Print the brief as JSON")
	nextCmd.Flags().StringVar(&nextOwner, "owner", "", "Brief for this owner instead of you")
	nextCmd.Flags().BoolVar(&nextSortDue, "sort-due", false, "Suggest ready tasks by earliest deadline")
	RootCmd.AddCommand(nextCmd)
}
