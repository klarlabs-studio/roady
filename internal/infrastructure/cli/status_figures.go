package cli

import (
	"fmt"

	"github.com/felixgeelhaar/roady/internal/infrastructure/wiring"
	"github.com/spf13/cobra"
)

var (
	statusFigures    bool
	statusSince      string
	statusBy         string
	statusPrivateIDs []string
	statusInitiative []string
)

var figuresFlagNames = wiring.FiguresNames{
	Project: "--project", Labels: "--label", Status: "--status", Since: "--since", By: "--by",
	Initiative: "--initiative", Private: "--private-task", Public: "--public",
}

func addFiguresFlags(cmd *cobra.Command) {
	f := cmd.Flags()
	f.BoolVar(&statusFigures, "figures", false, "Report task and project figures with --json")
	f.String("project", "", "With --figures: select a project by ID (empty selects unassigned tasks)")
	f.StringVar(&statusSince, "since", "", "With --figures: first date to count (YYYY-MM-DD)")
	f.StringVar(&statusBy, "by", "week", "With --figures: group counts by day or week")
	f.StringArrayVar(&statusPrivateIDs, "private-task", nil, "With --figures: include this exact private task ID (repeatable)")
	f.StringArrayVar(&statusInitiative, "initiative", nil, "With --figures: include this initiative by ID (repeatable)")
}

func checkFiguresFlags(cmd *cobra.Command) error {
	if !statusFigures {
		if cmd.Flags().Changed("project") {
			return fmt.Errorf("the project selector referred to a separate plan. Run roady project adopt")
		}
		for _, name := range []string{"since", "by", "private-task", "initiative"} {
			if cmd.Flags().Changed(name) {
				return fmt.Errorf("--%s requires --figures --json", name)
			}
		}
		return nil
	}
	if !statusJSON {
		return fmt.Errorf("--figures requires --json")
	}
	if viewPrivate {
		return fmt.Errorf("--figures requires an exact private task ID for each private task: use --private-task")
	}
	r, err := figuresRequest(cmd)
	if err != nil {
		return err
	}
	if err := r.Check(figuresFlagNames); err != nil {
		return err
	}
	for _, name := range []string{"snapshot", "priority", "due", "no-label", "ready", "blocked", "active", "limit"} {
		if cmd.Flags().Changed(name) {
			return fmt.Errorf("--%s cannot be used with --figures", name)
		}
	}
	return nil
}

func figuresRequest(cmd *cobra.Command) (wiring.FiguresRequest, error) {
	root, err := getProjectRoot()
	if err != nil {
		return wiring.FiguresRequest{}, err
	}
	r := wiring.FiguresRequest{
		Root: root, Project: optionalString(cmd, "project"), Status: optionalString(cmd, "status"),
		Since: statusSince, By: statusBy, InitiativeIDs: statusInitiative, PrivateIDs: statusPrivateIDs, Public: viewPublic,
	}
	if cmd.Flags().Changed("label") {
		r.Labels = statusLabels
	}
	return r, nil
}

func runStatusFigures(cmd *cobra.Command) error {
	r, err := figuresRequest(cmd)
	if err != nil {
		return err
	}
	figures, err := wiring.ReadFigures(cmd.Context(), r, figuresFlagNames)
	if err != nil {
		return MapError(err)
	}
	return wiring.WriteFigures(cmd.OutOrStdout(), figures)
}
