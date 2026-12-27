package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/spf13/cobra"
)

var (
	labelJSON                           bool
	labelIsGroup                        bool
	labelGroup, labelDesc, labelRenamed string
)

var labelCmd = &cobra.Command{
	Use:   "label",
	Short: "Define the labels tasks can carry, and count tasks per label",
	Long: `Define the labels tasks can carry, and count tasks per label.

A label stands alone or belongs to one group. A task has at most one label of
a group: setting another one replaces it. A project starts with the group Type
(Bug, Feature, Improvement, Maintenance, Security).

  roady label list
  roady label add Theme --is-group
  roady label add Search --group Theme --description "Finding things"
  roady add "Crash on an empty file" --label bug,search
  roady task list --status open --label bug`,
}

func labelService() (*application.LabelService, string, error) {
	root, err := getProjectRoot()
	if err != nil {
		return nil, "", fmt.Errorf("resolve project path: %w", err)
	}
	ws, err := workspaceFor(root)
	if err != nil {
		return nil, "", err
	}
	actor := resolveCurrentOwner(gitConfigUserName)
	if actor == "" {
		actor = "unknown-human"
	}
	return application.NewLabelService(ws.Repo, ws.Audit), actor, nil
}

func reportLabel(cmd *cobra.Command, changed bool, done string) {
	if !changed {
		done = "No changes."
	}
	_, _ = fmt.Fprintln(cmd.OutOrStdout(), done)
}

var labelListCmd = &cobra.Command{
	Use:   "list",
	Short: "List label groups and labels, with open and done tasks for each",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		svc, _, err := labelService()
		if err != nil {
			return err
		}
		list, err := svc.List()
		if err != nil {
			return MapError(err)
		}
		if labelJSON {
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(list)
		}
		printLabels(cmd.OutOrStdout(), list)
		return nil
	},
}

func printLabels(w io.Writer, list *application.LabelList) {
	section := func(title string, match func(planning.LabelCount) bool) {
		header := false
		for _, l := range list.Labels {
			if !match(l) {
				continue
			}
			if !header {
				_, _ = fmt.Fprintln(w, title)
				header = true
			}
			line := fmt.Sprintf("  %-20s %3d open  %3d done  %s", l.Label, l.Open, l.Done, l.Description)
			_, _ = fmt.Fprintln(w, strings.TrimRight(line, " "))
		}
		if !header && title != "" && strings.HasPrefix(title, "Group ") {
			_, _ = fmt.Fprintln(w, title+"\n  (no labels yet)")
		}
	}
	for _, g := range list.Groups {
		title := "Group " + g.Name
		if g.Description != "" {
			title += ": " + g.Description
		}
		section(title, func(l planning.LabelCount) bool { return strings.EqualFold(l.Group, g.Name) })
	}
	section("Without a group", func(l planning.LabelCount) bool {
		// A group that is not defined, as a merge can leave it, counts as none.
		grouped := slices.ContainsFunc(list.Groups, func(g planning.LabelGroup) bool { return strings.EqualFold(g.Name, l.Group) })
		return !grouped && !l.Undefined
	})
	section("On tasks but not defined (`roady label add` defines them)", func(l planning.LabelCount) bool { return l.Undefined })
}

var labelAddCmd = &cobra.Command{
	Use:   "add <name>",
	Short: "Define a label, in a group or standing alone, or a group with --is-group",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		svc, actor, err := labelService()
		if err != nil {
			return err
		}
		if labelIsGroup {
			if labelGroup != "" {
				return fmt.Errorf("groups have one level: give --is-group or --group, not both")
			}
			changed, err := svc.AddGroup(actor, planning.LabelGroup{Name: args[0], Description: labelDesc})
			if err != nil {
				return err
			}
			reportLabel(cmd, changed, "Added label group "+args[0]+".")
			return nil
		}
		changed, err := svc.Add(actor, planning.Label{Name: args[0], Group: labelGroup, Description: labelDesc})
		if err != nil {
			return err
		}
		reportLabel(cmd, changed, "Added label "+args[0]+".")
		return nil
	},
}

var labelEditCmd = &cobra.Command{
	Use:   "edit <name>",
	Short: "Rename a label or group, describe it, or move a label to another group",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		svc, actor, err := labelService()
		if err != nil {
			return err
		}
		var e planning.LabelEdit
		for flag, set := range map[string]func(){
			"name":        func() { e.Name = &labelRenamed },
			"group":       func() { e.Group = &labelGroup },
			"description": func() { e.Description = &labelDesc },
		} {
			if cmd.Flags().Changed(flag) {
				set()
			}
		}
		changed, err := svc.Edit(actor, args[0], e)
		if err != nil {
			return err
		}
		reportLabel(cmd, changed, "Changed "+args[0]+".")
		return nil
	},
}

var labelRemoveCmd = &cobra.Command{
	Use:   "remove <name>",
	Short: "Remove a label no task has, or a group without labels",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		svc, actor, err := labelService()
		if err != nil {
			return err
		}
		changed, err := svc.Remove(actor, args[0])
		if err != nil {
			return err
		}
		reportLabel(cmd, changed, "Removed "+args[0]+".")
		return nil
	},
}

func init() {
	labelListCmd.Flags().BoolVar(&labelJSON, "json", false, "Output in JSON format")
	labelAddCmd.Flags().BoolVar(&labelIsGroup, "is-group", false, "Define a group instead of a label")
	labelAddCmd.Flags().StringVar(&labelGroup, "group", "", "Group the label belongs to")
	labelAddCmd.Flags().StringVarP(&labelDesc, "description", "d", "", "What the label is for")
	labelEditCmd.Flags().StringVar(&labelRenamed, "name", "", "New name; tasks that have the label follow")
	labelEditCmd.Flags().StringVar(&labelGroup, "group", "", "Move the label to this group (empty: standing alone)")
	labelEditCmd.Flags().StringVarP(&labelDesc, "description", "d", "", "New description")
	labelCmd.AddCommand(labelListCmd, labelAddCmd, labelEditCmd, labelRemoveCmd)
	RootCmd.AddCommand(labelCmd)
}
