package planning

import (
	"slices"
	"strings"
)

// LabelsFor picks the project's labels for names from another tracker. A name
// the project defines is that label; otherwise alias may give the project's
// word for it. leftOut are the names no label was found for, and those that
// name two labels of one group: which one is meant is for a person to say.
// With create a name nothing defines is kept, for the caller to define.
func (p *Plan) LabelsFor(names []string, alias map[string]string, create bool) (labels, leftOut []string) {
	set := p.labelSet()
	from := map[string]string{} // the label -> the name it was given by
	for _, raw := range names {
		name, err := cleanLabelName(raw)
		if err != nil || name == "" || set.group(name) >= 0 {
			leftOut = append(leftOut, raw)
			continue
		}
		i := set.label(name)
		if i < 0 {
			if other, ok := alias[strings.ToLower(name)]; ok {
				i = set.label(other)
			}
		}
		switch {
		case i >= 0:
			name = set.Labels[i].Name
		case !create:
			leftOut = append(leftOut, raw)
			continue
		}
		if indexFold(labels, name) < 0 {
			labels = append(labels, name)
			from[name] = raw
		}
	}
	groups := map[string]int{}
	for _, l := range labels {
		groups[set.groupOf(l)]++
	}
	labels = slices.DeleteFunc(labels, func(l string) bool {
		twice := set.groupOf(l) != "" && groups[set.groupOf(l)] > 1
		if twice {
			leftOut = append(leftOut, from[l])
		}
		return twice
	})
	return labels, leftOut
}
