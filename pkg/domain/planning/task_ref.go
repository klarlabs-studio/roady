package planning

import (
	"regexp"
	"strconv"
	"strings"
)

// People and agents read a task by its title; what names it is the id. The
// title is quoted, as it may be anybody's words.

// Ref is the id with the title beside it.
func Ref(id, title string) string {
	if title == "" {
		return id
	}
	return id + " " + strconv.Quote(title)
}

// Titles are the titles of the plan's tasks by id.
func (p *Plan) Titles() map[string]string {
	out := map[string]string{}
	if p != nil {
		for _, t := range p.Tasks {
			out[t.ID] = t.Title
		}
	}
	return out
}

var idLike = regexp.MustCompile(`[A-Za-z0-9_-]+`)

// Mentioned are the titles of the tasks the text names by id. A plain word is
// not taken for an id, whatever a task was once called.
func Mentioned(text string, titles map[string]string) map[string]string {
	out := map[string]string{}
	for _, word := range idLike.FindAllString(text, -1) {
		if title := titles[word]; title != "" && strings.Contains(word, "-") {
			out[word] = title
		}
	}
	return out
}

// Annotate puts the title beside each task id in prose, unless the text holds
// the title already. Not for commands, which are to be copied.
func Annotate(text string, titles map[string]string) string {
	found := Mentioned(text, titles)
	done := map[string]bool{}
	for id, title := range found {
		done[id] = strings.Contains(text, title) || strings.Contains(text, strconv.Quote(title))
	}
	return idLike.ReplaceAllStringFunc(text, func(word string) string {
		title, ok := found[word]
		if !ok || done[word] {
			return word
		}
		done[word] = true
		return Ref(word, title)
	})
}

// Legend says, one line each, what the tasks a text names are called, leaving
// the text and the commands in it as they are.
func Legend(text string, titles map[string]string) string {
	var out strings.Builder
	found := Mentioned(text, titles)
	for _, word := range idLike.FindAllString(text, -1) {
		title, ok := found[word]
		if ok && !strings.Contains(text, title) && !strings.Contains(text, strconv.Quote(title)) {
			out.WriteString("\n  " + word + " is " + strconv.Quote(title))
			delete(found, word)
		}
	}
	return out.String()
}

var roadyMark = regexp.MustCompile(`\[roady:[^\]]*\]?`)

// CommitSubject is the subject roady suggests for the commit of a task: the
// title in words, then the mark. A mark inside the title would name another
// task, so it is taken out.
func CommitSubject(title, id string) string {
	title = strings.Join(strings.Fields(roadyMark.ReplaceAllString(title, "")), " ")
	title = strings.NewReplacer(`"`, "'", "`", "'", "$", "").Replace(title)
	return strings.TrimSpace(title + " [roady:" + id + "]")
}
