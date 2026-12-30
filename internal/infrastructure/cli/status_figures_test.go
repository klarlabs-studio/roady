package cli

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

func figuresCLI(t *testing.T, args ...string) (map[string]any, string) {
	t.Helper()
	raw, err := roady(t, append([]string{"status", "--figures", "--json"}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("figures JSON: %v\n%s", err, raw)
	}
	return out, raw
}

func figureEvent(at, action string, fields ...string) domain.Event {
	stamp, err := time.Parse(time.RFC3339, at)
	if err != nil {
		panic(err)
	}
	meta := map[string]any{}
	for i := 0; i < len(fields); i += 2 {
		meta[fields[i]] = fields[i+1]
	}
	return domain.Event{Timestamp: stamp, Action: action, Metadata: meta}
}

func figureCreation(at string, ids ...string) domain.Event {
	e := figureEvent(at, "plan.capture")
	changes := []any{}
	for _, id := range ids {
		changes = append(changes, map[string]any{"item": "task:" + id, "change": "created"})
	}
	e.Metadata["changes"] = changes
	return e
}

func figureFixture(t *testing.T, now string, tasks ...planning.Task) *storage.FilesystemRepository {
	t.Helper()
	dir, cleanup := withTempDir(t)
	t.Cleanup(cleanup)
	t.Setenv("ROADY_WORKSPACE", "")
	fixFiguresClock(t, now)
	repo := storage.NewFilesystemRepository(dir)
	if len(tasks) == 0 {
		return repo
	}
	plan := &planning.Plan{Tasks: tasks, ApprovalStatus: planning.ApprovalApproved}
	if err := repo.SavePlan(plan); err != nil {
		t.Fatal(err)
	}
	return repo
}

func fixFiguresClock(t *testing.T, now string) {
	t.Helper()
	t.Setenv("TZ", "Europe/Berlin")
	at := figureEvent(now, "").Timestamp
	// Replace at test time through the command's clock.
	old := statusFiguresNow
	t.Cleanup(func() { statusFiguresNow = old })
	statusFiguresNow = func() time.Time { return at }
}

func recordFiguresState(t *testing.T, repo *storage.FilesystemRepository, done ...string) {
	t.Helper()
	state := planning.NewExecutionState("fixture")
	for _, id := range done {
		unrelated := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		state.TaskStates[id] = planning.TaskResult{Status: planning.StatusDone, StartedAt: &unrelated, CompletedAt: &unrelated}
	}
	if err := repo.SaveState(state); err != nil {
		t.Fatal(err)
	}
}

func recordFigureEvents(t *testing.T, repo *storage.FilesystemRepository, events ...domain.Event) {
	t.Helper()
	path, err := repo.ResolvePath(storage.EventsFile)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	}()
	enc := json.NewEncoder(f)
	for _, e := range events {
		if err := enc.Encode(e); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStatusFiguresGolden(t *testing.T) {
	want, err := os.ReadFile(filepath.Join("testdata", "status-figures.golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	repo := figureFixture(t, "2027-01-15T17:00:00Z",
		planning.Task{ID: "task-part", DependsOn: []string{"task-main"}},
		planning.Task{ID: "task-old"},
		planning.Task{ID: "task-main"},
		planning.Task{ID: "task-stopped", Triage: &planning.Triage{Status: planning.TriageCanceled}},
	)
	recordFiguresState(t, repo, "task-main", "task-old")
	const project, milestone = "project-37c3a9c1", "milestone-b37a0001"
	projects := planning.NewProjectCatalog()
	projects.Projects[project] = planning.Project{Name: "Release", Status: "completed", Target: "2027-01-10"}
	projects.Milestones[milestone] = planning.Milestone{Project: project, Name: "Review", Order: 2}
	for _, id := range []string{"task-main", "task-part", "task-stopped", "task-deleted"} {
		projects.Tasks[id] = planning.Assignment{Project: project, Milestone: milestone}
	}
	if err := repo.SaveProjects(projects); err != nil {
		t.Fatal(err)
	}
	completion := figureEvent("2027-01-06T15:42:00Z", "task.completed", "task_id", "task-main")
	completion.ID = "completion"
	projectComplete := figureEvent("2027-01-07T10:00:00Z", "project.edited", "project_id", project)
	projectComplete.Metadata["after"] = map[string]any{"status": "completed"}
	projectComplete.Metadata["before"] = map[string]any{"status": "in_progress"}
	recordFigureEvents(t, repo,
		figureCreation("2027-01-04T08:00:00Z", "task-main", "task-stopped", "task-deleted"),
		figureEvent("2027-01-05T08:12:00Z", "task.transition", "task_id", "task-main", "event", "start"),
		completion, completion,
		figureEvent("2027-01-06T16:00:00Z", "task.completed", "task_id", "task-deleted"),
		projectComplete,
		figureCreation("2027-01-11T09:00:00Z", "task-part"),
		figureEvent("2027-01-12T09:00:00Z", "task.future", "task_id", "task-old", "status", "done"),
	)
	_, got := figuresCLI(t, "--since", "2027-01-04", "--by", "week")
	if got != string(want) {
		t.Fatalf("figures differ from golden file\n%s", got)
	}
}

func TestStatusFiguresCalendar(t *testing.T) {
	for _, tc := range []struct {
		name, zone, now, since, by, first, second string
		want                                      []string
		added                                     []float64
	}{
		{"year and empty week", "Europe/Berlin", "2027-01-12T12:00:00Z", "2026-12-30", "week", "2027-01-03T22:59:59Z", "2027-01-10T23:00:00Z",
			[]string{"2026-12-28", "2027-01-04", "2027-01-11"}, []float64{1, 0, 1}},
		{"short day", "Europe/Berlin", "2027-03-29T12:00:00Z", "2027-03-27", "day", "2027-03-27T23:00:00Z", "2027-03-28T22:00:00Z",
			[]string{"2027-03-27", "2027-03-28", "2027-03-29"}, []float64{0, 1, 1}},
		{"long day", "Europe/Berlin", "2027-11-01T12:00:00Z", "2027-10-31", "day", "2027-10-31T22:59:59Z", "2027-10-31T23:00:00Z",
			[]string{"2027-10-31", "2027-11-01"}, []float64{1, 1}},
		{"midnight clock change", "America/Sao_Paulo", "2018-11-05T12:00:00Z", "2018-11-04", "day", "2018-11-04T03:00:00Z", "2018-11-05T02:00:00Z",
			[]string{"2018-11-04", "2018-11-05"}, []float64{1, 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := figureFixture(t, tc.now, planning.Task{ID: "task-a"}, planning.Task{ID: "task-b"})
			t.Setenv("TZ", tc.zone)
			recordFigureEvents(t, repo, figureCreation(tc.first, "task-a"), figureCreation(tc.second, "task-b"))
			out, _ := figuresCLI(t, "--since", tc.since, "--by", tc.by)
			period := out["period"].(map[string]any)
			var dates []string
			var added []float64
			for _, b := range period["buckets"].([]any) {
				bucket := b.(map[string]any)
				dates = append(dates, bucket["from"].(string))
				added = append(added, bucket["added"].(float64))
			}
			if !reflect.DeepEqual(dates, tc.want) || !reflect.DeepEqual(added, tc.added) {
				t.Fatalf("buckets = %v added %v, want %v added %v", dates, added, tc.want, tc.added)
			}
		})
	}
}

func TestStatusFiguresTimeZone(t *testing.T) {
	for _, tc := range []struct {
		zone, asOf, created, week string
	}{
		{"America/New_York", "2027-01-03T21:00:00-05:00", "2027-01-03T17:00:00-05:00", "2026-12-28"},
		{"Asia/Kolkata", "2027-01-04T07:30:00+05:30", "2027-01-04T03:30:00+05:30", "2027-01-04"},
		{"+05:45", "2027-01-04T07:45:00+05:45", "2027-01-04T03:45:00+05:45", "2027-01-04"},
	} {
		t.Run(tc.zone, func(t *testing.T) {
			repo := figureFixture(t, "2027-01-04T02:00:00Z", planning.Task{ID: "task-a"})
			t.Setenv("TZ", tc.zone)
			recordFigureEvents(t, repo, figureCreation("2027-01-03T22:00:00Z", "task-a"))
			out, raw := figuresCLI(t)
			task := out["tasks"].([]any)[0].(map[string]any)
			buckets := out["period"].(map[string]any)["buckets"].([]any)
			if out["time_zone"] != tc.zone || out["as_of"] != tc.asOf || task["created"] != tc.created ||
				len(buckets) != 1 || buckets[0].(map[string]any)["from"] != tc.week {
				t.Fatalf("unexpected figures for TZ=%s:\n%s", tc.zone, raw)
			}
		})
	}
}

func TestStatusFiguresRejectsUnknownTimeZone(t *testing.T) {
	figureFixture(t, "2027-01-15T17:00:00Z")
	for _, zone := range []string{"No/Such_Zone", "Local", "+25:00"} {
		t.Setenv("TZ", zone)
		out, err := roady(t, "status", "--figures", "--json")
		if err == nil || !strings.Contains(err.Error(), "TZ") || !strings.Contains(err.Error(), zone) || out != "" {
			t.Errorf("TZ=%s: want an error naming the zone, got output %q and error %v", zone, out, err)
		}
	}
}

func TestStatusFiguresLocalZoneFile(t *testing.T) {
	repo := figureFixture(t, "2027-01-04T02:00:00Z", planning.Task{ID: "task-a"})
	recordFigureEvents(t, repo, figureCreation("2027-01-03T22:00:00Z", "task-a"))
	dir := t.TempDir()
	zoneFile := filepath.Join(dir, "zoneinfo", "Region", "City")
	if err := os.MkdirAll(filepath.Dir(zoneFile), 0700); err != nil {
		t.Fatal(err)
	}
	// A TZif file with one fixed transition type and no transitions.
	data := make([]byte, 54)
	copy(data, "TZif")
	binary.BigEndian.PutUint32(data[36:], 1) // transition types
	binary.BigEndian.PutUint32(data[40:], 4) // abbreviation bytes
	binary.BigEndian.PutUint32(data[44:], 3600)
	copy(data[50:], "SMP\x00")
	if err := os.WriteFile(zoneFile, data, 0600); err != nil {
		t.Fatal(err)
	}

	t.Run("system link", func(t *testing.T) {
		link := filepath.Join(dir, "localtime")
		if err := os.Symlink(filepath.Join("zoneinfo", "Region", "City"), link); err != nil {
			t.Fatal(err)
		}
		t.Setenv("TZ", "")
		if err := os.Unsetenv("TZ"); err != nil {
			t.Fatal(err)
		}
		loc, err := loadFiguresZone(link)
		if err != nil || loc.String() != "Region/City" || statusFiguresNow().In(loc).Format("-07:00") != "+01:00" {
			t.Fatalf("system zone = %v, %v", loc, err)
		}
	})
	t.Run("unnamed zone file", func(t *testing.T) {
		t.Setenv("TZ", zoneFile)
		out, raw := figuresCLI(t)
		if out["time_zone"] != "+01:00" || out["as_of"] != "2027-01-04T03:00:00+01:00" {
			t.Fatalf("unexpected figures for unnamed zone:\n%s", raw)
		}
	})
}

func TestStatusFiguresLifecycleAndPace(t *testing.T) {
	tasks := []planning.Task{{ID: "task-reopened"}, {ID: "task-returned"}, {ID: "task-no-new-completion"}}
	done := []string{"task-no-new-completion"}
	var events []domain.Event
	at := func(hour int) string { return fmt.Sprintf("2027-01-04T%02d:00:00Z", hour) }
	for i := 1; i <= 10; i++ {
		id := fmt.Sprintf("task-%02d", i)
		tasks = append(tasks, planning.Task{ID: id})
		done = append(done, id)
		events = append(events, figureEvent(at(0), "task.started", "task_id", id),
			figureEvent(at(i), "task.completed", "task_id", id))
	}
	events = append(events,
		figureEvent(at(2), "task.completed", "task_id", "task-10"),
		figureEvent(at(1), "task.transition", "task_id", "task-10", "event", "reopen"),
		figureEvent(at(3), "task.transition", "task_id", "task-10", "event", "reopen"),
		figureEvent(at(4), "task.started", "task_id", "task-10"),
		figureEvent(at(2), "task.completed", "task_id", "task-reopened"),
		figureEvent(at(3), "task.transition", "task_id", "task-reopened", "event", "reopen"),
		figureEvent(at(1), "task.started", "task_id", "task-returned"),
		figureEvent(at(2), "task.transition", "task_id", "task-returned", "event", "submit"),
		figureEvent(at(3), "task.transition", "task_id", "task-returned", "event", "return"),
		figureEvent(at(2), "task.completed", "task_id", "task-no-new-completion"),
		figureEvent(at(3), "task.transition", "task_id", "task-no-new-completion", "event", "reopen"),
	)
	repo := figureFixture(t, at(20), tasks...)
	recordFiguresState(t, repo, done...)
	recordFigureEvents(t, repo, events...)
	out, _ := figuresCLI(t, "--by", "day")
	pace := out["start_to_done"].(map[string]any)
	if pace["tasks"] != float64(10) || pace["median_hours"] != 5.5 || pace["slowest_tenth_hours"] != float64(10) {
		t.Fatalf("pace = %v", pace)
	}
	bucket := out["period"].(map[string]any)["buckets"].([]any)[0].(map[string]any)
	if bucket["done"] != float64(10) {
		t.Fatalf("bucket = %v", bucket)
	}
	for _, item := range out["tasks"].([]any) {
		task := item.(map[string]any)
		switch task["id"] {
		case "task-reopened", "task-returned", "task-no-new-completion":
			if task["done"] != nil {
				t.Errorf("stale completion: %v", task)
			}
		case "task-10":
			if task["done"] != "2027-01-04T11:00:00+01:00" || task["started"] != "2027-01-04T01:00:00+01:00" {
				t.Errorf("task-10 = %v", task)
			}
		}
	}
}

func TestStatusFiguresManyEvents(t *testing.T) {
	const n = 10_000
	tasks := make([]planning.Task, n)
	done := make([]string, n)
	events := make([]domain.Event, 0, 2*n)
	for i := range tasks {
		id := fmt.Sprintf("task-%05d", i)
		tasks[i].ID = id
		done[i] = id
		events = append(events,
			figureEvent("2027-01-05T08:00:00Z", "task.started", "task_id", id),
			figureEvent("2027-01-05T10:00:00Z", "task.completed", "task_id", id))
	}
	repo := figureFixture(t, "2027-01-05T12:00:00Z", tasks...)
	recordFiguresState(t, repo, done...)
	recordFigureEvents(t, repo, events...)
	// Decode through the real command without the small pipe in runRoady.
	resetFlags(RootCmd)
	t.Cleanup(func() { resetFlags(RootCmd) })
	var stdout strings.Builder
	RootCmd.SetOut(&stdout)
	t.Cleanup(func() { RootCmd.SetOut(nil) })
	RootCmd.SetArgs([]string{"status", "--figures", "--json"})
	if err := RootCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Pace struct {
			Tasks  int     `json:"tasks"`
			Median float64 `json:"median_hours"`
		} `json:"start_to_done"`
	}
	if err := json.Unmarshal([]byte(stdout.String()), &out); err != nil || out.Pace.Tasks != n || out.Pace.Median != 2 {
		t.Fatalf("pace = %+v, decode error = %v", out.Pace, err)
	}
}

func TestStatusFiguresBrokenLog(t *testing.T) {
	repo := figureFixture(t, "2027-01-15T17:00:00Z")
	path := filepath.Join(repo.ProjectBase(), storage.EventsFile)
	if err := os.WriteFile(path, []byte("\n{broken\n"), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := roady(t, "status", "--figures", "--json")
	if err == nil || !strings.Contains(err.Error(), "unmarshal event") || !strings.Contains(err.Error(), "line 2") || out != "" {
		t.Fatalf("figures on broken log = %q, %v", out, err)
	}
}

func TestStatusFiguresRequiresNamedPrivateTasks(t *testing.T) {
	dir := privateProject(t)
	fixFiguresClock(t, "2027-01-15T17:00:00Z")
	figuresGit(t, dir, "config", "remote.origin.url", "https://example.test/project")
	id := newPrivate(t, "Hidden task")
	other := newPrivate(t, "Another hidden task", "--after", id)
	pointer := filepath.Join(dir, ".git", storage.SharedStateDir, storage.RoadyDir, "private")
	if err := os.Remove(pointer); err != nil {
		t.Fatal(err)
	}
	before := snapshotTree(t, dir, os.Getenv("XDG_DATA_HOME"))
	out, raw := figuresCLI(t)
	if out["private_included"] != false || len(out["tasks"].([]any)) != 0 || strings.Contains(raw, "private_left_out") {
		t.Fatalf("default figures mention private work: %s", raw)
	}
	out, raw = figuresCLI(t, "--private-task", other)
	tasks := out["tasks"].([]any)
	if out["private_included"] != true || len(tasks) != 1 || tasks[0].(map[string]any)["id"] != other || strings.Contains(raw, id) {
		t.Fatalf("figures should include only the requested private task: %s", raw)
	}
	if after := snapshotTree(t, dir, os.Getenv("XDG_DATA_HOME")); !reflect.DeepEqual(before, after) {
		t.Fatal("reading figures changed files")
	}
	if _, err := roady(t, "status", "--figures", "--json", "--private"); err == nil || !strings.Contains(err.Error(), "--private-task") {
		t.Fatalf("figures with bulk private option: %v", err)
	}
}

func snapshotTree(t *testing.T, roots ...string) map[string]string {
	t.Helper()
	got := map[string]string{}
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				got[path] = "directory"
				return nil
			}
			data, err := os.ReadFile(path)
			got[path] = string(data)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return got
}

func TestStatusFiguresGitAndFilters(t *testing.T) {
	dir, cleanup := withPlainTempDir(t)
	t.Cleanup(cleanup)
	t.Setenv("ROADY_WORKSPACE", "")
	fixFiguresClock(t, "2027-01-15T17:00:00Z")
	repo := storage.NewFilesystemRepository(dir)
	figuresGit(t, dir, "init", "-q")
	empty, _ := figuresCLI(t)
	if empty["commit"] != nil || empty["uncommitted"] != false || empty["private_included"] != false {
		t.Fatalf("figures without a commit: %v", empty)
	}
	figuresGit(t, dir, "-c", "user.name=Tester", "-c", "user.email=test@example.test", "commit", "-qm", "start", "--allow-empty")
	run := func(args ...string) string {
		t.Helper()
		out, err := roady(t, args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return out
	}
	run("init", "sample")
	project := projectIDFromText(t, run("project", "add", "Release", "--status", "planned"), "project")
	run("add", "Keep", "--project", project, "--label", "fix", "--create-labels")
	run("add", "Skip", "--project", project)
	run("add", "Elsewhere", "--label", "fix")
	before := snapshotTree(t, repo.Root())
	out, raw := figuresCLI(t, "--project", project, "--label", "fix", "--status", "triage")
	if out["commit"] != figuresGit(t, dir, "rev-parse", "--short=7", "HEAD") || out["uncommitted"] != true ||
		len(out["projects"].([]any)) != 1 || len(out["tasks"].([]any)) != 1 || !strings.Contains(raw, "task-keep") {
		t.Fatalf("unexpected filtered figures: %s", raw)
	}
	if after := snapshotTree(t, repo.Root()); !reflect.DeepEqual(before, after) {
		t.Fatal("reading figures changed the worktree")
	}
	figuresGit(t, dir, "add", ".roady")
	staged, _ := figuresCLI(t)
	if staged["uncommitted"] != true {
		t.Fatalf("staged .roady files should be reported as uncommitted: %v", staged)
	}
	figuresGit(t, dir, "-c", "user.name=Tester", "-c", "user.email=test@example.test", "commit", "-qm", "record")
	if err := os.WriteFile(filepath.Join(dir, "outside.txt"), []byte("outside .roady"), 0600); err != nil {
		t.Fatal(err)
	}
	clean, _ := figuresCLI(t)
	if clean["uncommitted"] != false {
		t.Fatalf("figures should report only changes in .roady: %v", clean)
	}
}

func figuresGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestStatusFiguresFlags(t *testing.T) {
	figureFixture(t, "2027-01-15T17:00:00Z")
	for _, tc := range []struct {
		flags []string
		want  string
	}{
		{[]string{"--figures"}, "--json"},
		{[]string{"--json", "--since", "2027-01-04"}, "--figures"},
		{[]string{"--figures", "--json", "--by", "month"}, "day or week"},
		{[]string{"--figures", "--json", "--since", "2027-02-31"}, "YYYY-MM-DD"},
		{[]string{"--figures", "--json", "--since", "2027-01-16"}, "future"},
		{[]string{"--figures", "--json", "--private-task", "task-public"}, "private task ID"},
		{[]string{"--figures", "--json", "--project", "project-ffffffff"}, "no project"},
	} {
		t.Run(strings.Join(tc.flags, " "), func(t *testing.T) {
			_, err := roady(t, append([]string{"status"}, tc.flags...)...)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestStatusFiguresDoesNotCreditWorkFromBeforeRecreation(t *testing.T) {
	repo := figureFixture(t, "2027-01-15T17:00:00Z", planning.Task{ID: "task-reused"})
	recordFiguresState(t, repo, "task-reused")
	recordFigureEvents(t, repo,
		figureCreation("2027-01-12T08:00:00Z", "task-reused"),
		figureCreation("2027-01-01T08:00:00Z", "task-reused"),
		figureEvent("2027-01-02T08:00:00Z", "task.started", "task_id", "task-reused"),
		figureEvent("2027-01-03T08:00:00Z", "task.completed", "task_id", "task-reused"),
	)
	out, raw := figuresCLI(t)
	task := out["tasks"].([]any)[0].(map[string]any)
	if task["created"] != "2027-01-12T09:00:00+01:00" || task["done"] != nil || task["started"] != nil {
		t.Fatalf("figures credit work from a previous task: %s", raw)
	}
}

func TestStatusFiguresSplitUsesCurrentAssignments(t *testing.T) {
	_, cleanup := withPlainTempDir(t)
	t.Cleanup(cleanup)
	t.Setenv("ROADY_WORKSPACE", "")
	fixFiguresClock(t, "2027-01-15T17:00:00Z")
	run := func(args ...string) string {
		t.Helper()
		out, err := roady(t, args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return out
	}
	run("init", "sample")
	project := projectIDFromText(t, run("project", "add", "Release", "--status", "planned"), "project")
	milestone := projectIDFromText(t, run("project", "milestone", "add", project, "Review", "--order", "1"), "milestone")
	run("add", "Original", "--milestone", milestone)
	run("split", "task-original", "Check", "Describe", "--sequential")
	out, raw := figuresCLI(t, "--project", project)
	tasks := out["tasks"].([]any)
	if len(tasks) != 3 {
		t.Fatalf("want the original and both parts: %s", raw)
	}
	for _, item := range tasks {
		task := item.(map[string]any)
		if task["milestone"] != milestone || task["project"] != project || task["done"] != nil {
			t.Fatalf("unexpected split task: %v", task)
		}
	}
}

func TestStatusFiguresSkipsUnknownEventsWithoutState(t *testing.T) {
	repo := figureFixture(t, "2027-01-15T17:00:00Z", planning.Task{ID: "task-a"})
	recordFigureEvents(t, repo, figureEvent("2027-01-15T08:00:00Z", "task.future", "task_id", "task-a"))
	out, _ := figuresCLI(t)
	if got := out["tasks"].([]any)[0].(map[string]any)["status"]; got != "todo" {
		t.Fatalf("status = %v, want todo", got)
	}
}

// The task that is left out has the work; the selected one waits for it.
func TestStatusFiguresFilterDoesNotHideALostState(t *testing.T) {
	repo := figureFixture(t, "2027-01-15T17:00:00Z",
		planning.Task{ID: "task-first"},
		planning.Task{ID: "task-second", Labels: []string{"shown"}, DependsOn: []string{"task-first"}})
	recordFigureEvents(t, repo, figureEvent("2027-01-14T08:00:00Z", "task.completed", "task_id", "task-first"))
	if out, err := roady(t, "status", "--figures", "--json", "--label", "shown"); err == nil {
		t.Fatalf("the state is lost, but figures say:\n%s", out)
	}
}

func TestStatusFiguresCountWorkOfAFastClockForALostState(t *testing.T) {
	repo := figureFixture(t, "2027-01-15T17:00:00Z", planning.Task{ID: "task-a"})
	recordFigureEvents(t, repo, figureEvent("2027-01-15T18:00:00Z", "task.completed", "task_id", "task-a"))
	if out, err := roady(t, "status", "--figures", "--json"); err == nil {
		t.Fatalf("the state is lost, but figures say:\n%s", out)
	}
}
