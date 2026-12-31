package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/spf13/cobra"
)

func projectService(projectID *string) (*application.ProjectService, error) {
	root, err := getProjectRoot()
	if err != nil {
		return nil, err
	}
	if projectID != nil {
		if err := checkProjectArg(*projectID); err != nil {
			return nil, err
		}
	}
	ws, err := planStoreFor(root)
	if err != nil {
		return nil, err
	}
	if !ws.Repo.IsInitialized() {
		return nil, fmt.Errorf("run `roady init` first")
	}
	return application.NewProjectService(ws.Repo, ws.Audit, currentActor()), nil
}

func newProjectChangeCmd(add bool) *cobra.Command {
	cmd := &cobra.Command{Use: "edit <project-id>", Short: "Change a project", Args: cobra.ExactArgs(1)}
	if add {
		cmd.Use, cmd.Short = "add <name>", "Add a project"
		cmd.Args = func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 || strings.TrimSpace(args[0]) == "" {
				return fmt.Errorf("give the project a name")
			}
			return cobra.ExactArgs(1)(cmd, args)
		}
	}
	flags := cmd.Flags()
	if !add {
		flags.String("name", "", "Project name")
	} else {
		flags.Bool("json", false, "Print the new id as JSON")
	}
	flags.String("status", "", "Backlog, Planned, In Progress, Completed or Canceled")
	flags.StringP("description", "d", "", "Description (empty clears)")
	flags.String("lead", "", "Project lead (empty clears)")
	flags.String("start", "", "Start date, YYYY-MM-DD (empty clears)")
	flags.String("target", "", "Target date, YYYY-MM-DD (empty clears)")
	flags.String("link", "", "Project link (empty clears)")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		edit := application.ProjectEdit{
			Status: optionalString(cmd, "status"), Description: optionalString(cmd, "description"),
			Lead: optionalString(cmd, "lead"), Start: optionalString(cmd, "start"),
			Target: optionalString(cmd, "target"), Link: optionalString(cmd, "link"),
		}
		id := args[0]
		var projectID *string
		if add {
			edit.Name, id = &args[0], ""
		} else {
			edit.Name = optionalString(cmd, "name")
			projectID = &id
		}
		svc, err := projectService(projectID)
		if err != nil {
			return err
		}
		id, err = svc.ChangeProject(id, add, edit)
		if err != nil {
			return err
		}
		if add {
			return printCreatedID(cmd, id)
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), "Project", id)
		return err
	}
	return cmd
}

func newMilestoneChangeCmd(add bool) *cobra.Command {
	cmd := &cobra.Command{Use: "edit <milestone-id>", Short: "Change a milestone", Args: cobra.ExactArgs(1)}
	if add {
		cmd.Use, cmd.Short = "add <project-id> <name>", "Add a milestone"
		cmd.Args = cobra.ExactArgs(2)
	}
	flags := cmd.Flags()
	if !add {
		flags.String("name", "", "Milestone name")
	} else {
		flags.Bool("json", false, "Print the new id as JSON")
	}
	flags.StringP("description", "d", "", "Description (empty clears)")
	flags.String("target", "", "Target date, YYYY-MM-DD (empty clears)")
	flags.Int("order", 0, "Display order")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		edit := application.MilestoneEdit{
			Description: optionalString(cmd, "description"),
			Target:      optionalString(cmd, "target"),
		}
		if flags.Changed("order") {
			order, err := flags.GetInt("order")
			if err != nil {
				return err
			}
			edit.Order = &order
		}
		id := args[0]
		var project string
		var projectID *string
		if add {
			project, projectID = args[0], &args[0]
			edit.Name, id = &args[1], ""
		} else {
			if err := checkMilestoneArg(id); err != nil {
				return err
			}
			edit.Name = optionalString(cmd, "name")
		}
		svc, err := projectService(projectID)
		if err != nil {
			return err
		}
		id, err = svc.ChangeMilestone(project, id, add, edit)
		if err != nil {
			return err
		}
		if add {
			return printCreatedID(cmd, id)
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), "Milestone", id)
		return err
	}
	return cmd
}

var removeMilestoneCmd = &cobra.Command{
	Use: "remove <milestone-id>", Short: "Remove a milestone",
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := checkMilestoneArg(args[0]); err != nil {
			return err
		}
		svc, err := projectService(nil)
		if err != nil {
			return err
		}
		n, err := svc.RemoveMilestone(args[0])
		if err != nil {
			return err
		}
		noun := "tasks"
		if n == 1 {
			noun = "task"
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "Removed milestone %s. %d %s kept in the project.\n", args[0], n, noun)
		return err
	},
}

var projectListCmd = &cobra.Command{
	Use: "list", Short: "List projects and progress", Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		jsonOut, _ := cmd.Flags().GetBool("json")
		showAdoptionHint(cmd, jsonOut)
		svc, err := projectService(nil)
		if err != nil {
			return err
		}
		projects, err := svc.List()
		if err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		if jsonOut {
			return writeProjectJSON(out, projects)
		}
		if len(projects) == 0 {
			_, err = fmt.Fprintln(out, "No projects.")
			return err
		}
		for _, p := range projects {
			printProjectSummary(out, p)
		}
		return nil
	},
}

var projectShowCmd = &cobra.Command{
	Use: "show <project-id>", Short: "Show one project, its milestones and tasks",
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		svc, err := projectService(&args[0])
		if err != nil {
			return err
		}
		p, err := svc.Show(args[0])
		if err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
			return writeProjectJSON(out, p)
		}
		printProject(out, p)
		return nil
	},
}

func printProjectSummary(w io.Writer, p application.ProjectSummary) {
	progress := "no tasks"
	if n := p.Progress; n.Total > 0 {
		percent := 100 * n.Done / n.Total
		progress = fmt.Sprintf("%d/%d done (%d%%), %d started", n.Done, n.Total, percent, n.Started)
	}
	health := "no update"
	if u := p.Update; u != nil {
		health = u.Health.Word() + " (" + updateAge(*u) + ")"
	}
	_, _ = fmt.Fprintf(w, "%s (%s) — %s, %s, %s\n", p.Name, p.ID, p.Status.Word(), progress, health)
}

func printProject(w io.Writer, p application.ProjectView) {
	printProjectSummary(w, p.ProjectSummary)
	printUpdates(w, p)
	for _, f := range []struct{ label, value string }{
		{"Description", p.Description}, {"Lead", p.Lead}, {"Start", p.Start}, {"Target", p.Target}, {"Link", p.Link},
	} {
		if f.value != "" {
			_, _ = fmt.Fprintf(w, "%s: %s\n", f.label, f.value)
		}
	}
	names := map[string]string{}
	if len(p.Milestones) > 0 {
		_, _ = fmt.Fprintln(w, "Milestones")
		for _, m := range p.Milestones {
			names[m.ID] = m.Name
			_, _ = fmt.Fprintf(w, "  %s (%s)\n", m.Name, m.ID)
			if m.Target != "" {
				_, _ = fmt.Fprintln(w, "    Target:", m.Target)
			}
			if m.Description != "" {
				_, _ = fmt.Fprintln(w, "   ", m.Description)
			}
		}
	}
	if len(p.Tasks) > 0 {
		_, _ = fmt.Fprintln(w, "Tasks")
		for _, t := range p.Tasks {
			milestone := ""
			if t.Milestone != "" {
				milestone = " (" + names[t.Milestone] + ")"
			}
			title := t.Title
			if t.ImportedFrom != "" {
				title += " (title of an issue)"
			}
			_, _ = fmt.Fprintf(w, "  [%s] %s  %s%s\n", t.Status.Label(), t.ID, title, milestone)
		}
	}
}

func writeProjectJSON(w io.Writer, value any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(value)
}

func printCreatedID(cmd *cobra.Command, id string) error {
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]string{"id": id})
	}
	_, err := fmt.Fprintln(cmd.OutOrStdout(), id)
	return err
}

func init() {
	projectCmd := &cobra.Command{Use: "project", Short: "Group tasks into projects and milestones"}
	milestoneCmd := &cobra.Command{Use: "milestone", Short: "Manage a project's milestones"}
	milestoneCmd.AddCommand(newMilestoneChangeCmd(true), newMilestoneChangeCmd(false), removeMilestoneCmd)
	projectCmd.AddCommand(newProjectChangeCmd(true), newProjectChangeCmd(false), projectListCmd, projectShowCmd, newProjectAdoptCmd(), newProjectUpdateCmd(), milestoneCmd)
	for _, cmd := range []*cobra.Command{projectListCmd, projectShowCmd} {
		cmd.Flags().Bool("json", false, "Print the result as JSON")
	}
	RootCmd.AddCommand(projectCmd)
}
