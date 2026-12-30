package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"strings"
	"time"

	"github.com/felixgeelhaar/roady/internal/infrastructure/wiring"
	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
	"github.com/spf13/cobra"
)

// Flag variables for status command
var (
	statusFilter   string
	priorityFilter string
	statusDue      string
	readyOnly      bool
	blockedOnly    bool
	activeOnly     bool
	statusLimit    int
	statusJSON     bool
	snapshotMode   bool
	statusLabels   []string
	statusNoLabels []string
)

var statusCmd = &cobra.Command{
	Use:   "status",
	Args:  cobra.NoArgs,
	Short: "Show a high-level summary of the project state",
	Long: `Show a high-level summary of the project state.

Use flags to filter tasks:
  --status, -s    Filter by status (triage,backlog,todo,in_progress,done,canceled;
                  also open,ready,blocked,verified,accepted,unverified)
  --priority, -p  Filter by priority (high,medium,low)
  --label         Show only tasks with all of these labels
  --no-label      Show only tasks with none of these labels
  --ready         Show only tasks ready to start (unlocked + pending)
  --blocked       Show only blocked tasks
  --active        Show only in-progress tasks
  --limit, -n     Limit number of tasks shown
  --json          Output in JSON format

Examples:
  roady status --status todo
  roady status -s in_progress,triage -p high
  roady status --ready --limit 5
  roady status --json
  roady status --figures --json --by week`,
	RunE: runStatusCmd,
}

// statusJSONOutput represents the JSON output format for status
type statusJSONOutput struct {
	Project  string           `json:"project"`
	Version  string           `json:"version"`
	Features int              `json:"features"`
	Plan     *planJSONOutput  `json:"plan,omitempty"`
	Drift    *driftJSONOutput `json:"drift,omitempty"`
	// NeedsDecision lists tasks an agent could not do as specified.
	NeedsDecision []application.NeedsDecision `json:"needs_decision,omitempty"`
	privateJSONOutput
}

// privateJSONOutput is what the JSON says about private tasks: the tasks when
// they are asked for, otherwise only how many the filters match. No other
// figure counts them.
type privateJSONOutput struct {
	Private []taskJSONOutput `json:"private_tasks,omitempty"`
	LeftOut int              `json:"private_left_out,omitempty"`
}

type planJSONOutput struct {
	Status   string           `json:"status"`
	Tasks    int              `json:"total_tasks"`
	Progress float64          `json:"progress"`
	Counts   map[string]int   `json:"counts"`
	Items    []taskJSONOutput `json:"tasks,omitempty"`
	// Labels counts the plan's tasks per label, whatever the filters.
	Labels []planning.LabelCount `json:"labels,omitempty"`
}

type taskJSONOutput struct {
	ID        string           `json:"id"`
	Title     string           `json:"title"`
	Status    string           `json:"status"`
	Priority  string           `json:"priority"`
	Origin    string           `json:"origin,omitempty"`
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
	Private   bool             `json:"private,omitempty"`
	// ImportedFrom marks the title of an issue other people wrote.
	ImportedFrom string `json:"imported_from,omitempty"`
}

type driftJSONOutput struct {
	HasDrift bool `json:"has_drift"`
	Count    int  `json:"count"`
}

func runStatusCmd(cmd *cobra.Command, args []string) error {
	if err := checkFiguresFlags(cmd); err != nil {
		return err
	}
	if err := planning.ValidateDueFilter(statusDue); err != nil {
		return err
	}
	statuses, err := planning.ParseStatusFilter(statusFilter)
	if err != nil {
		return err
	}
	if statusFigures {
		return runStatusFigures(cmd, statuses)
	}
	if _, err := planning.ParseTaskPriorities(priorityFilter); err != nil {
		return err
	}
	if snapshotMode && viewPrivate {
		return fmt.Errorf("--snapshot shows the project without its private tasks; leave out --private")
	}
	if hint, ok := emptyStateHintForCurrentDir(); ok {
		return outputEmptyState(cmd, hint, statuses)
	}

	services, err := loadServicesForCurrentDir()
	if err != nil {
		return err
	}

	repo := services.Workspace.Repo

	productSpec, err := repo.LoadSpec()
	if err != nil {
		return err
	}

	plan, err := repo.LoadPlan()
	if err != nil {
		return err
	}

	state, err := repo.LoadState()
	if err != nil {
		return err
	}

	labels, err := plan.LabelFilter(statusLabels, statusNoLabels)
	if err != nil {
		return err
	}

	// Check drift
	var driftCount int
	report, driftErr := services.Drift.DetectDrift(cmd.Context())
	if driftErr == nil && len(report.Issues) > 0 {
		driftCount = len(report.Issues)
	}

	// Snapshot mode — uses coordinator for consistent view
	if snapshotMode {
		if labels.Active() {
			return fmt.Errorf("--snapshot shows the whole project; leave out --label and --no-label")
		}
		return outputSnapshot(services, statusJSON)
	}

	board := services.Plan.Board(plan, state)
	private, err := readPrivateStatus(cmd, services.Workspace, statuses, &labels)
	if err != nil {
		return err
	}

	// JSON output mode
	if statusJSON {
		return outputStatusJSON(productSpec, plan, state, board, driftCount, statuses, labels, private)
	}

	// Text output mode
	return outputStatusText(cmd, productSpec, plan, state, board, driftCount, statuses, labels, private)
}

func outputStatusJSON(productSpec *spec.ProductSpec, plan *planning.Plan, state *planning.ExecutionState, board *planning.Board, driftCount int, statuses planning.StatusFilter, labels planning.LabelFilter, private privateStatus) error {
	output := statusJSONOutput{
		Project:  productSpec.Title,
		Version:  productSpec.Version,
		Features: len(productSpec.Features),

		privateJSONOutput: private.json(),
	}

	if plan != nil {
		counts := board.Count()
		planOutput := &planJSONOutput{
			Labels:   planning.LabelsInUse(planning.CountLabels(plan, state)),
			Status:   string(plan.ApprovalStatus),
			Tasks:    len(plan.Tasks),
			Progress: counts.Progress(),
			Counts:   counts.Map(),
		}

		// Filter and include tasks
		now := time.Now()
		filteredTasks := limitTasks(board.SortTasks(filterTasks(plan.Tasks, board, statuses, labels)))
		for _, t := range filteredTasks {
			planOutput.Items = append(planOutput.Items, statusItem(t, board, state, now))
		}

		output.Plan = planOutput
		output.NeedsDecision = application.NeedsDecisions(state)
	}

	if driftCount > 0 {
		output.Drift = &driftJSONOutput{
			HasDrift: true,
			Count:    driftCount,
		}
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(output)
}

func statusItem(t planning.Task, board *planning.Board, state *planning.ExecutionState, now time.Time) taskJSONOutput {
	view := board.View(t)
	review, _ := state.Review(t.ID)
	return taskJSONOutput{
		ID:        t.ID,
		Title:     t.Title,
		Status:    string(view.Status),
		Priority:  string(t.ChosenPriority()),
		Origin:    string(t.NormalisedOrigin()),
		DueDate:   t.DueDate,
		DueStatus: board.DueStatus(t, now),
		Unlocked:  view.Ready,
		Blocked:   view.Blocked,
		BlockedBy: view.BlockedBy,
		Verified:  view.Verified,
		Accepted:  view.Accepted,
		Labels:    t.Labels,
		ReviewBy:  review.By,
		ReviewRef: review.Detail,

		ImportedFrom: t.ImportedFrom(),
	}
}

func outputStatusText(cmd *cobra.Command, productSpec *spec.ProductSpec, plan *planning.Plan, state *planning.ExecutionState, board *planning.Board, driftCount int, statuses planning.StatusFilter, labels planning.LabelFilter, private privateStatus) error {
	// No version: the one in spec.yaml is not kept up with the releases.
	fmt.Printf("Project: %s\n", productSpec.Title)
	fmt.Printf("Spec features: %d\n", len(productSpec.Features))

	if plan == nil {
		fmt.Println("Plan status: No plan yet. " + planHint)
		private.print()
		return nil
	}
	fmt.Printf("Plan status: %s\n", plan.ApprovalStatus)

	counts := board.Count()

	fmt.Printf("Plan tasks: %d\n", len(plan.Tasks))
	line := func(name string, n int, note string) {
		fmt.Println(strings.TrimRight(fmt.Sprintf("- %-12s %d %s", name+":", n, note), " "))
	}
	if n := counts.By[planning.BoardTriage]; n > 0 {
		note := "(waiting for a decision; see `roady triage`)"
		if snoozed := application.NewInbox(plan, state, false, time.Now()).Snoozed; snoozed > 0 {
			note = fmt.Sprintf("(%d snoozed; see `roady triage`)", snoozed)
		}
		line("Triage", n, note)
	}
	if n := counts.By[planning.BoardBacklog]; n > 0 {
		line("Backlog", n, "")
	}
	line("Todo", counts.By[planning.BoardTodo], "")
	line("In Progress", counts.By[planning.BoardInProgress], "")
	if n := counts.By[planning.BoardInReview]; n > 0 {
		line("In Review", n, "(waiting for someone to read it)")
	}
	line("Blocked", counts.Blocked, "(of the ones above)")
	line("Done", counts.By[planning.BoardDone], "")
	if counts.By[planning.BoardDone] > 0 {
		fmt.Printf("  %d verified, %d accepted without verification, %d awaiting verification\n", counts.Verified, counts.Accepted, counts.Unverified())
	}
	if n := counts.By[planning.BoardCanceled]; n > 0 {
		line("Canceled", n, "")
	}

	if n := len(plan.Tasks) - counts.By[planning.BoardCanceled]; n > 0 {
		fmt.Printf("\nOverall Progress: %.1f%% (%d/%d tasks finished)\n", counts.Progress(), counts.By[planning.BoardDone], n)
	}

	// Filter tasks
	filteredTasks := filterTasks(plan.Tasks, board, statuses, labels)

	// Show filter info if any filter is active
	if hasActiveFilters() {
		fmt.Printf("\nFiltered Tasks (%d matching)\n", len(filteredTasks))
	} else {
		fmt.Println("\nTask Overview")
	}
	fmt.Println("----------------")

	printStatusTasks(limitTasks(board.SortTasks(filteredTasks)), board, "")

	if len(filteredTasks) == 0 && len(private.tasks) == 0 && hasActiveFilters() {
		fmt.Println("  No tasks match the current filters.")
	}

	if !hasActiveFilters() {
		printInReview(plan, state)
	}

	if nd := application.RenderNeedsDecisions(application.NeedsDecisions(state)); nd != "" {
		fmt.Print("\n" + nd)
	}

	private.print()

	// Drift warning
	if driftCount > 0 {
		fmt.Printf("\nDRIFT DETECTED: %d issues found. Run 'roady drift detect' for details.\n", driftCount)
	}

	fmt.Printf("\nAudit Trail: %s\n", auditLogPath(currentWorkspaceName()))
	return nil
}

// printInReview lists the tasks that wait for a reader, with who finished
// them and what to read.
func printInReview(plan *planning.Plan, state *planning.ExecutionState) {
	header := "\nIn review\n----------------\n"
	shown, cut := 0, 0
	for _, t := range plan.Tasks {
		review, ok := state.Review(t.ID)
		if !ok {
			continue
		}
		if statusLimit > 0 && shown == statusLimit {
			cut++
			continue
		}
		shown++
		fmt.Print(header)
		header = ""
		ref := ""
		if review.Detail != "" {
			ref = "; read " + review.Detail
		}
		fmt.Printf("%s — %s (finished by %s%s)\n", t.ID, t.Title, review.By, ref)
	}
	if cut > 0 {
		fmt.Printf("and %d more\n", cut)
	}
}

// printStatusTasks prints a line for each task; mark goes behind the titles.
func printStatusTasks(tasks []planning.Task, board *planning.Board, mark string) {
	now := time.Now()
	for _, t := range tasks {
		view := board.View(t)
		origin := t.NormalisedOrigin()
		marker := ""
		if origin == planning.OriginAI {
			// Flag AI-proposed tasks so reviewers can give them extra
			// scrutiny in the task overview.
			marker = " [AI]"
		}
		// Append a "from doc:line" annotation when the task carries
		// provenance from a source document (e.g. spec analyze output).
		if !t.Source.IsZero() {
			if t.Source.Line > 0 {
				marker += fmt.Sprintf(" from %s:%d", t.Source.Doc, t.Source.Line)
			} else {
				marker += fmt.Sprintf(" from %s", t.Source.Doc)
			}
		}
		if labels := planning.FormatLabels(t.Labels); labels != "" {
			marker += " " + labels
		}
		if label := t.DueDate.Label(board.DueStatus(t, now)); label != "" {
			marker += " — " + label
		}
		fmt.Printf("%s [%-11s] %-40s (Priority: %s)%s\n", getStatusPrefix(view), view.Word(), t.Title+mark, priorityWord(t), marker)
	}
}

// auditLogPath is where the audit log of the named workspace lives, relative to
// the repository root; empty names the root project.
func auditLogPath(workspace string) string {
	if workspace == "" {
		return ".roady/events.jsonl"
	}
	return path.Join(".roady", "projects", workspace, "events.jsonl")
}

// filterTasks applies all active filters to the task list
func filterTasks(tasks []planning.Task, board *planning.Board, statuses planning.StatusFilter, labels planning.LabelFilter) []planning.Task {
	var filtered []planning.Task

	// runStatusCmd has refused a value that does not parse.
	priorityFilters, _ := planning.ParseTaskPriorities(priorityFilter)

	now := time.Now()
	for _, t := range tasks {
		view := board.View(t)
		switch {
		case statusDue != "" && board.DueStatus(t, now) != statusDue,
			!labels.Match(t.Labels),
			readyOnly && !view.Ready,
			blockedOnly && !view.Blocked,
			activeOnly && view.Status != planning.BoardInProgress,
			!statuses.Match(view),
			len(priorityFilters) > 0 && !containsPriority(priorityFilters, t.ChosenPriority()):
			continue
		}
		filtered = append(filtered, t)
	}

	return filtered
}

// limitTasks applies --limit to sorted tasks.
func limitTasks(tasks []planning.Task) []planning.Task {
	if statusLimit > 0 && len(tasks) > statusLimit {
		return tasks[:statusLimit]
	}
	return tasks
}

// getStatusPrefix returns the display prefix for a status
func getStatusPrefix(v planning.TaskView) string {
	switch {
	case v.Verified:
		return "[V]"
	case v.Status == planning.BoardDone:
		return "[D]"
	case v.Status == planning.BoardInProgress:
		return "[W]"
	case v.Status == planning.BoardInReview:
		return "[R]"
	case v.Status == planning.BoardTriage:
		return "[?]"
	case v.Status == planning.BoardCanceled:
		return "[-]"
	case v.Blocked:
		return "[B]"
	default:
		return "[ ]"
	}
}

// priorityWord is the task's priority as status prints it.
func priorityWord(t planning.Task) string {
	if p := t.ChosenPriority(); p != "" {
		return string(p)
	}
	return "none"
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

// hasActiveFilters returns true if any filter is active
func hasActiveFilters() bool {
	return statusFilter != "" || priorityFilter != "" || statusDue != "" || readyOnly || blockedOnly || activeOnly ||
		len(statusLabels) > 0 || len(statusNoLabels) > 0
}

func outputSnapshot(services *wiring.AppServices, jsonOut bool) error {
	ctx := context.Background()
	snapshot, err := services.Plan.GetProjectSnapshot(ctx)
	if err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}

	if jsonOut {
		type snapshotJSON struct {
			Progress      float64  `json:"progress"`
			TotalTasks    int      `json:"total_tasks"`
			Triage        []string `json:"triage"`
			Backlog       []string `json:"backlog"`
			UnlockedTasks []string `json:"unlocked_tasks"`
			BlockedTasks  []string `json:"blocked_tasks"`
			InProgress    []string `json:"in_progress"`
			InReview      []string `json:"in_review"`
			Completed     []string `json:"completed"`
			Verified      []string `json:"verified"`
			Canceled      []string `json:"canceled"`
		}

		totalTasks := 0
		if snapshot.Plan != nil {
			totalTasks = len(snapshot.Plan.Tasks)
		}

		out := snapshotJSON{
			Progress:      snapshot.Progress,
			TotalTasks:    totalTasks,
			Triage:        orEmptySlice(snapshot.Triage),
			Backlog:       orEmptySlice(snapshot.Backlog),
			UnlockedTasks: orEmptySlice(snapshot.UnlockedTasks),
			BlockedTasks:  orEmptySlice(snapshot.BlockedTasks),
			InProgress:    orEmptySlice(snapshot.InProgress),
			InReview:      orEmptySlice(snapshot.InReview),
			Completed:     orEmptySlice(snapshot.Completed),
			Verified:      orEmptySlice(snapshot.Verified),
			Canceled:      orEmptySlice(snapshot.Canceled),
		}

		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	}

	totalTasks := 0
	if snapshot.Plan != nil {
		totalTasks = len(snapshot.Plan.Tasks)
	}

	fmt.Printf("Project Snapshot\n")
	fmt.Printf("================\n")
	fmt.Printf("Progress:    %.1f%%\n", snapshot.Progress)
	fmt.Printf("Total Tasks: %d\n", totalTasks)
	fmt.Printf("Triage:      %d\n", len(snapshot.Triage))
	fmt.Printf("Backlog:     %d\n", len(snapshot.Backlog))
	fmt.Printf("In Review:   %d\n", len(snapshot.InReview))
	fmt.Printf("Ready:       %d\n", len(snapshot.UnlockedTasks))
	fmt.Printf("Blocked:     %d\n", len(snapshot.BlockedTasks))
	fmt.Printf("In Progress: %d\n", len(snapshot.InProgress))
	fmt.Printf("Completed:   %d\n", len(snapshot.Completed))
	fmt.Printf("Verified:    %d\n", len(snapshot.Verified))
	fmt.Printf("Canceled:    %d\n", len(snapshot.Canceled))

	return nil
}

func orEmptySlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func init() {
	statusCmd.Flags().StringVarP(&statusFilter, "status", "s", "",
		"Filter by status (triage,backlog,todo,in_progress,done,canceled; also open,ready,blocked,verified,accepted,unverified)")
	statusCmd.Flags().StringVarP(&priorityFilter, "priority", "p", "",
		"Filter by priority (high,medium,low)")
	statusCmd.Flags().StringVar(&statusDue, "due", "", "Filter unfinished tasks by deadline: upcoming or overdue")
	statusCmd.Flags().StringSliceVar(&statusLabels, "label", nil, "Only tasks with all of these labels")
	statusCmd.Flags().StringSliceVar(&statusNoLabels, "no-label", nil, "Only tasks with none of these labels")
	statusCmd.Flags().BoolVar(&readyOnly, "ready", false,
		"Show only tasks ready to start (in Todo, not blocked)")
	statusCmd.Flags().BoolVar(&blockedOnly, "blocked", false,
		"Show only blocked tasks")
	statusCmd.Flags().BoolVar(&activeOnly, "active", false,
		"Show only in-progress tasks")
	statusCmd.Flags().IntVarP(&statusLimit, "limit", "n", 0,
		"Limit number of tasks shown; private tasks are a list of their own")
	statusCmd.Flags().BoolVar(&statusJSON, "json", false,
		"Output in JSON format")
	statusCmd.Flags().BoolVar(&snapshotMode, "snapshot", false,
		"Show coordinator-based project snapshot with progress and categorized task counts")

	addFiguresFlags(statusCmd)
	addPrivateFlags(statusCmd)
	RootCmd.AddCommand(statusCmd)
}
