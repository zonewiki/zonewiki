package wiki_test

import (
	"sort"
	"zonewiki/internal/access"
)

func titles(tasks []*access.Task) []string {
	out := []string{}
	for _, t := range tasks {
		out = append(out, t.Title)
	}
	sort.Strings(out)
	return out
}
