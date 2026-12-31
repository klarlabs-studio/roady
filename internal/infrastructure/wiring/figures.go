package wiring

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"time"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// FiguresNow is the clock of the figures.
var FiguresNow = time.Now

// FiguresRequest is what `roady status --figures --json` and roady_status with
// figures are asked. A nil field was not given.
type FiguresRequest struct {
	Root string
	// Project selects one project, and "" the tasks in none.
	Project *string
	Labels  []string
	Status  *string
	// Since is a date, and "" no limit.
	Since         string
	By            string
	InitiativeIDs []string
	PrivateIDs    []string
	// Public is set when the caller asked for public output.
	Public bool
}

// FiguresNames is what the caller calls the fields, for the refusals.
type FiguresNames struct {
	Project, Labels, Status, Since, By, Initiative, Private, Public string
}

// Check refuses what does not go together and what cannot be a value.
func (r FiguresRequest) Check(n FiguresNames) error {
	if r.Project != nil && *r.Project != "" {
		if err := checkFiguresProject(r.Root, *r.Project); err != nil {
			return err
		}
	}
	if len(r.InitiativeIDs) > 0 {
		narrowed := ""
		switch {
		case r.Project != nil:
			narrowed = n.Project
		case r.Labels != nil:
			narrowed = n.Labels
		case r.Status != nil:
			narrowed = n.Status
		}
		if narrowed != "" {
			return fmt.Errorf("%s narrows the figures of this repository; it cannot be used with %s", narrowed, n.Initiative)
		}
	}
	for _, id := range r.InitiativeIDs {
		if !planning.IsInitiativeID(id) {
			return fmt.Errorf("%s needs an initiative ID. See roady initiative list", n.Initiative)
		}
	}
	if r.Public && len(r.PrivateIDs) > 0 {
		return fmt.Errorf("%s cannot be used with %s", n.Private, n.Public)
	}
	if r.Public && len(r.InitiativeIDs) > 0 {
		return fmt.Errorf("%s cannot be used with %s: initiatives are only yours", n.Initiative, n.Public)
	}
	if r.By != "day" && r.By != "week" {
		return fmt.Errorf("%s must be day or week", n.By)
	}
	for _, id := range r.PrivateIDs {
		if !planning.IsPrivateID(id) {
			return fmt.Errorf("%s needs an exact private task ID", n.Private)
		}
	}
	if r.Since != "" {
		since, err := time.Parse(time.DateOnly, r.Since)
		if err != nil || since.Year() == 0 || since.Format(time.DateOnly) != r.Since {
			return fmt.Errorf("%s must be a date in YYYY-MM-DD format", n.Since)
		}
	}
	return nil
}

func checkFiguresProject(root, id string) error {
	const move = ". To move a separate plan, run roady project adopt"
	if !planning.IsProjectID(id) {
		return fmt.Errorf("invalid project id %q. See roady project list%s", id, move)
	}
	// A separate plan of 0.33 may have a name that looks like an id.
	names, err := storage.NewFilesystemRepository(root).SeparatePlans()
	if err != nil {
		return fmt.Errorf("%w%s", err, move)
	}
	if slices.Contains(names, id) {
		return fmt.Errorf("%q names a separate plan. Move it first with roady project adopt%s", id, move)
	}
	return nil
}

// ReadFigures answers a request. It only reads the repository and the private
// tasks; initiatives note in the user's data directory where they were found.
func ReadFigures(ctx context.Context, r FiguresRequest, n FiguresNames) (application.Figures, error) {
	var none application.Figures
	if err := r.Check(n); err != nil {
		return none, err
	}
	var statuses planning.StatusFilter
	if r.Status != nil {
		var err error
		if statuses, err = planning.ParseStatusFilter(*r.Status); err != nil {
			return none, err
		}
	}
	zone, err := LoadFiguresZone("/etc/localtime")
	if err != nil {
		return none, err
	}
	opt := application.FiguresOptions{
		Now: FiguresNow().In(zone), By: r.By, Project: r.Project, Labels: r.Labels, Statuses: statuses, PrivateIDs: r.PrivateIDs,
	}
	if r.Since != "" {
		if r.Since > opt.Now.Format(time.DateOnly) {
			return none, fmt.Errorf("%s cannot be in the future", n.Since)
		}
		since, _ := time.Parse(time.DateOnly, r.Since) // Check has parsed it
		opt.Since = &since
	}
	root, err := filepath.Abs(r.Root)
	if err != nil {
		return none, err
	}
	ws, err := OpenPlanStore(root)
	if err != nil {
		return none, fmt.Errorf("open plan store: %w", err)
	}
	opt.Commit, opt.Dirty, err = ws.Repo.RoadyRevision(ctx)
	if err != nil {
		return none, err
	}
	var private application.FigureTaskRepository
	if len(opt.PrivateIDs) > 0 {
		repo, err := storage.OpenPrivateReadOnly(ws.Repo)
		if err != nil {
			return none, fmt.Errorf("read the private tasks: %w", err)
		}
		if repo != nil {
			private = repo
		}
	}
	figures, err := application.ReadFigures(ws.Repo, private, opt)
	if err != nil {
		return none, err
	}
	if len(r.InitiativeIDs) > 0 {
		svc, err := NewInitiativeService(root, "") // nothing is written under a name
		if err != nil {
			return none, err
		}
		initiatives, err := svc.Figures(r.InitiativeIDs, opt)
		if err != nil {
			return none, err
		}
		figures.AddInitiatives(initiatives)
	}
	return figures, nil
}

// WriteFigures writes an answer as the CLI and MCP give it.
func WriteFigures(w io.Writer, figures any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(figures)
}
