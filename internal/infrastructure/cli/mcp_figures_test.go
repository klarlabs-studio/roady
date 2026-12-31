package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"go.klarlabs.de/mcp/client"

	inframcp "github.com/felixgeelhaar/roady/internal/infrastructure/mcp"
	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// mcpStatus serves dir over MCP and calls roady_status.
func mcpStatus(t *testing.T, dir string) func(map[string]any) (string, bool) {
	t.Helper()
	srv, err := inframcp.NewServer(dir)
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan struct{})
	go func() { _ = srv.ServeHTTP(ctx, addr); close(served) }()
	t.Cleanup(func() { cancel(); <-served })
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		conn, err := net.Dial("tcp", addr)
		if err == nil {
			_ = conn.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
	}
	tr, err := client.NewHTTPTransport("http://" + addr)
	if err != nil {
		t.Fatal(err)
	}
	c := client.New(tr, client.WithTimeout(10*time.Second))
	t.Cleanup(func() { _ = c.Close() })
	if _, err := c.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	return func(args map[string]any) (string, bool) {
		t.Helper()
		res, err := c.CallTool(ctx, "roady_status", args)
		if err != nil {
			return err.Error(), true
		}
		if len(res.Content) == 0 {
			t.Fatalf("%v: no content", args)
		}
		return res.Content[0].Text, res.IsError
	}
}

// figuresWorld is a repository with a project, an update, a private task and
// an initiative.
func figuresWorld(t *testing.T) (dir, project, private, initiative string) {
	t.Helper()
	dir = privateProject(t)
	fixFiguresClock(t, "2027-01-15T17:00:00Z")
	figuresGit(t, dir, "config", "remote.origin.url", "https://example.test/project")
	project = projectIDPattern.FindString(mustRoady(t, "project", "add", "Release", "--status", "in-progress"))
	mustRoady(t, "add", "Public work", "--project", project)
	mustRoady(t, "add", "Unassigned work", "--label", "bug", "--create-labels")
	mustRoady(t, "project", "update", project, "--health", "at-risk", "-m", "Behind.")
	private = newPrivate(t, "Hidden work")
	initiative = newInitiative(t, "Push")
	mustRoady(t, "initiative", "edit", initiative, "--add-project", project)
	mustRoady(t, "initiative", "update", initiative, "--health", "at-risk", "-m", "Behind too.")
	return dir, project, private, initiative
}

func TestMCPFiguresAreTheCLIFigures(t *testing.T) {
	dir, project, private, initiative := figuresWorld(t)
	call := mcpStatus(t, dir)
	for name, c := range map[string]struct {
		cli  []string
		args map[string]any
	}{
		"everything":  {nil, map[string]any{}},
		"json asked":  {nil, map[string]any{"json": true}},
		"empty lists": {[]string{"--initiative", initiative}, map[string]any{"labels": []string{}, "without_labels": []string{}, "initiative_ids": []string{initiative}}},
		"project":     {[]string{"--project", project}, map[string]any{"project_id": project}},
		"unassigned":  {[]string{"--project", ""}, map[string]any{"project_id": ""}},
		"labels":      {[]string{"--label", "bug"}, map[string]any{"labels": []string{"bug"}}},
		"status":      {[]string{"--status", "done"}, map[string]any{"status": "done"}},
		"period":      {[]string{"--since", "2027-01-01", "--by", "day"}, map[string]any{"since": "2027-01-01", "by": "day"}},
		"private":     {[]string{"--private-task", private}, map[string]any{"private_task_ids": []string{private}}},
		"initiative":  {[]string{"--initiative", initiative}, map[string]any{"initiative_ids": []string{initiative}}},
		"all by name": {[]string{"--initiative", initiative, "--private-task", private}, map[string]any{"initiative_ids": []string{initiative}, "private_task_ids": []string{private}}},
	} {
		t.Run(name, func(t *testing.T) {
			_, want := figuresCLI(t, c.cli...)
			c.args["figures"] = true
			got, failed := call(c.args)
			if failed || got != want {
				t.Errorf("MCP (error %v):\n%s\nCLI:\n%s", failed, got, want)
			}
		})
	}
	got, _ := call(map[string]any{"figures": true})
	var out map[string]any
	if err := json.Unmarshal([]byte(got), &out); err != nil {
		t.Fatal(err)
	}
	if out["private_included"] != false || out["initiatives"] != nil || strings.Contains(got, private) || strings.Contains(got, initiative) {
		t.Errorf("figures name what was not asked for:\n%s", got)
	}
}

func TestMCPFiguresRefusals(t *testing.T) {
	dir, project, private, initiative := figuresWorld(t)
	call := mcpStatus(t, dir)
	with := func(extra map[string]any) map[string]any {
		extra["figures"] = true
		return extra
	}
	for name, c := range map[string]struct {
		args map[string]any
		want string
	}{
		"since alone":            {map[string]any{"since": "2027-01-01"}, "since requires figures"},
		"by alone":               {map[string]any{"by": "day"}, "by requires figures"},
		"project alone":          {map[string]any{"project_id": project}, "project_id requires figures"},
		"initiatives alone":      {map[string]any{"initiative_ids": []string{initiative}}, "initiative_ids requires figures"},
		"private alone":          {map[string]any{"private_task_ids": []string{private}}, "private_task_ids requires figures"},
		"priority":               {with(map[string]any{"priority": "high"}), "priority cannot be used with figures"},
		"due":                    {with(map[string]any{"due": "overdue"}), "due cannot be used with figures"},
		"without labels":         {with(map[string]any{"without_labels": []string{"bug"}}), "without_labels cannot be used with figures"},
		"ready":                  {with(map[string]any{"ready": true}), "ready cannot be used with figures"},
		"blocked":                {with(map[string]any{"blocked": true}), "blocked cannot be used with figures"},
		"active":                 {with(map[string]any{"active": true}), "active cannot be used with figures"},
		"limit":                  {with(map[string]any{"limit": 5}), "limit cannot be used with figures"},
		"snapshot":               {with(map[string]any{"snapshot": true}), "snapshot cannot be used with figures"},
		"stats":                  {with(map[string]any{"stats": true}), "stats cannot be used with figures"},
		"by month":               {with(map[string]any{"by": "month"}), "by must be day or week"},
		"empty by":               {with(map[string]any{"by": ""}), "by must be day or week"},
		"since":                  {with(map[string]any{"since": "yesterday"}), "since must be a date"},
		"future":                 {with(map[string]any{"since": "2099-01-01"}), "since cannot be in the future"},
		"project id":             {with(map[string]any{"project_id": "Release"}), "invalid project id"},
		"no such project":        {with(map[string]any{"project_id": "project-00000000"}), "project-00000000"},
		"private id":             {with(map[string]any{"private_task_ids": []string{"hidden"}}), "needs an exact private task ID"},
		"no such private":        {with(map[string]any{"private_task_ids": []string{"private-00000000"}}), "no private task"},
		"initiative id":          {with(map[string]any{"initiative_ids": []string{"Push"}}), "needs an initiative ID"},
		"no such initiative":     {with(map[string]any{"initiative_ids": []string{"initiative-00000000"}}), "no initiative"},
		"initiative and project": {with(map[string]any{"initiative_ids": []string{initiative}, "project_id": project}), "project_id narrows"},
		"initiative and labels":  {with(map[string]any{"initiative_ids": []string{initiative}, "labels": []string{"bug"}}), "labels narrows"},
		"initiative and status":  {with(map[string]any{"initiative_ids": []string{initiative}, "status": "done"}), "status narrows"},
	} {
		t.Run(name, func(t *testing.T) {
			got, failed := call(c.args)
			if !failed || !strings.Contains(got, c.want) {
				t.Errorf("error %v, %q; want %q", failed, got, c.want)
			}
		})
	}
}

// Some clients send every field, empty when it is not used.
func TestMCPStatusIgnoresEmptyFigureFields(t *testing.T) {
	dir, _, _, _ := figuresWorld(t)
	call := mcpStatus(t, dir)
	want, _ := call(map[string]any{})
	got, failed := call(map[string]any{"since": "", "by": "", "project_id": "", "initiative_ids": []string{}, "private_task_ids": []string{}})
	if failed || got != want {
		t.Errorf("error %v, %.300q; want %.300q", failed, got, want)
	}
}

// roady_status with figures only reads, in the server's repository and in one
// named by project_path.
func TestMCPFiguresCreateNothing(t *testing.T) {
	dir, _, private, initiative := figuresWorld(t)
	other := t.TempDir()
	call := mcpStatus(t, other)
	// Once first: initiatives note where they were found.
	args := map[string]any{"figures": true, "project_path": dir, "initiative_ids": []string{initiative}, "private_task_ids": []string{private}}
	call(args)
	before := treeNames(t, dir, other, os.Getenv("XDG_DATA_HOME"))
	for _, a := range []map[string]any{args, {"figures": true}, {"figures": true, "since": "nonsense", "project_path": dir}} {
		call(a)
	}
	if after := treeNames(t, dir, other, os.Getenv("XDG_DATA_HOME")); !reflect.DeepEqual(before, after) {
		t.Errorf("figures made or removed files:\n%v\n%v", before, after)
	}
	empty := t.TempDir()
	if got, failed := call(map[string]any{"figures": true, "project_path": empty}); failed {
		t.Errorf("a folder without a plan: %s", got)
	}
	if _, failed := call(map[string]any{"figures": true, "project_path": empty, "since": "nonsense"}); !failed {
		t.Error("a bad date was taken")
	}
	if names := treeNames(t, empty); len(names) != 1 {
		t.Errorf("figures made %v", names)
	}
}

func treeNames(t *testing.T, roots ...string) []string {
	t.Helper()
	var out []string
	for name := range snapshotTree(t, roots...) {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// An answer lists 500 tasks. It says how many it left out, never leaves out one
// asked for by name, and counts them all.
func TestMCPFiguresSayWhatTheyLeaveOut(t *testing.T) {
	dir, project, private, initiative := figuresWorld(t)
	repo := storage.NewFilesystemRepository(dir)
	plan, err := repo.LoadPlan()
	if err != nil {
		t.Fatal(err)
	}
	for i := range 600 {
		plan.Tasks = append(plan.Tasks, planning.Task{ID: fmt.Sprintf("a-%04d", i), Title: "Filler"})
	}
	if err := repo.SavePlan(plan); err != nil {
		t.Fatal(err)
	}
	call := mcpStatus(t, dir)
	got, failed := call(map[string]any{"figures": true, "private_task_ids": []string{private}, "initiative_ids": []string{initiative}})
	var out application.Figures
	if err := json.Unmarshal([]byte(got), &out); err != nil || failed {
		t.Fatalf("%v %v: %.300s", err, failed, got)
	}
	named := slices.ContainsFunc(out.Tasks, func(t application.FigureTask) bool { return t.ID == private })
	member := out.Initiatives[0].Projects[0]
	if len(out.Tasks) != 500 || out.TasksLeftOut != 103 || !named || !strings.Contains(out.Hint, "104 tasks are not listed") {
		t.Errorf("listed %d, left out %d, named %v, hint %q", len(out.Tasks), out.TasksLeftOut, named, out.Hint)
	}
	if member.Project.ID != project || len(member.Tasks) != 0 || member.TasksLeftOut != 1 || member.Project.Tasks["triage"] != 1 {
		t.Errorf("initiative project = %+v", member)
	}
	added := 0
	for _, b := range out.Period.Buckets {
		added += b.Added
	}
	if strings.Contains(got, "tasks.a-0599.") || !strings.Contains(got, "tasks.a-0000.created") {
		t.Errorf("unknown does not follow the listed tasks; added %d", added)
	}
	// The command line lists them all.
	if _, raw := figuresCLI(t); !strings.Contains(raw, `"a-0599"`) || strings.Contains(raw, "tasks_left_out") {
		t.Error("the command line left tasks out")
	}
}

// A title from an issue says so, as on the command line.
func TestMCPFiguresMarkImportedTitles(t *testing.T) {
	dir := privateProject(t)
	fixFiguresClock(t, "2027-01-15T17:00:00Z")
	repo := storage.NewFilesystemRepository(dir)
	plan := &planning.Plan{ApprovalStatus: planning.ApprovalApproved, Tasks: []planning.Task{
		{ID: "task-issue", Title: "From outside", Origin: planning.OriginIssue, Source: planning.TaskSource{Doc: "https://github.com/acme/app/issues/7"}},
	}}
	if err := repo.SavePlan(plan); err != nil {
		t.Fatal(err)
	}
	if plan.Tasks[0].ImportedFrom() == "" {
		t.Fatal("the fixture is no imported task")
	}
	got, _ := mcpStatus(t, dir)(map[string]any{"figures": true})
	if _, want := figuresCLI(t); got != want || !strings.Contains(got, `"imported_from"`) {
		t.Errorf("imported title is not marked:\n%s", got)
	}
}
