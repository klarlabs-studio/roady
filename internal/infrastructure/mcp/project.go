package mcp

import (
	"context"

	"github.com/felixgeelhaar/roady/pkg/application"
)

// ProjectArgs is `roady project <action>`.
type ProjectArgs struct {
	Action          string  `json:"action" jsonschema:"required,description=add|edit|list|show|milestones|update"`
	ProjectID       string  `json:"project_id,omitempty" jsonschema:"description=edit, show, update and milestones list or add: the project"`
	MilestoneAction string  `json:"milestone_action,omitempty" jsonschema:"description=milestones: list (default), add, edit or remove"`
	MilestoneID     string  `json:"milestone_id,omitempty" jsonschema:"description=milestones edit and remove: the milestone"`
	Name            *string `json:"name,omitempty" jsonschema:"description=add: required"`
	Status          *string `json:"status,omitempty" jsonschema:"description=Project status: backlog, planned, in-progress, completed or canceled; add needs it"`
	Description     *string `json:"description,omitempty" jsonschema:"description=Empty clears"`
	Lead            *string `json:"lead,omitempty" jsonschema:"description=Empty clears"`
	Start           *string `json:"start,omitempty" jsonschema:"description=YYYY-MM-DD; empty clears"`
	Target          *string `json:"target,omitempty" jsonschema:"description=YYYY-MM-DD; empty clears"`
	Link            *string `json:"link,omitempty" jsonschema:"description=Empty clears"`
	Order           *int    `json:"order,omitempty" jsonschema:"description=milestones: display order"`
	Health          string  `json:"health,omitempty" jsonschema:"description=update: on-track, at-risk or off-track"`
	Text            string  `json:"text,omitempty" jsonschema:"description=update: what is going on. Written into the repository and public if it is; never edited"`
	Agent           string  `json:"agent,omitempty" jsonschema:"description=Acting agent, recorded in the audit trail"`
	SessionID       string  `json:"session_id,omitempty" jsonschema:"description=Session ID recorded in the audit trail"`
	ProjectPath     string  `json:"project_path,omitempty" jsonschema:"description=Project directory (default: server root)"`
}

func (s *Server) handleProject(_ context.Context, a ProjectArgs) (any, error) {
	if refused := refuseIdentity(a.Agent, a.SessionID); refused != nil {
		return refused, nil
	}
	ws, err := s.servicesForPath(a.ProjectPath)
	if err != nil {
		return mcpErrCause("Failed to load project at the given path.", err), nil
	}
	if ws.PlanStore == nil || !ws.PlanStore.Repo.IsInitialized() {
		return mcpErr("This repository has no plan yet; use roady_init."), nil
	}
	svc := application.NewProjectService(ws.PlanStore.Repo, ws.PlanStore.Audit, actingAs(a.Agent)).
		As(a.Agent, a.SessionID)

	var out any
	switch a.Action {
	case "add", "edit":
		add := a.Action == "add"
		id := a.ProjectID
		if add {
			id = ""
		}
		id, err = svc.ChangeProject(id, add, application.ProjectEdit{Name: a.Name, Status: a.Status,
			Description: a.Description, Lead: a.Lead, Start: a.Start, Target: a.Target, Link: a.Link})
		out = map[string]string{"id": id}
	case "list":
		out, err = svc.List()
	case "show":
		out, err = svc.Show(a.ProjectID)
	case "update":
		out, err = svc.PostUpdate(a.ProjectID, a.Health, a.Text)
	case "milestones":
		return projectMilestones(svc, a)
	default:
		return actionError("roady_project", a.Action)
	}
	if err != nil {
		return mcpErr(err.Error()), nil
	}
	return out, nil
}

func projectMilestones(svc *application.ProjectService, a ProjectArgs) (any, error) {
	edit := application.MilestoneEdit{Name: a.Name, Description: a.Description, Target: a.Target, Order: a.Order}
	var out any
	var err error
	switch a.MilestoneAction {
	case "", "list":
		var view application.ProjectView
		view, err = svc.Show(a.ProjectID)
		out = view.Milestones
	case "add", "edit":
		add := a.MilestoneAction == "add"
		id := a.MilestoneID
		if add {
			id = ""
		}
		id, err = svc.ChangeMilestone(a.ProjectID, id, add, edit)
		out = map[string]string{"id": id}
	case "remove":
		var kept int
		kept, err = svc.RemoveMilestone(a.MilestoneID)
		out = map[string]any{"id": a.MilestoneID, "tasks_kept_in_project": kept}
	default:
		return mcpErr("milestone_action must be list, add, edit or remove"), nil
	}
	if err != nil {
		return mcpErr(err.Error()), nil
	}
	return out, nil
}
