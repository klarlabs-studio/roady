package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

func TestPrintLabelsShowsEveryLabel(t *testing.T) {
	var out bytes.Buffer
	printLabels(&out, &application.LabelList{
		Groups: []planning.LabelGroup{{Name: "Type"}, {Name: "Theme"}},
		Labels: []planning.LabelCount{
			{Label: "Bug", Group: "type", Open: 1},
			{Label: "Alone"},
			{Label: "Orphan", Group: "Gone"},
			{Label: "Leftover", Undefined: true},
		},
	})
	for _, want := range []string{"Group Type", "Bug", "Group Theme\n  (no labels yet)", "Without a group", "Alone", "Orphan", "not defined", "Leftover"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("want %q in:\n%s", want, out.String())
		}
	}
}
