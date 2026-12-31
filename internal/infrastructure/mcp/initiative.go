package mcp

import (
	"context"

	"github.com/felixgeelhaar/roady/internal/infrastructure/wiring"
	"github.com/felixgeelhaar/roady/pkg/application"
)

// InitiativeArgs is `roady initiative <action>`.
type InitiativeArgs struct {
	Action        string  `json:"action" jsonschema:"required,description=add|edit|list|show|update"`
	InitiativeID  string  `json:"initiative_id,omitempty" jsonschema:"description=edit, show and update: the initiative"`
	Name          *string `json:"name,omitempty" jsonschema:"description=add: required"`
	Status        *string `json:"status,omitempty" jsonschema:"description=proposed, planned, active, completed or canceled; add needs it"`
	Description   *string `json:"description,omitempty" jsonschema:"description=Empty clears"`
	Owner         *string `json:"owner,omitempty" jsonschema:"description=Empty clears"`
	Target        *string `json:"target,omitempty" jsonschema:"description=YYYY-MM-DD; empty clears"`
	AddProject    string  `json:"add_project,omitempty" jsonschema:"description=edit: a project of the repository in project_path, by id"`
	RemoveProject string  `json:"remove_project,omitempty" jsonschema:"description=edit: take this project out"`
	Health        string  `json:"health,omitempty" jsonschema:"description=update: on-track, at-risk or off-track"`
	Text          string  `json:"text,omitempty" jsonschema:"description=update: what is going on; never edited"`
	Agent         string  `json:"agent,omitempty" jsonschema:"description=Acting agent, recorded with an update"`
	SessionID     string  `json:"session_id,omitempty" jsonschema:"description=Session ID recorded with an update"`
	ProjectPath   string  `json:"project_path,omitempty" jsonschema:"description=Repository directory (default: server root); add_project takes the project from it"`
}

func (s *Server) handleInitiative(_ context.Context, a InitiativeArgs) (any, error) {
	if refused := refuseIdentity(a.Agent, a.SessionID); refused != nil {
		return refused, nil
	}
	svc, err := wiring.NewInitiativeService(s.rootFor(a.ProjectPath), actingAs(a.Agent))
	if err != nil {
		return mcpErr(err.Error()), nil
	}
	ambient := wiring.AmbientProvenance()
	agent, session := a.Agent, a.SessionID
	if agent == "" {
		agent = ambient.Agent
	}
	if agent == "" || agent == "cli" { // over MCP it is an agent either way
		agent = "an agent"
	}
	if session == "" && ambient.SessionGiven {
		session = ambient.SessionID
	}
	svc.As(agent, session)

	var out any
	switch a.Action {
	case "add", "edit":
		add := a.Action == "add"
		id := a.InitiativeID
		if add {
			id = ""
		}
		id, err = svc.Change(id, add, application.InitiativeEdit{Name: a.Name, Status: a.Status,
			Description: a.Description, Owner: a.Owner, Target: a.Target,
			AddProject: a.AddProject, RemoveProject: a.RemoveProject})
		out = map[string]string{"id": id}
	case "list":
		out, err = svc.List()
	case "show":
		out, err = svc.Show(a.InitiativeID)
	case "update":
		out, err = svc.PostUpdate(a.InitiativeID, a.Health, a.Text)
	default:
		return actionError("roady_initiative", a.Action)
	}
	if err != nil {
		return mcpErr(err.Error()), nil
	}
	return out, nil
}
