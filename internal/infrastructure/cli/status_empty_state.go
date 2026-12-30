package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

// planHint names the ways to a plan.
const planHint = "Record it with `roady capture`, add tasks one by one with `roady add`, take over issues with " +
	"`roady import github`, or run `roady plan generate` (--ai prints a prompt; roady calls no model)."

// emptyStateStep represents a remaining onboarding step. The first stage that
// applies is what the user is told to run next. Stages are listed in order.
type emptyStateStep struct {
	Stage   string `json:"stage"`          // machine-readable id
	Reason  string `json:"reason"`         // why we are stopping here
	Command string `json:"command"`        // suggested command
	Hint    string `json:"hint,omitempty"` // extra context
}

// emptyStateHintForCurrentDir inspects the project the command targets (the
// root project, or the workspace --workspace or ROADY_WORKSPACE names) and
// returns a hint when an upstream artifact is missing (no .roady/, no
// spec.yaml, etc). Callers can short-circuit `status` and other read-only
// commands with the hint instead of surfacing a raw filesystem error to the
// user.
func emptyStateHintForCurrentDir() (emptyStateStep, bool) {
	root, err := getProjectRoot()
	if err != nil {
		return emptyStateStep{}, false
	}
	workspace := currentWorkspaceName()
	if workspace == "" {
		return emptyStateHintForRoot(root)
	}
	ws, err := planStoreFor(root)
	if err != nil {
		// An invalid name: the command itself reports it.
		return emptyStateStep{}, false
	}
	return emptyStateHintForProject(root, ws.Repo.ProjectBase(), workspace)
}

func emptyStateHintForRoot(root string) (emptyStateStep, bool) {
	return emptyStateHintForProject(root, filepath.Join(root, ".roady"), "")
}

// emptyStateHintForProject checks the project whose files live in base, under
// the repository root. workspace is the workspace's name, empty for the root
// project.
func emptyStateHintForProject(root, base, workspace string) (emptyStateStep, bool) {
	roadyDir := filepath.Join(root, ".roady")
	if !pathExists(roadyDir) {
		return emptyStateStep{
			Stage:   "uninitialised",
			Reason:  "No .roady/ directory found in this project.",
			Command: "roady init",
			Hint:    "Then `roady setup <agent>` connects your coding agent (claude-code, codex, gemini, cursor, ...).",
		}, true
	}

	if workspace != "" && !pathExists(base) {
		return emptyStateStep{
			Stage:   "no-project",
			Reason:  fmt.Sprintf("No workspace %q under .roady/projects/.", workspace),
			Command: fmt.Sprintf("roady --workspace %s init", workspace),
		}, true
	}

	if !pathExists(filepath.Join(base, "spec.yaml")) {
		return emptyStateStep{
			Stage:   "no-spec",
			Reason:  "No spec.yaml yet — Roady doesn't know what you're building.",
			Command: "roady spec analyze docs/",
			Hint:    "Or rerun `roady init` with --interactive to pick a starter template.",
		}, true
	}

	if !pathExists(filepath.Join(base, "plan.json")) {
		return emptyStateStep{
			Stage:   "no-plan",
			Reason:  "Spec exists but no plan has been generated.",
			Command: "roady plan generate",
			Hint:    planHint,
		}, true
	}

	return emptyStateStep{}, false
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func writeEmptyStateText(cmd *cobra.Command, step emptyStateStep) {
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintln(out, step.Reason)
	_, _ = fmt.Fprintln(out)
	_, _ = fmt.Fprintf(out, "Next: %s\n", step.Command)
	if step.Hint != "" {
		_, _ = fmt.Fprintf(out, "Hint: %s\n", step.Hint)
	}
}

func writeEmptyStateJSON(cmd *cobra.Command, step emptyStateStep, private privateJSONOutput) error {
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetIndent("", "  ")
	return enc.Encode(struct {
		EmptyState emptyStateStep `json:"empty_state"`
		privateJSONOutput
	}{step, private})
}
