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
	// Update is the newest one; nil is "no update".
	Update *ProjectUpdate `json:"update"`
}

type ProjectView struct {
	ProjectSummary
	EarlierUpdates []ProjectUpdate `json:"earlier_updates"`
	Milestones     []MilestoneView `json:"milestones"`
	Tasks          []ProjectTask   `json:"tasks"`
}

type MilestoneView struct {
	ID string `json:"id"`
	planning.Milestone
}

type ProjectTask struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// ImportedFrom is the issue the title is from.
	ImportedFrom string               `json:"imported_from,omitempty"`
	Status       planning.BoardStatus `json:"status"`
	Milestone    string               `json:"milestone,omitempty"`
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
	if len(c.Projects) == 0 {
		return out, nil
	}
	updates, err := s.updates()
	if err != nil {
		return nil, err
	}
	now := s.now()
	for _, id := range slices.Sorted(maps.Keys(c.Projects)) {
		summary := projectSummary(c, id, tasks[id])
		if u := updates[id]; len(u) > 0 {
			summary.Update = &s.viewUpdates(u[:1], now)[0]
		}
		out = append(out, summary)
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
			m.Name, m.Description = oneLine(m.Name), strings.TrimSpace(PlainText(m.Description))
			milestones = append(milestones, MilestoneView{ID: milestone, Milestone: m})
		}
	}
	slices.SortFunc(milestones, func(a, b MilestoneView) int {
		return cmp.Or(cmp.Compare(a.Order, b.Order), strings.Compare(a.ID, b.ID))
	})
	updates, err := s.updates()
	if err != nil {
		return ProjectView{}, err
	}
	view := ProjectView{
		ProjectSummary: projectSummary(c, id, tasks[id]),
		EarlierUpdates: []ProjectUpdate{},
		Milestones:     milestones,
		Tasks:          append([]ProjectTask{}, tasks[id]...),
	}
	if all := s.viewUpdates(updates[id], s.now()); len(all) > 0 {
		view.Update, view.EarlierUpdates = &all[0], all[1:]
	}
	return view, nil
}

func projectSummary(c *planning.ProjectCatalog, id string, tasks []ProjectTask) ProjectSummary {
	p := c.Projects[id]
	p.Name, p.Lead, p.Link = oneLine(p.Name), oneLine(p.Lead), oneLine(p.Link)
	p.Description = strings.TrimSpace(PlainText(p.Description))
	out := ProjectSummary{ID: id, Project: p}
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
	return tasksByProject(c, plan, state), nil
}

func tasksByProject(c *planning.ProjectCatalog, plan *planning.Plan, state *planning.ExecutionState) map[string][]ProjectTask {
	board := planning.NewBoard(plan, state)
	out := map[string][]ProjectTask{}
	for _, t := range plan.Tasks {
		if a, ok := c.Tasks[t.ID]; ok {
			out[a.Project] = append(out[a.Project], ProjectTask{ID: t.ID, Title: oneLine(t.Title), ImportedFrom: oneLine(t.ImportedFrom()), Status: board.Status(t), Milestone: a.Milestone})
		}
	}
	return out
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
