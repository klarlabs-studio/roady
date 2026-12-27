package drift

import (
	"regexp"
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
		commits = append(commits, Commit{Hash: hash, Subject: subject, Squashed: squashedSubjects(subject, body)})
	}
	return commits
}

// gitSquashSubject is the message git proposes after merge --squash.
const gitSquashSubject = "Squashed commit of the following:"

// pullRequestTitle is the subject GitHub gives a squashed pull request.
var pullRequestTitle = regexp.MustCompile(`\(#\d+\)$`)

// squashedSubjects returns the subjects of the commits a squash merge folded
// into one, nil for any other commit. Only the two known layouts count: text
// in a commit's body is prose, and a marker mentioned there claims nothing.
func squashedSubjects(subject, body string) []string {
	switch {
	case subject == gitSquashSubject:
		return gitSquashSubjects(body)
	case pullRequestTitle.MatchString(subject):
		return gitHubSquashSubjects(body)
	}
	return nil
}

// gitSquashSubjects reads commits as git log prints them: "commit <hash>",
// headers, then the message indented by four spaces. Its first paragraph is
// the subject.
func gitSquashSubjects(body string) []string {
	var subjects, subject []string
	wanted := false
	end := func() {
		if len(subject) > 0 {
			subjects = append(subjects, strings.Join(subject, " "))
			subject, wanted = nil, false
		}
	}
	for line := range strings.SplitSeq(body, "\n") {
		text, indented := strings.CutPrefix(line, "    ")
		text = strings.TrimSpace(text)
		switch {
		case strings.HasPrefix(line, "commit "):
			end()
			wanted = true
		case indented && text != "" && wanted:
			subject = append(subject, text)
		default:
			end()
		}
	}
	end()
	return subjects
}

// gitHubSquashSubjects reads "* <subject>" entries, each a paragraph of its
// own, the first at the start. A list inside a commit's text has its items on
// neighbouring lines and is left alone.
func gitHubSquashSubjects(body string) []string {
	var subjects []string
	for i, paragraph := range strings.Split(strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n")), "\n\n") {
		text, ok := strings.CutPrefix(strings.TrimSpace(paragraph), "* ")
		if !ok || strings.Contains(text, "\n") {
			if i == 0 {
				return nil
			}
			continue
		}
		subjects = append(subjects, strings.TrimSpace(text))
	}
	if len(subjects) < 2 {
		return nil // GitHub lists the commits only when there are several
	}
	return subjects
}
