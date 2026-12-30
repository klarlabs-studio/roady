package mcp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/drift"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// One tool per CLI noun, with the CLI's verbs as actions: `roady plan approve`
// is roady_plan {action: approve}. Every project operation is reachable over
// MCP, and knowing one surface means knowing the other. Operations that
// configure the host rather than the project (setup, hook, mcp, completion,
// the interactive config wizard, doctor) are CLI-only.
//
// Decisions and destructive operations run only after the user confirms in
// their client (see confirm): an agent may ask to approve a plan or accept
// drift, but a person decides.

// scope is the target of an operation that needs confirmation.
type scope struct {
	ProjectPath string
	Workspace   string
}

// NounActions lists each noun tool's actions: the CLI's verbs for that noun.
// It is the one place the surface is declared, so a parity test can hold the
// CLI and MCP to each other.
var NounActions = map[string][]string{
	"roady_task":   {"start", "complete", "block", "unblock", "stop", "reopen", "verify", "check", "dispatch", "list", "renew", "history", "accept", "submit", "return"},
	"roady_plan":   {"get", "generate", "approve", "reject", "prune", "prioritize", "decompose", "import"},
	"roady_spec":   {"get", "add", "analyze", "explain", "import", "lock", "review", "validate"},
	"roady_drift":  {"detect", "accept", "explain", "semantic", "record"},
	"roady_audit":  {"verify", "trail"},
	"roady_state":  {"get", "rebuild"},
	"roady_policy": {"check"},
	"roady_git":    {"sync", "suggest", "link", "resolve"},
	"roady_goal":   {"list", "add", "edit", "render", "import"},
	"roady_label":  {"list", "add", "edit", "remove"},
	"roady_triage": {"list", "accept", "decline", "snooze"},
}

// SingleTools are CLI commands without verbs, served as one tool each.
var SingleTools = []string{"roady_init", "roady_next", "roady_status", "roady_query", "roady_capture"}

// GatedActions need the user's confirmation (approval.go).
var GatedActions = map[string][]string{
	"roady_plan":  {"approve", "reject", "prune"},
	"roady_spec":  {"analyze", "import", "lock"},
	"roady_drift": {"accept"},
	"roady_task":  {"accept"},
	"roady_state": {"rebuild"},
}

// actionError reports an unknown action with the ones that exist.
func actionError(tool, action string) (any, error) {
	names := append([]string(nil), NounActions[tool]...)
	sort.Strings(names)
	return mcpErr(fmt.Sprintf("%s has no action %q; use one of: %s", tool, action, strings.Join(names, ", "))), nil
}

// --- roady_task ---------------------------------------------------------------

// TaskArgs is `roady task <action>`.
type TaskArgs struct {
	Action    string   `json:"action" jsonschema:"required,description=start|complete|block|unblock|stop|reopen|verify|check|dispatch|list|renew (keep your claim; starting a task claims it with an expiring lease)|history (what happened to it)|submit (your work is finished and waits to be read; ends your claim)|return (hand a task in review back, with a reason)|accept (take finished tasks as done without verification; needs the user's confirmation)"`
	TaskID    string   `json:"task_id,omitempty" jsonschema:"description=The task (all actions but list and accept)"`
	TaskIDs   []string `json:"task_ids,omitempty" jsonschema:"description=accept: the finished tasks"`
	AllDone   bool     `json:"all_done,omitempty" jsonschema:"description=accept: every done task that is not verified or accepted"`
	Evidence  string   `json:"evidence,omitempty" jsonschema:"description=Proof for complete/verify, e.g. a commit; for block, what is wrong"`
	Reason    string   `json:"reason,omitempty" jsonschema:"description=block: spec-conflict or cannot-complete when the task cannot be done as specified — say so instead of forcing it done; a person decides. accept: why they are taken as done without verification (required). return: what is missing (required)"`
	Ref       string   `json:"ref,omitempty" jsonschema:"description=submit: the commit or pull request to read"`
	Unclaimed bool     `json:"unclaimed,omitempty" jsonschema:"description=return: put it back into Todo for anybody instead of claiming it for who finished it"`
	Agent     string   `json:"agent,omitempty" jsonschema:"description=Acting agent; for dispatch, the subagent taking the task"`
	SessionID string   `json:"session_id,omitempty" jsonschema:"description=Session ID recorded in the audit trail"`
	DryRun    bool     `json:"dry_run,omitempty" jsonschema:"description=dispatch: build the brief without claiming"`
	Status    string   `json:"status,omitempty" jsonschema:"description=list: ready (default), open (neither done nor canceled), triage, backlog, todo, in_progress, in_review, blocked, done, verified, accepted, unverified, canceled, unassigned or all; several with commas"`
	Owner     string   `json:"owner,omitempty" jsonschema:"description=list: only this owner's tasks"`
	Due       string   `json:"due,omitempty" jsonschema:"description=list: upcoming or overdue unfinished tasks"`
	SortDue   bool     `json:"sort_due,omitempty" jsonschema:"description=list: earliest deadline first; undated tasks last"`
	Limit     int      `json:"limit,omitempty" jsonschema:"description=list: page size"`
	Offset    int      `json:"offset,omitempty" jsonschema:"description=list: page start"`

	Labels        []string `json:"labels,omitempty" jsonschema:"description=list: only tasks with all of these labels"`
	WithoutLabels []string `json:"without_labels,omitempty" jsonschema:"description=list: only tasks with none of these labels"`
	ProjectPath   string   `json:"project_path,omitempty" jsonschema:"description=Project directory (default: server root)"`
	Workspace     string   `json:"workspace,omitempty" jsonschema:"description=Workspace in .roady/projects (default: root)"`
}

var taskTransitions = map[string]bool{"start": true, "complete": true, "block": true, "unblock": true, "stop": true, "reopen": true, "verify": true}

func (s *Server) handleTask(ctx context.Context, a TaskArgs) (any, error) {
	switch {
	case a.Action == "block" && a.Reason != "":
		return s.handleBlockWithReason(a)
	case taskTransitions[a.Action]:
		return s.handleTransitionTask(ctx, TransitionTaskArgs{TaskID: a.TaskID, Event: a.Action, Evidence: a.Evidence,
			SessionID: a.SessionID, Agent: a.Agent, ProjectPath: a.ProjectPath, Workspace: a.Workspace})
	case a.Action == "check":
		return s.handleTaskCheck(ctx, TaskCheckArgs{TaskID: a.TaskID, ProjectPath: a.ProjectPath, Workspace: a.Workspace})
	case a.Action == "dispatch":
		return s.handleDispatchTask(ctx, DispatchTaskArgs{TaskID: a.TaskID, Agent: a.Agent, Session: a.SessionID,
			DryRun: a.DryRun, ProjectPath: a.ProjectPath, Workspace: a.Workspace})
	case a.Action == "history":
		svc, err := s.servicesForPath(a.ProjectPath, a.Workspace)
		if err != nil {
			return mcpErrCause("Failed to load project at the given path.", err), nil
		}
		entries, err := svc.Task.TaskHistory(a.TaskID)
		if err != nil {
			return mcpErr(err.Error()), nil
		}
		return application.RenderHistory(a.TaskID, entries), nil
	case a.Action == "accept":
		return s.handleAcceptFinished(ctx, a)
	case a.Action == "submit", a.Action == "return":
		return s.handleReview(a)
	case a.Action == "renew":
		return s.handleRenewClaim(a)
	case a.Action == "list":
		return s.handleTasks(ctx, TasksArgs{Status: a.Status, Assignee: a.Owner, Limit: a.Limit, Offset: a.Offset, Due: a.Due, SortDue: a.SortDue,
			Labels: a.Labels, WithoutLabels: a.WithoutLabels,
			ProjectPath: a.ProjectPath, Workspace: a.Workspace})
	}
	return actionError("roady_task", a.Action)
}

// handleReview submits and returns tasks. The actor is named as for the other
// moves.
func (s *Server) handleReview(a TaskArgs) (any, error) {
	svc, err := s.servicesForPath(a.ProjectPath, a.Workspace)
	if err != nil {
		return mcpErrCause("Failed to load project at the given path.", err), nil
	}
	actor := actingAs(a.Agent)
	if a.SessionID != "" || a.Agent != "" {
		previous := svc.Audit.Provenance()
		svc.Audit.SetProvenance(previous.WithSession(a.SessionID, a.Agent))
		defer svc.Audit.SetProvenance(previous)
	}
	msg := "is in review"
	if a.Action == "submit" {
		err = svc.Task.Submit(a.TaskID, actor, a.Ref)
	} else {
		msg, err = "was returned from review", svc.Task.Return(a.TaskID, actor, a.Reason, a.Unclaimed)
	}
	if err != nil {
		return mcpErr(fmt.Sprintf("Failed to %s task '%s': %v", a.Action, a.TaskID, err)), nil
	}
	return fmt.Sprintf("Task %s %s", a.TaskID, msg), nil
}

// --- roady_plan ---------------------------------------------------------------

// PlanArgs is `roady plan <action>`.
type PlanArgs struct {
	Action      string `json:"action" jsonschema:"required,description=get|generate|approve|reject|prune|prioritize|decompose|import. approve, reject and prune need the user's confirmation."`
	Path        string `json:"path,omitempty" jsonschema:"description=import: the plan file"`
	FeatureID   string `json:"feature_id,omitempty" jsonschema:"description=import: attach to this existing feature"`
	Parallel    bool   `json:"parallel,omitempty" jsonschema:"description=import: leave steps independent"`
	IncludeDone bool   `json:"include_done,omitempty" jsonschema:"description=import: include checked-off steps"`
	DryRun      bool   `json:"dry_run,omitempty" jsonschema:"description=import: preview only"`
	ProjectPath string `json:"project_path,omitempty" jsonschema:"description=Project directory (default: server root)"`
	Workspace   string `json:"workspace,omitempty" jsonschema:"description=Workspace in .roady/projects (default: root)"`
}

func (s *Server) handlePlan(ctx context.Context, a PlanArgs) (any, error) {
	m := PlanMutateArgs{ProjectPath: a.ProjectPath, Workspace: a.Workspace}
	switch a.Action {
	case "get":
		return s.handleGetPlan(ctx, GetPlanArgs{ProjectPath: a.ProjectPath, Workspace: a.Workspace})
	case "generate":
		return s.handleGeneratePlan(ctx, GeneratePlanArgs{ProjectPath: a.ProjectPath, Workspace: a.Workspace})
	case "approve":
		return s.gated(ctx, scope{ProjectPath: a.ProjectPath, Workspace: a.Workspace}, "plan approve", "Approve the current plan so its tasks can start?", func() (any, error) {
			return s.handleApprovePlan(ctx, ApprovePlanArgs{ProjectPath: a.ProjectPath, Workspace: a.Workspace})
		})
	case "reject":
		return s.gated(ctx, scope{ProjectPath: a.ProjectPath, Workspace: a.Workspace}, "plan reject", "Reject the current plan? Its tasks cannot start until it is approved again.", func() (any, error) {
			return s.handlePlanReject(ctx, m)
		})
	case "prune":
		return s.gated(ctx, scope{ProjectPath: a.ProjectPath, Workspace: a.Workspace}, "plan prune", "Remove plan tasks that no longer match anything in the spec?", func() (any, error) {
			return s.handlePlanPrune(ctx, m)
		})
	case "prioritize":
		return s.handleSuggestPriorities(ctx, SuggestPrioritiesArgs{ProjectPath: a.ProjectPath, Workspace: a.Workspace})
	case "decompose":
		return s.handleSmartDecompose(ctx, SmartDecomposeArgs{ProjectPath: a.ProjectPath, Workspace: a.Workspace})
	case "import":
		return s.handlePlanImport(ctx, PlanImportArgs{Path: a.Path, FeatureID: a.FeatureID, Parallel: a.Parallel,
			IncludeDone: a.IncludeDone, DryRun: a.DryRun, ProjectPath: a.ProjectPath, Workspace: a.Workspace})
	}
	return actionError("roady_plan", a.Action)
}

// --- roady_spec ---------------------------------------------------------------

// SpecArgs is `roady spec <action>`.
type SpecArgs struct {
	Action      string `json:"action" jsonschema:"required,description=get|add|analyze|explain|import|lock|review|validate. analyze, import and lock need the user's confirmation."`
	Title       string `json:"title,omitempty" jsonschema:"description=add: feature title"`
	Description string `json:"description,omitempty" jsonschema:"description=add: feature description"`
	Dir         string `json:"dir,omitempty" jsonschema:"description=analyze: directory of markdown documents"`
	Path        string `json:"path,omitempty" jsonschema:"description=import: one markdown document"`
	ProjectPath string `json:"project_path,omitempty" jsonschema:"description=Project directory (default: server root)"`
	Workspace   string `json:"workspace,omitempty" jsonschema:"description=Workspace in .roady/projects (default: root)"`
}

func (s *Server) handleSpec(ctx context.Context, a SpecArgs) (any, error) {
	m := PlanMutateArgs{ProjectPath: a.ProjectPath, Workspace: a.Workspace}
	switch a.Action {
	case "get":
		return s.handleGetSpec(ctx, GetSpecArgs{ProjectPath: a.ProjectPath, Workspace: a.Workspace})
	case "add":
		return s.handleAddFeature(ctx, AddFeatureArgs{Title: a.Title, Description: a.Description, ProjectPath: a.ProjectPath, Workspace: a.Workspace})
	case "analyze":
		return s.gated(ctx, scope{ProjectPath: a.ProjectPath, Workspace: a.Workspace}, "spec analyze", fmt.Sprintf("Regenerate the spec from the documents in %q? This rewrites spec.yaml.", a.Dir), func() (any, error) {
			return s.handleSpecAnalyze(ctx, SpecAnalyzeArgs{Dir: a.Dir, ProjectPath: a.ProjectPath, Workspace: a.Workspace})
		})
	case "import":
		return s.gated(ctx, scope{ProjectPath: a.ProjectPath, Workspace: a.Workspace}, "spec import", fmt.Sprintf("Replace the spec with the one in %q?", a.Path), func() (any, error) {
			return s.handleSpecImport(ctx, SpecImportArgs{Path: a.Path, ProjectPath: a.ProjectPath, Workspace: a.Workspace})
		})
	case "lock":
		return s.gated(ctx, scope{ProjectPath: a.ProjectPath, Workspace: a.Workspace}, "spec lock", "Make the current spec the drift baseline? Differences from the old baseline stop being reported as drift.", func() (any, error) {
			return s.handleSpecLock(ctx, m)
		})
	case "explain":
		return s.handleExplainSpec(ctx, ExplainSpecArgs{ProjectPath: a.ProjectPath, Workspace: a.Workspace})
	case "review":
		return s.handleReviewSpec(ctx, ReviewSpecArgs{ProjectPath: a.ProjectPath, Workspace: a.Workspace})
	case "validate":
		return s.handleSpecValidate(ctx, m)
	}
	return actionError("roady_spec", a.Action)
}

// --- roady_drift --------------------------------------------------------------

// DriftArgs is `roady drift <action>`.
type DriftArgs struct {
	Action      string                    `json:"action" jsonschema:"required,description=detect|accept|explain|semantic|record. accept needs the user's confirmation. semantic returns a prompt; record stores the judgements on it."`
	Judgements  []drift.SemanticJudgement `json:"judgements,omitempty" jsonschema:"description=record: one per requirement: requirement_id, agrees, explanation"`
	Checks      bool                      `json:"checks,omitempty" jsonschema:"description=detect: also re-run the acceptance checks of verified tasks and report failures as regressions"`
	ProjectPath string                    `json:"project_path,omitempty" jsonschema:"description=Project directory (default: server root)"`
	Workspace   string                    `json:"workspace,omitempty" jsonschema:"description=Workspace in .roady/projects (default: root)"`
}

func (s *Server) handleDrift(ctx context.Context, a DriftArgs) (any, error) {
	switch a.Action {
	case "detect":
		return s.handleDetectDrift(ctx, DetectDriftArgs{Checks: a.Checks, ProjectPath: a.ProjectPath, Workspace: a.Workspace})
	case "semantic":
		return s.handleDetectDrift(ctx, DetectDriftArgs{Semantic: true, ProjectPath: a.ProjectPath, Workspace: a.Workspace})
	case "record":
		return s.handleRecordSemanticDrift(ctx, RecordSemanticDriftArgs{Judgements: a.Judgements, ProjectPath: a.ProjectPath, Workspace: a.Workspace})
	case "explain":
		return s.handleExplainDrift(ctx, ExplainDriftArgs{ProjectPath: a.ProjectPath, Workspace: a.Workspace})
	case "accept":
		return s.gated(ctx, scope{ProjectPath: a.ProjectPath, Workspace: a.Workspace}, "drift accept", "Accept the current drift as intended? The spec becomes the new baseline and these differences stop being reported.", func() (any, error) {
			return s.handleAcceptDrift(ctx, AcceptDriftArgs{ProjectPath: a.ProjectPath, Workspace: a.Workspace})
		})
	}
	return actionError("roady_drift", a.Action)
}

// --- roady_audit, roady_state, roady_policy, roady_git --------------------------

// AuditArgs is `roady audit <action>`.
type AuditArgs struct {
	Action      string `json:"action" jsonschema:"required,description=verify|trail"`
	Baseline    string `json:"baseline,omitempty" jsonschema:"description=verify: git revision whose log must still be present (default HEAD)"`
	TaskID      string `json:"task_id,omitempty" jsonschema:"description=trail: for this task"`
	Agent       string `json:"agent,omitempty" jsonschema:"description=trail: for this agent"`
	Session     string `json:"session_id,omitempty" jsonschema:"description=trail: for this session"`
	Since       string `json:"since,omitempty" jsonschema:"description=trail: 7d, 2w or a date"`
	ProjectPath string `json:"project_path,omitempty" jsonschema:"description=Project directory (default: server root)"`
	Workspace   string `json:"workspace,omitempty" jsonschema:"description=Workspace in .roady/projects (default: root)"`
}

func (s *Server) handleAudit(ctx context.Context, a AuditArgs) (any, error) {
	switch a.Action {
	case "verify":
		return s.handleAuditVerify(ctx, AuditVerifyArgs{Baseline: a.Baseline, ProjectPath: a.ProjectPath, Workspace: a.Workspace})
	case "trail":
		return s.handleAuditTrail(ctx, AuditTrailArgs{TaskID: a.TaskID, Agent: a.Agent, Session: a.Session, Since: a.Since,
			ProjectPath: a.ProjectPath, Workspace: a.Workspace})
	}
	return actionError("roady_audit", a.Action)
}

// StateArgs is `roady state <action>`.
type StateArgs struct {
	Action      string `json:"action" jsonschema:"required,description=get|rebuild. rebuild needs the user's confirmation."`
	ProjectPath string `json:"project_path,omitempty" jsonschema:"description=Project directory (default: server root)"`
	Workspace   string `json:"workspace,omitempty" jsonschema:"description=Workspace in .roady/projects (default: root)"`
}

func (s *Server) handleState(ctx context.Context, a StateArgs) (any, error) {
	switch a.Action {
	case "get":
		return s.handleGetState(ctx, GetStateArgs{ProjectPath: a.ProjectPath, Workspace: a.Workspace})
	case "rebuild":
		return s.gated(ctx, scope{ProjectPath: a.ProjectPath, Workspace: a.Workspace}, "state rebuild", "Rebuild state.json from the event log, replacing the current file?", func() (any, error) {
			return s.handleStateRebuild(ctx, PlanMutateArgs{ProjectPath: a.ProjectPath, Workspace: a.Workspace})
		})
	}
	return actionError("roady_state", a.Action)
}

// VerbArgs is a noun with a single verb (`roady policy check`, `roady git sync`).
type VerbArgs struct {
	Action      string `json:"action,omitempty" jsonschema:"description=The one action (default)"`
	ProjectPath string `json:"project_path,omitempty" jsonschema:"description=Project directory (default: server root)"`
	Workspace   string `json:"workspace,omitempty" jsonschema:"description=Workspace in .roady/projects (default: root)"`
}

func (s *Server) handlePolicy(ctx context.Context, a VerbArgs) (any, error) {
	if a.Action != "" && a.Action != "check" {
		return actionError("roady_policy", a.Action)
	}
	return s.handleCheckPolicy(ctx, CheckPolicyArgs{ProjectPath: a.ProjectPath, Workspace: a.Workspace})
}

// GitArgs is `roady git <action>`.
type GitArgs struct {
	Action      string `json:"action,omitempty" jsonschema:"description=sync (default: complete tasks whose [roady:<task>] marks are merged into the default branch)|suggest (commits no task claims, with the task each most likely served)|link (record commit as task_id's evidence)|resolve (merge plan.json, tasks.json, state.json and events.jsonl after a git merge stopped on them)"`
	Commit      string `json:"commit,omitempty" jsonschema:"description=link: the commit (hash or ref)"`
	TaskID      string `json:"task_id,omitempty" jsonschema:"description=link: the task the commit served"`
	Limit       int    `json:"limit,omitempty" jsonschema:"description=suggest: at most this many commits (default 50)"`
	Agent       string `json:"agent,omitempty" jsonschema:"description=link and resolve: acting agent, recorded in the audit trail"`
	Prefer      string `json:"prefer,omitempty" jsonschema:"description=resolve: ours or theirs, for what both sides changed differently. Without it such conflicts are listed and nothing is written; ask the user which side is right."`
	DryRun      bool   `json:"dry_run,omitempty" jsonschema:"description=resolve: only say what would happen"`
	ProjectPath string `json:"project_path,omitempty" jsonschema:"description=Project directory (default: server root)"`
	Workspace   string `json:"workspace,omitempty" jsonschema:"description=Workspace in .roady/projects (default: root)"`
}

func (s *Server) handleGit(ctx context.Context, a GitArgs) (any, error) {
	switch a.Action {
	case "", "sync":
		return s.handleGitSync(ctx, GitSyncArgs{ProjectPath: a.ProjectPath, Workspace: a.Workspace})
	case "suggest", "link", "resolve":
		svc, err := s.servicesForPath(a.ProjectPath, a.Workspace)
		if err != nil {
			return mcpErrCause("Failed to load project at the given path.", err), nil
		}
		if a.Action == "suggest" {
			limit := a.Limit
			if limit <= 0 {
				limit = 50
			}
			sugs, err := svc.Git.Suggest(limit)
			if err != nil {
				return mcpErr(err.Error()), nil
			}
			return map[string]any{"unclaimed": sugs, "hint": "Link a commit to the task it served with action link (commit, task_id); drift stops counting it."}, nil
		}
		actor := actingAs(a.Agent)
		if a.Action == "resolve" {
			side, err := planning.ParseMergeSide(a.Prefer)
			if err != nil {
				return mcpErr(err.Error()), nil
			}
			resolve := func() (any, error) {
				res, err := svc.Git.Resolve(application.ResolveOptions{Prefer: side, DryRun: a.DryRun, Actor: actor})
				if err != nil {
					return mcpErr(err.Error()), nil
				}
				return res, nil
			}
			if side == "" || a.DryRun {
				return resolve()
			}
			// Which side is right is a decision, and only a person makes it.
			return s.gated(ctx, scope{ProjectPath: a.ProjectPath, Workspace: a.Workspace}, "git resolve --prefer "+string(side),
				fmt.Sprintf("Take %q wherever both sides of the merge changed the same thing in roady's files?", side), resolve)
		}
		hash, linked, err := svc.Git.Link(a.Commit, a.TaskID, actor)
		if err != nil {
			return mcpErr(err.Error()), nil
		}
		return map[string]any{"commit": hash, "task_id": a.TaskID, "linked": linked}, nil
	}
	return actionError("roady_git", a.Action)
}

// --- roady_goal ---------------------------------------------------------------

// GoalArgs is `roady goal <action>`.
type GoalArgs struct {
	Action       string   `json:"action" jsonschema:"required,description=list|add|edit|render (write ROADMAP.md from the goals)|import (read goals from a hand-kept roadmap file at path)"`
	Path         string   `json:"path,omitempty" jsonschema:"description=import: the roadmap file (## Now / Next / Later / Done)"`
	Sections     []string `json:"sections,omitempty" jsonschema:"description=import: read a section as a horizon, \"<heading prefix>=now|next|later|ideas|done|out of scope\""`
	SectionGoals []string `json:"section_goals,omitempty" jsonschema:"description=import: make each section whose heading starts with the prefix one goal, e.g. \"Phase=shipped\""`
	GoalID       string   `json:"goal_id,omitempty" jsonschema:"description=edit: the goal; add: its id (default goal-<title>)"`
	Title        *string  `json:"title,omitempty" jsonschema:"description=add: required"`
	Description  *string  `json:"description,omitempty"`
	Horizon      *string  `json:"horizon,omitempty" jsonschema:"description=now, next or later"`
	Status       *string  `json:"status,omitempty" jsonschema:"description=idea (needs no features), planned, shipped or out_of_scope"`
	Milestone    *string  `json:"milestone,omitempty" jsonschema:"description=Release or checkpoint"`
	Features     []string `json:"features,omitempty" jsonschema:"description=Feature ids to link to the goal"`
	DryRun       bool     `json:"dry_run,omitempty"`
	Force        bool     `json:"force,omitempty" jsonschema:"description=render: replace a ROADMAP.md edited by hand (needs the user's confirmation)"`
	ProjectPath  string   `json:"project_path,omitempty" jsonschema:"description=Project directory (default: server root)"`
	Workspace    string   `json:"workspace,omitempty" jsonschema:"description=Workspace in .roady/projects (default: root)"`
}

func (s *Server) handleGoal(ctx context.Context, a GoalArgs) (any, error) {
	svc, err := s.servicesForPath(a.ProjectPath, a.Workspace)
	if err != nil {
		return mcpErrCause("Failed to load project at the given path.", err), nil
	}
	sp, err := svc.Workspace.Repo.LoadSpec()
	if err != nil {
		return mcpErrCause("Failed to load the spec.", err), nil
	}
	e := application.GoalEdit{ID: a.GoalID, Title: a.Title, Description: a.Description, Horizon: a.Horizon,
		Status: a.Status, Milestone: a.Milestone, Features: a.Features}
	var doc application.CaptureDoc
	switch a.Action {
	case "list":
		plan, _ := svc.Workspace.Repo.LoadPlan()
		state, _ := svc.Workspace.Repo.LoadState()
		return application.BuildRoadmap(sp, plan, state), nil
	case "render":
		return s.renderRoadmap(ctx, svc.Workspace.Repo, sp, a)
	case "add":
		doc, _, err = application.AddGoalDoc(sp, e)
	case "edit":
		doc, _, err = application.EditGoalDoc(sp, e)
	case "import":
		return s.importRoadmap(svc.Capture, svc.Workspace.Repo.Root(), a)
	default:
		return actionError("roady_goal", a.Action)
	}
	if err != nil {
		return mcpErr(err.Error()), nil
	}
	result, err := svc.Capture.Capture(doc, application.CaptureOptions{Actor: actingAs(), DryRun: a.DryRun, Origin: planning.OriginAI})
	if err != nil {
		return mcpErr(fmt.Sprintf("Failed to record the goal: %v", err)), nil
	}
	return result, nil
}

// renderRoadmap writes ROADMAP.md. Replacing a file edited by hand throws
// away what the edit said, so force needs the user's confirmation.
func (s *Server) renderRoadmap(ctx context.Context, repo *storage.FilesystemRepository, sp *spec.ProductSpec, a GoalArgs) (any, error) {
	pol, _ := repo.LoadPolicy()
	path, ok := application.RoadmapPath(repo.Root(), pol, repo.IsSubProject())
	if !ok {
		return mcpErr("A workspace's roadmap has no default file; render it with `roady goal render --out <file>`, or set roadmap: in its policy.yaml."), nil
	}
	if a.DryRun {
		return application.RenderRoadmapMarkdown(sp), nil
	}
	write := func() (any, error) {
		if err := application.RoadmapInProject(repo.Root(), path); err != nil {
			return mcpErr(err.Error()), nil
		}
		res, err := application.WriteRoadmap(path, sp, a.Force)
		if err != nil {
			return mcpErr(err.Error()), nil
		}
		return res, nil
	}
	if a.Force {
		return s.gated(ctx, scope{ProjectPath: a.ProjectPath, Workspace: a.Workspace}, "goal render --force", fmt.Sprintf("Replace %s, including edits made to it by hand, with the roadmap rendered from the goals?", filepath.Base(path)), write)
	}
	return write()
}

// handleRenewClaim keeps the caller's claim on an in-progress task alive.
func (s *Server) handleRenewClaim(a TaskArgs) (any, error) {
	svc, err := s.servicesForPath(a.ProjectPath, a.Workspace)
	if err != nil {
		return mcpErrCause("Failed to load project at the given path.", err), nil
	}
	actor := actingAs(a.Agent)
	if a.SessionID != "" || a.Agent != "" {
		previous := svc.Audit.Provenance()
		svc.Audit.SetProvenance(previous.WithSession(a.SessionID, a.Agent))
		defer svc.Audit.SetProvenance(previous)
	}
	lease, err := svc.Task.RenewClaim(a.TaskID, actor)
	if err != nil {
		return mcpErr(err.Error()), nil
	}
	return lease, nil
}

// handleBlockWithReason is the agent's honest exit from work it cannot do as
// specified: the task is blocked with a reason a person resolves.
func (s *Server) handleBlockWithReason(a TaskArgs) (any, error) {
	svc, err := s.servicesForPath(a.ProjectPath, a.Workspace)
	if err != nil {
		return mcpErrCause("Failed to load project at the given path.", err), nil
	}
	actor := actingAs(a.Agent)
	if a.SessionID != "" || a.Agent != "" {
		previous := svc.Audit.Provenance()
		svc.Audit.SetProvenance(previous.WithSession(a.SessionID, a.Agent))
		defer svc.Audit.SetProvenance(previous)
	}
	if err := svc.Task.BlockWithReason(a.TaskID, a.Reason, a.Evidence, actor); err != nil {
		return mcpErr(err.Error()), nil
	}
	return fmt.Sprintf("Task %s blocked (%s). A person will resolve it; it shows in status and drift until then. Pick another task with roady_next.", a.TaskID, a.Reason), nil
}

// importRoadmap reads goals from a hand-kept roadmap file. It is an
// ordinary capture — goals order work and do not reopen the plan's approval.
func (s *Server) importRoadmap(capture *application.CaptureService, root string, a GoalArgs) (any, error) {
	if strings.TrimSpace(a.Path) == "" {
		return mcpErr("import needs path: the roadmap file to read"), nil
	}
	path := a.Path
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	f, err := os.Open(path)
	if err != nil {
		return mcpErr(fmt.Sprintf("Cannot read %s: %v", a.Path, err)), nil
	}
	defer func() { _ = f.Close() }()
	opts, err := application.RoadmapImportOptionsFrom(a.Sections, a.SectionGoals)
	if err != nil {
		return mcpErr(err.Error()), nil
	}
	imp, err := application.ImportRoadmapMarkdownWith(f, opts)
	if err != nil {
		return mcpErr(err.Error()), nil
	}
	if len(imp.Doc.Goals) == 0 {
		return mcpErr(application.NoGoalsError(a.Path, imp.Skipped).Error()), nil
	}
	result, err := capture.Capture(imp.Doc, application.CaptureOptions{Actor: actingAs(), DryRun: a.DryRun, Origin: planning.OriginAI, Via: application.ViaRoadmapImport})
	if err != nil {
		return mcpErr(fmt.Sprintf("Failed to record the goals: %v", err)), nil
	}
	return map[string]any{"result": result, "skipped_sections": imp.Skipped}, nil
}

// handleAcceptFinished is roady_task accept: the user decides whether finished
// work is taken as done without verification, never the agent alone.
func (s *Server) handleAcceptFinished(ctx context.Context, a TaskArgs) (any, error) {
	what := fmt.Sprintf("%d finished tasks (%s)", len(a.TaskIDs), strings.Join(a.TaskIDs, ", "))
	if a.AllDone {
		what = "every finished task awaiting verification"
	}
	question := fmt.Sprintf("Accept %s as done without verification? Reason: %q. They stop being reported as awaiting verification; this is not verification.", what, a.Reason)
	return s.gated(ctx, scope{ProjectPath: a.ProjectPath, Workspace: a.Workspace}, "task accept", question, func() (any, error) {
		svc, err := s.servicesForPath(a.ProjectPath, a.Workspace)
		if err != nil {
			return mcpErrCause("Failed to load project at the given path.", err), nil
		}
		actor := a.Agent
		if actor == "" {
			actor = "user"
		}
		accepted, err := svc.Task.AcceptFinished(ctx, a.TaskIDs, a.AllDone, actor, a.Reason)
		if err != nil {
			return mcpErr(err.Error()), nil
		}
		return fmt.Sprintf("Accepted %d tasks as done without verification: %s", len(accepted), strings.Join(accepted, ", ")), nil
	})
}
