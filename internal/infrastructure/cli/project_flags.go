package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
	"github.com/spf13/cobra"
)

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

func projectFlags(cmd *cobra.Command, root string) (project, milestone *string, err error) {
	project, milestone = optionalString(cmd, "project"), optionalString(cmd, "milestone")
	if project != nil && *project != "" {
		if err := checkProjectArg(root, *project); err != nil {
			return nil, nil, err
		}
	}
	if milestone != nil && *milestone != "" {
		if err := checkMilestoneArg(*milestone); err != nil {
			return nil, nil, err
		}
	}
	return project, milestone, nil
}

func checkProjectArg(root, id string) error {
	if planning.IsProjectID(id) {
		return nil
	}
	if id != "" && storage.ValidateProjectName(id) == nil {
		ws, err := storage.NewFilesystemRepositoryForProject(root, id)
		if err != nil {
			return err
		}
		info, err := os.Stat(ws.ProjectBase())
		switch {
		case err == nil && info.IsDir():
			return fmt.Errorf("%q is a workspace name. Use --workspace %s. See roady project list for project ids", id, id)
		case err != nil && !os.IsNotExist(err):
			return err
		}
	}
	return fmt.Errorf("invalid project id %q. See roady project list", id)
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
	root, err := getProjectRoot()
	if err != nil {
		return nil, err
	}
	project, milestone, err := projectFlags(cmd, root)
	if err != nil {
		return nil, err
	}
	if private {
		return nil, errPrivateProject
	}
	return &application.ProjectAssignmentEdit{Task: id, RequireExisting: existing, Project: project, Milestone: milestone}, nil
}
