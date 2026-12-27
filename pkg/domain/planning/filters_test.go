package planning

import (
	"slices"
	"strings"
	"testing"
)

func TestParseTaskStatuses(t *testing.T) {
	got, err := ParseTaskStatuses(" pending, in_progress ,")
	if err != nil || !slices.Equal(got, []TaskStatus{StatusPending, StatusInProgress}) {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := ParseTaskStatuses(""); err != nil || got != nil {
		t.Fatalf("no filter: got %v, %v", got, err)
	}
	if _, err := ParseTaskStatuses("pending,pendign"); err == nil ||
		!strings.Contains(err.Error(), `"pendign"`) || !strings.Contains(err.Error(), "verified") {
		t.Fatalf("want the word and the known ones named, got %v", err)
	}
}

func TestParseTaskPriorities(t *testing.T) {
	got, err := ParseTaskPriorities("high,low")
	if err != nil || !slices.Equal(got, []TaskPriority{PriorityHigh, PriorityLow}) {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := ParseTaskPriorities("urgent"); err == nil || !strings.Contains(err.Error(), "medium") {
		t.Fatalf("got %v", err)
	}
}
