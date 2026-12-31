package application

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

type FiguresOptions struct {
	Now        time.Time
	Since      *time.Time // Calendar date represented at UTC midnight.
	By         string
	Project    *string
	Labels     []string
	Statuses   planning.StatusFilter
	PrivateIDs []string
	Commit     *string
	Dirty      *bool
}

type FigureTaskRepository interface {
	LoadPlan() (*planning.Plan, error)
	LoadEventsStrict() ([]domain.Event, error)
	LoadStateWithWorkCount(int) (*planning.ExecutionState, error)
}

type FiguresRepository interface {
	FigureTaskRepository
	LoadProjects() (*planning.ProjectCatalog, error)
	Root() string
}

type Figures struct {
	Format          int             `json:"format"`
	AsOf            time.Time       `json:"as_of"`
	TimeZone        string          `json:"time_zone"`
	Commit          *string         `json:"commit"`
	Uncommitted     *bool           `json:"uncommitted"`
	PrivateIncluded bool            `json:"private_included"`
	Projects        []FigureProject `json:"projects"`
	Tasks           []FigureTask    `json:"tasks"`
	Period          FigurePeriod    `json:"period"`
	StartToDone     FigurePace      `json:"start_to_done"`
	// Initiatives are those asked for by id, and null without one.
	Initiatives []FigureInitiative `json:"initiatives"`
	Unknown     []FigureUnknown    `json:"unknown"`
	// TasksLeftOut and Hint are set only by LimitTasks.
	TasksLeftOut int    `json:"tasks_left_out,omitempty"`
	Hint         string `json:"hint,omitempty"`
}

type FigureUnknown struct {
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

type FigureProject struct {
	ID             string                 `json:"id"`
	Name           string                 `json:"name"`
	Status         planning.ProjectStatus `json:"status"`
	Start          *string                `json:"start"`
	Target         *string                `json:"target"`
	FirstStarted   *time.Time             `json:"first_started"`
	Completed      *time.Time             `json:"completed"`
	Tasks          figureCounts           `json:"tasks"`
	Milestones     []FigureMilestone      `json:"milestones"`
	Update         *ProjectUpdate         `json:"update"`
	UpdateAgeHours *float64               `json:"update_age_hours"`
}

type FigureMilestone struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	Order        int          `json:"order"`
	Status       *string      `json:"status"`
	Start        *string      `json:"start"`
	Target       *string      `json:"target"`
	FirstStarted *time.Time   `json:"first_started"`
	Completed    *time.Time   `json:"completed"`
	Tasks        figureCounts `json:"tasks"`
}

type FigureTask struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// ImportedFrom is the issue the title is from.
	ImportedFrom string               `json:"imported_from,omitempty"`
	Project      *string              `json:"project"`
	Milestone    *string              `json:"milestone"`
	Status       planning.BoardStatus `json:"status"`
	Created      *time.Time           `json:"created"`
	Started      *time.Time           `json:"started"`
	Done         *time.Time           `json:"done"`
	DependsOn    []string             `json:"depends_on"`
	*FigureOpenAge
}

type FigureOpenAge struct {
	AgeHours *float64 `json:"age_hours"`
}

type figureCounts map[planning.BoardStatus]int

type figureGroup struct {
	counts figureCounts
	first  time.Time
}

func (g *figureGroup) add(status planning.BoardStatus, start *time.Time) {
	g.counts[status]++
	if status != planning.BoardCanceled && start != nil {
		keepEarliest(&g.first, *start)
	}
}

func newFigureCounts() figureCounts {
	counts := figureCounts{}
	for _, status := range planning.BoardStatuses() {
		counts[status] = 0
	}
	return counts
}

func figureGroupAt(groups map[string]*figureGroup, key string) *figureGroup {
	group := groups[key]
	if group == nil {
		group = &figureGroup{counts: newFigureCounts()}
		groups[key] = group
	}
	return group
}

type figureSelection struct {
	tasks []planning.Task
	board *planning.Board
}

func selectFigureTasks(plan *planning.Plan, catalog *planning.ProjectCatalog, opts FiguresOptions, labels planning.LabelFilter, private bool) ([]planning.Task, error) {
	var out []planning.Task
	seen := map[string]bool{}
	named := make(map[string]bool, len(opts.PrivateIDs))
	for _, id := range opts.PrivateIDs {
		named[id] = false
	}
	for _, task := range orEmptyPlan(plan).Tasks {
		if seen[task.ID] {
			continue
		}
		seen[task.ID] = true
		_, requested := named[task.ID]
		if private {
			if !requested {
				continue
			}
			named[task.ID] = true
		} else if planning.RefusePrivateText(task.ID) != nil {
			continue
		}
		if (opts.Project != nil && catalog.Tasks[task.ID].Project != *opts.Project) || !labels.Match(task.Labels) {
			continue
		}
		out = append(out, task)
	}
	if private {
		for _, id := range opts.PrivateIDs {
			if !named[id] {
				return nil, fmt.Errorf("no private task %q in this repository", id)
			}
		}
	}
	return out, nil
}

func readFigureTasks(repo FigureTaskRepository, catalog *planning.ProjectCatalog, opts FiguresOptions, labels planning.LabelFilter, plan *planning.Plan, private bool) (figureSelection, figureHistory, error) {
	tasks, err := selectFigureTasks(plan, catalog, opts, labels, private)
	if err != nil {
		return figureSelection{}, figureHistory{}, err
	}
	events, err := repo.LoadEventsStrict()
	if err != nil {
		return figureSelection{}, figureHistory{}, err
	}
	history := readFigureHistory(events, tasks, plan, catalog, opts.Now)
	history.updates = projectUpdates(slices.Clone(events))
	state, err := repo.LoadStateWithWorkCount(history.taskEvents)
	if err != nil {
		return figureSelection{}, figureHistory{}, err
	}
	board := planning.NewBoard(plan, state)
	if opts.Statuses.Active() {
		tasks = slices.DeleteFunc(tasks, func(t planning.Task) bool { return !opts.Statuses.Match(board.View(t)) })
	}
	return figureSelection{tasks: tasks, board: board}, history, nil
}

// ReadFigures combines the current plan and catalog with dates from the audit
// log. The sources are read without taking an intent or execution lock.
func ReadFigures(repo FiguresRepository, private FigureTaskRepository, opts FiguresOptions) (Figures, error) {
	catalog, err := repo.LoadProjects()
	if err != nil {
		return Figures{}, err
	}
	if err := checkProjectFilters(catalog, opts.Project, nil); err != nil {
		return Figures{}, err
	}
	plan, err := repo.LoadPlan()
	if err != nil {
		return Figures{}, err
	}
	labels, err := plan.LabelFilter(opts.Labels, nil)
	if err != nil {
		return Figures{}, err
	}
	selection, history, err := readFigureTasks(repo, catalog, opts, labels, plan, false)
	if err != nil {
		return Figures{}, err
	}
	out := newFigures(opts)
	groups := map[string]*figureGroup{}
	out.addTasks(selection, history, catalog, groups, nil)
	out.addProjects(catalog, history, groups, opts.Project)
	if len(opts.PrivateIDs) > 0 {
		if private == nil {
			return Figures{}, fmt.Errorf("no private tasks in this repository")
		}
		plan, err := private.LoadPlan()
		if err != nil {
			return Figures{}, fmt.Errorf("read the private plan: %w", err)
		}
		noProjects := planning.NewProjectCatalog()
		selection, history, err := readFigureTasks(private, noProjects, opts, labels, plan, true)
		if err != nil {
			return Figures{}, fmt.Errorf("read private figures: %w", err)
		}
		out.PrivateIncluded = len(selection.tasks) > 0
		out.addTasks(selection, history, noProjects, nil, opts.PrivateIDs)
	}
	out.finish(opts)
	return out, nil
}

func newFigures(opts FiguresOptions) Figures {
	zone := opts.Now.Location().String()
	if zone == "" || zone == "Local" {
		zone = opts.Now.Format("-07:00")
	}
	out := Figures{
		Format: 1, AsOf: opts.Now, TimeZone: zone, Commit: opts.Commit, Uncommitted: opts.Dirty,
		Projects: []FigureProject{}, Tasks: []FigureTask{}, Unknown: []FigureUnknown{},
	}
	out.unknown("initiatives", "none asked for by id")
	switch {
	case opts.Dirty == nil:
		out.unknown("commit", "no Git repository")
		out.unknown("uncommitted", "no Git repository")
	case opts.Commit == nil:
		out.unknown("commit", "no commit yet")
	}
	return out
}

// AddInitiatives puts in the initiatives that were asked for.
func (f *Figures) AddInitiatives(all []FigureInitiative) {
	f.Initiatives = all
	f.Unknown = slices.DeleteFunc(f.Unknown, func(u FigureUnknown) bool { return u.Field == "initiatives" })
}

// LimitTasks keeps at most limit tasks in the whole answer, those named in keep
// first, and says how many were left out of each list. Counts, pace and periods
// still count them.
func (f *Figures) LimitTasks(limit int, keep []string) {
	left := limit
	f.TasksLeftOut = cutFigureTasks(&f.Tasks, &f.Unknown, &left, keep)
	total := f.TasksLeftOut
	for i := range f.Initiatives {
		for j := range f.Initiatives[i].Projects {
			p := &f.Initiatives[i].Projects[j]
			p.TasksLeftOut = cutFigureTasks(&p.Tasks, &p.Unknown, &left, nil)
			total += p.TasksLeftOut
		}
	}
	if total > 0 {
		f.Hint = fmt.Sprintf("%d tasks are not listed: an answer lists at most %d. Counts, pace and periods include them. "+
			"Narrow with project_id, labels or status, ask for fewer initiatives, or run `roady status --figures --json` for all.", total, limit)
	}
}

// cutFigureTasks takes out the tasks there is no room for, with what is unknown
// about them.
func cutFigureTasks(tasks *[]FigureTask, unknown *[]FigureUnknown, left *int, keep []string) int {
	named := 0
	for _, t := range *tasks {
		if slices.Contains(keep, t.ID) {
			named++
		}
	}
	room := max(*left-named, 0)
	gone := map[string]bool{}
	*tasks = slices.DeleteFunc(*tasks, func(t FigureTask) bool {
		if slices.Contains(keep, t.ID) {
			return false
		}
		if room > 0 {
			room--
			return false
		}
		gone[t.ID] = true
		return true
	})
	*left = max(*left-len(*tasks), 0)
	if len(gone) > 0 {
		*unknown = slices.DeleteFunc(*unknown, func(u FigureUnknown) bool {
			rest, ok := strings.CutPrefix(u.Field, "tasks.")
			end := strings.LastIndexByte(rest, '.') // an id can hold dots
			return ok && end >= 0 && gone[rest[:end]]
		})
	}
	return len(gone)
}

func (f *Figures) unknown(field, reason string) {
	f.Unknown = append(f.Unknown, FigureUnknown{Field: field, Reason: reason})
}

func (f *Figures) date(field string, at time.Time, reason string) *time.Time {
	if at.IsZero() {
		f.unknown(field, reason)
		return nil
	}
	value := at.In(f.AsOf.Location())
	return &value
}

func (f *Figures) text(field, value, reason string) *string {
	if value == "" {
		f.unknown(field, reason)
		return nil
	}
	return &value
}

func (f *Figures) addTasks(selection figureSelection, history figureHistory, catalog *planning.ProjectCatalog, groups map[string]*figureGroup, allowedPrivate []string) {
	for _, task := range selection.tasks {
		dates := *history.tasks[task.ID]
		status := selection.board.Status(task)
		a := catalog.Tasks[task.ID]
		item := f.figureTask(task, status, a, dates, allowedPrivate)
		if a.Project != "" {
			figureGroupAt(groups, a.Project).add(status, item.Started)
			if a.Milestone != "" {
				figureGroupAt(groups, a.Milestone).add(status, item.Started)
			}
		}
		f.Tasks = append(f.Tasks, item)
	}
}

func (f *Figures) figureTask(task planning.Task, status planning.BoardStatus, a planning.Assignment, dates figureTaskDates, allowedPrivate []string) FigureTask {
	field := "tasks." + task.ID
	t := FigureTask{
		ID: task.ID, Title: task.Title, ImportedFrom: task.ImportedFrom(), Status: status,
		Created:   f.date(field+".created", dates.created, "no creation recorded in the audit log"),
		Started:   f.date(field+".started", dates.firstStart(), "no start recorded in the audit log"),
		DependsOn: []string{},
	}
	if a.Project != "" {
		t.Project = &a.Project
	}
	if a.Milestone != "" {
		t.Milestone = &a.Milestone
	}
	for _, dep := range task.DependsOn {
		if planning.RefusePrivateText(dep) == nil || slices.Contains(allowedPrivate, dep) {
			t.DependsOn = append(t.DependsOn, dep)
		}
	}
	if status == planning.BoardDone {
		t.Done = f.date(field+".done", dates.completion(), "no current completion recorded in the audit log")
	} else if status != planning.BoardCanceled {
		t.FigureOpenAge = &FigureOpenAge{}
		if t.Created != nil {
			hours := f.AsOf.Sub(*t.Created).Hours()
			t.AgeHours = &hours
		} else {
			f.unknown(field+".age_hours", "no creation recorded in the audit log")
		}
	}
	return t
}

func (f *Figures) addProjects(catalog *planning.ProjectCatalog, history figureHistory, groups map[string]*figureGroup, filter *string) {
	milestones := map[string][]FigureMilestone{}
	for id, m := range catalog.Milestones {
		project := m.Project
		if filter != nil && project != *filter {
			continue
		}
		field := "projects." + project + ".milestones." + id
		g := figureGroupAt(groups, id)
		f.unknown(field+".status", "milestone status is not recorded")
		f.unknown(field+".start", "milestone start dates are not set")
		f.unknown(field+".completed", "milestone completion is not recorded")
		milestones[project] = append(milestones[project], FigureMilestone{
			ID: id, Name: oneLine(m.Name), Order: m.Order, Tasks: g.counts,
			Target:       f.text(field+".target", m.Target, "no date set"),
			FirstStarted: f.date(field+".first_started", g.first, "no start recorded for the selected tasks"),
		})
	}
	for _, id := range slices.Sorted(maps.Keys(catalog.Projects)) {
		if filter != nil && id != *filter {
			continue
		}
		f.addProject(id, catalog.Projects[id], history.projects[id], figureGroupAt(groups, id), milestones[id])
		f.addUpdate(history.updates[id])
	}
}

func (f *Figures) addProject(id string, p planning.Project, change figureProjectChange, g *figureGroup, milestones []FigureMilestone) {
	field := "projects." + id
	if milestones == nil {
		milestones = []FigureMilestone{}
	}
	slices.SortFunc(milestones, func(a, b FigureMilestone) int {
		return cmp.Or(cmp.Compare(a.Order, b.Order), strings.Compare(a.ID, b.ID))
	})
	project := FigureProject{
		ID: id, Name: oneLine(p.Name), Status: p.Status, Milestones: milestones, Tasks: g.counts,
		Start:        f.text(field+".start", p.Start, "no date set"),
		Target:       f.text(field+".target", p.Target, "no date set"),
		FirstStarted: f.date(field+".first_started", g.first, "no start recorded for the selected tasks"),
	}
	switch {
	case p.Status != "completed":
		f.unknown(field+".completed", "not completed")
	case change.status != "completed":
		f.unknown(field+".completed", "no current completion recorded in the audit log")
	default:
		project.Completed = f.date(field+".completed", change.at, "no current completion recorded in the audit log")
	}
	f.Projects = append(f.Projects, project)
}

// addUpdate gives the newest update to the project just added. Its age has a
// field of its own here.
func (f *Figures) addUpdate(updates []ProjectUpdate) {
	p := &f.Projects[len(f.Projects)-1]
	field := "projects." + p.ID
	if len(updates) == 0 {
		f.unknown(field+".update", "no update")
		f.unknown(field+".update_age_hours", "no update")
		return
	}
	u := updates[0]
	u.setAge(f.AsOf)
	u.At = u.At.In(f.AsOf.Location())
	p.Update, p.UpdateAgeHours = &u, u.AgeHours
	if u.AgeHours == nil {
		f.unknown(field+".update_age_hours", "dated after as_of, by another computer's clock")
	}
}

func (f *Figures) finish(opts FiguresOptions) {
	slices.SortFunc(f.Tasks, func(a, b FigureTask) int { return strings.Compare(a.ID, b.ID) })
	f.Period = figurePeriod(f.AsOf, opts.Since, opts.By, f.Tasks)
	f.StartToDone = f.figurePace()
	slices.SortFunc(f.Unknown, func(a, b FigureUnknown) int { return strings.Compare(a.Field, b.Field) })
}
