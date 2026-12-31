package cli

import (
	"cmp"
	"fmt"
	"io"
	"strings"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/spf13/cobra"
)

func newProjectUpdateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update <project-id> --health on-track|at-risk|off-track -m <text>",
		Short: "Say how a project is going",
		Long: `Say how a project is going. roady adds what happened since the last
update from the audit log: tasks done, added and canceled, and dates moved.

The text is written into the repository, in .roady/events.jsonl. In a public
repository everybody can read it. An update is never edited; post a new one to
correct it.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			health, _ := cmd.Flags().GetString("health")
			text, _ := cmd.Flags().GetString("message")
			svc, err := projectService(&args[0])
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
			printUpdate(cmd.OutOrStdout(), u)
			return nil
		},
	}
	cmd.Flags().String("health", "", "on-track, at-risk or off-track")
	cmd.Flags().StringP("message", "m", "", "What is going on; written into the repository")
	cmd.Flags().Bool("json", false, "Print the update as JSON")
	return cmd
}

// updateAge is how old an update is, in the largest unit that fits.
func updateAge(u application.ProjectUpdate) string {
	if u.AgeHours == nil {
		return "dated after now"
	}
	n, unit := int(*u.AgeHours/24), "day"
	switch {
	case *u.AgeHours < 1.0/60:
		return "just now"
	case *u.AgeHours < 1:
		n, unit = int(*u.AgeHours*60), "minute"
	case *u.AgeHours < 24:
		n, unit = int(*u.AgeHours), "hour"
	}
	if n != 1 {
		unit += "s"
	}
	return fmt.Sprintf("%d %s ago", n, unit)
}

// printUpdates shows the newest update in full and one line for each before it.
func printUpdates(w io.Writer, p application.ProjectView) {
	if p.Update == nil {
		_, _ = fmt.Fprintln(w, "no update")
		return
	}
	printUpdate(w, *p.Update)
	if len(p.EarlierUpdates) > 0 {
		_, _ = fmt.Fprintln(w, "Earlier updates")
	}
	for _, u := range p.EarlierUpdates {
		first, _, more := strings.Cut(u.Text, "\n")
		if more {
			first += " …"
		}
		_, _ = fmt.Fprintf(w, "  %s  %s, %s: %s\n", u.At.Local().Format("2006-01-02 15:04"), u.Health.Word(), u.By, first)
	}
}

func printUpdate(w io.Writer, u application.ProjectUpdate) {
	by := u.By
	// An agent over MCP may give no name; its session is still recorded.
	if u.Agent != "" || u.SessionID != "" {
		by += fmt.Sprintf(" (agent %s, session %s)", cmp.Or(u.Agent, "not named"), u.SessionID)
	}
	_, _ = fmt.Fprintf(w, "%s — %s by %s, %s\n", u.Health.Word(), updateAge(u), by, u.At.Local().Format("2006-01-02 15:04"))
	// Indented, so that no line of the text passes for one of roady's.
	for line := range strings.SplitSeq(u.Text, "\n") {
		_, _ = fmt.Fprintln(w, "  "+line)
	}
	printFacts(w, u.Facts)
}

func printFacts(w io.Writer, f *application.UpdateFacts) {
	if f == nil {
		return
	}
	if f.Since == nil {
		reason := "not recorded"
		if len(f.Unknown) > 0 {
			reason = f.Unknown[0].Reason
		}
		_, _ = fmt.Fprintf(w, "What happened since before: unknown, %s\n", reason)
		return
	}
	_, _ = fmt.Fprintf(w, "Since %s\n", f.Since.Local().Format("2006-01-02 15:04"))
	reasons := map[string]string{}
	for _, u := range f.Unknown {
		reasons[u.Field] = u.Reason
	}
	for _, list := range []struct {
		label, field string
		ids          []string
	}{{"Done", "done", f.Done}, {"Added", "added", f.Added}, {"Canceled", "canceled", f.Canceled}} {
		switch {
		case list.ids == nil:
			_, _ = fmt.Fprintf(w, "  %s: unknown, %s\n", list.label, reasons[list.field])
		case len(list.ids) == 0:
			_, _ = fmt.Fprintf(w, "  %s: none\n", list.label)
		default:
			_, _ = fmt.Fprintf(w, "  %s: %d\n", list.label, len(list.ids))
			for _, id := range list.ids {
				title := planning.TaskTitle{Text: f.Titles[id], ImportedFrom: f.TitlesImportedFrom[id]}
				_, _ = fmt.Fprintln(w, "    "+planning.Ref(id, title))
			}
		}
	}
	for _, m := range f.DatesMoved {
		what := "Project"
		if m.Milestone != "" {
			what = "Milestone " + m.Name + " (" + m.Milestone + ")"
		}
		from, to := m.From, m.To
		if from == "" {
			from = "no date"
		}
		if to == "" {
			to = "no date"
		}
		_, _ = fmt.Fprintf(w, "  %s %s date: %s → %s\n", what, m.Field, from, to)
	}
}
