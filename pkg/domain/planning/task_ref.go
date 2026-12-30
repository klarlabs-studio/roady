package planning

import (
	"regexp"
	"strconv"
	"strings"
)

// People and agents read a task by its title; what names it is the id. The
// title is quoted, as it may be anybody's words.

// TaskTitle is a title with where it is from. Whatever writes one beside an id
// takes this, so that the words of an issue are marked wherever they stand.
type TaskTitle struct {
	Text string
	// ImportedFrom is the issue the title is from, "" for any other task.
	ImportedFrom string
}

// Quoted is the title in quotes; that of an issue says that it is one.
func (t TaskTitle) Quoted() string {
	if t.ImportedFrom == "" {
		return strconv.Quote(t.Text)
	}
	return strconv.Quote(t.Text) + " (title of an issue)"
}

// TitleRef is the task's title as it is written beside its id.
func (t Task) TitleRef() TaskTitle { return TaskTitle{t.Title, t.ImportedFrom()} }

// Ref is the id with the title beside it.
func Ref(id string, title TaskTitle) string {
	if title.Text == "" {
		return id
	}
	return id + " " + title.Quoted()
}

// Titles are the titles of the plan's tasks by id.
func (p *Plan) Titles() map[string]TaskTitle {
	out := map[string]TaskTitle{}
	if p != nil {
		for _, t := range p.Tasks {
			out[t.ID] = t.TitleRef()
		}
	}
	return out
}

// TitleFields splits titles into what an answer carries in fields of its own:
// the titles, and the issues those of issues are from. Nil when empty.
func TitleFields(titles map[string]TaskTitle) (text, importedFrom map[string]string) {
	for id, t := range titles {
		if t.Text == "" {
			continue
		}
		if text == nil {
			text = map[string]string{}
		}
		text[id] = t.Text
		if t.ImportedFrom != "" {
			if importedFrom == nil {
				importedFrom = map[string]string{}
			}
			importedFrom[id] = t.ImportedFrom
		}
	}
	return text, importedFrom
}

// said reports whether the text holds the title already, so that it need not be
// written again. That of an issue only counts with its mark.
func (t TaskTitle) said(text string) bool {
	if t.ImportedFrom != "" {
		return strings.Contains(text, t.Quoted())
	}
	return strings.Contains(text, t.Text) || strings.Contains(text, t.Quoted())
}

var idLike = regexp.MustCompile(`[A-Za-z0-9_-]+`)

// Mentioned are the titles of the tasks the text names by id. A plain word is
// not taken for an id, whatever a task was once called.
func Mentioned(text string, titles map[string]TaskTitle) map[string]TaskTitle {
	out := map[string]TaskTitle{}
	for _, word := range idLike.FindAllString(text, -1) {
		if title := titles[word]; title.Text != "" && strings.Contains(word, "-") {
			out[word] = title
		}
	}
	return out
}

// Annotate puts the title beside each task id in prose, unless the text holds
// the title already. Not for commands, which are to be copied.
func Annotate(text string, titles map[string]TaskTitle) string {
	found := Mentioned(text, titles)
	done := map[string]bool{}
	for id, title := range found {
		done[id] = title.said(text)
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
func Legend(text string, titles map[string]TaskTitle) string {
	var out strings.Builder
	found := Mentioned(text, titles)
	for _, word := range idLike.FindAllString(text, -1) {
		title, ok := found[word]
		if ok && !title.said(text) {
			out.WriteString("\n  " + word + " is " + title.Quoted())
			delete(found, word)
		}
	}
	return out.String()
}

// CommitSubject is the subject roady suggests for the commit of a task: the
// title in words, then the mark. A title is anybody's words and must not form a
// mark of another task, so it keeps no square bracket at all: without one there
// is none, whatever else is taken out or put in.
func CommitSubject(title, id string) string {
	title = strings.NewReplacer(`"`, "'", "`", "'", "$", "", `\`, "", "[", "", "]", "").Replace(title)
	title = strings.Join(strings.Fields(title), " ")
	return strings.TrimSpace(title + " [roady:" + id + "]")
}

// Rename puts for each id in the text what names maps it to. An id in quotes
// loses them when the replacement brings its own quotes or brackets.
func Rename(text string, names map[string]string) string {
	for id, name := range names {
		if strings.HasPrefix(name, `"`) || strings.HasPrefix(name, "(") {
			text = strings.ReplaceAll(text, `"`+id+`"`, name)
		}
	}
	return idLike.ReplaceAllStringFunc(text, func(word string) string {
		if name, ok := names[word]; ok {
			return name
		}
		return word
	})
}
