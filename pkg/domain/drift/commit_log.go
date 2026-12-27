package drift

import (
	"regexp"
	"strings"
)

// CommitLogFormat is the git log --format that ParseCommitLog reads: hash,
// subject and body, with separators no message contains.
const CommitLogFormat = "--format=%H%x1f%s%x1f%b%x1e"

// ParseCommitLog reads the output of git log with CommitLogFormat.
func ParseCommitLog(out string) []Commit {
	commits := []Commit{}
	for record := range strings.SplitSeq(out, "\x1e") {
		fields := strings.SplitN(strings.TrimLeft(record, "\n"), "\x1f", 3)
		if len(fields) != 3 || fields[0] == "" {
			continue
		}
		commits = append(commits, Commit{Hash: fields[0], Subject: fields[1], Squashed: squashedSubjects(fields[1], fields[2])})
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
	var subjects []string
	switch {
	case subject == gitSquashSubject:
		// As git log prints them: "commit <hash>", headers, then the
		// message indented by four spaces, its subject first.
		wanted := false
		for line := range strings.Lines(body) {
			if strings.HasPrefix(line, "commit ") {
				wanted = true
			} else if text, ok := strings.CutPrefix(line, "    "); ok && wanted {
				subjects = append(subjects, strings.TrimSpace(text))
				wanted = false
			}
		}
	case pullRequestTitle.MatchString(subject):
		for line := range strings.Lines(body) {
			if text, ok := strings.CutPrefix(line, "* "); ok {
				subjects = append(subjects, strings.TrimSpace(text))
			}
		}
	}
	return subjects
}
