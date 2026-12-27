package planning

import (
	"fmt"
	"regexp"
	"strings"
)

// privateID matches the id of a private task anywhere in a text. The ids are
// random, so they say nothing themselves, and their shape is one no ordinary
// text has. What stands before it does not matter: in JSON a line break is
// written as \n, which looks like a word that goes on.
var privateID = regexp.MustCompile(`(?i)(private-[0-9a-f]{8})(?:[^0-9a-f]|$)`)

// RefusePrivate stops a write that would put a private task, or a mention of
// one, into a file of the repository. Git keeps what was once committed, so
// this is checked where bytes leave roady, whichever command they come from.
func RefusePrivate(file string, data []byte) error {
	if id := privateID.FindSubmatch(data); id != nil {
		return fmt.Errorf("%s names the private task %s: nothing was written, since git would publish it", file, id[1])
	}
	return nil
}

// RefusePrivateText is RefusePrivate for what someone typed, before a change
// starts: refused at its second file, the change would be saved by half.
func RefusePrivateText(texts ...string) error {
	return RefusePrivate("the text", []byte(strings.Join(texts, "\n")))
}
