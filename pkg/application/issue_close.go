package application

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// IssueTracker is where the issues of imported tasks live.
type IssueTracker interface {
	// Look reads an issue as it is now, and what happened to it since.
	Look(ctx context.Context, link string, since time.Time) (IssueNow, error)
	// Close closes an issue as completed and says why in a comment. It can be
	// closed and the comment missing: then both results are set.
	Close(ctx context.Context, link, comment string) (closed bool, err error)
}

// IssueNow is an issue as the tracker has it.
type IssueNow struct {
	Open bool
	// Stays says what happened after the time asked for that a person should
	// look at first, "" for nothing.
	Stays string
}

// IssueClosing is one issue and what becomes of it.
type IssueClosing struct {
	TaskID  string `json:"task_id"`
	Title   string `json:"title"`
	Link    string `json:"issue"`
	Why     string `json:"why"`
	Private bool   `json:"private,omitempty"`
	Closed  bool   `json:"closed,omitempty"`

	comment  string
	finished time.Time
}

// IssueClosings sorts the issues of a project's tasks.
type IssueClosings struct {
	// Close may be closed, Keep stay open for a person to look at.
	Close []IssueClosing `json:"close"`
	Keep  []IssueClosing `json:"keep"`
	// Unfinished counts tasks somebody still has to work on, Gone the issues
	// that are closed already, Unread those of Keep that could not be read.
	Unfinished int `json:"unfinished"`
	Gone       int `json:"closed_before"`
	Unread     int `json:"unread,omitempty"`
}

// IssueCloser closes the issues of tasks that are verified or accepted, and
// writes nothing in the project.
type IssueCloser struct {
	repo    domain.Repository
	tracker IssueTracker
	private bool
}

// NewIssueCloser closes the issues of a project's tasks, or of its private ones.
func NewIssueCloser(repo domain.Repository, tracker IssueTracker, private bool) *IssueCloser {
	return &IssueCloser{repo: repo, tracker: tracker, private: private}
}

// List says which issues may be closed, and which not and why. It only reads.
func (c *IssueCloser) List(ctx context.Context) (*IssueClosings, error) {
	out := &IssueClosings{Close: []IssueClosing{}, Keep: []IssueClosing{}}
	plan, err := c.repo.LoadPlan()
	if err != nil || plan == nil {
		return out, err
	}
	state, err := c.repo.LoadState()
	if err != nil {
		return nil, err
	}
	events, err := c.repo.LoadEvents()
	if err != nil {
		return nil, err
	}
	verified := verifications(events)
	board := planning.NewBoard(plan, state)
	for _, t := range plan.Tasks {
		link := t.ImportedFrom()
		if link == "" {
			continue
		}
		i := IssueClosing{TaskID: t.ID, Title: t.Title, Link: link, Private: c.private}
		view, result := board.View(t), state.TaskStates[t.ID]
		may := false
		switch view.Status {
		case planning.BoardCanceled:
			i.Why = "the task is canceled; whether that answers the issue is for a person to say"
		case planning.BoardDone:
			may = c.mayClose(&i, view, result, verified[t.ID])
		default:
			out.Unfinished++
			continue
		}
		now, err := c.tracker.Look(ctx, link, i.finished)
		switch {
		case err != nil:
			i.Why = "the issue cannot be read: " + err.Error()
			out.Unread++
			out.Keep = append(out.Keep, i)
		case !now.Open:
			out.Gone++
		case may && now.Stays == "":
			out.Close = append(out.Close, i)
		case may:
			i.Why = now.Stays
			out.Keep = append(out.Keep, i)
		default:
			out.Keep = append(out.Keep, i)
		}
	}
	return out, nil
}

// mayClose applies the rule: the task is verified, or a person accepted it. That
// it is done is one agent's word, and a commit that names it is no more.
func (c *IssueCloser) mayClose(i *IssueClosing, view planning.TaskView, result planning.TaskResult, verified domain.Event) bool {
	finished := result.CompletedAt
	switch {
	case view.Verified:
		i.Why = "verified" + byWhom(verified.Actor, metaString(verified.Metadata, "agent"), verified.Timestamp)
	case view.Accepted:
		i.Why = "accepted" + byWhom(result.Accepted.By, "", result.Accepted.At)
		if finished == nil && !result.Accepted.At.IsZero() {
			finished = &result.Accepted.At
		}
	default:
		i.Why = "the task is done, but neither verified nor accepted"
		return false
	}
	if finished == nil {
		i.Why += ", but roady does not know when the task was finished, so it cannot tell what was said since"
		return false
	}
	i.finished = *finished
	i.comment = "Done in roady."
	if !c.private && plainID.MatchString(i.TaskID) {
		i.comment = "Done in roady, task " + i.TaskID + "."
	}
	return true
}

// plainID is an id that means nothing else in a comment, such as a mention.
var plainID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// byWhom says who it was and when, as far as that is known.
func byWhom(actor, agent string, at time.Time) string {
	out := ""
	if actor != "" {
		out = " by " + actor
		if agent != "" && agent != actor {
			out += " (" + agent + ")"
		}
	}
	if !at.IsZero() {
		out += " on " + at.Local().Format("2006-01-02 15:04")
	}
	return out
}

// verifications finds the last verification of each task.
func verifications(events []domain.Event) map[string]domain.Event {
	out := map[string]domain.Event{}
	for _, e := range events {
		id := metaString(e.Metadata, "task_id")
		if id != "" && metaString(e.Metadata, "event") == "verify" && !e.Timestamp.Before(out[id].Timestamp) {
			out[id] = e
		}
	}
	return out
}

// Apply closes what List found, after a person said yes to it. It looks at
// each issue again, because asking takes time. An issue that fails does not
// keep the others open; the first error is returned with the rest done.
func (c *IssueCloser) Apply(ctx context.Context, list *IssueClosings) error {
	var failed error
	left := []IssueClosing{}
	for _, i := range list.Close {
		if i.comment == "" || i.finished.IsZero() || i.Private != c.private {
			return fmt.Errorf("%s was not decided here", i.Link)
		}
		now, err := c.tracker.Look(ctx, i.Link, i.finished)
		switch {
		case err != nil:
		case !now.Open:
			list.Gone++
			continue
		case now.Stays != "":
			i.Why = now.Stays
			list.Keep = append(list.Keep, i)
			continue
		default:
			i.Closed, err = c.tracker.Close(ctx, i.Link, i.comment)
		}
		if err != nil {
			i.Why = "not closed: " + err.Error()
			if i.Closed {
				i.Why = "closed, but without the comment: " + err.Error()
			}
			if failed == nil {
				failed = fmt.Errorf("%s: %w", i.Link, err)
			}
		}
		left = append(left, i)
	}
	list.Close = left
	return failed
}
