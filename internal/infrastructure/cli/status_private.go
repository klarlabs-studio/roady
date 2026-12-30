package cli

import (
	"fmt"
	"time"

	"github.com/felixgeelhaar/roady/internal/infrastructure/wiring"
	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/spf13/cobra"
)

// privateStatus is what roady status knows of the project's private tasks:
// those the filters match, apart from the project's own figures.
type privateStatus struct {
	tasks []planning.Task
	board *planning.Board
	state *planning.ExecutionState
	plan  *planning.Plan
}

// readPrivateStatus applies the filters to the private tasks. labels is the
// project's filter, or nil when it has no plan to make one from.
func readPrivateStatus(cmd *cobra.Command, ws *wiring.PlanStore, statuses planning.StatusFilter, labels *planning.LabelFilter) (p privateStatus, err error) {
	var badLabel error
	err = readPrivate(ws, cmd.ErrOrStderr(), func(private *wiring.PlanStore) error {
		plan, err := private.Repo.LoadPlan()
		if plan == nil || err != nil {
			return err
		}
		if labels == nil {
			own, err := plan.LabelFilter(statusLabels, statusNoLabels)
			if err != nil {
				badLabel = err // the caller's mistake, not the store's
				return nil
			}
			labels = &own
		}
		state, err := private.Repo.LoadState()
		if err != nil {
			return err
		}
		board := planning.NewBoard(plan, state)
		p = privateStatus{tasks: filterTasks(plan.Tasks, board, statuses, *labels), board: board, state: state, plan: plan}
		return nil
	})
	if badLabel != nil {
		err = badLabel
	}
	return p, err
}

// print adds them to the text, in a part of their own.
func (p privateStatus) print() {
	if len(p.tasks) == 0 {
		return
	}
	fmt.Printf("\nPrivate tasks (%d, not in the figures above)\n", len(p.tasks))
	fmt.Println("----------------")
	printStatusTasks(limitTasks(p.board.SortTasks(p.tasks)), p.board, " (private)")
	if nd := application.RenderNeedsDecisions(application.NeedsDecisions(p.plan, p.state)); nd != "" {
		fmt.Print("\n" + nd)
	}
}

func (p privateStatus) json() privateJSONOutput {
	if !viewPrivate {
		return privateJSONOutput{LeftOut: len(p.tasks)}
	}
	var out privateJSONOutput
	now := time.Now()
	for _, t := range limitTasks(p.board.SortTasks(p.tasks)) {
		item := statusItem(t, p.board, p.state, now)
		item.Private = true
		out.Private = append(out.Private, item)
	}
	return out
}

// outputEmptyState says what the project lacks. It may have private tasks
// before it has a plan.
func outputEmptyState(cmd *cobra.Command, hint emptyStateStep, statuses planning.StatusFilter) error {
	var private privateStatus
	if (hint.Stage == "no-plan" || hint.Stage == "no-spec") && !snapshotMode {
		services, err := loadServicesForCurrentDir()
		if err != nil {
			return err
		}
		if private, err = readPrivateStatus(cmd, services.PlanStore, statuses, nil); err != nil {
			return err
		}
	}
	if statusJSON {
		return writeEmptyStateJSON(cmd, hint, private.json())
	}
	writeEmptyStateText(cmd, hint)
	private.print()
	return nil
}
