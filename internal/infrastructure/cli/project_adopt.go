package cli

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/storage"
	"github.com/spf13/cobra"
)

func newProjectAdoptCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use: "adopt [NAME ...]", Short: "Move separate plans into this repository's plan",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, names []string) error {
			root, err := getProjectRoot()
			if err != nil {
				return err
			}
			dryRun, _ := cmd.Flags().GetBool("dry-run")
			keepGaps, _ := cmd.Flags().GetBool("keep-log-gaps")
			result, err := application.AdoptProjects(cmd.Context(), storage.NewFilesystemRepository(root), application.AdoptionOptions{
				Names: names, DryRun: dryRun, KeepLogGaps: keepGaps, Actor: currentActor(),
			})
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
				return writeProjectJSON(out, result)
			}
			return printAdoption(out, result)
		},
	}
	cmd.Flags().Bool("dry-run", false, "Show the migration without writing files")
	cmd.Flags().Bool("json", false, "Print the result as JSON")
	cmd.Flags().Bool("keep-log-gaps", false, "Keep existing audit gaps and unhashed entries. Audit verify still reports them")
	return cmd
}

func printAdoption(out io.Writer, result *application.AdoptionResult) error {
	if len(result.Projects) == 0 {
		_, err := fmt.Fprintln(out, "No separate plans. There is nothing to do.")
		return err
	}
	var report strings.Builder
	verb := "Adopted"
	if result.DryRun {
		verb = "Would adopt"
	}
	if result.Created {
		if result.DryRun {
			report.WriteString("Would create a root plan.\n")
		} else {
			report.WriteString("Created a root plan.\n")
		}
	}
	for _, p := range result.Projects {
		_, _ = fmt.Fprintf(&report, "%s %s as %s (%s, %s).\n", verb, p.Source, p.Name, p.ID, p.Status.Word())
		for _, group := range []struct {
			name string
			ids  map[string]string
		}{
			{"task", p.Tasks}, {"feature", p.Features}, {"requirement", p.Requirements},
			{"goal", p.Goals}, {"decision", p.Decisions}, {"constraint", p.Constraints},
		} {
			same := 0
			for _, old := range slices.Sorted(maps.Keys(group.ids)) {
				if group.ids[old] == old {
					same++
					continue
				}
				_, _ = fmt.Fprintf(&report, "  %s %s → %s\n", group.name, old, group.ids[old])
			}
			if same > 0 {
				_, _ = fmt.Fprintf(&report, "  %s ids kept: %d\n", group.name, same)
			}
		}
	}
	report.WriteString(result.Approval + "\n")
	for _, warning := range result.Warnings {
		report.WriteString(warning + "\n")
	}
	_, err := io.WriteString(out, report.String())
	return err
}
