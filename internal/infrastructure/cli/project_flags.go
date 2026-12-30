package cli

import (
	"errors"
	"fmt"
	"slices"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
	"github.com/spf13/cobra"
)

const adoptCommand = "roady project adopt"

var errPrivateProject = errors.New("a private task cannot belong to a project or milestone")

func optionalString(cmd *cobra.Command, name string) *string {
	if !cmd.Flags().Changed(name) {
		return nil
	}
	value, _ := cmd.Flags().GetString(name)
	return &value
}

func addProjectFlags(cmd *cobra.Command, project, milestone string) {
	cmd.Flags().String("project", "", project)
	cmd.Flags().String("milestone", "", milestone)
}

func hasProjectFlags(cmd *cobra.Command) bool {
	return cmd.Flags().Changed("project") || cmd.Flags().Changed("milestone")
}

func projectFlags(cmd *cobra.Command) (project, milestone *string, err error) {
	project, milestone = optionalString(cmd, "project"), optionalString(cmd, "milestone")
	if project != nil && *project != "" {
		if err := checkProjectArg(*project); err != nil {
			return nil, nil, fmt.Errorf("%w. To move a separate plan, run roady project adopt", err)
		}
	}
	if milestone != nil && *milestone != "" {
		if err := checkMilestoneArg(*milestone); err != nil {
			return nil, nil, err
		}
	}
	return project, milestone, nil
}

func checkProjectArg(id string) error {
	if !planning.IsProjectID(id) {
		return fmt.Errorf("invalid project id %q. See roady project list", id)
	}
	// A separate plan of 0.33 may have a name that looks like an id.
	root, err := getProjectRoot()
	if err != nil {
		return err
	}
	names, err := storage.NewFilesystemRepository(root).SeparatePlans()
	if err != nil {
		return err
	}
	if slices.Contains(names, id) {
		return fmt.Errorf("%q names a separate plan. Move it first with %s", id, adoptCommand)
	}
	return nil
}

func checkMilestoneArg(id string) error {
	if !planning.IsMilestoneID(id) {
		return fmt.Errorf("invalid milestone id %q. See roady project list, then roady project show PROJECT-ID", id)
	}
	return nil
}

func taskProjectChange(cmd *cobra.Command, id string, existing, private bool) (*application.ProjectAssignmentEdit, error) {
	if !hasProjectFlags(cmd) {
		return nil, nil
	}
	project, milestone, err := projectFlags(cmd)
	if err != nil {
		return nil, err
	}
	if private {
		return nil, errPrivateProject
	}
	return &application.ProjectAssignmentEdit{Task: id, RequireExisting: existing, Project: project, Milestone: milestone}, nil
}

// showAdoptionHint names the command when 0.33 left separate plans behind.
func showAdoptionHint(cmd *cobra.Command, jsonOut bool) {
	root, err := getProjectRoot()
	if err != nil {
		return // the command itself reports an invalid root
	}
	names, err := storage.NewFilesystemRepository(root).SeparatePlans()
	if err != nil || len(names) == 0 {
		return
	}
	out := cmd.OutOrStdout()
	if jsonOut {
		out = cmd.ErrOrStderr()
	}
	_, _ = fmt.Fprintf(out, "Separate plans in .roady/projects can be moved with %s.\n", adoptCommand)
}
