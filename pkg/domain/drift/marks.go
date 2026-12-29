package drift

import (
	"regexp"
	"strings"
)

// Mark is a [roady:<task>] mark found in a commit message.
type Mark struct {
	Task string
	// Ignored says why the mark does not count; empty when it does.
	Ignored string
}

// Why a mark does not count.
const (
	inRevert = "it is in a revert"
	inCode   = "it is in a code block"
	inText   = "it is quoted in running text"
)

var (
	markPattern = regexp.MustCompile(`\[roady:([^\]\s]+)\]`)
	// revertLine is what git writes into a revert.
	revertLine = regexp.MustCompile(`(?m)^This reverts commit [0-9a-f]{7,}`)
	// marksOnly is a line that holds marks and nothing else.
	marksOnly     = regexp.MustCompile(`^(?:\[roady:[^\]\s]+\]\s*)+$`)
	quotedInTicks = regexp.MustCompile("`+[^`]+`+")
	fenceRun      = regexp.MustCompile("^(?:`{3,}|~{3,})")
	revertSubject = regexp.MustCompile(`^(?:Revert "|(?i:revert)(?:\([^)]*\))?!?:)`)
)

// Marks returns every mark of the commit, in the order the work was done:
// the commits squashed into it first, and each message's body before its
// subject, which names what the whole amounts to. A mark counts in a subject
// and on a line of its own in a body.
func (c Commit) Marks() []Mark {
	var marks []Mark
	for _, m := range c.Squashed {
		marks = append(marks, m.marks()...)
	}
	own := Message{Subject: c.Subject, Body: c.Body}.marks()
	if isRevert(c.Subject, c.Body) {
		return ignoreAll(append(marks, own...), inRevert)
	}
	return append(marks, own...)
}

func (m Message) marks() []Mark {
	marks := append(bodyMarks(m.Body), subjectMarks(m.Subject)...)
	if isRevert(m.Subject, m.Body) {
		return ignoreAll(marks, inRevert)
	}
	return marks
}

// isRevert tells a message that takes work back, which quotes its marks.
func isRevert(subject, body string) bool {
	if strings.HasPrefix(subject, `Reapply "`) {
		return false // it brings reverted work back, though its body says "reverts"
	}
	return revertSubject.MatchString(subject) || revertLine.MatchString(body)
}

func ignoreAll(marks []Mark, reason string) []Mark {
	for i := range marks {
		marks[i].Ignored = reason
	}
	return marks
}

func marksIn(text, ignored string) []Mark {
	var marks []Mark
	for _, m := range markPattern.FindAllStringSubmatch(text, -1) {
		marks = append(marks, Mark{Task: m[1], Ignored: ignored})
	}
	return marks
}

// subjectMarks counts every mark of a subject except one in backticks.
func subjectMarks(subject string) []Mark {
	marks := marksIn(quotedInTicks.ReplaceAllString(subject, " "), "")
	for _, quoted := range quotedInTicks.FindAllString(subject, -1) {
		marks = append(marks, marksIn(quoted, inCode)...)
	}
	return marks
}

// bodyMarks counts the marks that have a line to themselves outside code.
func bodyMarks(body string) []Mark {
	var marks []Mark
	fence := ""
	for line := range strings.SplitSeq(body, "\n") {
		text := strings.TrimSpace(line)
		var isFence bool
		if fence, isFence = fenceAfter(fence, text); isFence {
			continue
		}
		reason := ""
		switch {
		case fence != "" || isIndentedCode(line) || isTicked(text):
			reason = inCode
		case !marksOnly.MatchString(text):
			reason = inText
		}
		marks = append(marks, marksIn(text, reason)...)
	}
	return marks
}

// fenceAfter returns the fence still open after line, given the one open before
// it, and whether the line is a fence itself. A fence is closed by one of the
// same character, at least as long, with nothing after it.
func fenceAfter(open, line string) (string, bool) {
	fence := fenceRun.FindString(line)
	switch rest := line[len(fence):]; {
	case fence == "":
		return open, false
	case open == "":
		// Backticks that close on the same line are code in the text.
		if fence[0] == '`' && strings.Contains(rest, "`") {
			return "", false
		}
		return fence, true
	case strings.HasPrefix(fence, open) && rest == "":
		return "", true
	}
	return open, false
}

func isIndentedCode(line string) bool {
	return strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t")
}

// isTicked tells a line of which every mark is in backticks.
func isTicked(text string) bool {
	return markPattern.MatchString(text) && !markPattern.MatchString(quotedInTicks.ReplaceAllString(text, ""))
}
