package planning

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
)

var (
	projectID   = regexp.MustCompile(`^project-[0-9a-f]{8}$`)
	milestoneID = regexp.MustCompile(`^milestone-[0-9a-f]{8}$`)
)

func IsProjectID(id string) bool   { return projectID.MatchString(id) }
func IsMilestoneID(id string) bool { return milestoneID.MatchString(id) }
func NewProjectID() string         { return randomID("project-") }
func NewMilestoneID() string       { return randomID("milestone-") }

type ProjectStatus string

func ParseProjectStatus(value string) (ProjectStatus, error) {
	status := ProjectStatus(strings.Join(strings.Fields(strings.ReplaceAll(strings.ToLower(value), "-", " ")), "_"))
	switch status {
	case "backlog", "planned", "in_progress", "completed", "canceled":
		return status, nil
	default:
		return "", fmt.Errorf("project status must be Backlog, Planned, In Progress, Completed or Canceled")
	}
}

func (s ProjectStatus) Word() string {
	switch s {
	case "":
		return ""
	case "in_progress":
		return "In Progress"
	}
	return strings.ToUpper(string(s[:1])) + string(s[1:])
}

type Project struct {
	Name        string        `json:"name"`
	Status      ProjectStatus `json:"status"`
	Description string        `json:"description,omitempty"`
	Lead        string        `json:"lead,omitempty"`
	Start       string        `json:"start,omitempty"`
	Target      string        `json:"target,omitempty"`
	Link        string        `json:"link,omitempty"`
}

type Milestone struct {
	Project     string `json:"project"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Target      string `json:"target,omitempty"`
	Order       int    `json:"order"`
}

type Assignment struct {
	Project   string `json:"project"`
	Milestone string `json:"milestone,omitempty"`
}

// ProjectCatalog holds the optional projects and their task assignments.
type ProjectCatalog struct {
	Projects   map[string]Project
	Milestones map[string]Milestone
	Tasks      map[string]Assignment
}

func NewProjectCatalog() *ProjectCatalog {
	return &ProjectCatalog{Projects: map[string]Project{}, Milestones: map[string]Milestone{}, Tasks: map[string]Assignment{}}
}

func checkProjectDate(field, value string) error {
	if value == "" {
		return nil
	}
	date, err := time.Parse(time.DateOnly, value)
	if err != nil || date.Format(time.DateOnly) != value || date.Year() == 0 {
		return fmt.Errorf("%s date %q must be YYYY-MM-DD", field, value)
	}
	return nil
}

func (p Project) check() error {
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("project name is required")
	}
	if status, err := ParseProjectStatus(string(p.Status)); err != nil || status != p.Status {
		return fmt.Errorf("invalid project status %q; use Backlog, Planned, In Progress, Completed or Canceled", p.Status)
	}
	if err := checkProjectDate("start", p.Start); err != nil {
		return err
	}
	if err := checkProjectDate("target", p.Target); err != nil {
		return err
	}
	if p.Start != "" && p.Target != "" && p.Target < p.Start {
		return fmt.Errorf("target date is before the start date")
	}
	return nil
}

func (m Milestone) check() error {
	if strings.TrimSpace(m.Name) == "" {
		return fmt.Errorf("milestone name is required")
	}
	return checkProjectDate("target", m.Target)
}

func (c *ProjectCatalog) Check() error {
	for _, id := range slices.Sorted(maps.Keys(c.Projects)) {
		if !IsProjectID(id) {
			return fmt.Errorf("invalid project id %q", id)
		}
		if err := c.Projects[id].check(); err != nil {
			return fmt.Errorf("project %q: %w", id, err)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(c.Milestones)) {
		if !IsMilestoneID(id) {
			return fmt.Errorf("invalid milestone id %q", id)
		}
		m := c.Milestones[id]
		if _, ok := c.Projects[m.Project]; !ok {
			return fmt.Errorf("milestone %q must belong to a project", id)
		}
		if err := m.check(); err != nil {
			return fmt.Errorf("milestone %q: %w", id, err)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(c.Tasks)) {
		if err := c.CheckAssignment(c.Tasks[id]); err != nil {
			return fmt.Errorf("task %q: %w", id, err)
		}
	}
	return nil
}

func (c *ProjectCatalog) CheckAssignment(a Assignment) error {
	if _, ok := c.Projects[a.Project]; !ok {
		if a.Project == "" {
			return fmt.Errorf("a milestone needs a project")
		}
		return fmt.Errorf("no project %q", a.Project)
	}
	if a.Milestone != "" {
		m, ok := c.Milestones[a.Milestone]
		if !ok {
			return fmt.Errorf("no milestone %q", a.Milestone)
		}
		if m.Project != a.Project {
			return fmt.Errorf("milestone %q belongs to project %q", a.Milestone, m.Project)
		}
	}
	return nil
}

// Assign changes the fields given. A milestone alone selects its project.
// Moving to another project clears the milestone unless a new one is given.
func (c *ProjectCatalog) Assign(task string, project, milestone *string) error {
	if IsPrivateID(task) {
		return fmt.Errorf("a private task cannot belong to a project or milestone")
	}
	a := c.Tasks[task]
	if project != nil && a.Project != *project {
		a = Assignment{Project: *project}
	}
	if milestone != nil {
		a.Milestone = *milestone
		if project == nil && a.Milestone != "" {
			m, ok := c.Milestones[a.Milestone]
			if !ok {
				return fmt.Errorf("no milestone %q", a.Milestone)
			}
			a.Project = m.Project
		}
	}
	if a == (Assignment{}) {
		delete(c.Tasks, task)
		return nil
	}
	if err := c.CheckAssignment(a); err != nil {
		return err
	}
	c.Tasks[task] = a
	return nil
}
