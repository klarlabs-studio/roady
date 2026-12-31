package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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
	// Keep the caller’s old selector out of the test process.
	if err := os.Unsetenv("ROADY_PROJECT"); err != nil {
		panic(err)
	}
	// git tidies a repository in the background after a commit, while a test
	// reads its files or removes it.
	for name, value := range map[string]string{
		"GIT_CONFIG_COUNT": "2",
		"GIT_CONFIG_KEY_0": "maintenance.auto", "GIT_CONFIG_VALUE_0": "false",
		"GIT_CONFIG_KEY_1": "gc.auto", "GIT_CONFIG_VALUE_1": "0",
	} {
		if err := os.Setenv(name, value); err != nil {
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
	if out, err := exec.Command("go", "build", "-tags", "roadytest", "-o", builtRoady, "../../cmd/roady").CombinedOutput(); err != nil {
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

// named takes `--id <id>` out of an add: a new task gets its id from roady.
// The binary under test is told which one to make instead.
func named(args []string) ([]string, []string) {
	if len(args) == 0 || args[0] != "add" {
		return args, nil
	}
	i := slices.Index(args, "--id")
	if i < 0 {
		return args, nil
	}
	return slices.Concat(args[:i], args[i+2:]), []string{"ROADY_TEST_ID=" + args[i+1]}
}
