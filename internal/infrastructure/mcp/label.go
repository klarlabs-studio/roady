package mcp

import (
	"context"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// LabelArgs is `roady label <action>`.
type LabelArgs struct {
	Action      string  `json:"action" jsonschema:"required,description=list (groups and labels with open and done task counts)|add|edit|remove (only when no task has it)"`
	Name        string  `json:"name,omitempty" jsonschema:"description=add, edit, remove: the label or group"`
	NewName     *string `json:"new_name,omitempty" jsonschema:"description=edit: rename it; tasks follow"`
	Group       *string `json:"group,omitempty" jsonschema:"description=add, edit: the group the label belongs to; empty stands alone. A task has at most one label of a group"`
	Description *string `json:"description,omitempty" jsonschema:"description=add, edit: what it is for"`
	IsGroup     bool    `json:"is_group,omitempty" jsonschema:"description=add: define a group instead of a label"`
	Agent       string  `json:"agent,omitempty" jsonschema:"description=Acting agent, recorded in the audit trail"`
	ProjectPath string  `json:"project_path,omitempty" jsonschema:"description=Project directory (default: server root)"`
}

func (s *Server) handleLabel(_ context.Context, a LabelArgs) (any, error) {
	if refused := refuseIdentity(a.Agent); refused != nil {
		return refused, nil
	}
	ws, err := s.servicesForPath(a.ProjectPath)
	if err != nil {
		return mcpErrCause("Failed to load project at the given path.", err), nil
	}
	svc := application.NewLabelService(ws.PlanStore.Repo, ws.PlanStore.Audit)
	actor := actingAs(a.Agent)
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	var changed bool
	switch a.Action {
	case "list":
		list, err := svc.List()
		if err != nil {
			return mcpErr(err.Error()), nil
		}
		return list, nil
	case "add":
		switch {
		case a.IsGroup && str(a.Group) != "":
			return mcpErr("groups have one level: give is_group or group, not both"), nil
		case a.IsGroup:
			changed, err = svc.AddGroup(actor, planning.LabelGroup{Name: a.Name, Description: str(a.Description)})
		default:
			changed, err = svc.Add(actor, planning.Label{Name: a.Name, Group: str(a.Group), Description: str(a.Description)})
		}
	case "edit":
		changed, err = svc.Edit(actor, a.Name, planning.LabelEdit{Name: a.NewName, Group: a.Group, Description: a.Description})
	case "remove":
		changed, err = svc.Remove(actor, a.Name)
	default:
		return actionError("roady_label", a.Action)
	}
	if err != nil {
		return mcpErr(err.Error()), nil
	}
	return map[string]any{"name": a.Name, "action": a.Action, "changed": changed}, nil
}
