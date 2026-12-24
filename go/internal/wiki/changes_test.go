package wiki

import (
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/plaintest"
)

// changesSay: the messages of user's Changes, one per line.
func changesSay(wk *Wiki, user string) string {
	var out []string
	for _, e := range plaintest.Must(wk.Content.WikiChanges(access.AsUser(user), ChangesOf{}, 100)) {
		out = append(out, e.Msg)
	}
	return strings.Join(out, "\n")
}
