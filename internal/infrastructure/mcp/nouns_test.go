package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
	mcpserver "go.klarlabs.de/mcp/server"
)

// The surface is one tool per CLI noun, plus the single-verb commands.
var surface = []string{
	"roady_audit", "roady_capture", "roady_drift", "roady_git", "roady_goal", "roady_init", "roady_initiative", "roady_label", "roady_next",
	"roady_plan", "roady_policy", "roady_project", "roady_query", "roady_spec", "roady_state", "roady_status", "roady_task", "roady_triage",
}

func TestServer_ToolPerCLINoun(t *testing.T) {
	server := setupCoordinatorTestServer(t)
	var got []string
	for _, tool := range server.mcpServer.Tools() {
		got = append(got, tool.Name)
	}
	sort.Strings(got)
	if strings.Join(got, ",") != strings.Join(surface, ",") {
		t.Errorf("tools = %v\nwant %v", got, surface)
	}
	declared := append([]string(nil), SingleTools...)
	for tool := range NounActions {
		declared = append(declared, tool)
	}
	sort.Strings(declared)
	if strings.Join(declared, ",") != strings.Join(got, ",") {
		t.Errorf("NounActions + SingleTools = %v, registered %v", declared, got)
	}
}

// Every declared action reaches a handler: none falls through to "has no
// action". Arguments are empty, so many fail — but on their own terms.
func TestEveryNounActionDispatches(t *testing.T) {
	server := setupCoordinatorTestServer(t)
	server.confirm = func(context.Context, string) error { return errors.New("declined in test") }
	ctx := context.Background()
	call := map[string]func(action string) (any, error){
		"roady_task": func(a string) (any, error) {
			return server.handleTask(ctx, TaskArgs{Action: a, TaskID: "t1", DryRun: true})
		},
		"roady_plan":   func(a string) (any, error) { return server.handlePlan(ctx, PlanArgs{Action: a}) },
		"roady_spec":   func(a string) (any, error) { return server.handleSpec(ctx, SpecArgs{Action: a}) },
		"roady_drift":  func(a string) (any, error) { return server.handleDrift(ctx, DriftArgs{Action: a}) },
		"roady_audit":  func(a string) (any, error) { return server.handleAudit(ctx, AuditArgs{Action: a, TaskID: "t1"}) },
		"roady_state":  func(a string) (any, error) { return server.handleState(ctx, StateArgs{Action: a}) },
		"roady_policy": func(a string) (any, error) { return server.handlePolicy(ctx, VerbArgs{Action: a}) },
		"roady_git":    func(a string) (any, error) { return server.handleGit(ctx, GitArgs{Action: a}) },
		"roady_label":  func(a string) (any, error) { return server.handleLabel(ctx, LabelArgs{Action: a}) },
		"roady_project": func(a string) (any, error) {
			return server.handleProject(ctx, ProjectArgs{Action: a})
		},
		"roady_initiative": func(a string) (any, error) {
			return server.handleInitiative(ctx, InitiativeArgs{Action: a})
		},
		"roady_triage": func(a string) (any, error) {
			return server.handleTriage(ctx, TriageArgs{Action: a, TaskID: "t1"})
		},
		"roady_goal": func(a string) (any, error) {
			return server.handleGoal(ctx, GoalArgs{Action: a, GoalID: "goal-x", DryRun: true})
		},
	}
	for tool, actions := range NounActions {
		for _, action := range append(actions, "no-such-action") {
			res, err := call[tool](action)
			if err != nil {
				t.Errorf("%s %s: protocol error %v", tool, action, err)
				continue
			}
			text := resultText(res)
			if action == "no-such-action" {
				if !strings.Contains(text, "has no action") {
					t.Errorf("%s accepted an unknown action: %s", tool, text)
				}
				continue
			}
			if strings.Contains(text, "has no action") {
				t.Errorf("%s %s is declared but not handled", tool, action)
			}
		}
	}
}

// A gated operation changes nothing unless the user confirms, and says what
// to do instead.
// Which side of a merge is right is the user's decision; only looking is not.
func TestPreferringASideNeedsTheUser(t *testing.T) {
	server := setupCoordinatorTestServer(t)
	res, _ := server.handleGit(context.Background(), GitArgs{Action: "resolve", Prefer: "theirs"})
	if text := resultText(res); !isToolError(res) || !strings.Contains(text, "roady git resolve --prefer theirs") || !strings.Contains(text, "Nothing was changed") {
		t.Errorf("without a way to ask: %s", text)
	}
	for _, args := range []GitArgs{{Action: "resolve"}, {Action: "resolve", Prefer: "ours", DryRun: true}} {
		if res, _ := server.handleGit(context.Background(), args); isToolError(res) && strings.Contains(resultText(res), "needs your approval") {
			t.Errorf("%+v: %s", args, resultText(res))
		}
	}
}

func TestGatedActionsNeedTheUser(t *testing.T) {
	server := setupCoordinatorTestServer(t)
	repo := storage.NewFilesystemRepository(server.root)
	plan, _ := repo.LoadPlan()
	plan.ApprovalStatus = planning.ApprovalPending
	_ = repo.SavePlan(plan)
	ctx := context.Background()

	// No client support for asking: the real elicitation path refuses.
	res, _ := server.handlePlan(ctx, PlanArgs{Action: "approve"})
	text := resultText(res)
	if !isToolError(res) || !strings.Contains(text, "roady plan approve") || !strings.Contains(text, "Nothing was changed") {
		t.Errorf("approve without a way to ask: %s", text)
	}
	if p, _ := repo.LoadPlan(); p.ApprovalStatus != planning.ApprovalPending {
		t.Fatal("the plan was approved without the user")
	}

	// The user declines.
	server.confirm = func(context.Context, string) error { return errors.New("you declined the request") }
	res, _ = server.handlePlan(ctx, PlanArgs{Action: "approve"})
	if !isToolError(res) || !strings.Contains(resultText(res), "declined") {
		t.Errorf("declined approve: %s", resultText(res))
	}
	if p, _ := repo.LoadPlan(); p.ApprovalStatus != planning.ApprovalPending {
		t.Fatal("a declined approval approved the plan")
	}

	// The user confirms: the plan is approved and the confirmation recorded.
	var asked string
	server.confirm = func(_ context.Context, msg string) error { asked = msg; return nil }
	res, _ = server.handlePlan(ctx, PlanArgs{Action: "approve"})
	if isToolError(res) {
		t.Fatalf("confirmed approve failed: %s", resultText(res))
	}
	if !strings.Contains(asked, "roady plan approve") {
		t.Errorf("the user was asked %q", asked)
	}
	if p, _ := repo.LoadPlan(); p.ApprovalStatus != planning.ApprovalApproved {
		t.Error("a confirmed approval did not approve the plan")
	}
	events, _ := repo.LoadEvents()
	found := false
	for _, e := range events {
		if e.Action == "approval.confirmed" && e.Metadata["operation"] == "plan approve" {
			found = true
		}
	}
	if !found {
		t.Error("the user's confirmation is not in the audit log")
	}

	// Every gated action asks; none runs silently.
	for tool, actions := range GatedActions {
		for _, action := range actions {
			asked = ""
			server.confirm = func(_ context.Context, msg string) error { asked = msg; return errors.New("no") }
			switch tool {
			case "roady_plan":
				_, _ = server.handlePlan(ctx, PlanArgs{Action: action})
			case "roady_spec":
				_, _ = server.handleSpec(ctx, SpecArgs{Action: action})
			case "roady_drift":
				_, _ = server.handleDrift(ctx, DriftArgs{Action: action})
			case "roady_state":
				_, _ = server.handleState(ctx, StateArgs{Action: action})
			case "roady_task":
				_, _ = server.handleTask(ctx, TaskArgs{Action: action, AllDone: true, Reason: "history"})
			default:
				t.Errorf("%s: this test does not know how to call it", tool)
			}
			if asked == "" {
				t.Errorf("%s %s ran without asking the user", tool, action)
			}
		}
	}
}

func isToolError(res any) bool {
	r, ok := res.(*mcpserver.StructuredResult)
	return ok && r.IsError
}

// resultText renders any handler result as text for assertions.
func resultText(res any) string {
	if r, ok := res.(*mcpserver.StructuredResult); ok {
		var b strings.Builder
		for _, c := range r.Content {
			b.WriteString(c.Text)
		}
		return b.String()
	}
	raw, _ := json.Marshal(res)
	return string(raw)
}

// Goals go through capture: an agent can put work on the roadmap, move it
// between horizons and link features, and list the result.
func TestGoalToolRecordsTheRoadmap(t *testing.T) {
	server := setupCoordinatorTestServer(t)
	ctx := context.Background()
	str := func(s string) *string { return &s }

	res, _ := server.handleGoal(ctx, GoalArgs{Action: "add", Title: str("Offline mode"), Horizon: str("next")})
	if isToolError(res) {
		t.Fatalf("add: %s", resultText(res))
	}
	res, _ = server.handleGoal(ctx, GoalArgs{Action: "edit", GoalID: "goal-offline-mode", Horizon: str("sideways")})
	if !strings.Contains(resultText(res), "unknown horizon") {
		t.Errorf("a bad horizon should be rejected: %s", resultText(res))
	}
	res, _ = server.handleGoal(ctx, GoalArgs{Action: "edit", GoalID: "goal-offline-mode", Horizon: str("now")})
	if isToolError(res) {
		t.Fatalf("edit: %s", resultText(res))
	}
	res, _ = server.handleGoal(ctx, GoalArgs{Action: "edit", GoalID: "goal-nope", Horizon: str("now")})
	if !isToolError(res) {
		t.Errorf("editing a goal that does not exist should fail: %s", resultText(res))
	}
	res, _ = server.handleGoal(ctx, GoalArgs{Action: "list"})
	b, _ := json.Marshal(res)
	if !strings.Contains(string(b), `"name":"Now"`) || !strings.Contains(string(b), "goal-offline-mode") {
		t.Errorf("list = %s", b)
	}
}

// Rendering the roadmap over MCP writes ROADMAP.md; replacing a hand edit
// is a decision for the user.
func TestGoalRenderOverMCP(t *testing.T) {
	server := setupCoordinatorTestServer(t)
	ctx := context.Background()
	str := func(s string) *string { return &s }
	if res, _ := server.handleGoal(ctx, GoalArgs{Action: "add", Title: str("Offline mode"), Horizon: str("now")}); isToolError(res) {
		t.Fatal(resultText(res))
	}
	if res, _ := server.handleGoal(ctx, GoalArgs{Action: "render", DryRun: true}); !strings.Contains(resultText(res), "### Offline mode") {
		t.Errorf("dry run: %s", resultText(res))
	}
	if res, _ := server.handleGoal(ctx, GoalArgs{Action: "render"}); isToolError(res) {
		t.Fatalf("render: %s", resultText(res))
	}
	path := filepath.Join(server.root, "ROADMAP.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(path, append(raw, []byte("\nhand edit\n")...), 0o644)
	if res, _ := server.handleGoal(ctx, GoalArgs{Action: "render"}); !isToolError(res) {
		t.Errorf("a hand edit must not be replaced without force: %s", resultText(res))
	}
	server.confirm = func(context.Context, string) error { return errors.New("declined") }
	if res, _ := server.handleGoal(ctx, GoalArgs{Action: "render", Force: true}); !strings.Contains(resultText(res), "roady goal render --force") {
		t.Errorf("force without the user: %s", resultText(res))
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "hand edit") {
		t.Error("a declined force still replaced the file")
	}
	server.confirm = func(context.Context, string) error { return nil }
	if res, _ := server.handleGoal(ctx, GoalArgs{Action: "render", Force: true}); isToolError(res) {
		t.Errorf("confirmed force: %s", resultText(res))
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "hand edit") {
		t.Error("a confirmed force left the hand edit in place")
	}
}

// An agent keeps its claim over MCP, also from a new session after a
// restart (same name, docs/adr/0003-claim-ownership.md); another agent
// cannot renew or take it.
func TestRenewClaimOverMCP(t *testing.T) {
	server := setupCoordinatorTestServer(t)
	ctx := context.Background()
	repo := storage.NewFilesystemRepository(server.root)
	plan, _ := repo.LoadPlan()
	id := plan.Tasks[0].ID
	if res, _ := server.handleTask(ctx, TaskArgs{Action: "start", TaskID: id, Agent: "claude", SessionID: "s1"}); isToolError(res) {
		t.Fatalf("start: %s", resultText(res))
	}
	if res, _ := server.handleTask(ctx, TaskArgs{Action: "renew", TaskID: id, Agent: "claude", SessionID: "s1"}); isToolError(res) {
		t.Errorf("renew: %s", resultText(res))
	}
	if res, _ := server.handleTask(ctx, TaskArgs{Action: "renew", TaskID: id, Agent: "claude", SessionID: "s2"}); isToolError(res) {
		t.Errorf("the holder could not renew after a restart: %s", resultText(res))
	}
	if res, _ := server.handleTask(ctx, TaskArgs{Action: "renew", TaskID: id, Agent: "codex", SessionID: "s3"}); !isToolError(res) {
		t.Errorf("another agent renewed the claim: %s", resultText(res))
	}
	if res, _ := server.handleTask(ctx, TaskArgs{Action: "complete", TaskID: id, Agent: "codex", SessionID: "s3"}); !isToolError(res) {
		t.Errorf("another agent completed the claimed task: %s", resultText(res))
	}
	if res, _ := server.handleTask(ctx, TaskArgs{Action: "start", TaskID: id, Agent: "codex", SessionID: "s3"}); !strings.Contains(resultText(res), "claimed by claude") {
		t.Errorf("a second agent took the task: %s", resultText(res))
	}
}

func TestDriftDetectWithChecksOverMCP(t *testing.T) {
	server := setupCoordinatorTestServer(t)
	res, _ := server.handleDrift(context.Background(), DriftArgs{Action: "detect", Checks: true})
	if isToolError(res) {
		t.Fatalf("detect with checks: %s", resultText(res))
	}
}

func TestBlockWithReasonOverMCP(t *testing.T) {
	server := setupCoordinatorTestServer(t)
	ctx := context.Background()
	repo := storage.NewFilesystemRepository(server.root)
	plan, _ := repo.LoadPlan()
	id := plan.Tasks[0].ID
	if res, _ := server.handleTask(ctx, TaskArgs{Action: "start", TaskID: id, Agent: "codex"}); isToolError(res) {
		t.Fatal(resultText(res))
	}
	if res, _ := server.handleTask(ctx, TaskArgs{Action: "block", TaskID: id, Reason: "spec-conflict"}); !isToolError(res) {
		t.Errorf("a conflict without a detail must be refused: %s", resultText(res))
	}
	res, _ := server.handleTask(ctx, TaskArgs{Action: "block", TaskID: id, Reason: "cannot-complete", Evidence: "no credentials", Agent: "codex"})
	if isToolError(res) || !strings.Contains(resultText(res), "A person will resolve it") {
		t.Fatalf("block: %s", resultText(res))
	}
	st, _ := server.handleStatus(ctx, StatusArgs{})
	if !strings.Contains(resultText(st), "Needs a decision (1)") {
		t.Errorf("status: %s", resultText(st))
	}
}

func TestTaskHistoryOverMCP(t *testing.T) {
	server := setupCoordinatorTestServer(t)
	ctx := context.Background()
	res, _ := server.handleTask(ctx, TaskArgs{Action: "history", TaskID: "t1"})
	if isToolError(res) || !strings.Contains(resultText(res), "t1") {
		t.Errorf("history: %s", resultText(res))
	}
}

func TestStatsOverMCP(t *testing.T) {
	server := setupCoordinatorTestServer(t)
	res, _ := server.handleStatus(context.Background(), StatusArgs{Stats: true})
	if isToolError(res) || !strings.Contains(resultText(res), "Verified with a passing check") {
		t.Errorf("stats: %s", resultText(res))
	}
}

// An agent can move a hand-kept roadmap into goals; the path is relative to
// the project.
func TestGoalImportOverMCP(t *testing.T) {
	server := setupCoordinatorTestServer(t)
	ctx := context.Background()
	md := "## Now\n- **Offline mode** — works on a plane\n## Scratch\n- nope\n## Done\n- First release (v0.1)\n"
	if err := os.WriteFile(filepath.Join(server.root, "roadmap.md"), []byte(md), 0o644); err != nil {
		t.Fatal(err)
	}
	res, _ := server.handleGoal(ctx, GoalArgs{Action: "import", Path: "roadmap.md"})
	if isToolError(res) {
		t.Fatalf("import: %s", resultText(res))
	}
	b, _ := json.Marshal(res)
	if !strings.Contains(string(b), "goal:goal-offline-mode") || !strings.Contains(string(b), "goal:goal-first-release") || !strings.Contains(string(b), `"skipped_sections":["Scratch"]`) {
		t.Errorf("import = %s", b)
	}
	if res, _ := server.handleGoal(ctx, GoalArgs{Action: "import"}); !isToolError(res) {
		t.Error("import without a path should fail")
	}
	if res, _ := server.handleGoal(ctx, GoalArgs{Action: "import", Path: "missing.md"}); !isToolError(res) {
		t.Error("a missing file should fail")
	}
}

// roady_capture with from_notes returns the prompt and writes nothing.
func TestCaptureFromNotesOverMCP(t *testing.T) {
	server := setupCoordinatorTestServer(t)
	_ = os.WriteFile(filepath.Join(server.root, "decisions.md"), []byte("- 2026-06-09: Numbers are computed, never guessed.\n"), 0o644)
	res, _ := server.handleCapture(context.Background(), CaptureArgs{FromNotes: []string{"decisions.md"}})
	b, _ := json.Marshal(res)
	if isToolError(res) || !strings.Contains(string(b), "never guessed") || !strings.Contains(string(b), `"write_back":"roady_capture"`) {
		t.Fatalf("from_notes = %s", b)
	}
	if res, _ := server.handleCapture(context.Background(), CaptureArgs{FromNotes: []string{"missing.md"}}); !isToolError(res) {
		t.Error("a missing note should fail")
	}
}

// An agent may propose accepting finished work without verification; only the
// user's yes accepts it.
func TestTaskAcceptNeedsTheUser(t *testing.T) {
	server := setupCoordinatorTestServer(t)
	repo := storage.NewFilesystemRepository(server.root)
	st, _ := repo.LoadState()
	st.SetTaskStatus("t1", planning.StatusDone)
	_ = repo.SaveState(st)
	ctx := context.Background()
	args := TaskArgs{Action: "accept", TaskIDs: []string{"t1"}, Reason: "finished before roady"}

	server.confirm = func(context.Context, string) error { return errors.New("you declined the request") }
	res, _ := server.handleTask(ctx, args)
	if !isToolError(res) || !strings.Contains(resultText(res), "Nothing was changed") {
		t.Errorf("declined accept: %s", resultText(res))
	}
	if s, _ := repo.LoadState(); s.TaskStates["t1"].Accepted != nil {
		t.Fatal("t1 was accepted without the user")
	}

	var asked string
	server.confirm = func(_ context.Context, msg string) error { asked = msg; return nil }
	res, _ = server.handleTask(ctx, args)
	if isToolError(res) {
		t.Fatalf("confirmed accept failed: %s", resultText(res))
	}
	if !strings.Contains(asked, "t1") || !strings.Contains(asked, "finished before roady") || !strings.Contains(asked, "not verification") {
		t.Errorf("the user was asked %q", asked)
	}
	if s, _ := repo.LoadState(); !s.TaskStates["t1"].IsAccepted() {
		t.Error("a confirmed accept did not accept t1")
	}
}

// roady_task list tells accepted work apart: its own filter, a flag on each
// task, and unverified for what awaits verification.
func TestTaskListAccepted(t *testing.T) {
	server := setupCoordinatorTestServer(t)
	repo := storage.NewFilesystemRepository(server.root)
	st, _ := repo.LoadState()
	st.SetTaskStatus("t1", planning.StatusDone)
	st.SetTaskStatus("t2", planning.StatusDone)
	_ = st.Accept("t1", planning.Acceptance{By: "felix", Reason: "history"})
	_ = repo.SaveState(st)
	ctx := context.Background()

	// The fixture already has t4 done.
	for status, want := range map[string]string{"accepted": "t1", "unverified": "t2,t4"} {
		res, _ := server.handleTask(ctx, TaskArgs{Action: "list", Status: status})
		page, ok := res.(taskPage)
		if !ok {
			t.Fatalf("status=%s: %T", status, res)
		}
		var ids []string
		for _, task := range page.Tasks {
			ids = append(ids, task.ID)
			if task.Accepted != (status == "accepted") {
				t.Errorf("status=%s: %s accepted=%v", status, task.ID, task.Accepted)
			}
		}
		sort.Strings(ids)
		if got := strings.Join(ids, ","); got != want {
			t.Errorf("status=%s lists %s, want %s", status, got, want)
		}
	}
}

// roady_git suggest and link, as an agent calls them.
func TestUntaggedCommitThroughMCP(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	server := setupCoordinatorTestServer(t)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", server.root, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	if err := os.WriteFile(filepath.Join(server.root, "ready.go"), []byte("package x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", "ready.go")
	git("commit", "-q", "-m", "feat: the ready task done")
	t.Chdir(server.root)
	ctx := context.Background()

	res, _ := server.handleGit(ctx, GitArgs{Action: "suggest"})
	out, ok := res.(map[string]any)
	if !ok {
		t.Fatalf("suggest: %s", resultText(res))
	}
	sugs, _ := out["unclaimed"].([]application.CommitSuggestion)
	// One word in common with "Ready Task" is too little to guess on; the
	// commit is listed without a task (matching is tested in application).
	if len(sugs) != 1 || sugs[0].TaskID != "" {
		t.Fatalf("suggest: %+v", out)
	}
	res, _ = server.handleGit(ctx, GitArgs{Action: "link", Commit: sugs[0].Commit.Hash, TaskID: "t1"})
	if isToolError(res) {
		t.Fatalf("link: %s", resultText(res))
	}
	if linked, _ := res.(map[string]any)["linked"].(bool); !linked {
		t.Errorf("link: %+v", res)
	}
	res, _ = server.handleGit(ctx, GitArgs{Action: "suggest"})
	if sugs, _ := res.(map[string]any)["unclaimed"].([]application.CommitSuggestion); len(sugs) != 0 {
		t.Errorf("after link: %+v", sugs)
	}
}

func TestTheRoadmapOverMCPStaysInTheProject(t *testing.T) {
	server := setupCoordinatorTestServer(t)
	outside := filepath.Join(t.TempDir(), "roadmap.md")
	if err := storage.NewFilesystemRepository(server.root).SavePolicy(&domain.PolicyConfig{Roadmap: outside}); err != nil {
		t.Fatal(err)
	}
	if res, _ := server.handleGoal(context.Background(), GoalArgs{Action: "render"}); !isToolError(res) {
		t.Errorf("written: %s", resultText(res))
	}
	if _, err := os.Lstat(outside); !os.IsNotExist(err) {
		t.Errorf("made outside: %v", err)
	}
}

// Agents find an action through the description of its tool.
func TestDescriptionsNameEveryAction(t *testing.T) {
	for _, tool := range setupCoordinatorTestServer(t).mcpServer.Tools() {
		for _, action := range NounActions[tool.Name] {
			if !regexp.MustCompile(`\b` + action + `\b`).MatchString(tool.Description) {
				t.Errorf("%s does not name %s", tool.Name, action)
			}
		}
	}
}
