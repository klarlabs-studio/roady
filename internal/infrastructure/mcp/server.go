package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/felixgeelhaar/roady/internal/infrastructure/wiring"
	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/drift"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"go.klarlabs.de/mcp"
	"go.klarlabs.de/mcp/protocol"
	mcpserver "go.klarlabs.de/mcp/server"
)

// defaultHandlerTimeout is the maximum time a tool handler may run before
// the request context is cancelled.  AI-backed handlers (explain, query,
// decompose) are the main beneficiary — without this, a hung provider
// blocks the MCP connection indefinitely.
const defaultHandlerTimeout = 60 * time.Second

// maxCachedServices caps the number of cross-project service sets kept in
// memory.  When the cap is reached the oldest entry is evicted.
const maxCachedServices = 8

type Server struct {
	mcpServer *mcp.Server
	services  *wiring.AppServices
	initSvc   *application.InitService
	specSvc   *application.SpecService
	planSvc   *application.PlanService
	driftSvc  *application.DriftService
	policySvc *application.PolicyService
	taskSvc   *application.TaskService
	gitSvc    *application.GitService
	auditSvc  *application.EventSourcedAuditService
	root      string

	// svcCache caches AppServices built for cross-project paths so that
	// repeated requests don't rebuild the entire service stack (which
	// involves replaying the event log, loading AI config, etc.).
	svcCache   sync.Map // map[string]*wiring.AppServices
	svcCacheMu sync.Mutex
	svcKeys    []string // insertion-order keys for LRU eviction

	// confirm asks the user to approve a gated operation; nil asks through
	// MCP elicitation. Tests replace it.
	confirm confirmFunc
}

var (
	Version     = "dev"
	BuildCommit = "unknown"
	BuildDate   = "unknown"
)

// maxResponseItems caps list-style responses to prevent unbounded JSON
// serialization from exhausting memory or stalling the client.
const maxResponseItems = 500

// mcpErr returns a user-friendly error for MCP clients.
// Internal details are omitted — only the friendly message is returned.
// mcpErr reports a tool-execution failure in the form the MCP spec intends:
// a normal result carrying isError, with the message as content the model can
// read and act on.
//
// Returning a Go error instead makes the library treat it as a JSON-RPC
// protocol fault — it replaces the text with "internal error" and logs the
// real message to stderr, where an agent never sees it. Every one of Roady's
// carefully-worded messages was being thrown away that way; an agent calling
// a tool without a rate configured was told "internal error" and had no idea
// what to fix. Protocol errors are for malformed requests, not for a task
// that legitimately could not be done.
//
// The returned value is a result, so callers pass it as the *success* return
// and leave the error nil.
func mcpErr(friendly string) *mcpserver.StructuredResult {
	return &mcpserver.StructuredResult{
		IsError: true,
		Content: []mcpserver.Content{{Type: "text", Text: friendly}},
	}
}

// specHealth reports whether the project's spec currently parses.
//
// It exists because tools disagreed about whether a project was broken.
// roady_status reads plan.json and state.json and never unmarshals the spec,
// so it answered normally while spec.yaml held merge-conflict markers — the
// server looked healthy and exactly one tool looked flaky. A caller reasonably
// concluded roady was broken and stopped using it (#87).
//
// Returning the parse error rather than a boolean keeps the remedy in the same
// place as the symptom: the message names the file, line and reason, the same
// way the CLI does.
func specHealth(svc *wiring.AppServices) error {
	if svc == nil || svc.Spec == nil {
		return nil // nothing loaded; not this function's failure to report
	}
	_, err := svc.Spec.LockStatus()
	return err
}

// withSpecWarning prefixes a tool's answer with a spec-is-unparseable notice.
//
// The answer itself is still returned: status computed from plan.json is
// genuinely useful even when the spec is broken, and withholding it would
// trade one confusing outcome for another. What must not happen is returning
// it as though nothing were wrong.
func withSpecWarning(answer string, err error) string {
	if err == nil {
		return answer
	}
	return "WARNING: this project's spec.yaml does not currently parse, so any " +
		"tool that reads it will fail until it is repaired. Run `roady spec validate` " +
		"for the details.\nCause: " + err.Error() + "\n\n" + answer
}

// mcpErrCause is mcpErr with the diagnosis attached.
//
// The friendly sentence tells a caller what failed; the wrapped error tells
// them why, and roady's errors are specific enough to act on — "failed to
// unmarshal spec: yaml: line 11: could not find expected ':'" names the file,
// the line and the reason. Discarding it left the MCP caller with "Ensure the
// project is initialized with a valid spec" for a spec that was initialized
// and merely had conflict markers in it, while the CLI printed the exact
// cause for the same operation in the same process (#84).
//
// The reporter concluded roady itself was broken and hand-edited a backlog
// file instead. One line of detail would have pointed at the real problem.
func mcpErrCause(friendly string, err error) *mcpserver.StructuredResult {
	if err == nil {
		return mcpErr(friendly)
	}
	return mcpErr(friendly + " Cause: " + err.Error())
}

// requirePrompt guards the prompt-building handlers. It replaces the old
// requireAI nil-check: the provider is gone, but a services struct built
// against an unreadable project can still arrive without a PromptService,
// and a handler that dereferences it panics rather than answering.
func requirePrompt(svc *wiring.AppServices) *mcpserver.StructuredResult {
	if svc == nil || svc.Prompt == nil {
		return mcpErr("Project services are unavailable. Ensure the path points at an initialized Roady project.")
	}
	return nil
}

// servicesForPath returns services for the requested project scope.
// An empty path or the server root uses the server's default services.
// Services for other repositories are cached by path.
//
// Cross-project services are cached to avoid rebuilding the full stack
// (event replay, AI config loading, etc.) on every request.
func (s *Server) servicesForPath(pathOverride string) (*wiring.AppServices, error) {
	svc, err := s.openServices(pathOverride)
	if err != nil || svc.PlanStore == nil {
		return svc, err
	}
	// The services stay open between calls, and the files can change.
	if err := svc.PlanStore.Repo.CheckFiles(); err != nil {
		return nil, err
	}
	return svc, nil
}

func (s *Server) openServices(pathOverride string) (*wiring.AppServices, error) {
	usingDefault := pathOverride == "" || pathOverride == s.root
	if usingDefault {
		if s.services != nil {
			return s.services, nil
		}
		// Fallback for servers constructed without services (e.g. tests).
		return &wiring.AppServices{
			Init:   s.initSvc,
			Spec:   s.specSvc,
			Plan:   s.planSvc,
			Drift:  s.driftSvc,
			Policy: s.policySvc,
			Task:   s.taskSvc,
			Git:    s.gitSvc,
			Audit:  s.auditSvc,
		}, nil
	}

	root := pathOverride
	if root == "" {
		root = s.root
	}
	cacheKey := root

	// Check cache first.
	if cached, ok := s.svcCache.Load(cacheKey); ok {
		return cached.(*wiring.AppServices), nil
	}

	// Build fresh services (expensive — involves event replay, AI config, etc.).
	svc, err := wiring.BuildAppServices(root)
	if err != nil && svc == nil {
		return nil, err
	}

	// Atomically store; if another goroutine raced us, use theirs.
	if existing, loaded := s.svcCache.LoadOrStore(cacheKey, svc); loaded {
		return existing.(*wiring.AppServices), nil
	}

	// We won the race — track the key for LRU eviction.
	s.svcCacheMu.Lock()
	if len(s.svcKeys) >= maxCachedServices {
		evict := s.svcKeys[0]
		s.svcKeys = s.svcKeys[1:]
		s.svcCache.Delete(evict)
	}
	s.svcKeys = append(s.svcKeys, cacheKey)
	s.svcCacheMu.Unlock()

	return svc, nil
}

func NewServer(root string) (*Server, error) {
	services, err := wiring.BuildAppServices(root)
	if err != nil && services == nil {
		// Hard failure — can't build any services at all.
		return nil, fmt.Errorf("build services: %w", err)
	}
	// Soft failure (e.g. AI provider not configured) is tolerated —
	// services is non-nil but AI-dependent tools will return errors.

	info := mcp.ServerInfo{
		Name:    "roady",
		Version: Version,
	}

	s := &Server{
		mcpServer: mcp.NewServer(info,
			mcp.WithTitle("Roady MCP Server"),
			mcp.WithDescription("Roady exposes deterministic project state, plans, and drift analysis to MCP clients."),
			mcp.WithWebsiteURL("https://github.com/felixgeelhaar/roady"),
			mcp.WithBuildInfo(BuildCommit, BuildDate),
			mcp.WithInstructions("Use tools to read spec/plan, generate plans, detect drift, and transition tasks."),
		),
		services:  services,
		initSvc:   services.Init,
		specSvc:   services.Spec,
		planSvc:   services.Plan,
		driftSvc:  services.Drift,
		policySvc: services.Policy,
		taskSvc:   services.Task,
		gitSvc:    services.Git,
		auditSvc:  services.Audit,
		root:      root,
	}

	// The server is small enough to list whole; the old profiles are gone.
	// Say so rather than silently ignoring a setting someone relies on.
	if v := os.Getenv("ROADY_MCP_TOOLS"); v != "" {
		fmt.Fprintf(os.Stderr, "roady: ROADY_MCP_TOOLS=%q is ignored; every tool is always listed\n", v)
	}

	s.mcpServer.Use(refuseLegacyProject)
	s.mcpServer.Use(s.nameTasksInErrors)
	s.registerTools()
	s.registerSchemaResource()
	return s, nil
}

// Check the raw call before schema validation or dispatch can discard the old
// field. Even a null value counts as a supplied selector.
func refuseLegacyProject(next mcp.MiddlewareHandlerFunc) mcp.MiddlewareHandlerFunc {
	return func(ctx context.Context, req *protocol.Request) (*protocol.Response, error) {
		if req.Method == protocol.MethodToolsCall {
			var params struct {
				Arguments struct {
					Project json.RawMessage `json:"project"`
				} `json:"arguments"`
			}
			if json.Unmarshal(req.Params, &params) == nil && params.Arguments.Project != nil {
				return protocol.NewResponse(req.ID, mcpErr("The project field selected a separate plan. Run roady project adopt in the repository.")), nil
			}
		}
		return next(ctx, req)
	}
}

// Args structs for handlers that previously used struct{}

type DetectDriftArgs struct {
	Checks      bool   `json:"checks,omitempty"`
	Semantic    bool   `json:"semantic,omitempty" jsonschema:"description=Instead of structural drift, return the prompt for judging whether implementations still mean what their requirements say; record the judgements with roady_drift action record"`
	ProjectPath string `json:"project_path,omitempty" jsonschema:"description=Project directory (default: server root)"`
}

// DispatchTaskArgs hands a ready task to a subagent.
type DispatchTaskArgs struct {
	TaskID      string `json:"task_id" jsonschema:"description=The ready task to hand over."`
	Agent       string `json:"agent" jsonschema:"description=Name of the subagent taking the task. Recorded as the owner and against the completion transition."`
	Session     string `json:"session_id,omitempty" jsonschema:"description=Session ID to record the subagent's work under, so its events group separately from the dispatcher's."`
	DryRun      bool   `json:"dry_run,omitempty" jsonschema:"description=Build the brief without claiming the task."`
	ProjectPath string `json:"project_path,omitempty" jsonschema:"description=Project directory (default: server root)"`
}

func (s *Server) registerTools() {
	// One tool per CLI noun; actions are the CLI's verbs (see nouns.go).
	s.tool("roady_next").
		Description("The task you are on, or the next to start: why it exists (doc:line), what done means, last check, dependencies, what it unblocks. Read at session start and after compaction.").
		Handler(s.handleNext)

	s.tool("roady_capture").
		Description("Record goals, decisions, features, requirements and tasks, one or many, upserted by id (omitted fields keep their value). roady gives each new task its id (task- and eight hex digits): an id you write on a new task is a name inside this call only, for depends_on, and task-<requirement id> names the task of a requirement in the call; ids in the answer maps names to ids. An id of a task in the plan means that task. A requirement gets its task. Under a name of your own, a title that a task has already (ignoring case and outer spaces) is that task: it is edited like one named by id, existing in the answer lists it, and sending the same call again changes nothing. After a rename the old title is a new task. All or nothing; each rejection is returned. dry_run previews. To defer work, replace the depends_on lists of all affected tasks in one call and use reason to record why. project_id and milestone_id on a task put it into a project (roady_project). The CLI's add, edit, split, move and decide are shortcuts for this.").
		Handler(s.handleCapture)

	s.tool("roady_goal").
		Description("roady goal: list (the roadmap: goals by horizon with their features and progress), add, edit (move between now/next/later, ship, link features), render (write ROADMAP.md; replacing hand edits needs the user), import (goals from a hand-kept roadmap). A goal can be only an idea.").
		Handler(s.handleGoal)

	s.tool("roady_triage").
		Description("roady triage: decide about new tasks. A new task starts in triage, and nobody works on it until someone accepts it; tasks captured with a new feature or requirement wait for the plan's approval instead. list shows what waits and what each task needs; accept, decline and snooze decide. Who decided is recorded.").
		Handler(s.handleTriage)

	s.tool("roady_label").
		Description("roady label: list (label groups and labels, with open and done task counts), add (a label, in a group or alone, or a group with is_group), edit, remove. Put labels on tasks with roady_capture.").
		Handler(s.handleLabel)

	s.tool("roady_project").
		Description("roady project: projects group tasks, and are optional. add, edit, list, show, milestones (milestone_action list, add, edit or remove), update (say how a project is going: health and text; roady adds what happened since the last update). The text of an update is written into the repository, so it is public in a public one, and it is never edited. Put tasks into projects with project_id and milestone_id in roady_capture.").
		Handler(s.handleProject)

	s.tool("roady_initiative").
		Description("roady initiative: collects projects across repositories and says how they are going, and is optional. add, edit (also add_project and remove_project), list, show, update (health and text; roady adds what happened in each project since the last update). Kept in the user's data directory, outside every repository: never write an initiative's name or id into a repository, its tasks or its commit messages.").
		Handler(s.handleInitiative)

	s.tool("roady_task").
		Description("roady task: start, complete, block, unblock, stop, reopen, verify (re-runs the acceptance check), check (run it and record the result), dispatch (hand to a subagent), list, renew, submit (your finished work waits to be read; ends your claim), return (hand a task in review back), history (what happened to it), accept (finished tasks without verification; needs the user). start claims the task with a lease that roady_next renews; an unrenewed claim lapses and frees the task.").
		Handler(s.handleTask)

	s.tool("roady_plan").
		Description("roady plan: get, generate, import (a plan file an agent wrote), prioritize and decompose (prompts for your model); approve, reject and prune happen only if the user confirms.").
		Handler(s.handlePlan)

	s.tool("roady_spec").
		Description("roady spec: get, add, explain and review (prompts), validate; analyze, import and lock happen only if the user confirms.").
		Handler(s.handleSpec)

	s.tool("roady_drift").
		Description("roady drift: detect, explain, semantic (prompt for whether implementations still mean their requirements), record (the judgements on it); accept happens only if the user confirms.").
		Handler(s.handleDrift)

	s.tool("roady_status").
		Description("Project progress and tasks, filterable by ready, blocked, active, status and priority. With figures: true, the figures to draw a timeline or progress from; private tasks and initiatives are in them only when asked for by exact id, and the answer says so (private_included, initiatives). It writes nothing to the repository; initiatives note in your data directory where their repositories were found.").
		Handler(s.handleStatus)

	s.tool("roady_query").
		Description("Project context for a question, returned as a prompt for your model.").
		Handler(s.handleQuery)

	s.tool("roady_audit").
		Description("roady audit: verify (hash chain and the committed baseline), trail (evidence for a task, agent or session).").
		Handler(s.handleAudit)

	s.tool("roady_state").
		Description("roady state: get; rebuild (from the event log) happens only if the user confirms.").
		Handler(s.handleState)

	s.tool("roady_policy").
		Description("roady policy check: does the plan comply with policy (WIP limits, evidence).").
		Handler(s.handlePolicy)

	s.tool("roady_git").
		Description("roady git: sync moves tasks forward from [roady:<task-id>] commit markers; suggest lists commits no task claims with the task each likely served; link records a commit as a task's evidence; resolve merges roady's files after a git merge stopped on them, and stages them.").
		Handler(s.handleGit)

	s.tool("roady_init").
		Description("roady init: initialize planning in a repository.").
		Handler(s.handleInit)
}

// rootFor resolves the project directory a tool call addresses, mirroring
// servicesForPath: an explicit project_path wins, otherwise the server root.
// Paths must never resolve against the process working directory, which is
// routinely a different repository from the one being addressed.
func (s *Server) rootFor(pathOverride string) string {
	if strings.TrimSpace(pathOverride) != "" {
		return pathOverride
	}
	return s.root
}

// --- Parity handlers: CLI-only operations an agent could not reach ---

type RecordSemanticDriftArgs struct {
	Judgements  []drift.SemanticJudgement `json:"judgements" jsonschema:"description=One per requirement: requirement_id, agrees, and an explanation when agrees is false"`
	ProjectPath string                    `json:"project_path,omitempty" jsonschema:"description=Project directory (default: server root)"`
}

func (s *Server) handleRecordSemanticDrift(ctx context.Context, args RecordSemanticDriftArgs) (any, error) {
	svc, err := s.servicesForPath(args.ProjectPath)
	if err != nil {
		return mcpErrCause("Failed to load project at the given path.", err), nil
	}
	// The questions are rebuilt from the project as it is now, so a judgement
	// can only attach to a requirement roady actually asked about; an id the
	// model invented is rejected rather than recorded.
	_, questions, err := svc.Prompt.SemanticDrift(ctx)
	if err != nil {
		return mcpErr(err.Error()), nil
	}
	report, err := svc.Drift.RecordSemanticDrift(ctx, args.Judgements, questions)
	if err != nil {
		return mcpErr(err.Error()), nil
	}
	return map[string]any{
		"divergent": len(report.Issues),
		"issues":    report.Issues,
		"judged":    len(args.Judgements),
	}, nil
}

func (s *Server) handleQuery(ctx context.Context, args QueryArgs) (any, error) {
	svc, err := s.servicesForPath(args.ProjectPath)
	if err != nil {
		return mcpErrCause("Failed to load project at the given path.", err), nil
	}
	if bad := requirePrompt(svc); bad != nil {
		return bad, nil
	}
	req, err := svc.Prompt.QueryProject(ctx, args.Question)
	if err != nil {
		return mcpErr(err.Error()), nil
	}
	return req, nil
}

type QueryArgs struct {
	Question    string `json:"question" jsonschema:"description=A natural language question about the project"`
	ProjectPath string `json:"project_path,omitempty" jsonschema:"description=Project directory (default: server root)"`
}

type TransitionTaskArgs struct {
	TaskID      string `json:"task_id" jsonschema:"description=The ID of the task to transition"`
	Event       string `json:"event" jsonschema:"description=start, complete, block, unblock, stop, reopen or verify"`
	Evidence    string `json:"evidence,omitempty" jsonschema:"description=Optional evidence for the transition (e.g. commit hash)"`
	Actor       string `json:"actor,omitempty" jsonschema:"description=Who transitions (default ROADY_USER, else ai-agent)"`
	SessionID   string `json:"session_id,omitempty" jsonschema:"description=Agent session ID; recorded in the audit trail"`
	Agent       string `json:"agent,omitempty" jsonschema:"description=Agent name (e.g. codex); recorded in the audit trail"`
	ProjectPath string `json:"project_path,omitempty" jsonschema:"description=Project directory (default: server root)"`
}

// FlexBool accepts both boolean and string ("true"/"false") JSON values.
// MCP clients sometimes send string values for boolean fields.
type FlexBool bool

func (fb *FlexBool) UnmarshalJSON(data []byte) error {
	// Try bool first
	var b bool
	if err := json.Unmarshal(data, &b); err == nil {
		*fb = FlexBool(b)
		return nil
	}
	// Try string
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*fb = FlexBool(s == "true" || s == "1" || s == "yes")
		return nil
	}
	return fmt.Errorf("expected boolean or string, got %s", string(data))
}

// FlexInt accepts both integer and string JSON values.
type FlexInt int

func (fi *FlexInt) UnmarshalJSON(data []byte) error {
	var i int
	if err := json.Unmarshal(data, &i); err == nil {
		*fi = FlexInt(i)
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		var n int
		if _, err := fmt.Sscanf(s, "%d", &n); err == nil {
			*fi = FlexInt(n)
			return nil
		}
	}
	return fmt.Errorf("expected integer or string, got %s", string(data))
}

// StatusArgs defines filter parameters for roady_status tool
type StatusArgs struct {
	Due           string   `json:"due,omitempty" jsonschema:"description=Filter unfinished tasks: upcoming or overdue"`
	Stats         FlexBool `json:"stats,omitempty" jsonschema:"description=Return the adoption numbers (roady stats) instead"`
	Status        string   `json:"status,omitempty" jsonschema:"description=Comma-separated: triage,backlog,todo,in_progress,done,canceled; also open,ready,blocked,verified,accepted,unverified"`
	Priority      string   `json:"priority,omitempty" jsonschema:"description=Comma-separated: high,medium,low"`
	Ready         FlexBool `json:"ready,omitempty" jsonschema:"description=Only tasks ready to start"`
	Labels        []string `json:"labels,omitempty" jsonschema:"description=Only tasks with all of these labels"`
	WithoutLabels []string `json:"without_labels,omitempty" jsonschema:"description=Only tasks with none of these labels"`
	Blocked       FlexBool `json:"blocked,omitempty" jsonschema:"description=Only blocked tasks"`
	Active        FlexBool `json:"active,omitempty" jsonschema:"description=Only in-progress tasks"`
	Limit         FlexInt  `json:"limit,omitempty" jsonschema:"description=Maximum tasks returned"`
	JSON          FlexBool `json:"json,omitempty" jsonschema:"description=Structured output instead of text"`
	Snapshot      FlexBool `json:"snapshot,omitempty" jsonschema:"description=Progress and task ids by lifecycle stage instead of the task list"`
	ProjectPath   string   `json:"project_path,omitempty" jsonschema:"description=Project directory (default: server root)"`

	Figures        FlexBool `json:"figures,omitempty" jsonschema:"description=Return the figures as roady status --figures --json does: dates, counts and pace of tasks and projects. Narrow with project_id, labels and status"`
	Since          *string  `json:"since,omitempty" jsonschema:"description=figures: first date to count, YYYY-MM-DD"`
	By             *string  `json:"by,omitempty" jsonschema:"description=figures: group counts by day or week (default)"`
	ProjectID      *string  `json:"project_id,omitempty" jsonschema:"description=figures: one project; empty selects the tasks in none"`
	InitiativeIDs  []string `json:"initiative_ids,omitempty" jsonschema:"description=figures: add these initiatives, each by exact id"`
	PrivateTaskIDs []string `json:"private_task_ids,omitempty" jsonschema:"description=figures: add these private tasks, each by exact id"`
}

func (s *Server) handleTransitionTask(ctx context.Context, args TransitionTaskArgs) (any, error) {
	if refused := refuseIdentity(args.Actor, args.Agent, args.SessionID); refused != nil {
		return refused, nil
	}
	svc, err := s.servicesForPath(args.ProjectPath)
	if err != nil {
		return mcpErrCause("Failed to load project at the given path.", err), nil
	}
	actor := actingAs(args.Actor, args.Agent)

	// A caller that names its own session and agent overrides the ambient
	// process identity — an agent forwarding the run that spawned it knows
	// more than the server process does. Restored afterwards so one
	// request's identity never leaks into the next.
	if args.SessionID != "" || args.Agent != "" {
		previous := svc.Audit.Provenance()
		svc.Audit.SetProvenance(previous.WithSession(args.SessionID, args.Agent))
		defer svc.Audit.SetProvenance(previous)
	}

	err = svc.Task.TransitionTask(args.TaskID, args.Event, actor, args.Evidence)
	if err != nil {
		return mcpErr(fmt.Sprintf("Failed to transition task '%s' with event '%s': %v", args.TaskID, args.Event, err)), nil
	}
	msg := fmt.Sprintf("Task %s transitioned with event %s successfully", planning.Ref(args.TaskID, mcpTitles(svc)[args.TaskID]), args.Event)
	if args.Event == "start" {
		if note := svc.Task.CoordinationNote(); note != "" {
			msg += ". Note: " + note
		}
	}
	return msg, nil
}

func (s *Server) handleDetectDrift(ctx context.Context, args DetectDriftArgs) (any, error) {
	svc, err := s.servicesForPath(args.ProjectPath)
	if err != nil {
		return mcpErrCause("Failed to load project at the given path.", err), nil
	}
	if args.Semantic {
		req, questions, err := svc.Prompt.SemanticDrift(ctx)
		if err != nil {
			return mcpErr(err.Error()), nil
		}
		return map[string]any{"request": req, "questions": questions}, nil
	}
	report, err := svc.Drift.DetectDrift(ctx)
	if err != nil {
		return mcpErrCause("Failed to detect drift. Ensure both spec and plan exist.", err), nil
	}
	if args.Checks {
		regressions, _, err := svc.Task.RecheckVerified(ctx, actingAs(), application.CheckOptions{})
		if err != nil {
			return mcpErrCause("Failed to re-run the checks of verified tasks.", err), nil
		}
		report.Issues = append(report.Issues, regressions...)
	}
	return report, nil
}

func (s *Server) handleStatus(ctx context.Context, args StatusArgs) (any, error) {
	if args.Figures {
		return s.handleFigures(ctx, args)
	}
	if name := args.figuresOnly(); name != "" {
		return mcpErr(name + " requires figures: true"), nil
	}
	if err := planning.ValidateDueFilter(args.Due); err != nil {
		return mcpErr(err.Error()), nil
	}
	if args.Stats {
		svc, err := s.servicesForPath(args.ProjectPath)
		if err != nil {
			return mcpErrCause("Failed to load project at the given path.", err), nil
		}
		st, err := svc.Task.Stats()
		if err != nil {
			return mcpErr(err.Error()), nil
		}
		return st.Render(), nil
	}
	if args.Snapshot {
		if len(args.Labels)+len(args.WithoutLabels) > 0 {
			return mcpErr("snapshot shows the whole project; leave out labels and without_labels"), nil
		}
		return s.handleGetSnapshot(ctx, GetSnapshotArgs{ProjectPath: args.ProjectPath})
	}
	svc, err := s.servicesForPath(args.ProjectPath)
	if err != nil {
		return mcpErrCause("Failed to load project at the given path.", err), nil
	}
	plan, err := svc.Plan.GetPlan()
	if err != nil {
		return mcpErrCause("Failed to load plan. Generate a plan first with 'roady plan generate'.", err), nil
	}
	if plan == nil {
		// Also warned here: "generate a plan" is bad advice when the spec is
		// unparseable, because generating one reads it and will fail too.
		return withSpecWarning("No plan found. Record one with roady_capture, or run `roady plan generate`.", specHealth(svc)), nil
	}

	state, err := svc.Plan.GetState()
	if err != nil {
		return mcpErrCause("Failed to load execution state. Ensure a plan has been generated.", err), nil
	}
	if state == nil {
		return withSpecWarning("No execution state found.", specHealth(svc)), nil
	}

	statusFilters, err := planning.ParseStatusFilter(args.Status)
	if err != nil {
		return mcpErr(err.Error()), nil
	}
	priorityFilters, err := planning.ParseTaskPriorities(args.Priority)
	if err != nil {
		return mcpErr(err.Error()), nil
	}

	labels, err := plan.LabelFilter(args.Labels, args.WithoutLabels)
	if err != nil {
		return mcpErr(err.Error()), nil
	}

	// Filter tasks
	now := time.Now()
	var filtered []planning.Task
	board := svc.Plan.Board(plan, state)
	for _, t := range plan.Tasks {
		view := board.View(t)
		switch {
		case args.Due != "" && board.DueStatus(t, now) != args.Due,
			!labels.Match(t.Labels),
			bool(args.Ready) && !view.Ready,
			bool(args.Blocked) && !view.Blocked,
			bool(args.Active) && view.Status != planning.BoardInProgress,
			!statusFilters.Match(view),
			len(priorityFilters) > 0 && !containsPriority(priorityFilters, t.ChosenPriority()):
			continue
		}
		filtered = append(filtered, t)
	}

	// Apply limit (default to maxResponseItems to prevent unbounded responses).
	limit := int(args.Limit)
	if limit <= 0 {
		limit = maxResponseItems
	}
	matching := len(filtered)
	filtered = board.SortTasks(filtered)
	if len(filtered) > limit {
		filtered = filtered[:limit]
	}

	// Count all tasks by status (for summary)
	counts := board.Count()

	// JSON output
	if bool(args.JSON) {
		type taskOutput struct {
			ID        string           `json:"id"`
			Title     string           `json:"title"`
			Status    string           `json:"status"`
			Priority  string           `json:"priority"`
			Owner     string           `json:"owner,omitempty"`
			DueDate   planning.DueDate `json:"due_date,omitempty"`
			DueStatus string           `json:"due_status,omitempty"`
			Unlocked  bool             `json:"unlocked,omitempty"`
			Blocked   bool             `json:"blocked,omitempty"`
			BlockedBy []string         `json:"blocked_by,omitempty"`
			Verified  bool             `json:"verified,omitempty"`
			Accepted  bool             `json:"accepted,omitempty"`
			ReviewBy  string           `json:"review_by,omitempty"`
			ReviewRef string           `json:"review_ref,omitempty"`
			Labels    []string         `json:"labels,omitempty"`
			// ImportedFrom marks the title of an issue other people wrote.
			ImportedFrom string `json:"imported_from,omitempty"`
		}

		tasks := make([]taskOutput, 0, len(filtered))
		for _, t := range filtered {
			view := board.View(t)
			review, _ := state.Review(t.ID)
			tasks = append(tasks, taskOutput{
				ID:        t.ID,
				Title:     t.Title,
				Status:    string(view.Status),
				Priority:  string(t.ChosenPriority()),
				Owner:     state.TaskStates[t.ID].Owner,
				DueDate:   t.DueDate,
				DueStatus: board.DueStatus(t, now),
				Unlocked:  view.Ready,
				Blocked:   view.Blocked,
				BlockedBy: view.BlockedBy,
				Verified:  view.Verified,
				Accepted:  view.Accepted,
				ReviewBy:  review.By,
				ReviewRef: review.Detail,
				Labels:    t.Labels,

				ImportedFrom: t.ImportedFrom(),
			})
		}

		output := map[string]any{
			"total_tasks":    len(plan.Tasks),
			"filtered_count": matching,
			"counts":         counts.Map(),
			"tasks":          tasks,
		}
		if lc := planning.LabelsInUse(planning.CountLabels(plan, state)); len(lc) > 0 {
			output["labels"] = lc
		}
		if nd := application.NeedsDecisions(plan, state); len(nd) > 0 {
			output["needs_decision"] = nd
		}
		// A machine reader gets the same signal the text path prints, rather
		// than a clean object that implies a healthy project.
		if err := specHealth(svc); err != nil {
			output["spec_valid"] = false
			output["spec_error"] = err.Error()
		} else {
			output["spec_valid"] = true
		}

		jsonBytes, err := json.Marshal(output)
		if err != nil {
			return mcpErrCause("Failed to format status output.", err), nil
		}
		return string(jsonBytes), nil
	}

	// Text output
	statusStr := fmt.Sprintf("Tasks: %d total\n- Triage: %d\n- Backlog: %d\n- Todo: %d\n- In Progress: %d\n- In Review: %d\n- Done: %d (%d verified)\n- Canceled: %d\n- Blocked: %d",
		len(plan.Tasks), counts.By[planning.BoardTriage], counts.By[planning.BoardBacklog], counts.By[planning.BoardTodo],
		counts.By[planning.BoardInProgress], counts.By[planning.BoardInReview], counts.By[planning.BoardDone], counts.Verified, counts.By[planning.BoardCanceled], counts.Blocked)
	if nd := application.RenderNeedsDecisions(application.NeedsDecisions(plan, state)); nd != "" {
		statusStr += "\n\n" + strings.TrimRight(nd, "\n")
	}

	if labels.Active() || args.Due != "" || statusFilters.Active() || len(priorityFilters) > 0 || bool(args.Ready) || bool(args.Blocked) || bool(args.Active) {
		statusStr += fmt.Sprintf("\n\nFiltered Tasks: %d", matching)
		for _, t := range filtered {
			priority := string(t.ChosenPriority())
			if priority == "" {
				priority = "no priority"
			}
			statusStr += fmt.Sprintf("\n- [%s] %s %s (%s)", board.View(t).Word(), t.ID, t.QuotedTitle(), priority)
			if l := planning.FormatLabels(t.Labels); l != "" {
				statusStr += " " + l
			}
			if label := t.DueDate.Label(board.DueStatus(t, now)); label != "" {
				statusStr += " — " + label
			}
		}
	} else {
		var deadlines []string
		for _, t := range filtered {
			if due := board.DueStatus(t, now); due != "" {
				deadlines = append(deadlines, fmt.Sprintf("- %s (%s) — %s", t.QuotedTitle(), t.ID, t.DueDate.Label(due)))
			}
		}
		if len(deadlines) > 0 {
			statusStr += "\n\nDeadlines:\n" + strings.Join(deadlines, "\n")
		}
	}

	return withSpecWarning(statusStr, specHealth(svc)), nil
}

// containsPriority checks if a priority is in the list
func containsPriority(priorities []planning.TaskPriority, p planning.TaskPriority) bool {
	for _, priority := range priorities {
		if priority == p {
			return true
		}
	}
	return false
}

// serveMiddleware returns the standard middleware stack applied to every
// transport.  Recover catches handler panics so a single buggy tool call
// cannot crash the entire MCP process.  Timeout prevents hung AI/plugin
// calls from blocking the connection indefinitely.
func (s *Server) serveMiddleware() mcp.ServeOption {
	return mcp.WithMiddleware(
		mcp.Recover(),
		mcp.Timeout(defaultHandlerTimeout),
	)
}

func (s *Server) Start() error {
	return s.StartStdio()
}

func (s *Server) StartStdio() error {
	return s.ServeStdio(context.Background())
}

func (s *Server) ServeStdio(ctx context.Context) error {
	return mcp.ServeStdio(ctx, s.mcpServer, s.serveMiddleware())
}

// Dependency MCP handlers

// Debt MCP handlers

// handleDispatchTask prepares a task for handoff.
//
// The completion contract is the point: work a subagent does that never lands
// as a recorded transition is invisible to the audit trail, so the brief names
// the exact call and fills in the agent and session.
func (s *Server) handleDispatchTask(ctx context.Context, args DispatchTaskArgs) (any, error) {
	if refused := refuseIdentity(args.Agent, args.Session); refused != nil {
		return refused, nil
	}
	svc, err := s.servicesForPath(args.ProjectPath)
	if err != nil {
		return mcpErrCause("Failed to load project at the given path.", err), nil
	}
	if svc.Dispatch == nil {
		return mcpErr("Dispatch is unavailable. Ensure the path points at an initialized Roady project."), nil
	}

	brief, err := svc.Dispatch.Dispatch(ctx, args.TaskID, application.DispatchOptions{
		Agent:   args.Agent,
		Session: args.Session,
		Start:   !args.DryRun,
	})
	if err != nil {
		return mcpErr(err.Error()), nil
	}
	return brief, nil
}

// Coordinator-based snapshot and task query handlers (v0.6.0)

// --- Repository Sync Handlers ---

// --- Smart Decompose Handler ---

// --- Team Handlers ---

// TaskCheckArgs selects the task whose acceptance check to run.
type TaskCheckArgs struct {
	TaskID      string `json:"task_id" jsonschema:"description=The ID of the task whose check to run"`
	Actor       string `json:"actor,omitempty" jsonschema:"description=Who is running the check (defaults to ROADY_USER, else ai-agent)"`
	ProjectPath string `json:"project_path,omitempty" jsonschema:"description=Project directory (default: server root)"`
}

func (s *Server) handleTaskCheck(ctx context.Context, args TaskCheckArgs) (any, error) {
	if refused := refuseIdentity(args.Actor); refused != nil {
		return refused, nil
	}
	svc, err := s.servicesForPath(args.ProjectPath)
	if err != nil {
		return mcpErrCause("Failed to load project at the given path.", err), nil
	}
	actor := actingAs(args.Actor)
	// No confirmation over MCP: a manual check is a person's judgement, and an
	// agent confirming its own manual check would defeat it.
	result, err := svc.Task.RunCheck(ctx, args.TaskID, actor, application.CheckOptions{})
	if err != nil {
		return mcpErr(fmt.Sprintf("Failed to run the check for task '%s': %v", args.TaskID, err)), nil
	}
	return result, nil
}

// CaptureArgs is a capture document plus the usual project selectors.
type CaptureArgs struct {
	Decisions    []application.CaptureDecision `json:"decisions,omitempty" jsonschema:"description=Decisions to record: title, choice, context, consequences, goals/features/requirements they apply to, supersedes"`
	Goals        []application.CaptureGoal     `json:"goals,omitempty" jsonschema:"description=Roadmap goals to add or update (horizon now/next/later); features link to them with goal"`
	Features     []application.CaptureFeature  `json:"features,omitempty" jsonschema:"description=Features to add or update; each may carry requirements"`
	Tasks        []application.CaptureTask     `json:"tasks,omitempty" jsonschema:"description=Tasks to add or update"`
	DryRun       bool                          `json:"dry_run,omitempty" jsonschema:"description=Report what would change without writing"`
	Reason       string                        `json:"reason,omitempty" jsonschema:"description=Why the plan changed; recorded in the audit history"`
	CreateLabels bool                          `json:"create_labels,omitempty" jsonschema:"description=Define labels the project does not have yet instead of refusing them"`
	FromNotes    []string                      `json:"from_notes,omitempty" jsonschema:"description=Markdown notes (files or a directory) to turn into a capture document: returns a prompt and writes nothing"`
	Actor        string                        `json:"actor,omitempty" jsonschema:"description=Who is capturing (defaults to ROADY_USER, else ai-agent)"`
	ProjectPath  string                        `json:"project_path,omitempty" jsonschema:"description=Project directory (default: server root)"`
}

func (s *Server) handleCapture(ctx context.Context, args CaptureArgs) (any, error) {
	if refused := refuseIdentity(args.Actor); refused != nil {
		return refused, nil
	}
	svc, err := s.servicesForPath(args.ProjectPath)
	if err != nil {
		return mcpErrCause("Failed to load project at the given path.", err), nil
	}
	if len(args.FromNotes) > 0 {
		notes, err := application.ReadNotes(svc.PlanStore.Repo.Root(), args.FromNotes)
		if err != nil {
			return mcpErr(err.Error()), nil
		}
		req, err := svc.Prompt.NotesToCapture(ctx, notes)
		if err != nil {
			return mcpErr(err.Error()), nil
		}
		return req, nil
	}
	actor := actingAs(args.Actor)
	result, err := svc.Capture.Capture(application.CaptureDoc{Decisions: args.Decisions, Goals: args.Goals, Features: args.Features, Tasks: args.Tasks},
		application.CaptureOptions{Actor: actor, DryRun: args.DryRun, Origin: planning.OriginAI, Note: strings.TrimSpace(args.Reason), CreateLabels: args.CreateLabels})
	if err != nil {
		return mcpErr(fmt.Sprintf("Failed to capture: %v", err)), nil
	}
	// A rejected capture is a result the caller must act on, not a failed
	// call: it lists every item and why, and nothing was written.
	return result, nil
}

// PlanImportArgs names a plan file to import.
type PlanImportArgs struct {
	Path        string `json:"path" jsonschema:"required,description=Plan file to import (absolute, or relative to the project)"`
	Format      string `json:"format,omitempty" jsonschema:"description=auto (default), kiro, execplan or markdown"`
	FeatureID   string `json:"feature_id,omitempty" jsonschema:"description=Attach the tasks to this existing feature instead of creating one for the plan"`
	Parallel    bool   `json:"parallel,omitempty" jsonschema:"description=Leave steps independent instead of chaining each to the one before"`
	IncludeDone bool   `json:"include_done,omitempty" jsonschema:"description=Import steps already checked off"`
	DryRun      bool   `json:"dry_run,omitempty" jsonschema:"description=Report what would change without writing"`
	Actor       string `json:"actor,omitempty" jsonschema:"description=Who is importing (defaults to ROADY_USER, else ai-agent)"`
	ProjectPath string `json:"project_path,omitempty" jsonschema:"description=Project directory (default: server root)"`
}

func (s *Server) handlePlanImport(ctx context.Context, args PlanImportArgs) (any, error) {
	if refused := refuseIdentity(args.Actor); refused != nil {
		return refused, nil
	}
	if strings.TrimSpace(args.Path) == "" {
		return mcpErr("path is required: the plan file to import."), nil
	}
	svc, err := s.servicesForPath(args.ProjectPath)
	if err != nil {
		return mcpErrCause("Failed to load project at the given path.", err), nil
	}
	if svc.Capture == nil {
		return mcpErr("Project services are unavailable. Ensure the path points at an initialized Roady project."), nil
	}
	root := s.rootFor(args.ProjectPath)
	path := args.Path
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	current, _ := svc.Spec.GetSpec()
	imp, err := application.ImportPlanFile(path, current, application.PlanImportOptions{
		Format: args.Format, FeatureID: args.FeatureID, Parallel: args.Parallel, IncludeDone: args.IncludeDone, Root: root,
	})
	if err != nil {
		return mcpErr(fmt.Sprintf("Failed to import plan: %v", err)), nil
	}
	actor := actingAs(args.Actor)
	result, err := svc.Capture.Capture(imp.Doc, application.CaptureOptions{Actor: actor, DryRun: args.DryRun, Origin: planning.OriginAI,
		Via: application.ViaPlanImport, Note: "Imported plan " + args.Path})
	if err != nil {
		return mcpErr(fmt.Sprintf("Failed to import plan: %v", err)), nil
	}
	return map[string]any{
		"format":          imp.Format,
		"title":           imp.Title,
		"steps":           len(imp.Doc.Tasks),
		"skipped_done":    imp.Skipped,
		"skipped_bullets": imp.SkippedBullets,
		"result":          result,
	}, nil
}

// NextArgs selects whose brief to build.
type NextArgs struct {
	SortDue     bool   `json:"sort_due,omitempty" jsonschema:"description=Suggest ready tasks by earliest deadline"`
	Owner       string `json:"owner,omitempty" jsonschema:"description=Whose task to brief on (defaults to ROADY_USER, else ai-agent: the owner MCP transitions record)"`
	ProjectPath string `json:"project_path,omitempty" jsonschema:"description=Project directory (default: server root)"`
}

func (s *Server) handleNext(ctx context.Context, args NextArgs) (any, error) {
	if refused := refuseIdentity(args.Owner); refused != nil {
		return refused, nil
	}
	svc, err := s.servicesForPath(args.ProjectPath)
	if err != nil {
		return mcpErrCause("Failed to load project at the given path.", err), nil
	}
	owner := actingAs(args.Owner)
	brief, err := svc.Task.BriefWithDueOrder(ctx, owner, args.SortDue)
	if err != nil {
		return mcpErr(fmt.Sprintf("Failed to build the brief: %v", err)), nil
	}
	return map[string]any{"brief": brief.Render(), "detail": brief}, nil
}

func (s *Server) ServeHTTP(ctx context.Context, addr string) error {
	// Stateless Streamable HTTP (MCP 2026-07-28), mcp-go's default since
	// 1.26: no initialize handshake, and every request carries Mcp-Method and
	// MCP-Protocol-Version. Clients connect with server/discover (the SDK's
	// Connect).
	return mcp.ServeHTTPWithMiddleware(ctx, s.mcpServer, addr,
		[]mcp.HTTPOption{mcp.WithDefaultCORS()},
		s.serveMiddleware(),
	)
}

func (s *Server) ServeWebSocket(ctx context.Context, addr string) error {
	return mcp.ServeWebSocketWithMiddleware(ctx, s.mcpServer, addr,
		nil,
		s.serveMiddleware(),
	)
}

func (s *Server) ServeGRPC(ctx context.Context, addr string) error {
	return mcp.ServeGRPCWithMiddleware(ctx, s.mcpServer, addr,
		nil,
		s.serveMiddleware(),
	)
}
