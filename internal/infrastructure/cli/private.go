package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/felixgeelhaar/roady/internal/infrastructure/wiring"
	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/project"
	"github.com/spf13/cobra"
)

// workspaceForTask is where the task with this id is kept: with the project's
// private tasks, or in the project.
func workspaceForTask(id string) (*wiring.Workspace, error) {
	root, err := getProjectRoot()
	if err != nil {
		return nil, fmt.Errorf("resolve project path: %w", err)
	}
	ws, err := workspaceFor(root)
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

func taskServiceFor(ws *wiring.Workspace) *application.TaskService {
	return application.NewTaskService(ws.Repo, ws.Audit, application.NewPolicyService(ws.Repo))
}

var errProjectLabels = errors.New("a private task takes the labels the project has: define a new one with `roady label`, where everybody can see it")

// addPrivateTask adds a task to the project's private ones.
func addPrivateTask(cmd *cobra.Command, ws *wiring.Workspace, a application.AddTask) error {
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
	open := ws.CreatePrivate
	if editDryRun {
		open = ws.Private
	}
	private, err := open()
	if err != nil {
		return err
	}
	if private == nil {
		return errors.New("this would be the first private task of this project, and a dry run does not make the place for it: nothing was checked or written")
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

// privateTasks are the project's private tasks, marked as such. When they
// cannot be read, public work goes on and one line says so, unless they were
// asked for.
func privateTasks(ctx context.Context, ws *wiring.Workspace, warn io.Writer, askedFor bool) ([]project.TaskSummary, error) {
	private, err := ws.Private()
	var tasks []project.TaskSummary
	if err == nil && private != nil {
		tasks, err = application.NewProjectCoordinator(private.Repo, nil).GetTaskSummaries(ctx)
	}
	if err != nil && askedFor {
		return nil, fmt.Errorf("read the private tasks: %w", err)
	}
	if err != nil {
		_, _ = fmt.Fprintf(warn, "Private tasks are left out: %v\n", err)
		return nil, nil
	}
	for i := range tasks {
		tasks[i].Private = true
	}
	return tasks, nil
}
