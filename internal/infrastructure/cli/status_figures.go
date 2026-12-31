package cli

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
	"github.com/spf13/cobra"
)

var (
	statusFigures    bool
	statusSince      string
	statusBy         string
	statusPrivateIDs []string
	statusInitiative []string
	statusFiguresNow = time.Now
)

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
	if _, _, err := projectFlags(cmd); err != nil {
		return err
	}
	if !statusJSON {
		return fmt.Errorf("--figures requires --json")
	}
	if viewPrivate {
		return fmt.Errorf("--figures requires an exact private task ID for each private task: use --private-task")
	}
	if len(statusInitiative) > 0 {
		for _, name := range []string{"project", "label", "status"} {
			if cmd.Flags().Changed(name) {
				return fmt.Errorf("--%s narrows the figures of this repository; it cannot be used with --initiative", name)
			}
		}
	}
	for _, id := range statusInitiative {
		if !planning.IsInitiativeID(id) {
			return fmt.Errorf("--initiative needs an initiative ID. See roady initiative list")
		}
	}
	if viewPublic && len(statusPrivateIDs) > 0 {
		return fmt.Errorf("--private-task cannot be used with --public")
	}
	if viewPublic && len(statusInitiative) > 0 {
		return fmt.Errorf("--initiative cannot be used with --public: initiatives are only yours")
	}
	for _, name := range []string{"snapshot", "priority", "due", "no-label", "ready", "blocked", "active", "limit"} {
		if cmd.Flags().Changed(name) {
			return fmt.Errorf("--%s cannot be used with --figures", name)
		}
	}
	return nil
}

func figuresOptions(statuses planning.StatusFilter) (application.FiguresOptions, error) {
	if statusBy != "day" && statusBy != "week" {
		return application.FiguresOptions{}, fmt.Errorf("--by must be day or week")
	}
	for _, id := range statusPrivateIDs {
		if !planning.IsPrivateID(id) {
			return application.FiguresOptions{}, fmt.Errorf("--private-task needs an exact private task ID")
		}
	}
	zone, err := loadFiguresZone("/etc/localtime")
	if err != nil {
		return application.FiguresOptions{}, err
	}
	opt := application.FiguresOptions{
		Now: statusFiguresNow().In(zone), By: statusBy, Labels: statusLabels, Statuses: statuses, PrivateIDs: statusPrivateIDs,
	}
	if statusSince != "" {
		since, err := time.Parse(time.DateOnly, statusSince)
		if err != nil || since.Year() == 0 || since.Format(time.DateOnly) != statusSince {
			return application.FiguresOptions{}, fmt.Errorf("--since must be a date in YYYY-MM-DD format")
		}
		if statusSince > opt.Now.Format(time.DateOnly) {
			return application.FiguresOptions{}, fmt.Errorf("--since cannot be in the future")
		}
		opt.Since = &since
	}
	return opt, nil
}

func runStatusFigures(cmd *cobra.Command, statuses planning.StatusFilter) error {
	opt, err := figuresOptions(statuses)
	if err != nil {
		return err
	}
	root, err := getProjectRoot()
	if err != nil {
		return err
	}
	opt.Project, _, err = projectFlags(cmd)
	if err != nil {
		return err
	}
	ws, err := planStoreFor(root)
	if err != nil {
		return err
	}
	opt.Commit, opt.Dirty, err = ws.Repo.RoadyRevision(cmd.Context())
	if err != nil {
		return err
	}
	var private application.FigureTaskRepository
	if len(opt.PrivateIDs) > 0 {
		repo, err := storage.OpenPrivateReadOnly(ws.Repo)
		if err != nil {
			return fmt.Errorf("read the private tasks: %w", err)
		}
		if repo != nil {
			private = repo
		}
	}
	figures, err := application.ReadFigures(ws.Repo, private, opt)
	if err != nil {
		return MapError(err)
	}
	if len(statusInitiative) > 0 {
		svc, err := initiativeService("")
		if err != nil {
			return err
		}
		initiatives, err := svc.Figures(statusInitiative, opt)
		if err != nil {
			return err
		}
		figures.AddInitiatives(initiatives)
	}
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetIndent("", "  ")
	return enc.Encode(figures)
}
