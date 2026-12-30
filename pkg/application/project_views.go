package application

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/project"
)

type ProjectProgress struct {
	Done    int `json:"done"`
	Total   int `json:"total"`
	Started int `json:"started"`
}

func (p *ProjectProgress) count(status planning.BoardStatus) {
	if status == planning.BoardCanceled {
		return
	}
	p.Total++
	switch status {
	case planning.BoardDone:
		p.Done++
	case planning.BoardInProgress, planning.BoardInReview:
		p.Started++
	}
}

type ProjectSummary struct {
	ID string `json:"id"`
	planning.Project
	Progress ProjectProgress `json:"progress"`
}

type ProjectView struct {
	ProjectSummary
	Update     *string         `json:"update"`
	Milestones []MilestoneView `json:"milestones"`
	Tasks      []ProjectTask   `json:"tasks"`
}

type MilestoneView struct {
	ID string `json:"id"`
	planning.Milestone
}

type ProjectTask struct {
	ID        string               `json:"id"`
	Title     string               `json:"title"`
	Status    planning.BoardStatus `json:"status"`
	Milestone string               `json:"milestone,omitempty"`
}

func (s *ProjectService) List() ([]ProjectSummary, error) {
	c, err := s.repo.LoadProjects()
	if err != nil {
		return nil, err
	}
	tasks, err := s.projectTasks(c)
	if err != nil {
		return nil, err
	}
	out := make([]ProjectSummary, 0, len(c.Projects))
	for _, id := range slices.Sorted(maps.Keys(c.Projects)) {
		out = append(out, projectSummary(c, id, tasks[id]))
	}
	return out, nil
}

func (s *ProjectService) Show(id string) (ProjectView, error) {
	c, err := s.repo.LoadProjects()
	if err != nil {
		return ProjectView{}, err
	}
	if _, ok := c.Projects[id]; !ok {
		return ProjectView{}, fmt.Errorf("no project %q", id)
	}
	tasks, err := s.projectTasks(c)
	if err != nil {
		return ProjectView{}, err
	}
	milestones := []MilestoneView{}
	for milestone, m := range c.Milestones {
		if m.Project == id {
			milestones = append(milestones, MilestoneView{ID: milestone, Milestone: m})
		}
	}
	slices.SortFunc(milestones, func(a, b MilestoneView) int {
		return cmp.Or(cmp.Compare(a.Order, b.Order), strings.Compare(a.ID, b.ID))
	})
	return ProjectView{
		ProjectSummary: projectSummary(c, id, tasks[id]),
		Milestones:     milestones,
		Tasks:          append([]ProjectTask{}, tasks[id]...),
	}, nil
}

func projectSummary(c *planning.ProjectCatalog, id string, tasks []ProjectTask) ProjectSummary {
	out := ProjectSummary{ID: id, Project: c.Projects[id]}
	for _, t := range tasks {
		out.Progress.count(t.Status)
	}
	return out
}

func (s *ProjectService) projectTasks(c *planning.ProjectCatalog) (map[string][]ProjectTask, error) {
	if len(c.Tasks) == 0 {
		return nil, nil
	}
	plan, err := s.repo.LoadPlan()
	if err != nil || plan == nil {
		return nil, err
	}
	state, err := s.repo.LoadState()
	if err != nil {
		return nil, err
	}
	board := planning.NewBoard(plan, state)
	out := map[string][]ProjectTask{}
	for _, t := range plan.Tasks {
		if a, ok := c.Tasks[t.ID]; ok {
			out[a.Project] = append(out[a.Project], ProjectTask{ID: t.ID, Title: t.Title, Status: board.Status(t), Milestone: a.Milestone})
		}
	}
	return out, nil
}

// SelectProjectTasks applies only the filters that were given. A milestone id
// without a project selects that milestone directly.
func SelectProjectTasks(c *planning.ProjectCatalog, tasks []project.TaskSummary, projectID, milestoneID *string) ([]project.TaskSummary, error) {
	if err := checkProjectFilters(c, projectID, milestoneID); err != nil {
		return nil, err
	}
	out := make([]project.TaskSummary, 0, len(tasks))
	for _, t := range tasks {
		a := c.Tasks[t.ID]
		if !t.Private && (projectID == nil || a.Project == *projectID) &&
			(milestoneID == nil || a.Milestone == *milestoneID) {
			out = append(out, t)
		}
	}
	return out, nil
}

func checkProjectFilters(c *planning.ProjectCatalog, projectID, milestoneID *string) error {
	if projectID != nil && *projectID != "" {
		a := planning.Assignment{Project: *projectID}
		setStr(&a.Milestone, milestoneID)
		return c.CheckAssignment(a)
	}
	if milestoneID == nil || *milestoneID == "" {
		return nil
	}
	if projectID != nil {
		return fmt.Errorf("a milestone needs a project")
	}
	if _, exists := c.Milestones[*milestoneID]; exists {
		return nil
	}
	return fmt.Errorf("no milestone %q", *milestoneID)
}
