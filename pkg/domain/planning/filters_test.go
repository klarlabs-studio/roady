package planning

import (
	"slices"
	"strings"
	"testing"
)

func TestParseTaskPriorities(t *testing.T) {
	got, err := ParseTaskPriorities("high,low")
	if err != nil || !slices.Equal(got, []TaskPriority{PriorityHigh, PriorityLow}) {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := ParseTaskPriorities("urgent"); err == nil || !strings.Contains(err.Error(), "medium") {
		t.Fatalf("got %v", err)
	}
}
