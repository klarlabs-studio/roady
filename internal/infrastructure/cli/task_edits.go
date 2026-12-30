package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/felixgeelhaar/roady/internal/infrastructure/wiring"
	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/spf13/cobra"
)

// Single-task commands. Each builds a capture document and applies it, so it
// is validated like any capture and recorded as one plan.capture event.

var (
	editDryRun bool
	editCreate bool
	editJSON   bool

	addID, addReq, addFeature, addDesc, addPriority, addEstimate string
	addAfter, addBefore                                          []string
	addDue, editDue                                              string
	addGoal                                                      string
	addCheckRun, addCheckManual                                  string

	editTitle, editDesc, editPriority, editEstimate string
	editDependsOn, editAddDep, editDropDep          []string
	editCheckRun, editCheckManual                   string
	editChecks                                      bool

	addPrivate, addAccept, addBacklog, editBacklog, editTodo bool

	addLabels, editLabels, editAddLabel, editDropLabel []string

	splitSequential bool

	moveReq, moveFeature string
)

// applyEdit runs a capture built by one of the single-task commands.
func applyEdit(cmd *cobra.Command, ws *wiring.PlanStore, doc application.CaptureDoc, allowChecks bool, summary string) error {
	return applyEditVia(cmd, ws, doc, allowChecks, summary, "")
}

// applyEditVia is applyEdit recording which path the capture came by.
func applyEditVia(cmd *cobra.Command, ws *wiring.PlanStore, doc application.CaptureDoc, allowChecks bool, summary, via string) error {
	return runEditCapture(cmd, ws, doc, allowChecks, summary, via, nil)
}

func runEditCapture(cmd *cobra.Command, ws *wiring.PlanStore, doc application.CaptureDoc, allowChecks bool, summary, via string, assignment *application.ProjectAssignmentEdit) error {
	result, err := application.NewCaptureService(ws.Repo, ws.Audit).Capture(doc, application.CaptureOptions{
		Actor: currentActor(), DryRun: editDryRun, Origin: planning.OriginHuman, AllowCheckChange: allowChecks,
		Note: summary, Via: via, CreateLabels: editCreate, ProjectAssignment: assignment,
	})
	if err != nil {
		return MapError(err)
	}
	return printEdit(cmd, result, summary)
}

func printEdit(cmd *cobra.Command, result *application.CaptureResult, summary string) error {
	out := cmd.OutOrStdout()
	if editJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(result); err != nil {
			return err
		}
	} else {
		if summary != "" && result.Changed() && len(result.Rejected) == 0 {
			_, _ = fmt.Fprintln(out, planning.Annotate(summary, result.Refs()))
		}
		printCaptureResult(out, result)
	}
	if len(result.Rejected) > 0 {
		os.Exit(1)
	}
	return nil
}

func loadEditPlan() (*wiring.PlanStore, *planning.Plan, error) { return loadEditPlanFor("") }

// loadEditPlanFor loads the plan that has the task, or the project's for "".
func loadEditPlanFor(id string) (*wiring.PlanStore, *planning.Plan, error) {
	ws, err := planStoreForTask(id)
	if err != nil {
		return nil, nil, err
	}
	plan, err := ws.Repo.LoadPlan()
	if err != nil {
		return nil, nil, MapError(fmt.Errorf("load plan: %w", err))
	}
	return ws, plan, nil
}

func checkFromFlags(run, manual string) (*planning.Check, error) {
	switch {
	case run != "" && manual != "":
		return nil, fmt.Errorf("a check is either --check-run or --check-manual, not both")
	case run != "":
		return &planning.Check{Run: run}, nil
	case manual != "":
		return &planning.Check{Manual: manual}, nil
	}
	return nil, nil
}

var addCmd = &cobra.Command{
	Use:   "add <title>",
	Short: "Add one task",
	Long: `Add one task to the plan without writing a capture document.

  roady add "Handle an empty input file" --req pdf-gen --after task-7c1e09ab
  roady add "Load test the endpoint" --after task-7c1e09ab --before task-2b9d40f1
  roady add "Crash on an empty file" --priority high --label bug --accept
  roady add "Rotate the leaked key" --private

A new task starts in triage: nobody works on it until someone accepts it
(roady triage). --accept does that at once, given a priority and a type.

The task belongs to --req (which implies its feature) or --feature; with
neither, it joins the feature of the first --after task. With none of them it
is unplanned work — a chore or quick fix outside the spec — kept in the
inbox, or under a roadmap goal with --goal; drift notes it but never prunes it. --after tasks become
its dependencies; --before tasks come to depend on it.

roady gives the task its id, task- and eight letters and digits, and prints
it; the title is its name and can change. Adding a title that a task has
already adds no second one.

A --private task is kept outside the repository, in your data directory, and
git never sees it (docs/private-tasks.md). It has a random id, which the
commands of roady task, roady edit and roady triage take; it cannot be split,
moved or dispatched.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		assignment, err := taskProjectChange(cmd, "", false, addPrivate)
		if err != nil {
			return err
		}
		ws, plan, err := loadEditPlan()
		if err != nil {
			return err
		}
		check, err := checkFromFlags(addCheckRun, addCheckManual)
		if err != nil {
			return err
		}
		if addBacklog && !addAccept {
			return fmt.Errorf("--backlog goes with --accept: a new task is in triage until someone accepts it")
		}
		var due *string
		if cmd.Flags().Changed("due") {
			due = &addDue
		}
		task := application.AddTask{
			Title: args[0], ID: addID, Description: addDesc, Requirement: addReq, Feature: addFeature,
			After: addAfter, Before: addBefore, Priority: addPriority, Estimate: addEstimate, DueDate: due, Check: check, Goal: addGoal, Labels: addLabels,
			Accept: addAccept, Backlog: addBacklog,
		}
		if addPrivate {
			return addPrivateTask(cmd, ws, task)
		}
		if _, ok := planTask(plan, addID); addID != "" && !ok {
			return fmt.Errorf("no task %q: a new task gets its id from roady, so leave --id out and read the id from the answer", addID)
		}
		doc, id, err := application.AddTaskDoc(plan, task)
		if err != nil {
			return err
		}
		if assignment != nil {
			assignment.Task = id
		}
		return runAdd(cmd, ws, doc, id, addTitles(plan, id, args[0]), assignment)
	},
}

var editCmd = &cobra.Command{
	Use:   "edit <task-id>",
	Short: "Change fields of one task",
	Long: `Change one task's fields; anything not given stays as it is.

  roady edit task-7c1e09ab --priority high --estimate 2d
  roady edit task-7c1e09ab --add-dep task-2b9d40f1 --drop-dep task-a0b31c55
  roady edit task-7c1e09ab --check-run "go test ./pdf"
  roady edit task-7c1e09ab --add-label bug --drop-label "needs info"

Changing the check of work already started needs --change-checks, and is
recorded as an override.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		assignment, err := taskProjectChange(cmd, args[0], true, planning.IsPrivateID(args[0]))
		if err != nil {
			return err
		}
		ws, plan, err := loadEditPlanFor(args[0])
		if err != nil {
			return err
		}
		if editCreate && ws.Repo.IsPrivate() {
			return errProjectLabels
		}
		check, err := checkFromFlags(editCheckRun, editCheckManual)
		if err != nil {
			return err
		}
		e := application.EditTask{AddDeps: editAddDep, DropDeps: editDropDep, Check: check, AddLabels: editAddLabel, DropLabels: editDropLabel}
		flags := cmd.Flags()
		if flags.Changed("title") {
			e.Title = &editTitle
		}
		if flags.Changed("description") {
			e.Description = &editDesc
		}
		if flags.Changed("priority") {
			e.Priority = &editPriority
		}
		if flags.Changed("estimate") {
			e.Estimate = &editEstimate
		}
		if flags.Changed("due") {
			e.DueDate = &editDue
		}
		if flags.Changed("depends-on") {
			deps := append([]string{}, editDependsOn...)
			e.DependsOn = &deps
		}
		if flags.Changed("label") {
			labels := append([]string{}, editLabels...)
			e.Labels = &labels
		}
		switch {
		case editBacklog && editTodo:
			return fmt.Errorf("--backlog or --todo, not both")
		case editBacklog, editTodo:
			status := string(planning.BoardTodo)
			if editBacklog {
				status = string(planning.BoardBacklog)
			}
			e.Status = &status
		}
		e.ProjectAssignment = assignment != nil
		doc, err := application.EditTaskDoc(plan, args[0], e)
		if err != nil {
			return err
		}
		return runEditCapture(cmd, ws, doc, editChecks, "", "", assignment)
	},
}

var splitCmd = &cobra.Command{
	Use:   "split <task-id> <part> <part> [part...]",
	Short: "Break a task into parts",
	Long: `Break a task into two or more parts.

  roady split task-7c1e09ab "Lay out the page" "Embed fonts" "Write the file"

Each part becomes a task of its own in the same feature. The parts take over
what the task waited for, and the task now waits for its parts: it stays where
it was for everything that depends on it, and keeps its acceptance check as
proof that the parts add up. --sequential chains the parts in order.`,
	Args: cobra.MinimumNArgs(3),
	RunE: func(cmd *cobra.Command, args []string) error {
		if planning.IsPrivateID(args[0]) {
			return fmt.Errorf("a private task cannot be split: add its parts with `roady add --private --before %s`", args[0])
		}
		ws, _, err := loadEditPlan()
		if err != nil {
			return err
		}
		actor := resolveCurrentOwner(gitConfigUserName)
		if actor == "" {
			actor = "unknown-human"
		}
		result, parts, err := application.NewCaptureService(ws.Repo, ws.Audit).Split(args[0], args[1:], splitSequential,
			application.CaptureOptions{Actor: actor, DryRun: editDryRun, Origin: planning.OriginHuman})
		if err != nil {
			return MapError(err)
		}
		return printEdit(cmd, result, application.SplitNote(args[0], parts))
	},
}

var moveCmd = &cobra.Command{
	Use:   "move <task-id>",
	Short: "Move a task to another requirement or feature",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if planning.IsPrivateID(args[0]) {
			return fmt.Errorf("a private task belongs to no feature or requirement")
		}
		ws, plan, err := loadEditPlan()
		if err != nil {
			return err
		}
		doc, err := application.MoveTaskDoc(plan, args[0], moveReq, moveFeature)
		if err != nil {
			return err
		}
		return applyEdit(cmd, ws, doc, false, "")
	},
}

func init() {
	for _, c := range []*cobra.Command{addCmd, editCmd, splitCmd, moveCmd} {
		c.Flags().BoolVar(&editDryRun, "dry-run", false, "Report what would change without writing")
		c.Flags().BoolVar(&editJSON, "json", false, "Print the result as JSON")
		RootCmd.AddCommand(c)
	}

	f := addCmd.Flags()
	f.StringVar(&addID, "id", "", "A task in the plan to add to; a new task gets its id from roady")
	f.BoolVar(&addPrivate, "private", false, "Keep the task outside the repository, where git never sees it")
	f.StringVar(&addReq, "req", "", "Requirement the task serves (implies its feature)")
	f.StringVar(&addFeature, "feature", "", "Feature the task belongs to")
	f.StringVarP(&addDesc, "description", "d", "", "Task description")
	f.StringVar(&addGoal, "goal", "", "Roadmap goal for unplanned work (a task with no --req or --feature)")
	f.StringSliceVar(&addAfter, "after", nil, "Tasks this one depends on (comma-separated or repeated)")
	f.StringSliceVar(&addBefore, "before", nil, "Tasks that should depend on this one")
	f.StringVarP(&addPriority, "priority", "p", "", "low, medium or high")
	f.StringVar(&addDue, "due", "", "Due date (YYYY-MM-DD, through the local day) or RFC3339 timestamp")
	f.StringVar(&addEstimate, "estimate", "", "Estimate, e.g. 4h or 2d")
	f.StringSliceVar(&addLabels, "label", nil, "Labels (comma-separated or repeated); see `roady label list`")
	f.BoolVar(&addAccept, "accept", false, "Take it out of triage at once; needs --priority and a label of the group Type")
	f.BoolVar(&addBacklog, "backlog", false, "With --accept: to the backlog instead of Todo")
	f.StringVar(&addCheckRun, "check-run", "", "Acceptance check: a command that exits 0 when done")
	f.StringVar(&addCheckManual, "check-manual", "", "Acceptance check a person confirms")

	f = editCmd.Flags()
	f.StringVar(&editTitle, "title", "", "New title")
	f.StringVarP(&editDesc, "description", "d", "", "New description")
	f.StringVarP(&editPriority, "priority", "p", "", "low, medium or high")
	f.StringVar(&editDue, "due", "", "Due date (YYYY-MM-DD) or RFC3339 timestamp; empty clears")
	f.StringVar(&editEstimate, "estimate", "", "New estimate")
	f.StringSliceVar(&editDependsOn, "depends-on", nil, "Replace the dependencies (empty to clear)")
	f.StringSliceVar(&editAddDep, "add-dep", nil, "Add dependencies")
	f.StringSliceVar(&editDropDep, "drop-dep", nil, "Remove dependencies")
	f.StringSliceVar(&editLabels, "label", nil, "Replace the labels (empty to clear)")
	f.StringSliceVar(&editAddLabel, "add-label", nil, "Add labels; one of a group replaces the task's label of that group")
	f.StringSliceVar(&editDropLabel, "drop-label", nil, "Remove labels")
	f.BoolVar(&editBacklog, "backlog", false, "Move an accepted task to the backlog")
	f.BoolVar(&editTodo, "todo", false, "Move a task from the backlog to Todo")
	f.StringVar(&editCheckRun, "check-run", "", "Set a run check")
	f.StringVar(&editCheckManual, "check-manual", "", "Set a manual check")
	f.BoolVar(&editChecks, "change-checks", false, "Allow changing the check of work already started (recorded as an override)")

	for _, c := range []*cobra.Command{addCmd, editCmd} {
		addProjectFlags(c, "Project id (empty clears the project and milestone)", "Milestone id (selects its project if omitted; empty clears the milestone)")
		c.Flags().BoolVar(&editCreate, "create-labels", false, "Define labels the project does not have yet instead of refusing them")
	}

	splitCmd.Flags().BoolVar(&splitSequential, "sequential", false, "Chain the parts in the order given")

	moveCmd.Flags().StringVar(&moveReq, "req", "", "Requirement to move the task under")
	moveCmd.Flags().StringVar(&moveFeature, "feature", "", "Feature to move the task to")
}

func planTask(plan *planning.Plan, id string) (planning.Task, bool) {
	if plan != nil {
		for _, t := range plan.Tasks {
			if t.ID == id {
				return t, true
			}
		}
	}
	return planning.Task{}, false
}

// addTitles names the task `add` is about, which may be one that was there.
func addTitles(plan *planning.Plan, id, title string) map[string]planning.TaskTitle {
	if t, ok := planTask(plan, id); ok {
		return map[string]planning.TaskTitle{id: t.TitleRef()}
	}
	return map[string]planning.TaskTitle{id: {Text: strings.TrimSpace(title)}}
}

// runAdd applies the capture of `add` and says which task it is, also when the
// title was there already and nothing changed.
func runAdd(cmd *cobra.Command, ws *wiring.PlanStore, doc application.CaptureDoc, id string, titles map[string]planning.TaskTitle, assignment *application.ProjectAssignmentEdit) error {
	result, err := application.NewCaptureService(ws.Repo, ws.Audit).Capture(doc, application.CaptureOptions{
		Actor: currentActor(), DryRun: editDryRun, Origin: planning.OriginHuman, Note: "Task " + id,
		CreateLabels: editCreate, ProjectAssignment: assignment,
	})
	if err != nil {
		return MapError(err)
	}
	if len(result.Rejected) == 0 {
		// Added by another since this one looked: that task is the one.
		if there := result.IDs[id]; there != "" {
			delete(result.IDs, id)
			titles = map[string]planning.TaskTitle{there: result.Ref(there)}
			id = there
			if !editJSON {
				result.Existing = nil // said below
			}
		}
		result.TaskID, result.Titles = id, nil
		result.SetTitles(titles)
		if !result.Changed() && !editJSON {
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Task %s is there already.\n", planning.Ref(id, titles[id]))
		}
	}
	return printEdit(cmd, result, "Task "+planning.Ref(id, titles[id]))
}
