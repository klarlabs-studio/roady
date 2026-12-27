package sdk

import "context"

// StatusRequest provides typed parameters for the Status method.
type StatusRequest struct {
	Status   string `json:"status,omitempty"`
	Priority string `json:"priority,omitempty"`
	Ready    bool   `json:"ready,omitempty"`
	Blocked  bool   `json:"blocked,omitempty"`
	Active   bool   `json:"active,omitempty"`
	Limit    int    `json:"limit,omitempty"`
	// Labels keeps tasks with all of these; WithoutLabels, with none of these.
	Labels        []string `json:"labels,omitempty"`
	WithoutLabels []string `json:"without_labels,omitempty"`
}

// StatusTyped returns project status as a typed StatusResult.
func (c *Client) StatusTyped(ctx context.Context, req StatusRequest) (*StatusResult, error) {
	args := map[string]any{"json": true}
	if req.Status != "" {
		args["status"] = req.Status
	}
	if req.Priority != "" {
		args["priority"] = req.Priority
	}
	if req.Ready {
		args["ready"] = true
	}
	if req.Blocked {
		args["blocked"] = true
	}
	if req.Active {
		args["active"] = true
	}
	if len(req.Labels) > 0 {
		args["labels"] = req.Labels
	}
	if len(req.WithoutLabels) > 0 {
		args["without_labels"] = req.WithoutLabels
	}
	if req.Limit > 0 {
		args["limit"] = req.Limit
	}
	res, err := c.call(ctx, "roady_status", args)
	if err != nil {
		return nil, err
	}
	return unmarshalText[StatusResult](res)
}

// TransitionRequest provides typed parameters for task transitions.
type TransitionRequest struct {
	TaskID   string
	Event    string
	Evidence string
	Actor    string
}

// TransitionTaskTyped transitions a task using a typed request.
func (c *Client) TransitionTaskTyped(ctx context.Context, req TransitionRequest) (string, error) {
	args := map[string]any{"action": req.Event, "task_id": req.TaskID}
	if req.Evidence != "" {
		args["evidence"] = req.Evidence
	}
	if req.Actor != "" {
		args["agent"] = req.Actor
	}
	res, err := c.call(ctx, "roady_task", args)
	if err != nil {
		return "", err
	}
	return textResult(res)
}
