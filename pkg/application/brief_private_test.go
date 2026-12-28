package application_test

import (
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

func TestWhichBriefComesFirst(t *testing.T) {
	type side struct {
		mode, priority, due string
		waits               bool
	}
	brief := func(id string, s side) *application.TaskBrief {
		b := &application.TaskBrief{Mode: s.mode, WaitsForPlan: s.waits}
		if s.mode != "none" {
			b.Task = &application.BriefTask{ID: id, Priority: s.priority, DueDate: planning.DueDate(s.due)}
		}
		return b
	}
	for name, tc := range map[string]struct {
		public, private side
		sortDue         bool
		first, next     string
	}{
		"nothing private":           {side{mode: "suggested"}, side{mode: "none"}, false, "public", ""},
		"nothing public":            {side{mode: "none"}, side{mode: "suggested"}, false, "private", ""},
		"nothing at all":            {side{mode: "none"}, side{mode: "none"}, false, "", ""},
		"the same priority":         {side{mode: "suggested", priority: "high"}, side{mode: "suggested", priority: "high"}, false, "public", "private"},
		"the higher priority":       {side{mode: "suggested", priority: "low"}, side{mode: "suggested", priority: "high"}, false, "private", "public"},
		"what is in progress":       {side{mode: "suggested", priority: "high"}, side{mode: "active", priority: "low"}, false, "private", "public"},
		"two in progress":           {side{mode: "active", priority: "high"}, side{mode: "active", priority: "low", due: "2027-01-01"}, true, "public", ""},
		"what can start now":        {side{mode: "suggested", priority: "high", waits: true}, side{mode: "suggested", priority: "low"}, false, "private", "public"},
		"the deadline, when asked":  {side{mode: "suggested", priority: "high"}, side{mode: "suggested", due: "2027-01-02"}, true, "private", "public"},
		"the earlier of two":        {side{mode: "suggested", due: "2027-01-01"}, side{mode: "suggested", priority: "high", due: "2027-01-02"}, true, "public", "private"},
		"no deadline, unless asked": {side{mode: "suggested", priority: "high"}, side{mode: "suggested", due: "2027-01-02"}, false, "public", "private"},
	} {
		public := brief("public", tc.public)
		public.Ready, public.Remaining, public.Triage, public.PlanStatus = 3, 4, 5, "pending"
		private := brief("private", tc.private)
		private.Ready, private.Triage = 7, 2
		got := public.WithPrivate(private, tc.sortDue)
		first, next := "", ""
		if got.Task != nil {
			first = got.Task.ID
		}
		if got.Next != nil {
			next = got.Next.ID
		}
		if first != tc.first || next != tc.next {
			t.Errorf("%s: %q then %q, want %q then %q", name, first, next, tc.first, tc.next)
		}
		if got.Ready != 3 || got.Remaining != 4 || got.Triage != 5 || got.PlanStatus != "pending" || got.PrivateTriage != 2 {
			t.Errorf("%s: figures %+v", name, got)
		}
		if !strings.Contains(got.Render(), "2 private task(s) in triage") {
			t.Errorf("%s: %s", name, got.Render())
		}
	}
}
