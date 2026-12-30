package mcp

import (
	"context"
	"encoding/json"

	"go.klarlabs.de/mcp"
	"go.klarlabs.de/mcp/protocol"

	"github.com/felixgeelhaar/roady/internal/infrastructure/wiring"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// mcpTitles are the titles of the project's tasks, none when they cannot be
// read: an answer never fails for the want of a title.
func mcpTitles(svc *wiring.AppServices) map[string]planning.TaskTitle {
	if svc == nil || svc.Plan == nil {
		return nil
	}
	plan, err := svc.Plan.GetPlan()
	if err != nil {
		return nil
	}
	return plan.Titles()
}

// nameTasksInErrors says under an error what the tasks it names are called.
func (s *Server) nameTasksInErrors(next mcp.MiddlewareHandlerFunc) mcp.MiddlewareHandlerFunc {
	return func(ctx context.Context, req *protocol.Request) (*protocol.Response, error) {
		res, err := next(ctx, req)
		if err != nil || res == nil || req.Method != protocol.MethodToolsCall {
			return res, err
		}
		body, ok := res.Result.(map[string]any)
		if !ok || body["isError"] != true {
			return res, err
		}
		content, ok := body["content"].([]mcp.Content)
		if !ok {
			return res, err
		}
		var params struct {
			Arguments struct {
				ProjectPath string `json:"project_path"`
			} `json:"arguments"`
		}
		if json.Unmarshal(req.Params, &params) != nil {
			return res, err
		}
		svc, loadErr := s.servicesForPath(params.Arguments.ProjectPath)
		if loadErr != nil {
			return res, err
		}
		titles := mcpTitles(svc)
		for i := range content {
			content[i].Text += planning.Legend(content[i].Text, titles)
		}
		return res, err
	}
}
