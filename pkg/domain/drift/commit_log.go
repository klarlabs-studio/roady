package drift

import (
	"regexp"
	"slices"
	"strings"
)

// CommitLogArgs are the git log arguments whose output ParseCommitLog reads.
// NUL ends a commit: it is the one character a message cannot contain, so a
// commit's text cannot pass for another commit.
func CommitLogArgs() []string {
	return []string{"log", "-z", "--format=%H%n%s%n%b"}
}

// ParseCommitLog reads the output of git log with CommitLogArgs.
func ParseCommitLog(out string) []Commit {
	commits := []Commit{}
	for record := range strings.SplitSeq(out, "\x00") {
		hash, message, ok := strings.Cut(record, "\n")
		if !ok || hash == "" {
			continue
		}
		subject, body, _ := strings.Cut(message, "\n")
		squashed, rest := splitSquash(subject, strings.ReplaceAll(body, "\r\n", "\n"))
		commits = append(commits, Commit{Hash: hash, Subject: subject, Body: rest, Squashed: squashed})
	}
	return commits
}

// gitSquashSubject is the message git proposes after merge --squash.
const gitSquashSubject = "Squashed commit of the following:"

// pullRequestTitle is the subject GitHub gives a squashed pull request.
var pullRequestTitle = regexp.MustCompile(`\(#\d+\)$`)

// squashedCommit starts a commit in the message git proposes; decorations may
// follow the hash.
var squashedCommit = regexp.MustCompile(`^commit [0-9a-f]{40,64}\b`)

// splitSquash splits the body of a squash merge into the messages folded into
// it, oldest first, and the text that belongs to none of them. Only the two
// known layouts are split; any other body is returned whole.
func splitSquash(subject, body string) (folded []Message, rest string) {
	switch {
	case subject == gitSquashSubject:
		return gitSquashMessages(body)
	case pullRequestTitle.MatchString(subject):
		if folded = gitHubSquashMessages(body); folded != nil {
			return folded, ""
		}
	}
	return nil, body
}

// gitSquashMessages reads commits as git log prints them: "commit <hash>",
// headers, then the message indented by four spaces.
func gitSquashMessages(body string) (folded []Message, rest string) {
	var message, other []string
	inCommit := false
	end := func() {
		if m := messageOf(message); m.Subject != "" {
			folded = append(folded, m)
		}
		message = nil
	}
	for line := range strings.SplitSeq(body, "\n") {
		text, indented := strings.CutPrefix(line, "    ")
		if strings.TrimSpace(text) == "" {
			text = "" // an empty line, whatever space it holds, ends a paragraph
		}
		switch {
		case squashedCommit.MatchString(line):
			end()
			inCommit = true
		case inCommit && (indented || line == ""):
			message = append(message, text)
		case inCommit && len(message) <= 1:
			// a header, and the empty line that ends them
		default:
			end()
			inCommit = false
			other = append(other, line)
		}
	}
	end()
	slices.Reverse(folded) // git lists the newest first
	return folded, strings.Join(other, "\n")
}

// messageOf splits the lines of a message: its first paragraph is the subject.
func messageOf(lines []string) Message {
	text := strings.Trim(strings.Join(lines, "\n"), "\n")
	subject, body, _ := strings.Cut(text, "\n\n")
	var words []string
	for line := range strings.SplitSeq(subject, "\n") {
		words = append(words, strings.TrimSpace(line))
	}
	return Message{Subject: strings.TrimSpace(strings.Join(words, " ")), Body: body}
}

// gitHubSquashMessages reads "* <subject>" entries, each a paragraph of its
// own, the first at the start, each followed by its body. A list inside a
// commit's text has its items on neighbouring lines and is left in the body.
func gitHubSquashMessages(body string) []Message {
	var folded []Message
	fence := "" // open in the text of the entry before
	for i, paragraph := range strings.Split(strings.Trim(body, "\n"), "\n\n") {
		text, ok := strings.CutPrefix(strings.Trim(paragraph, "\n"), "* ")
		switch {
		case ok && fence == "" && !strings.Contains(text, "\n* "):
			folded = append(folded, Message{Subject: strings.Join(strings.Fields(text), " ")})
		case i == 0:
			return nil
		default:
			last := &folded[len(folded)-1]
			last.Body = strings.TrimPrefix(last.Body+"\n\n"+paragraph, "\n\n")
			for line := range strings.SplitSeq(paragraph, "\n") {
				fence, _ = fenceAfter(fence, strings.TrimSpace(line))
			}
		}
	}
	if len(folded) < 2 {
		return nil // GitHub lists the commits only when there are several
	}
	return folded
}
