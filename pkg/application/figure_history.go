package application

import (
	"strings"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

type figureTaskDates struct {
	created, done, invalidated time.Time
	canceled                   time.Time
	starts                     []time.Time
}

func (d figureTaskDates) firstStart() time.Time {
	var first time.Time
	for _, start := range d.starts {
		if !start.Before(d.created) {
			keepEarliest(&first, start)
		}
	}
	return first
}

func (d figureTaskDates) completion() time.Time {
	if d.done.After(d.invalidated) && !d.done.Before(d.created) {
		return d.done
	}
	return time.Time{}
}

type figureProjectChange struct {
	at     time.Time
	status string
}

type figureHistory struct {
	tasks      map[string]*figureTaskDates
	projects   map[string]figureProjectChange
	updates    map[string][]ProjectUpdate
	taskEvents int
}

// The log can be union-merged. Collect dates by timestamp without sorting
// the log or looking through it again for each task.
// It counts the work of every task of the plan: a lost state matters for the
// tasks that selected ones wait for, too.
func readFigureHistory(events []domain.Event, tasks []planning.Task, plan *planning.Plan, catalog *planning.ProjectCatalog, now time.Time) figureHistory {
	h := figureHistory{tasks: map[string]*figureTaskDates{}, projects: map[string]figureProjectChange{}}
	for _, t := range tasks {
		h.tasks[t.ID] = &figureTaskDates{}
	}
	others := map[string]*figureTaskDates{}
	for _, t := range orEmptyPlan(plan).Tasks {
		if h.tasks[t.ID] == nil {
			others[t.ID] = &figureTaskDates{}
		}
	}
	for _, e := range events {
		if e.Timestamp.IsZero() {
			continue
		}
		ahead := e.Timestamp.After(now) // another computer's clock: work, but no date
		action := e.Action
		if action == "" {
			action = e.Type
		}
		if ahead && (action == "plan.capture" || strings.HasPrefix(action, "project.")) {
			continue
		}
		switch action {
		case "plan.capture":
			h.capture(e)
		case "project.added", "project.edited":
			h.projectChange(e, action, catalog)
		default:
			id := metaString(e.Metadata, "task_id")
			if id == "" {
				id = e.AggregateID
			}
			dates := h.tasks[id]
			if dates == nil {
				dates = others[id]
			}
			if dates != nil && ahead {
				dates = &figureTaskDates{} // counts, and tells no date
			}
			if dates != nil && dates.observe(action, metaString(e.Metadata, "event"), e.Timestamp) {
				h.taskEvents++
			}
		}
	}
	return h
}

func (h figureHistory) capture(e domain.Event) {
	changes, _ := e.Metadata["changes"].([]any)
	for _, change := range changes {
		m, _ := change.(map[string]any)
		dates := h.taskCapture(metaString(m, "item"))
		if dates == nil {
			continue
		}
		switch metaString(m, "change") {
		case "created":
			keepLatest(&dates.created, e.Timestamp)
		case "updated":
			fields, _ := m["fields"].(map[string]any)
			triage, _ := fields["triage"].(map[string]any)
			next, _ := triage["to"].(map[string]any)
			if metaString(next, "status") == string(planning.TriageCanceled) {
				keepLatest(&dates.invalidated, e.Timestamp)
				keepLatest(&dates.canceled, e.Timestamp)
			}
		}
	}
	for _, item := range listOf(e.Metadata["created"]) {
		if dates := h.taskCapture(item); dates != nil {
			keepLatest(&dates.created, e.Timestamp)
		}
	}
}

func (h figureHistory) taskCapture(item string) *figureTaskDates {
	id, ok := strings.CutPrefix(item, "task:")
	if !ok {
		return nil
	}
	return h.tasks[id]
}

func (h figureHistory) projectChange(e domain.Event, action string, catalog *planning.ProjectCatalog) {
	id := metaString(e.Metadata, "project_id")
	if _, ok := catalog.Projects[id]; !ok || e.Timestamp.Before(h.projects[id].at) {
		return
	}
	before, _ := e.Metadata["before"].(map[string]any)
	after, _ := e.Metadata["after"].(map[string]any)
	status, prior := metaString(after, "status"), metaString(before, "status")
	if action == "project.edited" && prior == "" {
		return
	}
	if _, err := planning.ParseProjectStatus(status); err == nil && status != prior {
		h.projects[id] = figureProjectChange{at: e.Timestamp, status: status}
	}
}

func (d *figureTaskDates) observe(action, event string, at time.Time) bool {
	switch action {
	case "task.started":
		d.starts = append(d.starts, at)
	case "task.completed":
		keepLatest(&d.done, at)
	case "task.transition", "task.transitioned":
		switch event {
		case "start":
			d.starts = append(d.starts, at)
		case "complete":
			keepLatest(&d.done, at)
		case "reopen", "return", "submit":
			keepLatest(&d.invalidated, at)
		case "block", "unblock", "stop", "verify":
		default:
			return false
		}
	case "task.blocked", "task.unblocked", "task.verified", "task.accepted", "task.assign",
		"task.evidence", "task.check", "task.claim_expired", "task.claim_renewed", "task.check_changed", "task.regression":
	default:
		return false
	}
	return true
}

func keepEarliest(old *time.Time, at time.Time) {
	if !at.IsZero() && (old.IsZero() || at.Before(*old)) {
		*old = at
	}
}

func keepLatest(old *time.Time, at time.Time) {
	if at.After(*old) {
		*old = at
	}
}
