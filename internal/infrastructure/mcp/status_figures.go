package mcp

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/felixgeelhaar/roady/internal/infrastructure/wiring"
)

var figuresFieldNames = wiring.FiguresNames{
	Project: "project_id", Labels: "labels", Status: "status", Since: "since", By: "by",
	Initiative: "initiative_ids", Private: "private_task_ids",
}

// figuresOnly names a field that was given and means nothing without figures.
// An empty one was not: some clients send every field.
func (a StatusArgs) figuresOnly() string {
	switch {
	case a.Since != nil && *a.Since != "":
		return "since"
	case a.By != nil && *a.By != "":
		return "by"
	case a.ProjectID != nil && *a.ProjectID != "":
		return "project_id"
	case len(a.InitiativeIDs) > 0:
		return "initiative_ids"
	case len(a.PrivateTaskIDs) > 0:
		return "private_task_ids"
	}
	return ""
}

// notForFigures names a field that was given and cannot go with figures.
func (a StatusArgs) notForFigures() string {
	for _, f := range []struct {
		name  string
		given bool
	}{
		{"snapshot", bool(a.Snapshot)}, {"stats", bool(a.Stats)}, {"priority", a.Priority != ""}, {"due", a.Due != ""},
		{"without_labels", len(a.WithoutLabels) > 0}, {"ready", bool(a.Ready)}, {"blocked", bool(a.Blocked)},
		{"active", bool(a.Active)}, {"limit", a.Limit != 0},
	} {
		if f.given {
			return f.name
		}
	}
	return ""
}

// handleFigures is `roady status --figures --json`. It only reads, so it does
// not build the project's services.
func (s *Server) handleFigures(ctx context.Context, a StatusArgs) (any, error) {
	if name := a.notForFigures(); name != "" {
		return mcpErr(name + " cannot be used with figures"), nil
	}
	root := s.rootFor(a.ProjectPath)
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return mcpErr(fmt.Sprintf("project_path %q is not a directory", root)), nil
	}
	r := wiring.FiguresRequest{
		Root: root, Project: a.ProjectID, By: "week",
		InitiativeIDs: a.InitiativeIDs, PrivateIDs: a.PrivateTaskIDs,
	}
	if len(a.Labels) > 0 { // some clients send empty lists for what they do not use
		r.Labels = a.Labels
	}
	if a.Status != "" {
		r.Status = &a.Status
	}
	if a.Since != nil {
		r.Since = *a.Since
	}
	if a.By != nil {
		r.By = *a.By
	}
	figures, err := wiring.ReadFigures(ctx, r, figuresFieldNames)
	if err != nil {
		return mcpErr(err.Error()), nil
	}
	figures.LimitTasks(maxResponseItems, a.PrivateTaskIDs)
	var out strings.Builder
	if err := wiring.WriteFigures(&out, figures); err != nil {
		return mcpErrCause("Failed to format the figures.", err), nil
	}
	return out.String(), nil
}
