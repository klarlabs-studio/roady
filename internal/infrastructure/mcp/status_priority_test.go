package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
)

// Nobody chose a priority for a task added without one.
func TestMCPStatusShowsNoPriorityNobodyChose(t *testing.T) {
	ctx := context.Background()
	server := setupCoordinatorTestServer(t)
	res, err := server.handleCapture(ctx, CaptureArgs{Tasks: []application.CaptureTask{{ID: "open", Title: ptr("Nobody chose yet")}}})
	if err != nil || isToolError(res) {
		t.Fatalf("%v %s", err, resultText(res))
	}
	res, err = server.handleStatus(ctx, StatusArgs{JSON: true, Status: "triage"})
	if out := resultText(res); err != nil || !strings.Contains(out, `priority\":\"\"`) {
		t.Errorf("json: %v %s", err, out)
	}
	res, err = server.handleStatus(ctx, StatusArgs{Status: "triage"})
	if out := resultText(res); err != nil || !strings.Contains(out, "Nobody chose yet") || strings.Contains(out, "(medium)") {
		t.Errorf("text: %v %s", err, out)
	}
}
