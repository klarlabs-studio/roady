package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/felixgeelhaar/roady/internal/infrastructure/wiring"
)

func loadServicesForProject(root, project string) (*wiring.AppServices, error) {
	services, loadErr := wiring.BuildAppServicesForProject(root, project)
	if services == nil {
		return nil, fmt.Errorf("failed to build services: %w", loadErr)
	}
	if loadErr != nil {
		// Warnings go to stderr so they never corrupt machine-readable
		// stdout — `roady next > brief.md` and every `--json` flag
		// depend on stdout carrying the payload alone.
		fmt.Fprintf(os.Stderr, "Warning: %v\n", loadErr)
	}
	return services, nil
}

// currentWorkspaceName resolves the active workspace name from the --workspace
// flag, falling back to the ROADY_WORKSPACE environment variable. Empty string
// means the root project.
func currentWorkspaceName() string {
	if workspaceFlag != "" {
		return workspaceFlag
	}
	return os.Getenv("ROADY_WORKSPACE")
}

// planStoreFor opens the named workspace or the root project if no name is
// given. It keeps CLI reads and writes in the same place (issue #154).
func planStoreFor(root string) (*wiring.PlanStore, error) {
	ws, err := wiring.NewPlanStoreForProject(root, currentWorkspaceName())
	if err != nil {
		return nil, MapError(fmt.Errorf("select workspace: %w", err))
	}
	return ws, nil
}

func getProjectRoot() (string, error) {
	if projectPath != "" {
		abs, err := filepath.Abs(projectPath)
		if err != nil {
			return "", fmt.Errorf("invalid project path %q: %w", projectPath, err)
		}
		info, err := os.Stat(abs)
		if err != nil {
			return "", fmt.Errorf("project path %q: %w", abs, err)
		}
		if !info.IsDir() {
			return "", fmt.Errorf("project path %q is not a directory", abs)
		}
		return abs, nil
	}
	return os.Getwd()
}

func loadServicesForCurrentDir() (*wiring.AppServices, error) {
	root, err := getProjectRoot()
	if err != nil {
		return nil, err
	}
	return loadServicesForProject(root, currentWorkspaceName())
}
