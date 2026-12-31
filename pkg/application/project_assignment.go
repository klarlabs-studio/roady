package application

import (
	"errors"
	"fmt"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// ProjectAssignmentEdit is a CLI capture option. It is never a document field.
type ProjectAssignmentEdit struct {
	Task               string
	Project, Milestone *string
	RequireExisting    bool
}

// projectAssignmentSplit names the original task and the parts built by Split.
type projectAssignmentSplit struct {
	task  string
	parts []string
}

type taskAssignmentChange struct {
	task          string
	before, after planning.Assignment
}

func (change taskAssignmentChange) summary(preview bool) string {
	item := "assignment:" + change.task
	if !preview {
		return item
	}
	where := "project " + change.after.Project
	if change.after.Milestone != "" {
		where += ", milestone " + change.after.Milestone
	}
	return item + " (" + where + ")"
}

type projectAssignmentChanges struct {
	store   projectPlanWriter
	catalog *planning.ProjectCatalog
	tasks   []taskAssignmentChange
}

func (s *CaptureService) projectAssignments(opts CaptureOptions, prev, next *planning.Plan) (*projectAssignmentChanges, error) {
	edit := opts.ProjectAssignment
	if edit == nil {
		if opts.projectSplit == nil {
			return nil, nil
		}
		return s.splitProjectAssignments(opts.projectSplit)
	}
	if isPrivate(s.repo) || planning.IsPrivateID(edit.Task) {
		return nil, fmt.Errorf("a private task cannot belong to a project or milestone")
	}
	plan := next
	if edit.RequireExisting {
		plan = prev
	}
	if _, ok := findTask(orEmptyPlan(plan), edit.Task); !ok {
		return nil, fmt.Errorf("no task %q", edit.Task)
	}
	store, ok := s.repo.(projectPlanWriter)
	if !ok {
		return nil, fmt.Errorf("this repository cannot store projects")
	}
	c, err := store.LoadProjects()
	if err != nil {
		return nil, err
	}
	before := c.Tasks[edit.Task]
	if err := c.Assign(edit.Task, edit.Project, edit.Milestone); err != nil {
		return nil, err
	}
	after := c.Tasks[edit.Task]
	if before == after {
		return nil, nil
	}
	return &projectAssignmentChanges{store: store, catalog: c, tasks: []taskAssignmentChange{
		{task: edit.Task, before: before, after: after},
	}}, nil
}

// listedAssignments applies the projects and milestones that tasks of a
// capture name, by the rules of --project and --milestone. A wrong one is a
// rejection, so that nothing is written.
func (s *CaptureService) listedAssignments(tasks []CaptureTask, plan *planning.Plan, result *CaptureResult) (*projectAssignmentChanges, error) {
	var changes *projectAssignmentChanges
	for _, ct := range tasks {
		if ct.ProjectID == nil && ct.MilestoneID == nil {
			continue
		}
		if _, ok := findTask(plan, ct.ID); !ok {
			continue // refused as a task, which says why
		}
		if changes == nil {
			store, ok := s.repo.(projectPlanWriter)
			if !ok || isPrivate(s.repo) {
				return nil, fmt.Errorf("a private task cannot belong to a project or milestone")
			}
			c, err := store.LoadProjects()
			if err != nil {
				return nil, err
			}
			changes = &projectAssignmentChanges{store: store, catalog: c}
		}
		before := changes.catalog.Tasks[ct.ID]
		if err := changes.catalog.Assign(ct.ID, ct.ProjectID, ct.MilestoneID); err != nil {
			result.Rejected = append(result.Rejected, CaptureRejection{Item: "task:" + ct.ID, Reason: err.Error()})
			continue
		}
		if after := changes.catalog.Tasks[ct.ID]; after != before {
			changes.tasks = append(changes.tasks, taskAssignmentChange{task: ct.ID, before: before, after: after})
		}
	}
	if changes == nil || len(changes.tasks) == 0 {
		return nil, nil
	}
	return changes, nil
}

func (s *CaptureService) splitProjectAssignments(split *projectAssignmentSplit) (*projectAssignmentChanges, error) {
	store, ok := s.repo.(projectPlanWriter)
	if !ok || isPrivate(s.repo) {
		return nil, nil
	}
	c, err := store.LoadProjects()
	if err != nil {
		return nil, err
	}
	assignment, assigned := c.Tasks[split.task]
	if !assigned {
		return nil, nil
	}
	changes := &projectAssignmentChanges{store: store, catalog: c}
	for _, part := range split.parts {
		before := c.Tasks[part]
		if before == assignment {
			continue
		}
		if err := c.Assign(part, &assignment.Project, &assignment.Milestone); err != nil {
			return nil, err
		}
		changes.tasks = append(changes.tasks, taskAssignmentChange{task: part, before: before, after: assignment})
	}
	if len(changes.tasks) == 0 {
		return nil, nil
	}
	return changes, nil
}

func (changes *projectAssignmentChanges) record(s *CaptureService, actor string) error {
	if changes == nil {
		return nil
	}
	var err error
	for _, change := range changes.tasks {
		err = errors.Join(err, logProjectChange(s.audit, "project.task_assigned", actor, map[string]any{
			"task_id": change.task, "before": changes.namedAssignment(change.before), "after": changes.namedAssignment(change.after),
		}))
	}
	return err
}

type namedProjectAssignment struct {
	planning.Assignment
	ProjectName   string `json:"project_name,omitempty"`
	MilestoneName string `json:"milestone_name,omitempty"`
}

func (changes *projectAssignmentChanges) namedAssignment(a planning.Assignment) namedProjectAssignment {
	return namedProjectAssignment{
		Assignment: a, ProjectName: changes.catalog.Projects[a.Project].Name, MilestoneName: changes.catalog.Milestones[a.Milestone].Name,
	}
}
