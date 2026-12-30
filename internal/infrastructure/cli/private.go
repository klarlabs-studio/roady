package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/felixgeelhaar/roady/internal/infrastructure/wiring"
	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/project"
	"github.com/spf13/cobra"
)

// planStoreForTask is where the task with this id is kept: with the project's
// private tasks, or in the project.
func planStoreForTask(id string) (*wiring.PlanStore, error) {
	root, err := getProjectRoot()
	if err != nil {
		return nil, fmt.Errorf("resolve project path: %w", err)
	}
	ws, err := planStoreFor(root)
	if err != nil || !planning.IsPrivateID(id) {
		return ws, err
	}
	private, err := ws.Private()
	if err != nil {
		return nil, err
	}
	if private == nil {
		return nil, fmt.Errorf("there is no task %s: this project has no private tasks here", id)
	}
	return private, nil
}

func taskServiceFor(ws *wiring.PlanStore) *application.TaskService {
	return application.NewTaskService(ws.Repo, ws.Audit, application.NewPolicyService(ws.Repo))
}

var errProjectLabels = errors.New("a private task takes the labels the project has: define a new one with `roady label`, where everybody can see it")

// privateForAdding opens the private tasks to add some, and makes the place for
// them when there is none.
func privateForAdding(ws *wiring.PlanStore, dryRun bool) (*wiring.PlanStore, error) {
	if !dryRun {
		return ws.CreatePrivate()
	}
	private, err := ws.Private()
	if err == nil && private == nil {
		err = errors.New("this would be the first private task of this project, and a dry run does not make the place for it: nothing was checked or written")
	}
	return private, err
}

// addPrivateTask adds a task to the project's private ones.
func addPrivateTask(cmd *cobra.Command, ws *wiring.PlanStore, a application.AddTask) error {
	if a.ID != "" || a.Requirement != "" || a.Feature != "" || a.Goal != "" {
		return fmt.Errorf("a private task has a random id and belongs to no feature, requirement or goal: leave out --id, --feature, --req and --goal")
	}
	for _, id := range append(append([]string{}, a.After...), a.Before...) {
		if !planning.IsPrivateID(id) {
			return fmt.Errorf("a private task can only wait for private tasks, or they for it: %s is not one", id)
		}
	}
	if editCreate {
		return errProjectLabels
	}
	if _, err := ws.Repo.LoadSpec(); err != nil {
		return MapError(err)
	}
	private, err := privateForAdding(ws, editDryRun)
	if err != nil {
		return err
	}
	actor := resolveCurrentOwner(gitConfigUserName)
	if actor == "" {
		actor = "unknown-human"
	}
	result, id, err := application.NewCaptureService(private.Repo, private.Audit).AddPrivate(a, application.CaptureOptions{
		Actor: actor, DryRun: editDryRun, Origin: planning.OriginHuman,
	})
	if err != nil {
		return MapError(err)
	}
	if !result.Changed() && len(result.Rejected) == 0 && !editJSON { // the id is not to be guessed from the title
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Task %s has this title already.\n", id)
	}
	if len(result.Rejected) == 0 {
		result.SetTitles(map[string]planning.TaskTitle{id: {Text: strings.TrimSpace(a.Title)}})
	}
	return printEdit(cmd, result, "Task "+id)
}

// leaveOutPrivate returns the tasks without the private ones. Scripts and
// agents pass on what they read, so JSON has private tasks only on request. The
// list is a plain JSON array, so how many are missing goes to stderr.
func leaveOutPrivate(tasks []project.TaskSummary, note io.Writer) []project.TaskSummary {
	public := make([]project.TaskSummary, 0, len(tasks))
	for _, t := range tasks {
		if !t.Private {
			public = append(public, t)
		}
	}
	switch n := len(tasks) - len(public); n {
	case 0:
	case 1:
		_, _ = fmt.Fprintln(note, "1 private task left out; --private includes it")
	default:
		_, _ = fmt.Fprintf(note, "%d private tasks left out; --private includes them\n", n)
	}
	return public
}

// viewPublic and viewPrivate are the flags of every command that lists tasks.
var viewPublic, viewPrivate bool

func addPrivateFlags(cmds ...*cobra.Command) {
	for _, c := range cmds {
		c.Flags().BoolVar(&viewPublic, "public", false, "Leave out private tasks")
		c.Flags().BoolVar(&viewPrivate, "private", false, "With --json: include private tasks (the text always has them)")
		c.MarkFlagsMutuallyExclusive("public", "private")
	}
}

// readPrivate reads something from the project's private tasks, if it has any
// and they are wanted. When that fails, public work goes on and one line says
// so, unless private tasks were asked for.
func readPrivate(ws *wiring.PlanStore, warn io.Writer, read func(*wiring.PlanStore) error) error {
	if viewPublic {
		return nil
	}
	private, err := ws.Private()
	if err == nil && private != nil {
		err = read(private)
	}
	if err != nil && viewPrivate {
		return fmt.Errorf("read the private tasks: %w", err)
	}
	if err != nil {
		_, _ = fmt.Fprintf(warn, "Private tasks are left out: %v\n", err)
	}
	return nil
}

// privateTasks are the project's private tasks, marked as such.
func privateTasks(cmd *cobra.Command, ws *wiring.PlanStore) (tasks []project.TaskSummary, err error) {
	err = readPrivate(ws, cmd.ErrOrStderr(), func(private *wiring.PlanStore) (err error) {
		tasks, err = application.NewProjectCoordinator(private.Repo, nil).GetTaskSummaries(cmd.Context())
		for i := range tasks {
			tasks[i].Private = true
		}
		return err
	})
	return tasks, err
}

// listWithPrivate adds the private tasks of a status and an owner to a list of
// the project's tasks. A project may have private tasks and no plan yet.
func listWithPrivate(cmd *cobra.Command, ws *wiring.PlanStore, tasks []project.TaskSummary, listErr error, status, owner string) ([]project.TaskSummary, error) {
	private, err := privateTasks(cmd, ws)
	if err != nil {
		return nil, err
	}
	hidden := taskQueryJSON && !viewPrivate
	if listErr != nil && (len(private) == 0 || hidden || !errors.Is(listErr, project.ErrNoPlan)) {
		return nil, MapError(fmt.Errorf("list tasks: %w", listErr))
	}
	if private, err = project.SelectTasks(private, status, owner); err != nil {
		return nil, err
	}
	return append(tasks, private...), nil
}
