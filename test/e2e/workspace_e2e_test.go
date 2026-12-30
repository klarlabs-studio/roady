package e2e

import (
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const workspaceName = "orchard"

func TestWorkspaceCLI(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		lead     []string
		env      []string
		want     string
		rootTask bool
		help     bool
	}{
		{name: "long flag", args: []string{"--workspace", workspaceName}},
		{name: "short flag", args: []string{"-W", workspaceName}},
		{name: "environment", env: []string{"ROADY_WORKSPACE=" + workspaceName}},
		{name: "old long flag", args: []string{"--project", workspaceName}, want: "--workspace"},
		{name: "old flag before command", lead: []string{"--project", workspaceName}, want: "--workspace"},
		{name: "old short flag", args: []string{"-P", workspaceName}, want: "--workspace"},
		{name: "unknown project id", args: []string{"--project=project-ffffffff"}, want: `no project "project-ffffffff"`},
		{name: "empty project id", args: []string{"--project="}, rootTask: true},
		{name: "project flag without value", args: []string{"--project"}, want: "flag needs an argument"},
		{name: "project flag with help", args: []string{"--project", workspaceName, "--help"}, help: true},
		{name: "project flag with missing path", args: []string{"-C", "missing", "--project", workspaceName}, want: `project path "`},
		{name: "old environment", env: []string{"ROADY_PROJECT=" + workspaceName}, want: "ROADY_WORKSPACE"},
		{name: "old environment empty", env: []string{"ROADY_PROJECT="}, want: "ROADY_WORKSPACE"},
		{name: "old environment with new flag", args: []string{"-W", workspaceName}, env: []string{"ROADY_PROJECT=unknown"}, want: "ROADY_WORKSPACE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := workspaceFixture(t)
			before := workspaceFiles(t, dir)
			args := append(append([]string(nil), tc.lead...), "add", "Check the gate", "--id", "gate")
			args = append(args, tc.args...)
			cmd := exec.Command(roadyBinary(t), args...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), tc.env...)
			out, err := cmd.CombinedOutput()
			if tc.want != "" {
				if err == nil || !strings.Contains(string(out), tc.want) {
					t.Errorf("want refusal naming %s, got %v\n%s", tc.want, err, out)
				}
				if !maps.Equal(before, workspaceFiles(t, dir)) {
					t.Error("refused command changed files")
				}
				return
			}
			if err != nil {
				t.Fatalf("add: %v\n%s", err, out)
			}
			switch {
			case tc.help:
				if !strings.Contains(string(out), "--project") || !maps.Equal(before, workspaceFiles(t, dir)) {
					t.Errorf("expected help and no writes:\n%s", out)
				}
			case tc.rootTask:
				files := workspaceFiles(t, dir)
				if !strings.Contains(files[filepath.Join(dir, ".roady", "plan.json")], "gate") {
					t.Error("root plan has no gate task")
				}
				if _, exists := files[filepath.Join(dir, ".roady", "projects.json")]; exists {
					t.Error("empty --project created projects.json")
				}
			default:
				assertWorkspaceTask(t, dir, "gate")
			}
		})
	}
}

func TestWorkspaceCompletion(t *testing.T) {
	bin, dir := roadyBinary(t), t.TempDir()
	for _, tc := range []struct {
		args   []string
		want   []string
		absent string
	}{
		{[]string{"add", "--help"}, []string{"-W, --workspace", "--project", "--milestone"}, "-P, --project"},
		{[]string{"__complete", "add", "--work"}, []string{"--workspace"}, "--project"},
		{[]string{"__complete", "add", "--pro"}, []string{"--project"}, "--workspace"},
		{[]string{"status", "--help"}, []string{"-W, --workspace", "--project", "With --figures: select a project"}, "-P, --project"},
		{[]string{"__complete", "status", "--pro"}, []string{"--project", "With --figures: select a project"}, "--workspace"},
	} {
		cmd := exec.Command(bin, tc.args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil || strings.Contains(string(out), tc.absent) {
			t.Errorf("roady %v: want no %q, got %v\n%s", tc.args, tc.absent, err, out)
		}
		for _, want := range tc.want {
			if !strings.Contains(string(out), want) {
				t.Errorf("roady %v: missing %q\n%s", tc.args, want, out)
			}
		}
	}
}

func TestWorkspaceMCP(t *testing.T) {
	dir := workspaceFixture(t)
	peer := startMCP(t, roadyBinary(t), dir)
	var listed struct {
		Result struct {
			Tools []struct {
				Name        string `json:"name"`
				InputSchema struct {
					Properties map[string]json.RawMessage `json:"properties"`
				} `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if raw := workspaceMCPRequest(t, peer, "tools/list", nil); json.Unmarshal(raw, &listed) != nil || len(listed.Result.Tools) == 0 {
		t.Fatalf("tools/list: %s", raw)
	}
	for _, tool := range listed.Result.Tools {
		props := tool.InputSchema.Properties
		if props["workspace"] == nil || props["project"] != nil || props["project_path"] == nil {
			t.Errorf("%s should list workspace and project_path: %v", tool.Name, props)
		}
	}
	if raw := workspaceMCPRequest(t, peer, "resources/read", map[string]any{"uri": "roady://schema"}); !strings.Contains(string(raw), `"schema_version\":\"7.0.0\"`) {
		t.Errorf("schema resource should say 7.0.0: %s", raw)
	}

	for _, tc := range []struct {
		name  string
		extra map[string]any
	}{
		{name: "old field", extra: map[string]any{"project": workspaceName}},
		{name: "empty old field", extra: map[string]any{"project": ""}},
		{name: "null old field", extra: map[string]any{"project": nil}},
		{name: "old and new fields", extra: map[string]any{"project": 7, "workspace": workspaceName}},
		{name: "old field before reading path", extra: map[string]any{"project": workspaceName, "project_path": filepath.Join(dir, "missing")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := workspaceFiles(t, dir)
			args := map[string]any{"tasks": []map[string]string{{"id": "refused", "title": "Check the gate"}}}
			maps.Copy(args, tc.extra)
			result := workspaceMCPCall(t, peer, "roady_capture", args)
			if !result.IsError || !strings.Contains(result.Text(), "workspace") {
				t.Errorf("want refusal naming workspace, got %+v", result)
			}
			if !maps.Equal(before, workspaceFiles(t, dir)) {
				t.Error("refused call changed files")
			}
		})
	}
	result := workspaceMCPCall(t, peer, "roady_capture", map[string]any{
		"workspace": workspaceName, "tasks": []map[string]string{{"id": "gate", "title": "Check the gate"}},
	})
	if result.IsError {
		t.Errorf("capture: %s", result.Text())
	}
	assertWorkspaceTask(t, dir, "gate")
}

func workspaceFixture(t *testing.T) string {
	t.Helper()
	dir, source := t.TempDir(), t.TempDir()
	for _, root := range []string{dir, source} {
		cmd := exec.Command(roadyBinary(t), "init", "Garden", "--template", "minimal")
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("init: %v\n%s", err, out)
		}
	}
	projects := filepath.Join(dir, ".roady", "projects")
	if err := os.Mkdir(projects, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(source, ".roady"), filepath.Join(projects, workspaceName)); err != nil {
		t.Fatal(err)
	}
	return dir
}

func workspaceFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := make(map[string]string)
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			files[path] = ""
			return nil
		}
		data, err := os.ReadFile(path) // #nosec G304 -- test fixture
		files[path] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func assertWorkspaceTask(t *testing.T, dir, id string) {
	t.Helper()
	files := workspaceFiles(t, dir)
	if !strings.Contains(files[filepath.Join(dir, ".roady", "projects", workspaceName, "plan.json")], id) {
		t.Errorf("workspace plan has no task %q", id)
	}
	if strings.Contains(files[filepath.Join(dir, ".roady", "plan.json")], id) {
		t.Errorf("root plan contains workspace task %q", id)
	}
}

type workspaceToolResult struct {
	IsError bool `json:"isError"`
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
}

func (r workspaceToolResult) Text() string {
	var text strings.Builder
	for _, part := range r.Content {
		text.WriteString(part.Text)
	}
	return text.String()
}

func workspaceMCPCall(t *testing.T, peer *mcpPeer, tool string, args map[string]any) workspaceToolResult {
	t.Helper()
	var response struct {
		Result *workspaceToolResult `json:"result"`
	}
	raw := workspaceMCPRequest(t, peer, "tools/call", map[string]any{"name": tool, "arguments": args})
	if err := json.Unmarshal(raw, &response); err != nil || response.Result == nil {
		t.Fatalf("tools/call: %s (%v)", raw, err)
	}
	return *response.Result
}

func workspaceMCPRequest(t *testing.T, peer *mcpPeer, method string, params map[string]any) []byte {
	t.Helper()
	if params == nil {
		params = make(map[string]any)
	}
	params["_meta"] = map[string]any{
		"io.modelcontextprotocol/protocolVersion":    "2026-07-28",
		"io.modelcontextprotocol/clientInfo":         map[string]string{"name": "workspace-test", "version": "0"},
		"io.modelcontextprotocol/clientCapabilities": map[string]any{},
	}
	peer.send(t, map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	return peer.read(t)
}
