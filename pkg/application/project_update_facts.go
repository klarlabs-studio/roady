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
	// The log is read under its lock: it then holds every entry stamped up to
	// until, and what comes after is for the next update. The state is read
	// afterwards, so that it knows of all the log tells.
	var until time.Time
	var events []domain.Event
	if err := s.repo.WithLogLock(func() (err error) {
		until = s.now().Round(0)
		events, err = s.repo.LoadEventsStrict()
		return err
	}); err != nil {
		return nil, err
	}
	since, reason := factsSince(events, id, until)
	if reason != "" {
		return unknownFacts(until, reason), nil
	}
	plan, err := s.repo.LoadPlan()
	if err != nil {
		return nil, err
	}
	return factsBetween(events, plan, c, id, since, until, until, s.repo.LoadState)
}

// factsBetween is what happened to the project's tasks and dates after since
// and up to until. The state is read after the log, so that it knows of all the
// log tells. read is when that was: a completion the state has from well before
// and the log lacks is unknown, not none.
func factsBetween(events []domain.Event, plan *planning.Plan, c *planning.ProjectCatalog, id string,
	since, until, read time.Time, loadState func() (*planning.ExecutionState, error)) (*UpdateFacts, error) {
	events = slices.DeleteFunc(slices.Clone(events), func(e domain.Event) bool { return e.Timestamp.After(until) })
	var tasks []planning.Task
	for _, t := range orEmptyPlan(plan).Tasks {
		if c.Tasks[t.ID].Project == id {
			tasks = append(tasks, t)
		}
	}
	history := readFigureHistory(events, tasks, plan, c, until)
	// The log as the last update found it, for what was done already then.
	earlier := readFigureHistory(slices.DeleteFunc(slices.Clone(events), func(e domain.Event) bool {
		return e.Timestamp.After(since)
	}), tasks, plan, c, since)
	state, err := loadState()
	if err != nil {
		return nil, err
	}
	board := planning.NewBoard(plan, state)

	f := &UpdateFacts{Since: &since, Until: &until, Unknown: []FactUnknown{}, DatesMoved: movedDates(events, id, since, until)}
	f.Done, f.Canceled = []string{}, []string{}
	var noDone, noCancel int
	for _, t := range tasks {
		switch board.Status(t) {
		case planning.BoardDone:
			now, before := history.tasks[t.ID], earlier.tasks[t.ID]
			// Completing writes more than one entry, so a later one is no
			// news unless the task was undone in between.
			already := !before.completion().IsZero() && !now.invalidated.After(since)
			if at := now.completion(); !at.IsZero() {
				if at.After(since) && !already {
					f.Done = append(f.Done, t.ID)
				}
			} else if unrecorded(state.TaskStates[t.ID].CompletedAt, since, read) {
				noDone++
			}
		case planning.BoardCanceled:
			if at := history.tasks[t.ID].canceled; at.IsZero() {
				noCancel++
			} else if at.After(since) {
				f.Canceled = append(f.Canceled, t.ID)
			}
		}
	}
	added, noJoin := joinedSince(events, tasks, id, since, until)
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
			f.Unknown = append(f.Unknown, FactUnknown{Field: gap.field, Reason: fmt.Sprintf("this audit log has %s: %d", gap.what, gap.n)})
		}
	}
	return f, nil
}

// completionInFlight is how long a completion may take from the state to the
// log: longer than a writer waits for the log's lock.
const completionInFlight = time.Minute

// unrecorded says whether a done task with no completion in the log leaves the
// done tasks of the window unknown. completed is what the state says. One just
// saved is still on its way to the log, so that the next update has it. One
// saved shortly before the window may have been passed over as that by the last
// update, so it counts here too; one from before that is not news.
func unrecorded(completed *time.Time, since, until time.Time) bool {
	if completed == nil {
		return true
	}
	return completed.After(since.Add(-completionInFlight)) && until.Sub(*completed) > completionInFlight
}

func unknownFacts(until time.Time, reason string) *UpdateFacts {
	f := &UpdateFacts{Until: &until, Unknown: []FactUnknown{}}
	for _, field := range []string{"since", "done", "added", "canceled", "dates_moved"} {
		f.Unknown = append(f.Unknown, FactUnknown{Field: field, Reason: reason})
	}
	return f
}

// factsSince is where the last update stopped, or else when the project was
// added.
func factsSince(events []domain.Event, id string, now time.Time) (time.Time, string) {
	if len(events) == 0 {
		return time.Time{}, "there is no audit log"
	}
	var since time.Time
	if last := projectUpdates(slices.Clone(events))[id]; len(last) > 0 {
		since = last[0].At
		if f := last[0].Facts; f != nil && f.Until != nil {
			since = *f.Until
		}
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
