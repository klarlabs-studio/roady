package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/storage"
)

func TestReviewOverMCP(t *testing.T) {
	ctx := context.Background()
	server := setupCoordinatorTestServer(t)
	plan, err := storage.NewFilesystemRepository(server.root).LoadPlan()
	if err != nil {
		t.Fatal(err)
	}
	id := plan.Tasks[0].ID
	call := func(a TaskArgs) string {
		t.Helper()
		a.TaskID = id
		res, err := server.handleTask(ctx, a)
		if err != nil || isToolError(res) {
			t.Fatalf("%s: %v %s", a.Action, err, resultText(res))
		}
		return resultText(res)
	}
	call(TaskArgs{Action: "start", Agent: "claude"})
	call(TaskArgs{Action: "submit", Agent: "claude", Ref: "abc1234"})
	res, err := server.handleStatus(ctx, StatusArgs{JSON: true})
	if out := resultText(res); err != nil || !strings.Contains(out, "in_review") || !strings.Contains(out, "review_by") || !strings.Contains(out, "abc1234") {
		t.Fatalf("status: %v %s", err, out)
	}
	if res, _ := server.handleTask(ctx, TaskArgs{Action: "return", TaskID: id, Agent: "codex"}); !isToolError(res) {
		t.Error("return needs a reason")
	}
	call(TaskArgs{Action: "return", Agent: "codex", Reason: "no test", Unclaimed: true})
	call(TaskArgs{Action: "start", Agent: "codex"})
	call(TaskArgs{Action: "submit", Agent: "codex"})
	call(TaskArgs{Action: "complete", Agent: "codex"})
}
