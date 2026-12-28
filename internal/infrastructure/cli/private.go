package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/felixgeelhaar/roady/internal/infrastructure/wiring"
	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/project"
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

// privateAdd returns the private workspace and the id for a new private task.
// The same title again is the same task.
func privateAdd(ws *wiring.Workspace, title string, out io.Writer) (*wiring.Workspace, *planning.Plan, string, error) {
	if addID != "" || addReq != "" || addFeature != "" || addGoal != "" {
		return nil, nil, "", fmt.Errorf("a private task has a random id and belongs to no feature, requirement or goal: leave out --id, --feature, --req and --goal")
	}
	for _, id := range append(append([]string{}, addAfter...), addBefore...) {
		if !planning.IsPrivateID(id) {
			return nil, nil, "", fmt.Errorf("a private task can only wait for private tasks, or they for it: %s is not one", id)
		}
	}
	if _, err := ws.Repo.LoadSpec(); err != nil {
		return nil, nil, "", MapError(err)
	}
	if editCreate {
		return nil, nil, "", errProjectLabels
	}
	private, err := ws.CreatePrivate()
	if err != nil {
		return nil, nil, "", err
	}
	plan, err := private.Repo.LoadPlan()
	if err != nil {
		return nil, nil, "", err
	}
	for _, t := range plan.Tasks {
		if strings.EqualFold(strings.TrimSpace(t.Title), strings.TrimSpace(title)) {
			if !editJSON { // its id is not to be guessed from the title
				_, _ = fmt.Fprintf(out, "Task %s has this title already.\n", t.ID)
			}
			return private, plan, t.ID, nil
		}
	}
	return private, plan, planning.NewPrivateID(), nil
}

// privateTasks are the project's private tasks, marked as such. When they
// cannot be read, public work goes on and one line says so.
func privateTasks(ctx context.Context, ws *wiring.Workspace, warn io.Writer) []project.TaskSummary {
	private, err := ws.Private()
	var tasks []project.TaskSummary
	if err == nil && private != nil {
		tasks, err = application.NewProjectCoordinator(private.Repo, nil).GetTaskSummaries(ctx)
	}
	if err != nil {
		_, _ = fmt.Fprintf(warn, "Private tasks are left out: %v\n", err)
		return nil
	}
	for i := range tasks {
		tasks[i].Private = true
	}
	return tasks
}
