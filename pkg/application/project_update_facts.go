package application

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// updateFacts works out what happened to a project since its last update, or
// since it was added. It only reads the audit log: nobody types these.
func (s *ProjectService) updateFacts(c *planning.ProjectCatalog, id string) (*UpdateFacts, error) {
	now := s.now()
	events, err := s.repo.LoadEventsStrict()
	if err != nil {
		return nil, err
	}
	since, reason := factsSince(events, id, now)
	if reason != "" {
		return unknownFacts(reason), nil
	}
	plan, err := s.repo.LoadPlan()
	if err != nil {
		return nil, err
	}
	var tasks []planning.Task
	for _, t := range orEmptyPlan(plan).Tasks {
		if c.Tasks[t.ID].Project == id {
			tasks = append(tasks, t)
		}
	}
	history := readFigureHistory(events, tasks, plan, c, now)
	state, err := s.repo.LoadState()
	if err != nil {
		return nil, err
	}
	board := planning.NewBoard(plan, state)

	f := &UpdateFacts{Since: &since, Unknown: []FactUnknown{}, DatesMoved: movedDates(events, id, since, now)}
	f.Done, f.Canceled = []string{}, []string{}
	var noDone, noCancel int
	for _, t := range tasks {
		switch board.Status(t) {
		case planning.BoardDone:
			if at := history.tasks[t.ID].completion(); at.IsZero() {
				noDone++
			} else if at.After(since) {
				f.Done = append(f.Done, t.ID)
			}
		case planning.BoardCanceled:
			if at := history.tasks[t.ID].canceled; at.IsZero() {
				noCancel++
			} else if at.After(since) {
				f.Canceled = append(f.Canceled, t.ID)
			}
		}
	}
	added, noJoin := joinedSince(events, tasks, id, since, now)
	f.Added = added
	for _, gap := range []struct {
		field, what string
		n           int
		list        *[]string
	}{
		{"done", "no completion for some done tasks", noDone, &f.Done},
		{"canceled", "no cancellation for some canceled tasks", noCancel, &f.Canceled},
		{"added", "no record of some tasks joining the project", noJoin, &f.Added},
	} {
		if gap.n > 0 {
			*gap.list = nil
			f.Unknown = append(f.Unknown, FactUnknown{gap.field, fmt.Sprintf("this audit log has %s: %d", gap.what, gap.n)})
		}
	}
	return f, nil
}

func unknownFacts(reason string) *UpdateFacts {
	f := &UpdateFacts{Unknown: []FactUnknown{}}
	for _, field := range []string{"since", "done", "added", "canceled", "dates_moved"} {
		f.Unknown = append(f.Unknown, FactUnknown{field, reason})
	}
	return f
}

// factsSince is the time of the last update, or else of the project's creation.
func factsSince(events []domain.Event, id string, now time.Time) (time.Time, string) {
	if len(events) == 0 {
		return time.Time{}, "there is no audit log"
	}
	var since time.Time
	if last := projectUpdates(slices.Clone(events))[id]; len(last) > 0 {
		since = last[0].At
	} else {
		for _, e := range events {
			if e.Action == "project.added" && metaString(e.Metadata, "project_id") == id {
				keepEarliest(&since, e.Timestamp)
			}
		}
	}
	switch {
	case since.IsZero():
		return since, "the audit log does not say when the project was added"
	case since.After(now):
		return since, "the last update is dated after now, by another computer's clock"
	}
	return since, ""
}

// joinedSince lists the tasks the project has now that came into it after
// since, and counts those the log does not say it of.
func joinedSince(events []domain.Event, tasks []planning.Task, project string, since, now time.Time) ([]string, int) {
	joined := map[string]time.Time{}
	join := func(task string, at time.Time) {
		if latest := joined[task]; at.After(latest) {
			joined[task] = at
		}
	}
	for _, e := range events {
		if e.Timestamp.After(now) {
			continue
		}
		switch e.Action {
		case "project.task_assigned":
			before, _ := e.Metadata["before"].(map[string]any)
			after, _ := e.Metadata["after"].(map[string]any)
			if metaString(after, "project") == project && metaString(before, "project") != project {
				join(metaString(e.Metadata, "task_id"), e.Timestamp)
			}
		case "plan.adopted":
			// It names the tasks and not their project: any later move has
			// an entry of its own.
			adoption, _ := e.Metadata["adoption"].(map[string]any)
			ids, _ := adoption["tasks"].(map[string]any)
			for old := range ids {
				join(metaString(ids, old), e.Timestamp)
			}
		}
	}
	out, unknown := []string{}, 0
	for _, t := range tasks {
		switch at, ok := joined[t.ID]; {
		case !ok:
			unknown++
		case at.After(since):
			out = append(out, t.ID)
		}
	}
	return out, unknown
}

// movedDates compares each date's value before its first change after since
// with the one after its last.
func movedDates(events []domain.Event, project string, since, now time.Time) []MovedDate {
	changes := []domain.Event{}
	for _, e := range events {
		if (e.Action == "project.edited" || e.Action == "project.milestone.edited") &&
			metaString(e.Metadata, "project_id") == project && e.Timestamp.After(since) && !e.Timestamp.After(now) {
			changes = append(changes, e)
		}
	}
	slices.SortStableFunc(changes, func(a, b domain.Event) int { return a.Timestamp.Compare(b.Timestamp) })
	moved := map[string]*MovedDate{}
	for _, e := range changes {
		before, _ := e.Metadata["before"].(map[string]any)
		after, _ := e.Metadata["after"].(map[string]any)
		milestone := metaString(e.Metadata, "milestone_id")
		for _, field := range []string{"start", "target"} {
			from, to := metaString(before, field), metaString(after, field)
			if from == to {
				continue
			}
			key := milestone + " " + field
			if moved[key] == nil {
				moved[key] = &MovedDate{Milestone: milestone, Field: field, From: from}
			}
			moved[key].To, moved[key].Name = to, metaString(e.Metadata, "milestone_name")
		}
	}
	out := []MovedDate{}
	for _, key := range slices.SortedFunc(maps.Keys(moved), strings.Compare) {
		if m := moved[key]; m.From != m.To {
			out = append(out, *m)
		}
	}
	return out
}
