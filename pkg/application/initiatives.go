package application

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// InitiativeStore keeps the user's initiatives, outside every repository.
type InitiativeStore interface {
	Load() (*planning.Initiatives, error)
	Change(func(*planning.Initiatives) error) error
}

// Checkout is the plan of a repository as an initiative reads it: only read,
// never written.
type Checkout interface {
	FiguresRepository
	LoadState() (*planning.ExecutionState, error)
	Remote() string
	Main() string
}

// ReadCheckout reads the repository in dir.
type ReadCheckout func(dir string) (Checkout, error)

// InitiativeService is the one way in to initiatives, for the CLI and for MCP.
// It writes only to the user's store: no repository is told of an initiative.
type InitiativeService struct {
	store InitiativeStore
	read  ReadCheckout
	// here is the repository the caller is in. A project is added from it, and
	// a repository whose folder moved is found again there.
	here, actor    string
	agent, session string
	now            func() time.Time
	// Warn is told what went wrong beside an operation that succeeded.
	Warn func(message string)
}

func NewInitiativeService(store InitiativeStore, read ReadCheckout, here, actor string) *InitiativeService {
	return &InitiativeService{store: store, read: read, here: here, actor: actor, now: time.Now, Warn: func(string) {}}
}

// As records updates under this agent and session.
func (s *InitiativeService) As(agent, session string) *InitiativeService {
	s.agent, s.session = strings.TrimSpace(agent), strings.TrimSpace(session)
	return s
}

// InitiativeEdit changes the fields that are not nil, and adds or takes out a
// project.
type InitiativeEdit struct {
	Name, Status, Description, Owner, Target *string
	AddProject, RemoveProject                string
}

const initiativeNameLimit = 200

func (e InitiativeEdit) apply(i *planning.Initiative) error {
	if e.Name != nil {
		i.Name = oneLine(*e.Name)
	}
	if i.Name == "" {
		return fmt.Errorf("give the initiative a name")
	}
	if utf8.RuneCountInString(i.Name) > initiativeNameLimit {
		return fmt.Errorf("the name has more than %d characters", initiativeNameLimit)
	}
	if e.Description != nil {
		i.Description = strings.TrimSpace(PlainText(*e.Description))
		if utf8.RuneCountInString(i.Description) > updateTextLimit {
			return fmt.Errorf("the description has more than %d characters", updateTextLimit)
		}
	}
	if e.Owner != nil {
		i.Owner = oneLine(*e.Owner)
	}
	setStr(&i.Target, e.Target)
	status := string(i.Status)
	setStr(&status, e.Status)
	if strings.TrimSpace(status) == "" {
		return fmt.Errorf("give the initiative a status: proposed, planned, active, completed or canceled")
	}
	parsed, err := planning.ParseInitiativeStatus(status)
	if err != nil {
		return err
	}
	i.Status = parsed
	return nil
}

func noInitiative(id string) error { return fmt.Errorf("no initiative %q", id) }

// Change creates or edits an initiative.
func (s *InitiativeService) Change(id string, add bool, edit InitiativeEdit) (string, error) {
	// The repository is read before the store is locked.
	var joining *planning.InitiativeProject
	if edit.AddProject != "" {
		p, err := s.join(edit.AddProject)
		if err != nil {
			return "", err
		}
		joining = &p
	}
	if !add {
		all, err := s.store.Load()
		if err != nil {
			return "", err
		}
		if _, ok := all.Initiatives[id]; !ok {
			return "", noInitiative(id) // before a store is made for nothing
		}
	} else if err := edit.apply(&planning.Initiative{}); err != nil {
		return "", err
	}
	// Which repository is meant, when two have a project with this id.
	var here *string
	if edit.RemoveProject != "" {
		if co, err := s.read(s.here); err == nil {
			remote := co.Remote()
			here = &remote
		}
	}
	err := s.store.Change(func(all *planning.Initiatives) error {
		i, ok := all.Initiatives[id]
		switch {
		case add:
			id = unusedCatalogID(all.Initiatives, planning.NewInitiativeID)
			i = planning.Initiative{Added: s.now().Round(0)}
		case !ok:
			return noInitiative(id)
		}
		if err := edit.apply(&i); err != nil {
			return err
		}
		if joining != nil {
			i.Projects = joinProject(i.Projects, *joining)
		}
		if edit.RemoveProject != "" {
			left, err := removeProject(i.Projects, edit.RemoveProject, here)
			if err != nil {
				return err
			}
			i.Projects = left
		}
		all.Initiatives[id] = i
		return nil
	})
	return id, err
}

// join reads the project in the caller's repository.
func (s *InitiativeService) join(project string) (planning.InitiativeProject, error) {
	var out planning.InitiativeProject
	if !planning.IsProjectID(project) {
		return out, fmt.Errorf("invalid project id %q. See roady project list", project)
	}
	co, err := s.read(s.here)
	if err != nil {
		return out, fmt.Errorf("read the repository in %s: %w", s.here, err)
	}
	c, err := co.LoadProjects()
	if err != nil {
		return out, err
	}
	p, ok := c.Projects[project]
	if !ok {
		return out, fmt.Errorf("no project %q in %s; run this in its repository, or name it with -C", project, co.Root())
	}
	now := s.now().Round(0)
	return planning.InitiativeProject{
		Project: project, Remote: co.Remote(), Path: co.Root(), Main: co.Main(),
		Name: projectName(p), Added: now, LastRead: now,
	}, nil
}

func projectName(p planning.Project) string {
	name := []rune(oneLine(p.Name))
	return string(name[:min(len(name), initiativeNameLimit)])
}

// joinProject adds a project, or says anew where it is. A project without a
// remote is the same one wherever its folder is.
func joinProject(all []planning.InitiativeProject, p planning.InitiativeProject) []planning.InitiativeProject {
	i := slices.IndexFunc(all, func(old planning.InitiativeProject) bool { return old.Is(p.Remote, p.Project) })
	if i < 0 { // the same one, with another remote than it had
		i = slices.IndexFunc(all, func(old planning.InitiativeProject) bool {
			return old.Project == p.Project && (old.Remote == "" || old.Path == p.Path)
		})
	}
	if i < 0 {
		return append(all, p)
	}
	p.Added = all[i].Added
	p.Follow(all[i])
	all[i] = p
	return all
}

// removeProject takes a project out. Forks of a repository have the same
// project ids, so here, the caller's remote, says which one is meant.
func removeProject(all []planning.InitiativeProject, project string, here *string) ([]planning.InitiativeProject, error) {
	var found []string
	for _, p := range all {
		if p.Project == project {
			found = append(found, p.Remote)
		}
	}
	switch {
	case len(found) == 0:
		return nil, fmt.Errorf("the initiative has no project %q", project)
	case len(found) > 1 && (here == nil || !slices.Contains(found, *here)):
		return nil, fmt.Errorf("the initiative has project %q of %s: name one of the repositories with -C", project, strings.Join(found, " and of "))
	}
	return slices.DeleteFunc(all, func(p planning.InitiativeProject) bool {
		return p.Project == project && (len(found) == 1 || p.Remote == *here)
	}), nil
}

// memberRead is one project of an initiative as it was found now.
type memberRead struct {
	stored planning.InitiativeProject // updated when it was read
	was    planning.InitiativeProject // as the store had it
	co     Checkout                   // nil: not readable here
	plan   *planning.Plan
	c      *planning.ProjectCatalog
	events []domain.Event
	state  *planning.ExecutionState
	reason string
}

// find reads the project where it was last, in its main checkout, or in the
// caller's repository.
func (s *InitiativeService) find(p planning.InitiativeProject, now time.Time) memberRead {
	out := memberRead{stored: p, was: p}
	tried := map[string]bool{}
	for i, dir := range []string{p.Path, p.Main, s.here} {
		if dir == "" || tried[dir] {
			continue
		}
		tried[dir] = true
		remembered := i < 2
		m, err := s.readMember(p, dir, remembered)
		if err == nil {
			m.stored.Path, m.stored.Main, m.stored.LastRead = m.co.Root(), m.co.Main(), now
			m.stored.Remote = m.co.Remote()
			m.stored.Follow(p)
			m.stored.Name = projectName(m.c.Projects[p.Project])
			return m
		}
		if out.reason == "" { // why it is not where it was
			out.reason = oneLine(err.Error())
		}
		if !movedAway(p, err) {
			break // it is there and damaged: it stays the chosen one
		}
	}
	return out
}

var errOtherRepository = errors.New("the folder holds another repository: its remote is not the one the project was added with")

// movedAway reports whether the project may be looked for somewhere else: the
// folder is gone, or holds another repository. A clone that cannot be read for
// a while is not replaced by another one.
func movedAway(p planning.InitiativeProject, err error) bool {
	var other interface{ Remote() string }
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, errOtherRepository) ||
		(errors.As(err, &other) && p.Remote != "" && other.Remote() != p.Remote)
}

func (s *InitiativeService) readMember(p planning.InitiativeProject, dir string, remembered bool) (memberRead, error) {
	m := memberRead{stored: p, was: p}
	co, err := s.read(dir)
	if err != nil {
		return m, err
	}
	switch {
	case co.Remote() == p.Remote && (remembered || p.Remote != ""):
	case p.Remote == "" && remembered: // it has a remote by now
	default:
		return m, errOtherRepository
	}
	if m.c, err = co.LoadProjects(); err != nil {
		return m, err
	}
	if _, ok := m.c.Projects[p.Project]; !ok {
		return m, errors.New("the plan there has no such project")
	}
	if m.plan, err = co.LoadPlan(); err != nil {
		return m, err
	}
	if m.events, err = co.LoadEventsStrict(); err != nil {
		return m, err
	}
	if m.state, err = co.LoadState(); err != nil {
		return m, err
	}
	m.co = co
	return m, nil
}

// remember writes down where the projects were found and what they are called.
// What was asked for is done by then, and a data directory may be only
// readable, so a failure is a warning.
func (s *InitiativeService) remember(read map[string][]memberRead) {
	found := false
	for _, members := range read {
		found = found || slices.ContainsFunc(members, func(m memberRead) bool { return m.co != nil })
	}
	if !found {
		return
	}
	err := s.store.Change(func(all *planning.Initiatives) error {
		for id, members := range read {
			i, ok := all.Initiatives[id]
			if !ok {
				continue
			}
			for _, m := range members {
				for n, old := range i.Projects {
					// Somebody may have said meanwhile where it is.
					if m.co != nil && old.Is(m.was.Remote, m.was.Project) && old.Path == m.was.Path && old.Main == m.was.Main {
						i.Projects[n] = m.stored
					}
				}
			}
			all.Initiatives[id] = i
		}
		return nil
	})
	if err != nil {
		s.Warn("where the projects were found is not written down: " + oneLine(err.Error()))
	}
}

// InitiativeProjectView is one project beside the initiative's own health. One
// that cannot be read has its name, why, and when it was last read; nothing
// old is shown as current.
type InitiativeProjectView struct {
	ID         string                 `json:"id"`
	Name       string                 `json:"name"`
	Repository string                 `json:"repository,omitempty"`
	Path       string                 `json:"path"`
	Readable   bool                   `json:"readable"`
	Reason     string                 `json:"reason,omitempty"`
	LastRead   time.Time              `json:"last_read"`
	Status     planning.ProjectStatus `json:"status,omitempty"`
	Target     string                 `json:"target,omitempty"`
	Progress   *ProjectProgress       `json:"progress"`
	// Update is the project's newest; nil is "no update".
	Update *ProjectUpdate `json:"update"`
}

type InitiativeSummary struct {
	ID          string                    `json:"id"`
	Name        string                    `json:"name"`
	Status      planning.InitiativeStatus `json:"status"`
	Description string                    `json:"description,omitempty"`
	Owner       string                    `json:"owner,omitempty"`
	Target      string                    `json:"target,omitempty"`
	// Update is the initiative's newest; nil is "no update".
	Update *InitiativeUpdateView `json:"update"`
	// Progress is of the projects that can be read; NotReadable counts the
	// others.
	Progress    ProjectProgress         `json:"progress"`
	NotReadable int                     `json:"not_readable"`
	Projects    []InitiativeProjectView `json:"projects"`
}

type InitiativeView struct {
	InitiativeSummary
	EarlierUpdates []InitiativeUpdateView `json:"earlier_updates"`
}

// InitiativeUpdateView is an update with what is not stored: its age, and the
// titles of the tasks it lists.
type InitiativeUpdateView struct {
	planning.InitiativeUpdate
	AgeHours *float64 `json:"age_hours"`
	// Projects takes the place of the stored facts in JSON, with their titles.
	Projects []InitiativeFactsView `json:"projects"`
}

// InitiativeFactsView is a project's facts with the titles of its tasks. Two
// repositories can use one task id, so titles are kept per project.
type InitiativeFactsView struct {
	planning.InitiativeProjectFacts
	Titles map[string]string `json:"titles,omitempty"`
	// TitlesImportedFrom is the issue a title is from: somebody else wrote it.
	TitlesImportedFrom map[string]string `json:"titles_imported_from,omitempty"`
}

func (s *InitiativeService) view(u planning.InitiativeUpdate, read []memberRead, now time.Time) InitiativeUpdateView {
	out := InitiativeUpdateView{InitiativeUpdate: u}
	aged := ProjectUpdate{At: u.At}
	aged.setAge(now)
	out.AgeHours = aged.AgeHours
	out.Text, out.By, out.Agent = strings.TrimSpace(PlainText(u.Text)), oneLine(u.By), oneLine(u.Agent)
	out.SessionID = oneLine(u.SessionID)
	out.Projects = []InitiativeFactsView{}
	for _, p := range u.Projects {
		facts := InitiativeFactsView{InitiativeProjectFacts: p}
		if m, ok := memberOf(read, p); ok {
			titles := m.plan.Titles()
			for _, id := range slices.Concat(p.Done, p.Added, p.Canceled) {
				title, ok := titles[id]
				if !ok {
					continue
				}
				if facts.Titles == nil {
					facts.Titles = map[string]string{}
				}
				facts.Titles[id] = oneLine(title.Text)
				if title.ImportedFrom != "" {
					if facts.TitlesImportedFrom == nil {
						facts.TitlesImportedFrom = map[string]string{}
					}
					facts.TitlesImportedFrom[id] = oneLine(title.ImportedFrom)
				}
			}
		}
		out.Projects = append(out.Projects, facts)
	}
	return out
}

// memberOf is the project a stored fact is about, if it can be read now: by
// its remote, or else by one it had before.
func memberOf(read []memberRead, p planning.InitiativeProjectFacts) (memberRead, bool) {
	i := slices.IndexFunc(read, func(m memberRead) bool { return m.stored.Is(p.Remote, p.Project) })
	if i < 0 {
		i = slices.IndexFunc(read, func(m memberRead) bool { return m.stored.Project == p.Project && m.stored.WasAt(p.Remote) })
	}
	if i < 0 || read[i].co == nil {
		return memberRead{}, false
	}
	return read[i], true
}

func (s *InitiativeService) summary(id string, i planning.Initiative, read []memberRead, now time.Time) InitiativeSummary {
	out := InitiativeSummary{
		ID: id, Name: oneLine(i.Name), Status: i.Status, Owner: oneLine(i.Owner), Target: oneLine(i.Target),
		Description: strings.TrimSpace(PlainText(i.Description)), Projects: []InitiativeProjectView{},
	}
	if n := len(i.Updates); n > 0 {
		u := s.view(i.Updates[n-1], read, now)
		out.Update = &u
	}
	for _, m := range read {
		p := InitiativeProjectView{
			ID: m.stored.Project, Name: oneLine(m.stored.Name), Repository: oneLine(m.stored.Remote),
			Path: m.stored.Path, LastRead: m.stored.LastRead, Reason: m.reason,
		}
		if m.co == nil {
			out.NotReadable++
		} else {
			project := projectSummary(m.c, p.ID, tasksByProject(m.c, orEmptyPlan(m.plan), m.state)[p.ID])
			p.Readable, p.Status, p.Target, p.Progress = true, project.Status, project.Target, &project.Progress
			if u := projectUpdates(slices.Clone(m.events))[p.ID]; len(u) > 0 {
				u[0].setAge(now)
				u[0].Facts = nil
				p.Update = &u[0]
			}
			out.Progress.Done += project.Progress.Done
			out.Progress.Total += project.Progress.Total
			out.Progress.Started += project.Progress.Started
		}
		out.Projects = append(out.Projects, p)
	}
	return out
}

func (s *InitiativeService) readAll(projects []planning.InitiativeProject, now time.Time) []memberRead {
	out := make([]memberRead, len(projects))
	for i, p := range projects {
		out[i] = s.find(p, now)
	}
	return out
}

// List returns every initiative, by name.
func (s *InitiativeService) List() ([]InitiativeSummary, error) {
	all, err := s.store.Load()
	if err != nil {
		return nil, err
	}
	now := s.now().Round(0)
	read := map[string][]memberRead{}
	out := []InitiativeSummary{}
	for _, id := range slices.Sorted(maps.Keys(all.Initiatives)) {
		i := all.Initiatives[id]
		read[id] = s.readAll(i.Projects, now)
		out = append(out, s.summary(id, i, read[id], now))
	}
	slices.SortStableFunc(out, func(a, b InitiativeSummary) int { return cmp.Compare(a.Name, b.Name) })
	s.remember(read)
	return out, nil
}

func (s *InitiativeService) Show(id string) (InitiativeView, error) {
	all, err := s.store.Load()
	if err != nil {
		return InitiativeView{}, err
	}
	i, ok := all.Initiatives[id]
	if !ok {
		return InitiativeView{}, noInitiative(id)
	}
	now := s.now().Round(0)
	read := s.readAll(i.Projects, now)
	view := InitiativeView{InitiativeSummary: s.summary(id, i, read, now), EarlierUpdates: []InitiativeUpdateView{}}
	for n := len(i.Updates) - 2; n >= 0; n-- {
		view.EarlierUpdates = append(view.EarlierUpdates, s.view(i.Updates[n], read, now))
	}
	s.remember(map[string][]memberRead{id: read})
	return view, nil
}

// PostUpdate records how an initiative is going, with what happened since the
// last update in every project that can be read.
func (s *InitiativeService) PostUpdate(id, health, text string) (InitiativeUpdateView, error) {
	var none InitiativeUpdateView
	h, err := planning.ParseHealth(health)
	if err != nil {
		return none, err
	}
	if text, err = checkUpdateText(text); err != nil {
		return none, err
	}
	// The checkouts are read outside the store's lock. When another update came
	// in meanwhile, the facts are worked out again from where it ended.
	for range postTries {
		out, err := s.post(id, h, text)
		if !errors.Is(err, errPostedMeanwhile) {
			return out, err
		}
	}
	return none, fmt.Errorf("other updates of this initiative kept coming in: nothing was written, try again")
}

const postTries = 3

var errPostedMeanwhile = errors.New("another update came in")

func (s *InitiativeService) post(id string, health planning.Health, text string) (InitiativeUpdateView, error) {
	var none InitiativeUpdateView
	all, err := s.store.Load()
	if err != nil {
		return none, err
	}
	i, ok := all.Initiatives[id]
	if !ok {
		return none, noInitiative(id)
	}
	now := s.now().Round(0)
	read := s.readAll(i.Projects, now)
	u := planning.InitiativeUpdate{
		Health: health, Text: text, At: now, By: oneLine(s.actor), Agent: oneLine(s.agent), SessionID: oneLine(s.session),
		Projects: []planning.InitiativeProjectFacts{},
	}
	for _, m := range read {
		facts, err := initiativeFacts(i, m, now)
		if err != nil {
			return none, err
		}
		u.Projects = append(u.Projects, facts)
	}
	err = s.store.Change(func(all *planning.Initiatives) error {
		current, ok := all.Initiatives[id]
		if !ok {
			return noInitiative(id)
		}
		// Updates are only ever added.
		if len(current.Updates) != len(i.Updates) {
			return errPostedMeanwhile
		}
		current.Updates = append(current.Updates, u)
		all.Initiatives[id] = current
		return nil
	})
	if err != nil {
		return none, err
	}
	// The update is stored: from here on nothing may be told as its failure, or
	// it is posted again.
	s.remember(map[string][]memberRead{id: read})
	return s.view(u, read, now), nil
}

// initiativeFacts is what happened in a project since an update last saw it,
// or since it was added.
func initiativeFacts(i planning.Initiative, m memberRead, now time.Time) (planning.InitiativeProjectFacts, error) {
	out := planning.InitiativeProjectFacts{
		Project: m.stored.Project, Remote: m.stored.Remote, Name: m.stored.Name, Unknown: []planning.FactUnknown{},
	}
	unknown := func(reason string) planning.InitiativeProjectFacts {
		for _, field := range []string{"since", "done", "added", "canceled", "dates_moved"} {
			out.Unknown = append(out.Unknown, planning.FactUnknown{Field: field, Reason: reason})
		}
		return out
	}
	if m.co == nil {
		return unknown("not readable here: " + m.reason), nil
	}
	if len(m.events) == 0 {
		return unknown("there is no audit log"), nil
	}
	since := m.stored.Added
	for _, u := range slices.Backward(i.Updates) {
		n := slices.IndexFunc(u.Projects, func(p planning.InitiativeProjectFacts) bool {
			return p.Project == m.stored.Project && p.Until != nil && m.stored.WasAt(p.Remote)
		})
		if n >= 0 {
			since = *u.Projects[n].Until
			break
		}
	}
	// The window ends with the newest entry that was read. Entries are stamped
	// and written under the log's lock, so one still being written is later,
	// and the next update has it: nothing is locked in the other repository.
	until := since
	for _, e := range m.events {
		if e.Timestamp.After(until) && !e.Timestamp.After(now) {
			until = e.Timestamp
		}
	}
	state := func() (*planning.ExecutionState, error) { return m.state, nil }
	f, err := factsBetween(m.events, orEmptyPlan(m.plan), m.c, m.stored.Project, since, until, now, state)
	if err != nil {
		return out, err
	}
	out.Since, out.Until = f.Since, f.Until
	out.Done, out.Added, out.Canceled, out.DatesMoved, out.Unknown = f.Done, f.Added, f.Canceled, f.DatesMoved, f.Unknown
	// The log is another repository's: what it says of dates is its text.
	for n := range out.DatesMoved {
		d := &out.DatesMoved[n]
		d.Milestone, d.Name, d.Field, d.From, d.To = oneLine(d.Milestone), oneLine(d.Name), oneLine(d.Field), oneLine(d.From), oneLine(d.To)
	}
	return out, nil
}

// FigureInitiative is the figures of an initiative: the same per project as
// for a repository. A project that cannot be read is listed apart and is in no
// figure.
type FigureInitiative struct {
	ID             string                    `json:"id"`
	Name           string                    `json:"name"`
	Status         planning.InitiativeStatus `json:"status"`
	Target         *string                   `json:"target"`
	Update         *InitiativeUpdateView     `json:"update"`
	UpdateAgeHours *float64                  `json:"update_age_hours"`
	Projects       []FigureInitiativeProject `json:"projects"`
	NotReadable    []FigureNotReadable       `json:"not_readable"`
}

type FigureInitiativeProject struct {
	Repository  string          `json:"repository,omitempty"`
	Project     FigureProject   `json:"project"`
	Tasks       []FigureTask    `json:"tasks"`
	Period      FigurePeriod    `json:"period"`
	StartToDone FigurePace      `json:"start_to_done"`
	Unknown     []FigureUnknown `json:"unknown"`
	// TasksLeftOut is set only when the answer had no room for them.
	TasksLeftOut int `json:"tasks_left_out,omitempty"`
}

type FigureNotReadable struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Repository string    `json:"repository,omitempty"`
	LastRead   time.Time `json:"last_read"`
	Reason     string    `json:"reason"`
}

// Figures gives the figures of the initiatives asked for by id.
func (s *InitiativeService) Figures(ids []string, opts FiguresOptions) ([]FigureInitiative, error) {
	all, err := s.store.Load()
	if err != nil {
		return nil, err
	}
	read := map[string][]memberRead{}
	out := []FigureInitiative{}
	for _, id := range ids {
		i, ok := all.Initiatives[id]
		if !ok {
			return nil, noInitiative(id)
		}
		read[id] = s.readAll(i.Projects, opts.Now.Round(0))
		f := FigureInitiative{
			ID: id, Name: oneLine(i.Name), Status: i.Status,
			Projects: []FigureInitiativeProject{}, NotReadable: []FigureNotReadable{},
		}
		if i.Target != "" {
			f.Target = &i.Target
		}
		if n := len(i.Updates); n > 0 {
			u := s.view(i.Updates[n-1], read[id], opts.Now)
			f.Update, f.UpdateAgeHours = &u, u.AgeHours
		}
		for n, m := range read[id] {
			reason := m.reason
			if m.co != nil {
				figures, err := ReadFigures(m.co, nil, FiguresOptions{Now: opts.Now, Since: opts.Since, By: opts.By, Project: &m.stored.Project})
				if err == nil {
					f.Projects = append(f.Projects, FigureInitiativeProject{
						Repository: m.stored.Remote, Project: figures.Projects[0], Tasks: figures.Tasks,
						Period: figures.Period, StartToDone: figures.StartToDone,
						// What is unknown of the repository it is in is not asked here.
						Unknown: slices.DeleteFunc(figures.Unknown, func(u FigureUnknown) bool {
							return u.Field == "initiatives" || u.Field == "commit" || u.Field == "uncommitted"
						}),
					})
					continue
				}
				reason, read[id][n].co = oneLine(err.Error()), nil
				m.stored = i.Projects[n]
			}
			f.NotReadable = append(f.NotReadable, FigureNotReadable{
				ID: m.stored.Project, Name: oneLine(m.stored.Name), Repository: m.stored.Remote,
				LastRead: m.stored.LastRead, Reason: reason,
			})
		}
		out = append(out, f)
	}
	s.remember(read)
	return out, nil
}
