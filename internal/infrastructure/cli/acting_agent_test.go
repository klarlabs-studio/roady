package cli

import (
	"os"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain/provenance"
)

// The tests run in agent sessions too: without this, who they act as would
// depend on where they were started. A test that means an agent names it. They
// never read or write the developer's own data directory.
func TestMain(m *testing.M) {
	for _, name := range append(provenance.AgentEnv(), "ROADY_USER") {
		_ = os.Unsetenv(name)
	}
	data, err := os.MkdirTemp("", "roady-data-")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("XDG_DATA_HOME", data)
	_ = os.Setenv("LOCALAPPDATA", data)
	code := m.Run()
	_ = os.RemoveAll(data)
	os.Exit(code)
}

// In an agent session the person in the git config decided nothing.
func TestAnAgentIsNotRecordedAsThePersonOfTheGitConfig(t *testing.T) {
	person := func() string { return "Alice Example" }
	for name, tc := range map[string]struct {
		env  map[string]string
		want string
	}{
		"claude":      {map[string]string{"CLAUDECODE": "1"}, "claude-code"},
		"codex":       {map[string]string{"CODEX_SANDBOX": "seatbelt"}, "codex"},
		"named agent": {map[string]string{"ROADY_AGENT": "my-bot", "CLAUDECODE": "1"}, "my-bot"},
		"ROADY_USER":  {map[string]string{"ROADY_USER": "agent:roady", "CLAUDECODE": "1"}, "agent:roady"},
		"no agent":    {nil, "Alice Example"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("ROADY_USER", "")
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			if got := resolveCurrentOwner(person); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
