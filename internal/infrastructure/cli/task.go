package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/felixgeelhaar/roady/internal/infrastructure/wiring"
	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/project"
	"github.com/felixgeelhaar/roady/pkg/domain/provenance"
	"github.com/spf13/cobra"
)

var taskCmd = &cobra.Command{
	Use:   "task",
	Short: "Manage individual tasks",
}

func createTaskCommand(use, short, event string) *cobra.Command {
	var evidence string
	var override string
	var blockReason string
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			taskID := args[0]
			store, err := planStoreForTask(taskID)
			if err != nil {
				return err
			}
			service := taskServiceFor(store)
			if override != "" && claimEvents[event] {
				// A person moving a task someone else holds; audited with
				// the reason and the holder overridden.
				service = service.OverridingClaim(override)
			}

			// Same identity resolution as `roady task mine`, so ownership,
			// per-owner WIP limits, and team-role checks all agree on who
			// you are.
			actor := currentActor()

			switch {
			case event == "start":
				if err := service.StartTask(cmd.Context(), taskID, actor); err != nil {
					return MapError(fmt.Errorf("failed to start task: %w", err))
				}
			case event == "block":
				if err := service.BlockWithReason(taskID, blockReason, evidence, actor); err != nil {
					return MapError(fmt.Errorf("failed to block task: %w", err))
				}
			case event == "verify" && override != "":
				// A person verifying without the evidence the policy asks
				// for; recorded as an override with its reason.
				if err := service.VerifyWithOverride(cmd.Context(), taskID, actor, override); err != nil {
					return MapError(fmt.Errorf("failed to verify task: %w", err))
				}
			default:
				if err := service.TransitionTask(taskID, event, actor, evidence); err != nil {
					return MapError(fmt.Errorf("failed to transition task: %w", err))
				}
			}
			fmt.Printf("Task %s transition '%s' successful.\n", taskRef(store, taskID), event)
			if event == "start" {
				if note := service.CoordinationNote(); note != "" {
					fmt.Printf("Note: %s (docs/coordination.md).\n", note)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&evidence, "evidence", "e", "", "Evidence for the task completion (e.g. commit hash, URL)")
	if event == "block" {
		cmd.Flags().StringVar(&blockReason, "reason", "", "spec-conflict or cannot-complete when the task cannot be done as specified: a person decides, and drift reports it until then. Say what is wrong with -e")
		cmd.Long = `Block a task. An ordinary block means waiting on something.

When a task cannot be done as specified, block it with a reason instead of
forcing it done — bending a check or a test to pass is worse than saying so:

  roady task block task-x --reason spec-conflict -e "R2 requires sync writes, R5 forbids them"
  roady task block task-x --reason cannot-complete -e "needs production credentials"

A person resolves it: changes the requirement, re-scopes the task, or
unblocks it. Until then it shows in status and drift.`
	}
	if event == "verify" {
		cmd.Flags().StringVar(&override, "override", "", "Verify without the evidence verify_requires_evidence asks for, recording this reason. Does not override a failing check.")
	}
	if claimEvents[event] {
		cmd.Flags().StringVar(&override, "override", "", "Act on a task someone else holds the claim on (a person's decision), recording this reason and the holder in the audit log")
	}
	return cmd
}

// claimEvents are the transitions only a claim's holder makes, unless a
// person overrides.
var claimEvents = map[string]bool{"complete": true, "block": true, "stop": true}

// currentActor is who runs the command.
func currentActor() string {
	if actor := resolveCurrentOwner(gitConfigUserName); actor != "" {
		return actor
	}
	return "unknown-human"
}

var taskQueryJSON bool

var taskHistoryJSON bool

var taskHistoryCmd = &cobra.Command{
	Use:   "history <task-id>",
	Short: "What happened to a task: created, edited, split, moved, started, checked, blocked",
	Long: `Read a task's history back from the event log. Every edit records the
fields it changed, every transition and check its own event, so the history
is complete even though plan.json only holds the latest shape.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ws, err := planStoreForTask(args[0])
		if err != nil {
			return err
		}
		svc := taskServiceFor(ws)
		entries, err := svc.TaskHistory(args[0])
		if err != nil {
			return MapError(err)
		}
		if taskHistoryJSON {
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(entries)
		}
		_, err = fmt.Fprint(cmd.OutOrStdout(), application.RenderHistory(args[0], taskTitles(ws)[args[0]], entries))
		return err
	},
}

var taskRenewCmd = &cobra.Command{
	Use:   "renew <task-id>",
	Short: "Keep your claim on an in-progress task",
	Long: `Starting a task claims it with a lease (policy claim_lease, default 2h).
The lease is renewed whenever you run ` + "`roady next`" + ` (the session-start hook does,
also after compaction) and each time the agent writes a file (the write-guard
hook); this renews it explicitly. A claim nobody renews runs out and the task goes back to pending,
so an agent that crashed does not hold it forever.

A claim is held by who you are (ROADY_USER, in an agent session the agent, else git user.name or USER), not by
the process: after a restart you renew it as the same name. Only the holder
completes, blocks or stops a claimed task; a person can act on someone
else's with --override "<reason>", which is audited.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ws, err := planStoreForTask(args[0])
		if err != nil {
			return err
		}
		svc := taskServiceFor(ws)
		actor := resolveCurrentOwner(gitConfigUserName)
		lease, err := svc.RenewClaim(args[0], actor)
		if err != nil {
			return MapError(err)
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Claim on %s renewed until %s.\n", taskRefFor(args[0]), lease.ExpiresAt.Local().Format("2006-01-02 15:04"))
		return nil
	},
}

var taskReadyCmd = &cobra.Command{
	Use:   "ready",
	Args:  cobra.NoArgs,
	Short: "List tasks ready to start (in Todo, not blocked)",
	RunE:  runTaskReady,
}

var taskBlockedCmd = &cobra.Command{
	Use:   "blocked",
	Args:  cobra.NoArgs,
	Short: "List blocked tasks: waiting for another task, or for a reason someone gave",
	RunE:  runTaskBlocked,
}

var taskInProgressCmd = &cobra.Command{
	Use:   "in-progress",
	Args:  cobra.NoArgs,
	Short: "List currently in-progress tasks",
	RunE:  runTaskInProgress,
}

func runTaskReady(cmd *cobra.Command, args []string) error {
	services, err := loadServicesForCurrentDir()
	if err != nil {
		return err
	}
	tasks, err := services.Plan.GetReadyTasks(cmd.Context())
	return outputWithPrivate(cmd, services.PlanStore, "Ready Tasks", tasks, err, "ready", "")
}

func runTaskBlocked(cmd *cobra.Command, args []string) error {
	services, err := loadServicesForCurrentDir()
	if err != nil {
		return err
	}
	tasks, err := services.Plan.GetBlockedTasks(cmd.Context())
	return outputWithPrivate(cmd, services.PlanStore, "Blocked Tasks", tasks, err, "blocked", "")
}

func runTaskInProgress(cmd *cobra.Command, args []string) error {
	services, err := loadServicesForCurrentDir()
	if err != nil {
		return err
	}
	tasks, err := services.Plan.GetInProgressTasks(cmd.Context())
	return outputWithPrivate(cmd, services.PlanStore, "In-Progress Tasks", tasks, err, "in_progress", "")
}

// outputWithPrivate prints a list of the project's tasks with the private ones
// of the same status and owner.
func outputWithPrivate(cmd *cobra.Command, ws *wiring.PlanStore, title string, tasks []project.TaskSummary, listErr error, status, owner string) error {
	tasks, err := listWithPrivate(cmd, ws, tasks, listErr, status, owner)
	if err != nil {
		return err
	}
	if taskQueryJSON && !viewPrivate {
		tasks = leaveOutPrivate(tasks, cmd.ErrOrStderr())
	}
	return outputTaskSummaries(title, tasks, taskQueryJSON)
}

func outputTaskSummaries(title string, tasks []project.TaskSummary, jsonOut bool) error {
	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(tasks)
	}

	fmt.Printf("%s (%d)\n", title, len(tasks))
	fmt.Println(strings.Repeat("-", len(title)+10))
	for _, t := range tasks {
		title := t.Title
		if t.Private {
			title += " (private)"
		}
		if labels := planning.FormatLabels(t.Labels); labels != "" {
			title += " " + labels
		}
		fmt.Printf("  %-30s [%s] %s\n", t.ID, t.Priority, title)
		if t.Owner != "" {
			fmt.Printf("    → assigned: %s\n", t.Owner)
		}
	}
	if len(tasks) == 0 {
		fmt.Println("  (none)")
	}
	return nil
}

// resolveCurrentOwner determines who "me" is for owner-scoped task queries.
// Precedence: ROADY_USER, then the agent whose session this is, then git
// user.name, then USER: what an agent does is never recorded as the person of
// the git config. Returns "" when no identity is configured, which callers
// must treat as an error rather than as a query for unassigned tasks.
func resolveCurrentOwner(gitUserName func() string) string {
	if v := strings.TrimSpace(os.Getenv("ROADY_USER")); v != "" {
		return v
	}
	if v := provenance.DetectAgent(os.Getenv); v != "" {
		return v
	}
	if v := strings.TrimSpace(gitUserName()); v != "" {
		return v
	}
	return strings.TrimSpace(os.Getenv("USER"))
}

func gitConfigUserName() string {
	out, err := exec.Command("git", "config", "user.name").Output()
	if err != nil {
		return ""
	}
	return string(out)
}

var taskAssignedCmd = &cobra.Command{
	Use:   "assigned <assignee>",
	Short: "List tasks assigned to a person or agent",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return listTasksForOwner(cmd, args[0], "Tasks assigned to "+args[0])
	},
}

var taskMineCmd = &cobra.Command{
	Use:   "mine",
	Short: "List tasks assigned to you (ROADY_USER, the agent of this session, git user.name, or USER)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		owner := resolveCurrentOwner(gitConfigUserName)
		if owner == "" {
			return fmt.Errorf("cannot determine who you are: set ROADY_USER or git config user.name")
		}
		return listTasksForOwner(cmd, owner, "Your tasks ("+owner+")")
	},
}

var taskUnassignedCmd = &cobra.Command{
	Use:   "unassigned",
	Short: "List tasks with no assignee",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return listTasksForOwner(cmd, "", "Unassigned Tasks")
	},
}

func listTasksForOwner(cmd *cobra.Command, owner, title string) error {
	services, err := loadServicesForCurrentDir()
	if err != nil {
		return err
	}
	tasks, err := services.Plan.GetTasksByOwner(cmd.Context(), owner)
	status := "all"
	if owner == "" {
		status = "unassigned"
	}
	return outputWithPrivate(cmd, services.PlanStore, title, tasks, err, status, owner)
}

func init() {
	taskCmd.AddCommand(createTaskCommand("start", "Start a task (claims it; see `roady task renew`)", "start"))
	taskCmd.AddCommand(taskRenewCmd)
	taskHistoryCmd.Flags().BoolVar(&taskHistoryJSON, "json", false, "Print the history as JSON")
	taskCmd.AddCommand(taskHistoryCmd)
	taskCmd.AddCommand(createTaskCommand("block", "Block a task", "block"))
	taskCmd.AddCommand(createTaskCommand("unblock", "Unblock a task", "unblock"))
	taskCmd.AddCommand(createTaskCommand("complete", "Complete a task", "complete"))
	taskCmd.AddCommand(createTaskCommand("stop", "Stop working on a task", "stop"))
	taskCmd.AddCommand(createTaskCommand("reopen", "Reopen a completed task", "reopen"))
	taskCmd.AddCommand(createTaskCommand("verify", "Mark a completed task as verified; runs its acceptance check first and refuses if it fails", "verify"))

	taskReadyCmd.Flags().BoolVar(&taskQueryJSON, "json", false, "Output in JSON format")
	taskBlockedCmd.Flags().BoolVar(&taskQueryJSON, "json", false, "Output in JSON format")
	taskInProgressCmd.Flags().BoolVar(&taskQueryJSON, "json", false, "Output in JSON format")
	taskAssignedCmd.Flags().BoolVar(&taskQueryJSON, "json", false, "Output in JSON format")
	taskMineCmd.Flags().BoolVar(&taskQueryJSON, "json", false, "Output in JSON format")
	taskUnassignedCmd.Flags().BoolVar(&taskQueryJSON, "json", false, "Output in JSON format")

	addPrivateFlags(taskReadyCmd, taskBlockedCmd, taskInProgressCmd, taskAssignedCmd, taskMineCmd, taskUnassignedCmd)

	taskCmd.AddCommand(taskAssignedCmd)
	taskCmd.AddCommand(taskMineCmd)
	taskCmd.AddCommand(taskUnassignedCmd)

	taskCmd.AddCommand(taskReadyCmd)
	taskCmd.AddCommand(taskBlockedCmd)
	taskCmd.AddCommand(taskInProgressCmd)

	RootCmd.AddCommand(taskCmd)
}
