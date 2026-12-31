package cli

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/felixgeelhaar/roady/internal/infrastructure/wiring"
	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/spf13/cobra"
)

// initiativeService works from the repository -C names, or the current folder.
func initiativeService(id string) (*application.InitiativeService, error) {
	if id != "" && !planning.IsInitiativeID(id) {
		return nil, fmt.Errorf("invalid initiative id %q. See roady initiative list", id)
	}
	root, err := getProjectRoot()
	if err != nil {
		return nil, err
	}
	svc, err := wiring.NewInitiativeService(root, currentActor())
	if err != nil {
		return nil, err
	}
	ambient := wiring.AmbientProvenance()
	agent, session := ambient.Agent, ""
	if agent == "cli" { // a person at a terminal
		agent = ""
	}
	if ambient.SessionGiven {
		session = ambient.SessionID
	}
	return svc.As(agent, session), nil
}

func newInitiativeChangeCmd(add bool) *cobra.Command {
	cmd := &cobra.Command{Use: "edit <initiative-id>", Short: "Change an initiative, or add and take out projects", Args: cobra.ExactArgs(1)}
	cmd.Long = `Change an initiative.

--add-project takes a project of the repository you are in; -C names another
one. Adding a project again says anew where its repository is. Nothing is
written into the repository.`
	if add {
		cmd.Use, cmd.Short, cmd.Long = "add <name>", "Add an initiative", ""
	}
	flags := cmd.Flags()
	if add {
		flags.Bool("json", false, "Print the new id as JSON")
	} else {
		flags.String("name", "", "Initiative name")
		flags.String("add-project", "", "Put a project of this repository into it, by id")
		flags.String("remove-project", "", "Take a project out of it, by id")
	}
	flags.String("status", "", "Proposed, Planned, Active, Completed or Canceled")
	flags.StringP("description", "d", "", "Description (empty clears)")
	flags.String("owner", "", "Who answers for it (empty clears)")
	flags.String("target", "", "Target date, YYYY-MM-DD (empty clears)")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		edit := application.InitiativeEdit{
			Status: optionalString(cmd, "status"), Description: optionalString(cmd, "description"),
			Owner: optionalString(cmd, "owner"), Target: optionalString(cmd, "target"),
		}
		id := args[0]
		if add {
			edit.Name, id = &args[0], ""
		} else {
			edit.Name = optionalString(cmd, "name")
			edit.AddProject, _ = cmd.Flags().GetString("add-project")
			edit.RemoveProject, _ = cmd.Flags().GetString("remove-project")
		}
		svc, err := initiativeService(id)
		if err != nil {
			return err
		}
		id, err = svc.Change(id, add, edit)
		if err != nil {
			return err
		}
		if add {
			return printCreatedID(cmd, id)
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), "Initiative", id)
		return err
	}
	return cmd
}

func newInitiativeListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use: "list", Short: "List initiatives, their health and progress", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, err := initiativeService("")
			if err != nil {
				return err
			}
			all, err := svc.List()
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
				return writeProjectJSON(out, all)
			}
			if len(all) == 0 {
				_, err = fmt.Fprintln(out, "No initiatives.")
				return err
			}
			for _, i := range all {
				printInitiativeSummary(out, i)
			}
			return nil
		},
	}
	cmd.Flags().Bool("json", false, "Print the result as JSON")
	return cmd
}

func newInitiativeShowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use: "show <initiative-id>", Short: "Show one initiative and its projects", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := initiativeService(args[0])
			if err != nil {
				return err
			}
			view, err := svc.Show(args[0])
			if err != nil {
				return err
			}
			if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
				return writeProjectJSON(cmd.OutOrStdout(), view)
			}
			printInitiative(cmd.OutOrStdout(), view)
			return nil
		},
	}
	cmd.Flags().Bool("json", false, "Print the result as JSON")
	return cmd
}

func newInitiativeUpdateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update <initiative-id> --health on-track|at-risk|off-track -m <text>",
		Short: "Say how an initiative is going",
		Long: `Say how an initiative is going. roady adds what happened in each project
since the last update, from the audit logs it can read.

The update stays in your data directory; no repository is told. It is never
edited; post a new one to correct it.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			health, _ := cmd.Flags().GetString("health")
			text, _ := cmd.Flags().GetString("message")
			svc, err := initiativeService(args[0])
			if err != nil {
				return err
			}
			u, err := svc.PostUpdate(args[0], health, text)
			if err != nil {
				return err
			}
			if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
				return writeProjectJSON(cmd.OutOrStdout(), u)
			}
			printInitiativeHead(cmd.OutOrStdout(), u)
			printInitiativeFacts(cmd.OutOrStdout(), u.Projects)
			return nil
		},
	}
	cmd.Flags().String("health", "", "on-track, at-risk or off-track")
	cmd.Flags().StringP("message", "m", "", "What is going on")
	cmd.Flags().Bool("json", false, "Print the update as JSON")
	return cmd
}

func progressText(p application.ProjectProgress) string {
	if p.Total == 0 {
		return "no tasks"
	}
	return fmt.Sprintf("%d/%d done (%d%%), %d started", p.Done, p.Total, 100*p.Done/p.Total, p.Started)
}

func missingText(i application.InitiativeSummary) string {
	verb := "are"
	if i.NotReadable == 1 {
		verb = "is"
	}
	return fmt.Sprintf("%d of %d projects %s not readable here", i.NotReadable, len(i.Projects), verb)
}

func printInitiativeSummary(w io.Writer, i application.InitiativeSummary) {
	health := "no update"
	if u := i.Update; u != nil {
		health = u.Health.Word() + " (" + updateAge(application.ProjectUpdate{AgeHours: u.AgeHours}) + ")"
	}
	progress := progressText(i.Progress)
	switch {
	case len(i.Projects) == 0:
		progress = "no projects"
	case i.NotReadable == len(i.Projects):
		progress = "progress unknown"
	}
	if i.NotReadable > 0 {
		progress += " (" + missingText(i) + ")"
	}
	_, _ = fmt.Fprintf(w, "%s (%s) — %s, %s, %s\n", i.Name, i.ID, i.Status.Word(), health, progress)
}

func printInitiativeHead(w io.Writer, u application.InitiativeUpdateView) {
	printUpdate(w, application.ProjectUpdate{
		Health: u.Health, Text: u.Text, At: u.At, By: u.By, Agent: u.Agent, AgeHours: u.AgeHours,
	})
}

// nothingNew is a project that was read and where nothing happened.
func nothingNew(p application.InitiativeFactsView) bool {
	return p.Since != nil && p.Done != nil && p.Added != nil && p.Canceled != nil &&
		len(p.Done)+len(p.Added)+len(p.Canceled)+len(p.DatesMoved)+len(p.Unknown) == 0
}

// printInitiativeFacts names the projects with nothing new in one line, and
// spells out every other one.
func printInitiativeFacts(w io.Writer, projects []application.InitiativeFactsView) {
	names := map[string]int{}
	for _, p := range projects {
		names[p.Name]++
	}
	var quiet []string
	for _, p := range projects {
		name := application.PlainText(p.Name)
		if nothingNew(p) {
			if names[p.Name] > 1 { // forks and namesakes
				where := p.Remote
				if where == "" {
					where = p.Project
				}
				name += " (" + application.PlainText(where) + ")"
			}
			quiet = append(quiet, name)
			continue
		}
		_, _ = fmt.Fprintf(w, "%s (%s)\n", name, p.Project)
		printFacts(w, &application.UpdateFacts{
			Since: p.Since, Done: p.Done, Added: p.Added, Canceled: p.Canceled,
			DatesMoved: p.DatesMoved, Unknown: p.Unknown, Titles: p.Titles, TitlesImportedFrom: p.TitlesImportedFrom,
		})
	}
	if len(quiet) > 0 {
		_, _ = fmt.Fprintln(w, "Nothing new:", strings.Join(quiet, ", "))
	}
}

func printInitiative(w io.Writer, i application.InitiativeView) {
	printInitiativeSummary(w, i.InitiativeSummary)
	if i.Update == nil {
		_, _ = fmt.Fprintln(w, "no update")
	} else {
		printInitiativeHead(w, *i.Update)
	}
	printInitiativeProjects(w, i.InitiativeSummary)
	if i.Update != nil && len(i.Update.Projects) > 0 {
		_, _ = fmt.Fprintln(w, "Facts of the newest update")
		printInitiativeFacts(w, i.Update.Projects)
	}
	if len(i.EarlierUpdates) > 0 {
		_, _ = fmt.Fprintln(w, "Earlier updates")
		for _, u := range i.EarlierUpdates {
			first, _, more := strings.Cut(u.Text, "\n")
			if more {
				first += " …"
			}
			_, _ = fmt.Fprintf(w, "  %s  %s, %s: %s\n", u.At.Local().Format("2006-01-02 15:04"), u.Health.Word(), u.By, first)
		}
	}
	for _, f := range []struct{ label, value string }{
		{"Description", i.Description}, {"Owner", i.Owner}, {"Target", i.Target},
	} {
		if f.value != "" {
			_, _ = fmt.Fprintf(w, "%s: %s\n", f.label, f.value)
		}
	}
}

func printInitiativeProjects(w io.Writer, i application.InitiativeSummary) {
	if len(i.Projects) == 0 {
		return
	}
	_, _ = fmt.Fprintln(w, "Projects")
	for _, p := range i.Projects {
		where := p.Path
		if p.Repository != "" {
			where = p.Repository + ", " + p.Path
		}
		if !p.Readable {
			_, _ = fmt.Fprintf(w, "  %s (%s) — not readable here, last read on %s\n    %s\n    %s\n",
				p.Name, p.ID, p.LastRead.Local().Format(time.DateOnly), p.Reason, application.PlainText(where))
			continue
		}
		health := "no update"
		if u := p.Update; u != nil {
			health = u.Health.Word() + " (" + updateAge(*u) + ")"
		}
		_, _ = fmt.Fprintf(w, "  %s (%s) — %s, %s, %s\n    %s\n",
			p.Name, p.ID, p.Status.Word(), health, progressText(*p.Progress), application.PlainText(where))
	}
	if i.NotReadable > 0 {
		_, _ = fmt.Fprintf(w, "%s; the totals leave them out.\n", missingText(i))
	}
}

func init() {
	initiativeCmd := &cobra.Command{Use: "initiative", Short: "Collect projects across repositories and say how they are going"}
	initiativeCmd.AddCommand(newInitiativeChangeCmd(true), newInitiativeChangeCmd(false),
		newInitiativeListCmd(), newInitiativeShowCmd(), newInitiativeUpdateCmd())
	RootCmd.AddCommand(initiativeCmd)
}
