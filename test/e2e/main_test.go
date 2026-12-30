package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	// The tests run a binary built below, which go test cannot see. This
	// import tells it to run them again when the code changes instead of
	// answering "ok (cached)". For the command itself, which cannot be
	// imported, roadyBinary reads the source.
	_ "github.com/felixgeelhaar/roady/internal/infrastructure/cli"
)

var builtRoady string

// TestMain builds the roady these tests run. They used to look for dist/roady
// and skip when it was not there, which go test reports as "ok"; a binary left
// over from another commit passed for the code under test.
func TestMain(m *testing.M) {
	// The tests choose the workspace themselves, whatever the shell has set.
	for _, name := range []string{"ROADY_WORKSPACE", "ROADY_PROJECT"} {
		if err := os.Unsetenv(name); err != nil {
			panic(err)
		}
	}
	os.Exit(buildAndRun(m))
}

func buildAndRun(m *testing.M) int {
	dir, err := os.MkdirTemp("", "roady-e2e-bin-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = os.RemoveAll(dir) }()
	builtRoady = filepath.Join(dir, "roady")
	if out, err := exec.Command("go", "build", "-o", builtRoady, "../../cmd/roady").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build roady for the end-to-end tests: %v\n%s", err, out)
		return 1
	}
	return m.Run()
}

func roadyBinary(t *testing.T) string {
	t.Helper()
	// go test repeats the tests when a file read inside one has changed.
	sources, err := filepath.Glob("../../cmd/roady/*.go")
	if err != nil || len(sources) == 0 {
		t.Fatalf("no source of the roady command: %v", err)
	}
	for _, path := range sources {
		if _, err := os.ReadFile(path); err != nil { // #nosec G304 -- the repository's own source
			t.Fatal(err)
		}
	}
	return builtRoady
}
