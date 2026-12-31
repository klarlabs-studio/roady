package application

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// A task finished in a linked worktree is in the shared state and not in this
// checkout's log. That is unknown, not "nothing done", although the log's
// newest entry is older than the completion.
func TestInitiativeFactsDoNotCallAnUnloggedCompletionNone(t *testing.T) {
	added := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	completed, now := added.Add(time.Hour), added.Add(2*time.Hour)
	const project = "project-0000000a"
	catalog := planning.NewProjectCatalog()
	catalog.Projects[project] = planning.Project{Name: "P", Status: "planned"}
	catalog.Tasks["task-a"] = planning.Assignment{Project: project}
	state := planning.NewExecutionState("p")
	state.TaskStates["task-a"] = planning.TaskResult{Status: planning.StatusDone, CompletedAt: &completed}
	m := memberRead{
		stored: planning.InitiativeProject{Project: project, Added: added},
		co:     struct{ Checkout }{},
		plan:   &planning.Plan{Tasks: []planning.Task{{ID: "task-a"}}},
		c:      catalog,
		events: []domain.Event{{ID: "1", Action: "project.task_assigned", Timestamp: added.Add(time.Second)}},
		state:  state,
	}
	facts, err := initiativeFacts(planning.Initiative{}, m, now)
	if err != nil {
		t.Fatal(err)
	}
	if facts.Done != nil {
		t.Errorf("done = %v, want unknown", facts.Done)
	}
	if !slicesHasField(facts.Unknown, "done") {
		t.Errorf("unknown = %v", facts.Unknown)
	}
	if facts.Until == nil || !facts.Until.Equal(added.Add(time.Second)) {
		t.Errorf("the window still ends with the newest entry: %v", facts.Until)
	}
}

func slicesHasField(all []planning.FactUnknown, field string) bool {
	for _, u := range all {
		if u.Field == field {
			return true
		}
	}
	return false
}

// memoryStore keeps initiatives as the file does: a change that fails leaves
// them as they were.
type memoryStore struct{ all *planning.Initiatives }

func (s *memoryStore) Load() (*planning.Initiatives, error) {
	raw, err := json.Marshal(s.all.Initiatives)
	if err != nil {
		return nil, err
	}
	out := planning.NewInitiatives()
	return out, json.Unmarshal(raw, &out.Initiatives)
}

func (s *memoryStore) Change(change func(*planning.Initiatives) error) error {
	all, err := s.Load()
	if err != nil {
		return err
	}
	if err := change(all); err != nil {
		return err
	}
	s.all = all
	return nil
}

// oneTaskDone is a checkout with a project whose only task was finished at.
type oneTaskDone struct {
	Checkout
	at time.Time
}

const doneProject = "project-0000000a"

func (c oneTaskDone) Root() string   { return "/repo" }
func (c oneTaskDone) Remote() string { return "" }
func (c oneTaskDone) Main() string   { return "" }
func (c oneTaskDone) LoadProjects() (*planning.ProjectCatalog, error) {
	out := planning.NewProjectCatalog()
	out.Projects[doneProject] = planning.Project{Name: "P", Status: "planned"}
	out.Tasks["task-a"] = planning.Assignment{Project: doneProject}
	return out, nil
}
func (c oneTaskDone) LoadPlan() (*planning.Plan, error) {
	return &planning.Plan{Tasks: []planning.Task{{ID: "task-a"}}}, nil
}
func (c oneTaskDone) LoadEventsStrict() ([]domain.Event, error) {
	return []domain.Event{
		{ID: "1", Action: "project.task_assigned", Timestamp: c.at.Add(-time.Minute)},
		{ID: "2", Action: "task.transition", Timestamp: c.at, Metadata: map[string]any{"task_id": "task-a", "event": "complete"}},
	}, nil
}
func (c oneTaskDone) LoadState() (*planning.ExecutionState, error) {
	out := planning.NewExecutionState("p")
	out.TaskStates["task-a"] = planning.TaskResult{Status: planning.StatusDone, CompletedAt: &c.at}
	return out, nil
}

// postService reads oneTaskDone; during runs on every read, as another process
// would while this one reads.
func postService(t *testing.T, during func(*memoryStore)) (*InitiativeService, *memoryStore) {
	t.Helper()
	added := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	store := &memoryStore{planning.NewInitiatives()}
	store.all.Initiatives["initiative-0000000a"] = planning.Initiative{
		Name: "I", Status: "active", Added: added,
		Projects: []planning.InitiativeProject{{Project: doneProject, Path: "/repo", Added: added}},
	}
	read := func(string) (Checkout, error) {
		during(store)
		return oneTaskDone{at: added.Add(time.Hour)}, nil
	}
	return NewInitiativeService(store, read, "/repo", "me"), store
}

// postedElsewhere is an update another process wrote, which saw everything up
// to until.
func postedElsewhere(store *memoryStore, until time.Time) {
	i := store.all.Initiatives["initiative-0000000a"]
	i.Updates = append(i.Updates, planning.InitiativeUpdate{
		Health: "on_track", Text: "other", At: until,
		Projects: []planning.InitiativeProjectFacts{{Project: doneProject, Since: &until, Until: &until, Done: []string{"task-a"}}},
	})
	store.all.Initiatives["initiative-0000000a"] = i
}

// Of two posts at once, the second to be written starts where the first ended.
func TestInitiativePostsAtOnceReportNoTaskTwice(t *testing.T) {
	once := false
	svc, store := postService(t, func(s *memoryStore) {
		if !once {
			once = true
			postedElsewhere(s, time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC))
		}
	})
	u, err := svc.PostUpdate("initiative-0000000a", "on-track", "mine")
	if err != nil {
		t.Fatal(err)
	}
	if done := u.Projects[0].Done; len(done) != 0 {
		t.Errorf("reported again: %v", done)
	}
	if n := len(store.all.Initiatives["initiative-0000000a"].Updates); n != 2 {
		t.Errorf("updates = %d", n)
	}
}

func TestInitiativePostGivesUpWhenOthersKeepComing(t *testing.T) {
	others := 0
	svc, store := postService(t, func(s *memoryStore) {
		others++
		postedElsewhere(s, time.Date(2026, 12, 1, 10, others, 0, 0, time.UTC))
	})
	_, err := svc.PostUpdate("initiative-0000000a", "on-track", "mine")
	if err == nil || !strings.Contains(err.Error(), "nothing was written") {
		t.Fatalf("err = %v", err)
	}
	for _, u := range store.all.Initiatives["initiative-0000000a"].Updates {
		if u.Text == "mine" {
			t.Error("written after all")
		}
	}
}

// failingAfter lets the first changes through and fails the later ones.
type failingAfter struct {
	*memoryStore
	left int
}

func (s *failingAfter) Change(change func(*planning.Initiatives) error) error {
	if s.left == 0 {
		return errors.New("the disk is full")
	}
	s.left--
	return s.memoryStore.Change(change)
}

// The update is stored before where the projects were found is. A post that
// failed then would be posted again, and be there twice.
func TestInitiativePostSucceedsOnceTheUpdateIsStored(t *testing.T) {
	svc, store := postService(t, func(*memoryStore) {})
	svc.store = &failingAfter{store, 1}
	var warned []string
	svc.Warn = func(message string) { warned = append(warned, message) }
	u, err := svc.PostUpdate("initiative-0000000a", "on-track", "mine")
	if err != nil || u.Text != "mine" {
		t.Fatalf("u = %+v, %v", u, err)
	}
	if n := len(store.all.Initiatives["initiative-0000000a"].Updates); n != 1 {
		t.Errorf("updates = %d", n)
	}
	if len(warned) != 1 || !strings.Contains(warned[0], "the disk is full") {
		t.Errorf("warned = %q", warned)
	}
}

// A data directory can be readable and not writable, as in a sandbox.
func TestInitiativesAreReadWhenNothingCanBeWritten(t *testing.T) {
	svc, store := postService(t, func(*memoryStore) {})
	svc.store = &failingAfter{store, 0}
	warned := 0
	svc.Warn = func(string) { warned++ }
	if list, err := svc.List(); err != nil || len(list) != 1 {
		t.Errorf("list = %+v, %v", list, err)
	}
	if view, err := svc.Show("initiative-0000000a"); err != nil || view.ID != "initiative-0000000a" {
		t.Errorf("show = %+v, %v", view, err)
	}
	if warned != 2 {
		t.Errorf("warned %d times", warned)
	}
}
