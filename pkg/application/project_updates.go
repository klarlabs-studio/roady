package application

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/provenance"
)

// updateAction is the audit entry that is a project update. There is no other
// store: the log is append-only, says who and when, and a merge keeps the
// entries of both sides.
const updateAction = "project.update_posted"

const updateTextLimit = 4000

// ProjectUpdate is what somebody said about a project, and when. It is never
// changed; a correction is a new one.
type ProjectUpdate struct {
	Health planning.Health `json:"health"`
	Text   string          `json:"text"`
	At     time.Time       `json:"at"`
	By     string          `json:"by"`
	// Agent is set when an agent posted it, SessionID when the caller named one.
	Agent     string       `json:"agent,omitempty"`
	SessionID string       `json:"session_id,omitempty"`
	AgeHours  *float64     `json:"age_hours"`
	Facts     *UpdateFacts `json:"facts"`
}

// UpdateFacts is what roady found in the audit log between the update before
// and this one, for the tasks the project had then. A nil list is unknown, and
// Unknown says why; an empty one is none.
type UpdateFacts struct {
	Since *time.Time `json:"since"`
	// Until is the moment the facts cover, and where the next update's start.
	// Entries of earlier builds lack it.
	Until      *time.Time    `json:"until,omitempty"`
	Done       []string      `json:"done"`
	Added      []string      `json:"added"`
	Canceled   []string      `json:"canceled"`
	DatesMoved []MovedDate   `json:"dates_moved"`
	Unknown    []FactUnknown `json:"unknown"`
	// Titles are of the tasks listed, as they are now; they are not stored.
	Titles             map[string]string `json:"titles,omitempty"`
	TitlesImportedFrom map[string]string `json:"titles_imported_from,omitempty"`
}

type FactUnknown struct {
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

// MovedDate is a start or target date of the project or one of its milestones
// that is no longer what it was. An empty value is no date.
type MovedDate struct {
	Milestone string `json:"milestone_id,omitempty"`
	Name      string `json:"milestone_name,omitempty"`
	Field     string `json:"field"`
	From      string `json:"from"`
	To        string `json:"to"`
}

// oneLine is for what others wrote and roady prints in a line: no control
// characters, terminal sequences, invisible formatting or line breaks.
func oneLine(s string) string { return strings.Join(strings.Fields(PlainText(s)), " ") }

func checkUpdateText(text string) (string, error) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	switch {
	case text == "":
		return "", fmt.Errorf("say how it is going: the text of the update is empty")
	case !utf8.ValidString(text) || PlainText(text) != text:
		return "", fmt.Errorf("the text has control characters or invisible formatting")
	case utf8.RuneCountInString(text) > updateTextLimit:
		return "", fmt.Errorf("the text has more than %d characters", updateTextLimit)
	}
	return text, planning.RefusePrivateText(text)
}

// PostUpdate records how a project is going, with the facts since its last
// update.
func (s *ProjectService) PostUpdate(id, health, text string) (ProjectUpdate, error) {
	h, err := planning.ParseHealth(health)
	if err != nil {
		return ProjectUpdate{}, err
	}
	if text, err = checkUpdateText(text); err != nil {
		return ProjectUpdate{}, err
	}
	var out ProjectUpdate
	err = s.repo.WithIntentLock(func() error {
		c, err := s.repo.LoadProjects()
		if err != nil {
			return err
		}
		p, ok := c.Projects[id]
		if !ok {
			return fmt.Errorf("no project %q", id)
		}
		if err := checkProjectActor(s.audit, s.actor); err != nil {
			return err
		}
		if s.audit == nil {
			return errors.New("there is no audit log to write the update to")
		}
		facts, err := s.updateFacts(c, id)
		if err != nil {
			return err
		}
		meta := s.identify(map[string]any{
			"project_id": id, "project_name": p.Name, "health": h, "text": text, "facts": facts,
		})
		if err := logProjectChange(s.audit, updateAction, s.actor, meta); err != nil {
			return err
		}
		events, err := s.repo.LoadEventsStrict()
		if err != nil {
			return err
		}
		// The answer is the entry just appended. By time another one can be
		// newer, when its computer's clock is ahead.
		for _, e := range slices.Backward(events) {
			if e.Action == updateAction && metaString(e.Metadata, "project_id") == id {
				out = s.viewUpdates(projectUpdates([]domain.Event{e})[id], s.now())[0]
				return nil
			}
		}
		return fmt.Errorf("the update is not in the audit log")
	})
	return out, err
}

// projectUpdates reads the updates from the log, newest first. The log can be
// merged from two branches, so time decides and not the order of the lines.
func projectUpdates(events []domain.Event) map[string][]ProjectUpdate {
	slices.SortStableFunc(events, func(a, b domain.Event) int {
		return cmp.Or(b.Timestamp.Compare(a.Timestamp), strings.Compare(b.ID, a.ID))
	})
	out := map[string][]ProjectUpdate{}
	for _, e := range events {
		if e.Action != updateAction || e.Timestamp.IsZero() {
			continue
		}
		health, err := planning.ParseHealth(metaString(e.Metadata, "health"))
		if err != nil {
			continue
		}
		u := ProjectUpdate{
			Health: health, At: e.Timestamp, By: oneLine(e.Actor),
			Text:  strings.TrimSpace(PlainText(metaString(e.Metadata, "text"))),
			Facts: readFacts(e.Metadata["facts"]),
		}
		// A person at a terminal is recorded as the agent "cli". Over MCP it is
		// an agent even when it gave no name.
		agent, surface := metaString(e.Metadata, provenance.KeyAgent), metaString(e.Metadata, provenance.KeySurface)
		if agent != "cli" || surface != string(provenance.SurfaceCLI) {
			u.Agent = oneLine(agent)
		}
		if u.Agent == "" && surface == string(provenance.SurfaceMCP) {
			u.Agent = "an agent"
		}
		// roady gives every entry a session ID, and makes one up for each
		// command. Only one the caller named says anything here.
		if given, _ := e.Metadata[provenance.KeySessionGiven].(bool); given {
			u.SessionID = oneLine(metaString(e.Metadata, provenance.KeySessionID))
		}
		id := metaString(e.Metadata, "project_id")
		out[id] = append(out[id], u)
	}
	return out
}

// readFacts decodes what an entry holds. An entry edited into another shape has
// no facts.
func readFacts(value any) *UpdateFacts {
	data, err := json.Marshal(value)
	if err != nil || value == nil {
		return nil
	}
	f := &UpdateFacts{}
	if json.Unmarshal(data, f) != nil {
		return nil
	}
	for _, list := range [][]string{f.Done, f.Added, f.Canceled} {
		for i := range list {
			list[i] = oneLine(list[i])
		}
	}
	for i := range f.DatesMoved {
		m := &f.DatesMoved[i]
		m.Milestone, m.Name, m.Field, m.From, m.To = oneLine(m.Milestone), oneLine(m.Name), oneLine(m.Field), oneLine(m.From), oneLine(m.To)
	}
	for i := range f.Unknown {
		f.Unknown[i] = FactUnknown{Field: oneLine(f.Unknown[i].Field), Reason: oneLine(f.Unknown[i].Reason)}
	}
	f.Titles, f.TitlesImportedFrom = nil, nil
	return f
}

// setAge says how old the update is at now. One dated after now was written by
// a computer whose clock differs, and its age is unknown.
func (u *ProjectUpdate) setAge(now time.Time) {
	u.AgeHours = nil
	if age := now.Sub(u.At); age >= 0 {
		hours := age.Hours()
		u.AgeHours = &hours
	}
}

// viewUpdates adds what is not stored: the age, and the titles of the tasks.
func (s *ProjectService) viewUpdates(updates []ProjectUpdate, now time.Time) []ProjectUpdate {
	plan, err := s.repo.LoadPlan()
	if err != nil {
		plan = nil // the ids still say which tasks
	}
	titles := plan.Titles()
	for i := range updates {
		updates[i].setAge(now)
		f := updates[i].Facts
		if f == nil {
			continue
		}
		for _, id := range slices.Concat(f.Done, f.Added, f.Canceled) {
			title, ok := titles[id]
			if !ok {
				continue
			}
			if f.Titles == nil {
				f.Titles = map[string]string{}
			}
			f.Titles[id] = oneLine(title.Text)
			if title.ImportedFrom != "" {
				if f.TitlesImportedFrom == nil {
					f.TitlesImportedFrom = map[string]string{}
				}
				f.TitlesImportedFrom[id] = oneLine(title.ImportedFrom)
			}
		}
	}
	return updates
}

// updates reads every project's updates. A damaged line is an error: passing
// over it could show an older update as the newest, or none.
func (s *ProjectService) updates() (map[string][]ProjectUpdate, error) {
	events, err := s.repo.LoadEventsStrict()
	if err != nil {
		return nil, err
	}
	return projectUpdates(events), nil
}
