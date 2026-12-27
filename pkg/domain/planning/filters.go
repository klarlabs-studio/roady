package planning

import (
	"fmt"
	"strings"
)

// ParseTaskStatuses reads a comma-separated status filter. A word that is no
// status is an error: dropped, it left the filter wider than what was asked
// for, down to showing everything.
func ParseTaskStatuses(list string) ([]TaskStatus, error) {
	return parseFilter(list, "status", AllTaskStatuses())
}

// ParseTaskPriorities reads a comma-separated priority filter, as
// ParseTaskStatuses does for statuses.
func ParseTaskPriorities(list string) ([]TaskPriority, error) {
	return parseFilter(list, "priority", AllTaskPriorities())
}

func parseFilter[T ~string](list, what string, known []T) ([]T, error) {
	var out []T
	for word := range strings.SplitSeq(list, ",") {
		word = strings.TrimSpace(word)
		if word == "" {
			continue
		}
		value, ok := findWord(known, word)
		if !ok {
			return nil, fmt.Errorf("unknown %s %q: use %s", what, word, joinWords(known))
		}
		out = append(out, value)
	}
	return out, nil
}

func findWord[T ~string](known []T, word string) (T, bool) {
	for _, k := range known {
		if string(k) == word {
			return k, true
		}
	}
	return "", false
}

func joinWords[T ~string](known []T) string {
	words := make([]string, len(known))
	for i, k := range known {
		words[i] = string(k)
	}
	return strings.Join(words, ", ")
}
