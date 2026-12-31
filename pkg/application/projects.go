package application

import (
	"fmt"
	"strings"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/provenance"
)

type projectStore interface {
	LoadProjects() (*planning.ProjectCatalog, error)
	SaveProjects(*planning.ProjectCatalog) error
}

type projectPlanWriter interface {
	projectStore
	SavePlanWithProjects(*planning.Plan, *planning.ProjectCatalog, bool) error
}

type ProjectRepository interface {
	domain.IntentLocker
	projectStore
	LoadPlan() (*planning.Plan, error)
	LoadState() (*planning.ExecutionState, error)
	LoadEventsStrict() ([]domain.Event, error)
	WithLogLock(func() error) error
}

type ProjectService struct {
	repo  ProjectRepository
	audit domain.AuditLogger
	actor string
	// agent and session name who calls, when a caller says so per call.
	agent, session string
	now            func() time.Time
}

func NewProjectService(repo ProjectRepository, audit domain.AuditLogger, actor string) *ProjectService {
	return &ProjectService{repo: repo, audit: audit, actor: actor, now: time.Now}
}

// As records the changes under this agent and session. An empty one keeps what
// the process has.
func (s *ProjectService) As(agent, session string) *ProjectService {
	s.agent, s.session = strings.TrimSpace(agent), strings.TrimSpace(session)
	return s
}

func (s *ProjectService) identify(meta map[string]any) map[string]any {
	if s.agent != "" {
		meta[provenance.KeyAgent] = s.agent
	}
	if s.session != "" {
		meta[provenance.KeySessionID] = s.session
		meta[provenance.KeySessionGiven] = true
	}
	return meta
}

type ProjectEdit struct {
	Name, Status, Description, Lead, Start, Target, Link *string
}

func (e ProjectEdit) apply(p *planning.Project) error {
	if e.Name != nil {
		p.Name = strings.TrimSpace(*e.Name)
	}
	if p.Name == "" {
		return fmt.Errorf("give the project a name")
	}
	setStr(&p.Description, e.Description)
	setStr(&p.Lead, e.Lead)
	setStr(&p.Start, e.Start)
	setStr(&p.Target, e.Target)
	setStr(&p.Link, e.Link)
	status := string(p.Status)
	setStr(&status, e.Status)
	if strings.TrimSpace(status) == "" {
		return fmt.Errorf("give the project a status: --status backlog, planned, in-progress, completed or canceled")
	}
	parsed, err := planning.ParseProjectStatus(status)
	if err != nil {
		return err
	}
	p.Status = parsed
	return nil
}

// ChangeProject creates or edits a project.
func (s *ProjectService) ChangeProject(id string, add bool, edit ProjectEdit) (string, error) {
	action := "project.edited"
	if add {
		action = "project.added"
	}
	err := s.change(action, func(c *planning.ProjectCatalog) (map[string]any, error) {
		before, exists := c.Projects[id]
		if !add && !exists {
			return nil, fmt.Errorf("no project %q", id)
		}
		after := before
		if err := edit.apply(&after); err != nil {
			return nil, err
		}
		if add {
			id = unusedCatalogID(c.Projects, planning.NewProjectID)
		} else if after == before {
			return nil, nil
		}
		c.Projects[id] = after
		return map[string]any{"project_id": id, "project_name": after.Name, "before": before, "after": after}, nil
	})
	return id, err
}

type MilestoneEdit struct {
	Name, Description, Target *string
	Order                     *int
}

func (e MilestoneEdit) apply(m *planning.Milestone) {
	if e.Name != nil {
		m.Name = strings.TrimSpace(*e.Name)
	}
	setStr(&m.Description, e.Description)
	setStr(&m.Target, e.Target)
	if e.Order != nil {
		m.Order = *e.Order
	}
}

func (s *ProjectService) ChangeMilestone(project, id string, add bool, edit MilestoneEdit) (string, error) {
	action := "project.milestone.edited"
	if add {
		action = "project.milestone.added"
	}
	err := s.change(action, func(c *planning.ProjectCatalog) (map[string]any, error) {
		before, exists := c.Milestones[id]
		if !add && !exists {
			return nil, fmt.Errorf("no milestone %q", id)
		}
		after := before
		edit.apply(&after)
		if add {
			if _, ok := c.Projects[project]; !ok {
				return nil, fmt.Errorf("no project %q", project)
			}
			after.Project = project
			id = unusedCatalogID(c.Milestones, planning.NewMilestoneID)
		} else if after == before {
			return nil, nil
		}
		c.Milestones[id] = after
		return map[string]any{
			"project_id": after.Project, "project_name": c.Projects[after.Project].Name,
			"milestone_id": id, "milestone_name": after.Name, "before": before, "after": after,
		}, nil
	})
	return id, err
}

func (s *ProjectService) RemoveMilestone(id string) (int, error) {
	var count int
	err := s.change("project.milestone.removed", func(c *planning.ProjectCatalog) (map[string]any, error) {
		milestone, exists := c.Milestones[id]
		if !exists {
			return nil, fmt.Errorf("no milestone %q", id)
		}
		plan, err := s.repo.LoadPlan()
		if err != nil {
			return nil, err
		}
		var cleared []string
		for _, t := range orEmptyPlan(plan).Tasks {
			if c.Tasks[t.ID].Milestone == id {
				cleared = append(cleared, t.ID)
			}
		}
		for task, a := range c.Tasks {
			if a.Milestone == id {
				c.Tasks[task] = planning.Assignment{Project: milestone.Project}
			}
		}
		delete(c.Milestones, id)
		count = len(cleared)
		return map[string]any{
			"project_id": milestone.Project, "project_name": c.Projects[milestone.Project].Name,
			"milestone_id": id, "milestone_name": milestone.Name, "before": milestone, "task_ids": cleared,
		}, nil
	})
	return count, err
}

func (s *ProjectService) change(action string, change func(*planning.ProjectCatalog) (map[string]any, error)) error {
	return s.repo.WithIntentLock(func() error {
		c, err := s.repo.LoadProjects()
		if err != nil {
			return err
		}
		meta, err := change(c)
		if err != nil || meta == nil {
			return err
		}
		if err := checkProjectActor(s.audit, s.actor); err != nil {
			return err
		}
		if err := s.repo.SaveProjects(c); err != nil {
			return err
		}
		return logProjectChange(s.audit, action, s.actor, s.identify(meta))
	})
}

func unusedCatalogID[T any](items map[string]T, generate func() string) string {
	for {
		id := generate()
		if _, exists := items[id]; !exists {
			return id
		}
	}
}

func checkProjectActor(audit domain.AuditLogger, actor string) error {
	if s, ok := audit.(*AuditService); ok {
		p := s.Provenance()
		return planning.RefusePrivateText(actor, p.Agent, p.SessionID)
	}
	return planning.RefusePrivateText(actor)
}

func logProjectChange(audit domain.AuditLogger, action, actor string, meta map[string]any) error {
	if audit == nil {
		return nil
	}
	if err := audit.Log(action, actor, meta); err != nil {
		return fmt.Errorf("write audit log: %w", err)
	}
	return nil
}
