package mcp

import (
	"context"
	"slices"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// TriageArgs is `roady triage <action>`.
type TriageArgs struct {
	Action      string   `json:"action,omitempty" jsonschema:"description=list (default: tasks waiting for a decision, oldest first, with what each still needs)|accept (to Todo; needs a priority and a label of the group Type)|decline (with a reason)|snooze (hide until a day or a change)"`
	TaskID      string   `json:"task_id,omitempty" jsonschema:"description=The task (all actions but list)"`
	Priority    string   `json:"priority,omitempty" jsonschema:"description=accept: low, medium or high, when the task has none yet"`
	Labels      []string `json:"labels,omitempty" jsonschema:"description=accept: labels to add, e.g. bug"`
	Backlog     bool     `json:"backlog,omitempty" jsonschema:"description=accept: to the backlog instead of Todo"`
	Reason      string   `json:"reason,omitempty" jsonschema:"description=decline: why"`
	Until       string   `json:"until,omitempty" jsonschema:"description=snooze: YYYY-MM-DD"`
	Snoozed     bool     `json:"snoozed,omitempty" jsonschema:"description=list: snoozed tasks too"`
	Limit       int      `json:"limit,omitempty" jsonschema:"description=list: at most this many tasks (default 50, at most 200)"`
	Offset      int      `json:"offset,omitempty" jsonschema:"description=list: tasks to skip, for the next page"`
	Detail      bool     `json:"detail,omitempty" jsonschema:"description=list: with each task's full description"`
	Agent       string   `json:"agent,omitempty" jsonschema:"description=Who decides; recorded on the task and in the audit trail"`
	ProjectPath string   `json:"project_path,omitempty" jsonschema:"description=Project directory (default: server root)"`
	Workspace   string   `json:"workspace,omitempty" jsonschema:"description=Workspace in .roady/projects (default: root)"`
}

func (s *Server) handleTriage(_ context.Context, a TriageArgs) (any, error) {
	ws, err := s.servicesForPath(a.ProjectPath, a.Workspace)
	if err != nil {
		return mcpErrCause("Failed to load project at the given path.", err), nil
	}
	if a.Action == "" || a.Action == "list" {
		inbox, err := ws.Task.Inbox(a.Snoozed)
		if err != nil {
			return mcpErr(err.Error()), nil
		}
		return pageInbox(inbox, a.Offset, a.Limit, a.Detail), nil
	}
	plan, err := ws.Plan.GetPlan()
	if err != nil {
		return mcpErrCause("Failed to load the plan.", err), nil
	}
	var doc application.CaptureDoc
	switch a.Action {
	case "accept":
		doc, err = application.AcceptTaskDoc(plan, a.TaskID, application.AcceptTask{Priority: a.Priority, Labels: a.Labels, Backlog: a.Backlog})
	case "decline":
		doc, err = application.DeclineTaskDoc(plan, a.TaskID, a.Reason)
	case "snooze":
		doc, err = application.SnoozeTaskDoc(plan, a.TaskID, a.Until)
	default:
		return actionError("roady_triage", a.Action)
	}
	if err != nil {
		return mcpErr(err.Error()), nil
	}
	actor := actingAs(a.Agent)
	result, err := application.NewCaptureService(ws.Workspace.Repo, ws.Workspace.Audit).Capture(doc, application.CaptureOptions{Actor: actor, Origin: planning.OriginAI, Note: "Triage: " + a.Action + " " + a.TaskID})
	if err != nil {
		return mcpErr(err.Error()), nil
	}
	if len(result.Rejected) > 0 {
		return mcpErr(result.Rejected[0].Reason), nil
	}
	return result, nil
}

// triagePage is one page of the tasks waiting for a decision.
type triagePage struct {
	Tasks   []application.InboxItem `json:"tasks"`
	Snoozed int                     `json:"snoozed"`
	Total   int                     `json:"total"`
	Offset  int                     `json:"offset"`
	HasMore bool                    `json:"has_more"`
	Omitted string                  `json:"omitted,omitempty"`
}

// pageInbox keeps the answer small enough for a model's context, as the task
// listing does.
func pageInbox(in application.Inbox, offset, limit int, detail bool) triagePage {
	if limit <= 0 {
		limit = defaultTaskLimit
	}
	total := len(in.Tasks)
	start := min(max(offset, 0), total)
	end := min(start+min(limit, maxTaskLimit), total)
	page := triagePage{Tasks: slices.Clone(in.Tasks[start:end]), Snoozed: in.Snoozed, Total: total, Offset: start, HasMore: end < total}
	if page.Tasks == nil {
		page.Tasks = []application.InboxItem{}
	}
	if !detail {
		for i := range page.Tasks {
			if page.Tasks[i].Description != "" {
				page.Tasks[i].Description = ""
				page.Omitted = "descriptions; pass detail"
			}
		}
	}
	return page
}
