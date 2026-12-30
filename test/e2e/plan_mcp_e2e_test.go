package e2e

import (
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAdoptRejectsLegacyMCPField(t *testing.T) {
	dir := t.TempDir()
	checkout := checkout{t, dir, "ana"}
	checkout.roady("init", "Garden", "--template", "minimal")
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
	if raw := requestMCP(t, peer, "tools/list", nil); json.Unmarshal(raw, &listed) != nil || len(listed.Result.Tools) == 0 {
		t.Fatalf("tools/list: %s", raw)
	}
	for _, tool := range listed.Result.Tools {
		props := tool.InputSchema.Properties
		if props["workspace"] != nil || props["project"] != nil || props["project_path"] == nil {
			t.Errorf("%s should only list project_path as a repository selector: %v", tool.Name, props)
		}
	}
	if raw := requestMCP(t, peer, "resources/read", map[string]any{"uri": "roady://schema"}); !strings.Contains(string(raw), `"schema_version\":\"7.0.0\"`) {
		t.Errorf("schema resource should say 7.0.0: %s", raw)
	}

	for _, tc := range []struct {
		name  string
		extra map[string]any
	}{
		{name: "old field", extra: map[string]any{"project": "orchard"}},
		{name: "empty old field", extra: map[string]any{"project": ""}},
		{name: "null old field", extra: map[string]any{"project": nil}},
		{name: "old and new fields", extra: map[string]any{"project": 7, "workspace": "orchard"}},
		{name: "old field before reading path", extra: map[string]any{"project": "orchard", "project_path": filepath.Join(dir, "missing")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := checkoutFiles(t, dir)
			args := map[string]any{"tasks": []map[string]string{{"id": "refused", "title": "Check the gate"}}}
			maps.Copy(args, tc.extra)
			result := callMCPTool(t, peer, "roady_capture", args)
			if !result.IsError || !strings.Contains(result.Text(), "roady project adopt") {
				t.Errorf("want adoption guidance, got %+v", result)
			}
			if !maps.Equal(before, checkoutFiles(t, dir)) {
				t.Error("refused call changed files")
			}
		})
	}
	result := callMCPTool(t, peer, "roady_capture", map[string]any{
		"tasks": []map[string]string{{"id": "gate", "title": "Check the gate"}},
	})
	if result.IsError {
		t.Errorf("capture: %s", result.Text())
	}
	if !strings.Contains(checkoutFiles(t, dir)[filepath.Join(dir, ".roady", "plan.json")], "gate") {
		t.Fatal("root plan has no gate task")
	}
}

func checkoutFiles(t *testing.T, dir string) map[string]string {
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

type mcpToolResult struct {
	IsError bool `json:"isError"`
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
}

func (r mcpToolResult) Text() string {
	var text strings.Builder
	for _, part := range r.Content {
		text.WriteString(part.Text)
	}
	return text.String()
}

func callMCPTool(t *testing.T, peer *mcpPeer, tool string, args map[string]any) mcpToolResult {
	t.Helper()
	var response struct {
		Result *mcpToolResult `json:"result"`
	}
	raw := requestMCP(t, peer, "tools/call", map[string]any{"name": tool, "arguments": args})
	if err := json.Unmarshal(raw, &response); err != nil || response.Result == nil {
		t.Fatalf("tools/call: %s (%v)", raw, err)
	}
	return *response.Result
}

func requestMCP(t *testing.T, peer *mcpPeer, method string, params map[string]any) []byte {
	t.Helper()
	if params == nil {
		params = make(map[string]any)
	}
	params["_meta"] = map[string]any{
		"io.modelcontextprotocol/protocolVersion":    "2026-07-28",
		"io.modelcontextprotocol/clientInfo":         map[string]string{"name": "plan-test", "version": "0"},
		"io.modelcontextprotocol/clientCapabilities": map[string]any{},
	}
	peer.send(t, map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	return peer.read(t)
}
